package sandbox

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// TestDockerWorkerPythonBytecodeEnvAndPycacheMounts pins the worker env that
// keeps Python from loading a __pycache__ shipped in /workspace and the writable
// pycache subtrees that keep py_compile working while the stdlib cache stays on
// the read-only rootfs.
func TestDockerWorkerPythonBytecodeEnvAndPycacheMounts(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	b := NewDockerBackend(DockerConfig{
		WorkspaceRoot: root, HostWorkspaceRoot: root,
		AuditRoot: root, HostAuditRoot: root,
	})
	labels := map[string]string{LabelManagedBy: ManagedByRunner, LabelTask: "tpy"}

	var mu sync.Mutex
	var workerEnv []string
	var workerTmpfs map[string]string

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case r.Method == http.MethodGet && p == "/networks":
			_, _ = w.Write([]byte(`[
				{"Name":"egress-net","Driver":"bridge","IPAM":{"Config":[{"Subnet":"172.18.0.0/16","Gateway":"172.18.0.1"}]}},
				{"Name":"suncrow-task-tpy","Driver":"bridge","IPAM":{"Config":[{"Subnet":"172.31.9.0/24","Gateway":"172.31.9.1"}]}}]`))
		case r.Method == http.MethodGet && p == "/networks/suncrow-task-tpy":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Internal": true,
				"Labels":   labels,
				"IPAM":     map[string]any{"Config": []map[string]string{{"Subnet": "172.31.9.0/24"}}},
			})
		case r.Method == http.MethodGet && p == "/networks/egress-net":
			_, _ = w.Write([]byte(`{"Internal":false,"Labels":{},"IPAM":{"Config":[{"Subnet":"172.18.0.0/16","Gateway":"172.18.0.1"}]}}`))
		case r.Method == http.MethodPost && p == "/networks/egress-net/connect":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.HasPrefix(p, "/containers/"):
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && p == "/containers/create":
			switch r.URL.Query().Get("name") {
			case "suncrow-egress-tpy":
				_ = json.NewEncoder(w).Encode(map[string]string{"Id": "proxy-1"})
			case "suncrow-worker-tpy":
				var spec struct {
					Env        []string
					HostConfig struct{ Tmpfs map[string]string }
				}
				_ = json.NewDecoder(r.Body).Decode(&spec)
				mu.Lock()
				workerEnv = spec.Env
				workerTmpfs = spec.HostConfig.Tmpfs
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]string{"Id": "worker-1"})
			default:
				http.NotFound(w, r)
			}
		case r.Method == http.MethodPost && strings.HasPrefix(p, "/containers/") && strings.HasSuffix(p, "/start"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)

	transport := b.http.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", fake.Listener.Addr().String())
	}
	t.Cleanup(transport.CloseIdleConnections)

	if _, err := b.ensureTask(ctx, "tpy", ExecRequest{}); err != nil {
		t.Fatalf("ensureTask failed: %v", err)
	}

	mu.Lock()
	env := append([]string(nil), workerEnv...)
	tmpfs := workerTmpfs
	mu.Unlock()
	if len(env) == 0 {
		t.Fatal("worker create request did not carry env")
	}
	for _, want := range []string{
		"PYTHONPYCACHEPREFIX=" + WorkerPycachePrefix,
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONNOUSERSITE=1",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("worker env missing %q: %v", want, env)
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "PYTHONSAFEPATH=") {
			t.Fatalf("worker env sets %q; sibling imports from /workspace would break", kv)
		}
	}
	for _, dir := range []string{"/workspace", "/tmp", "/home/exec"} {
		if _, ok := tmpfs[WorkerPycachePrefix+dir]; !ok {
			t.Errorf("no writable pycache subtree for %s: %v", dir, tmpfs)
		}
	}
	if _, ok := tmpfs[WorkerPycachePrefix]; ok {
		t.Fatalf("pycache prefix root is writable, stdlib cache could be replaced: %v", tmpfs)
	}
}

func TestKubeWorkerPythonBytecodeEnvAndPycacheMounts(t *testing.T) {
	f, srv := newFakeKubeAPI(t)
	b := newTestKubeBackend(t, f, srv)
	if _, err := b.Exec(context.Background(), "t1", execReq("true")); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"PYTHONPYCACHEPREFIX":     WorkerPycachePrefix,
		"PYTHONDONTWRITEBYTECODE": "1",
		"PYTHONNOUSERSITE":        "1",
	}
	pod := f.obj("pods", b.getTask("t1").workerPod)
	ctr := dig(pod, "spec", "containers", 0)
	env := envOf(ctr)
	argv := f.lastExec()
	for k, v := range want {
		if env[k] != v {
			t.Errorf("pod env %s = %q, want %q", k, env[k], v)
		}
		if !slices.Contains(argv, k+"="+v) {
			t.Errorf("exec argv lacks %s=%s: %v", k, v, argv)
		}
	}
	if dig(ctr, "securityContext", "readOnlyRootFilesystem") != true {
		t.Fatal("worker rootfs is writable, so the prebuilt pycache is too")
	}
	vols := map[string]any{}
	for _, v := range dig(pod, "spec", "volumes").([]any) {
		vols[v.(map[string]any)["name"].(string)] = v
	}
	mounts := map[string]string{}
	for _, m := range dig(ctr, "volumeMounts").([]any) {
		mounts[m.(map[string]any)["mountPath"].(string)] = m.(map[string]any)["name"].(string)
	}
	for _, sub := range []string{"/workspace", "/tmp", "/home/exec"} {
		name, ok := mounts[WorkerPycachePrefix+sub]
		if !ok {
			t.Errorf("no writable mount at the pycache %s subtree", sub)
			continue
		}
		if dig(vols[name], "emptyDir", "medium") != "Memory" || dig(vols[name], "emptyDir", "sizeLimit") != "64Mi" {
			t.Errorf("pycache %s volume = %v", sub, vols[name])
		}
	}
	if _, ok := mounts[WorkerPycachePrefix]; ok {
		t.Error("the whole pycache prefix is writable")
	}
}
