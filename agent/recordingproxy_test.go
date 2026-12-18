package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/intercept"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

func TestRecordingProxyRegistrationOwnership(t *testing.T) {
	unregOld := RegisterRecordingProxyTaskURL(func(rawURL, taskID string, paced bool) string {
		return "old:" + taskID
	})
	unregNew := RegisterRecordingProxyTaskURL(func(rawURL, taskID string, paced bool) string {
		return "new:" + taskID
	})
	unregOld()
	if got := RecordingProxyTaskURLFor("http://proxy", "42", false); got != "new:42" {
		t.Fatalf("old cleanup cleared the newer registration: %q", got)
	}
	RegisterRecordingProxyTaskURL(nil)()
	if got := RecordingProxyTaskURLFor("http://proxy", "42", false); got != "new:42" {
		t.Fatalf("nil registration cleared the active signer: %q", got)
	}
	unregNew()
	if got := RecordingProxyTaskURLFor("http://proxy", "42", false); got != "http://proxy" {
		t.Fatalf("active cleanup left signer installed: %q", got)
	}
}

func TestProxyEnvForTaskSignsOrFallsBack(t *testing.T) {
	proxyVars := map[string]bool{"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true}
	proxyValues := func(env []string) []string {
		var out []string
		for _, e := range env {
			if k, v, _ := strings.Cut(e, "="); proxyVars[strings.ToUpper(k)] {
				out = append(out, v)
			}
		}
		return out
	}
	assertProxy := func(env []string, want, what string) {
		t.Helper()
		got := proxyValues(env)
		if len(got) != 6 {
			t.Fatalf("%s: %d proxy vars, want 6: %v", what, len(got), env)
		}
		for _, v := range got {
			if v != want {
				t.Fatalf("%s: proxy value %q, want %q", what, v, want)
			}
		}
	}

	unreg := RegisterRecordingProxyTaskURL(func(rawURL, taskID string, paced bool) string {
		if !paced {
			t.Errorf("Bash task attribution asked for paced=false")
		}
		return "http://signed-" + taskID + "@127.0.0.1:8788"
	})
	t.Cleanup(unreg)

	assertProxy(proxyEnvForTask("http://127.0.0.1:8788", "/ca.pem", 42),
		"http://signed-42@127.0.0.1:8788", "signed task env")
	assertProxy(proxyEnvForTask("http://127.0.0.1:8788", "/ca.pem", 0),
		"http://suncrow-pace:suncrow-pace@127.0.0.1:8788", "no task fallback")
	assertProxy(proxyEnvForTask("http://u:p@10.0.0.1:3128", "", 42),
		"http://u:p@10.0.0.1:3128", "capture off")

	unreg()
	assertProxy(proxyEnvForTask("http://127.0.0.1:8788", "/ca.pem", 42),
		"http://suncrow-pace:suncrow-pace@127.0.0.1:8788", "missing signer fallback")
}

func TestRecordingProxyTaskIDResolution(t *testing.T) {
	policy := &sandbox.EgressPolicy{TaskID: "9"}
	cases := []struct {
		name   string
		ctx    context.Context
		policy *sandbox.EgressPolicy
		want   string
	}{
		{
			name: "run info wins",
			ctx: intercept.WithTargetScope(
				WithRunInfo(context.Background(), RunInfo{TaskID: 42}),
				intercept.TargetScope{TaskID: "7"},
			),
			policy: policy,
			want:   "42",
		},
		{
			name: "target scope fallback",
			ctx:  intercept.WithTargetScope(context.Background(), intercept.TargetScope{TaskID: "7"}),
			want: "7",
		},
		{
			name: "sandbox info fallback",
			ctx:  WithSandboxRunInfo(context.Background(), SandboxRunInfo{TaskID: "8"}),
			want: "8",
		},
		{
			name:   "policy fallback",
			ctx:    context.Background(),
			policy: policy,
			want:   "9",
		},
		{
			name:   "non-positive policy ignored",
			ctx:    context.Background(),
			policy: &sandbox.EgressPolicy{TaskID: "0"},
			want:   "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RecordingProxyTaskID(c.ctx, c.policy); got != c.want {
				t.Fatalf("RecordingProxyTaskID = %q, want %q", got, c.want)
			}
		})
	}
}
