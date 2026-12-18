package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/egress"
	"github.com/LCUstiEcho/suncrow/sandbox"
	"github.com/LCUstiEcho/suncrow/traffic"
)

func startTaskAttributionProxy(t *testing.T) *traffic.Traffic {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	tr, err := traffic.Open(t.TempDir(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	go func() { _ = tr.Start() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return tr
		}
		if time.Now().After(deadline) {
			t.Fatalf("recording proxy did not listen on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCustomHTTPToolRecordsTaskAttribution(t *testing.T) {
	prev := egress.CurrentProfile()
	t.Cleanup(func() { egress.SetProfile(prev) })
	egress.SetProfile(egress.Profile{Name: "off"})

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(target.Close)

	tr := startTaskAttributionProxy(t)
	unreg := agent.RegisterRecordingProxyTaskURL(tr.TaskProxyURL)
	t.Cleanup(unreg)
	s := &Server{m: &Manager{traffic: tr, trafficOn: true}}

	waitTaskID := func(path, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			var taskID string
			err := tr.DB().QueryRow(`SELECT task_id FROM exchanges WHERE url LIKE ? ORDER BY ts DESC, id DESC LIMIT 1`, "%"+path).Scan(&taskID)
			if err == nil {
				if taskID != want {
					t.Fatalf("%s task_id = %q, want %q", path, taskID, want)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s was not recorded: %v", path, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	runinfoCtx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 42})
	runAssessmentHTTPTool(t, s, runinfoCtx, httpExec{URL: target.URL + "/runinfo", UseRecordingProxy: true})
	waitTaskID("/runinfo", "42")

	scopeCtx := gatedCtx(&Task{ID: "43"}, 0)
	runAssessmentHTTPTool(t, s, scopeCtx, httpExec{URL: target.URL + "/scope", UseRecordingProxy: true})
	waitTaskID("/scope", "43")

	runAssessmentHTTPTool(t, s, context.Background(), httpExec{URL: target.URL + "/unowned", UseRecordingProxy: true})
	waitTaskID("/unowned", "")

	if rows, err := tr.DB().Query(`SELECT task_id FROM exchanges`); err != nil {
		t.Fatal(err)
	} else {
		defer rows.Close()
		seen := map[string]int{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			seen[id]++
		}
		if seen["42"] != 1 || seen["43"] != 1 || seen[""] != 1 || len(seen) != 3 {
			t.Fatalf("recorded task attribution counts = %v, want map[42:1 43:1 :1]", seen)
		}
	}
}

func TestCustomHTTPToolProxyAttributionSkipsSandbox(t *testing.T) {
	tr, err := traffic.Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	unreg := agent.RegisterRecordingProxyTaskURL(tr.TaskProxyURL)
	t.Cleanup(unreg)

	s := &Server{m: &Manager{traffic: tr, trafficOn: true}}
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 42})
	req := httptest.NewRequest("GET", "http://app.example.test/", nil)
	proxyURL := func() *url.URL {
		t.Helper()
		trp := s.httpProxyTransportForTask(ctx, httpExec{URL: req.URL.String(), UseRecordingProxy: true})
		if trp == nil || trp.Proxy == nil {
			t.Fatal("recording proxy transport unavailable")
		}
		u, err := trp.Proxy(req)
		if err != nil || u == nil {
			t.Fatalf("transport proxy = %v, %v", u, err)
		}
		return u
	}
	if u := proxyURL(); u.User == nil || u.User.Username() != traffic.TaskMarkerUser {
		t.Fatalf("non-sandbox recording proxy userinfo = %v, want task marker", u.User)
	}

	prev := agent.CurrentSandboxExecutor()
	agent.SetSandboxExecutor(&agent.SandboxExecutor{Mode: sandbox.ModeRequired})
	t.Cleanup(func() { agent.SetSandboxExecutor(prev) })
	if u := proxyURL(); u.User != nil {
		t.Fatalf("sandbox recording proxy carried panel task attribution: %v", u.User)
	}
}
