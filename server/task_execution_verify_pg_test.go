package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

// verifyTestClient answers the three self-test commands from a fake worker.
type verifyTestClient struct {
	*stubSandboxClient
	files map[string][]byte
}

func (c *verifyTestClient) Exec(ctx context.Context, taskID string, req sandbox.ExecRequest) (sandbox.ExecResponse, error) {
	c.execs = append(c.execs, req)
	if fn := c.stubSandboxClient.execFn; fn != nil {
		return fn(ctx, taskID, req)
	}
	script := ""
	if len(req.Argv) > 2 {
		script = req.Argv[2]
	}
	switch {
	case strings.Contains(script, "id; pwd"):
		return sandbox.ExecResponse{
			Stdout: "uid=10001(exec) gid=10001(exec) groups=10001(exec)\n/workspace",
		}, nil
	case strings.HasPrefix(script, "cat /workspace/"):
		return sandbox.ExecResponse{Stdout: string(c.files[".suncrow/verify.txt"])}, nil
	case strings.Contains(script, "curl"):
		return sandbox.ExecResponse{Stdout: "HTTP:200\ne2e-egress-ok"}, nil
	default:
		return sandbox.ExecResponse{}, fmt.Errorf("unexpected argv %v", req.Argv)
	}
}

type verifyTestFS struct{ files map[string][]byte }

func (f *verifyTestFS) Stat(context.Context, string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
func (f *verifyTestFS) Lstat(context.Context, string) (fs.FileInfo, error) {
	return nil, fs.ErrNotExist
}
func (f *verifyTestFS) ReadDir(context.Context, string) ([]fs.DirEntry, error) {
	return nil, fs.ErrNotExist
}
func (f *verifyTestFS) ReadFile(_ context.Context, path string) ([]byte, error) {
	data, ok := f.files[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}
func (f *verifyTestFS) WriteFile(_ context.Context, path string, data []byte, _ fs.FileMode) error {
	f.files[path] = append([]byte(nil), data...)
	return nil
}
func (f *verifyTestFS) MkdirAll(context.Context, string, fs.FileMode) error { return nil }

func (c *verifyTestClient) TaskFS(context.Context, string) (sandbox.TaskFS, error) {
	return &verifyTestFS{files: c.files}, nil
}

// PG test: the operator self-test reports exec/taskfs/egress from the bound
// task route, and a failed plane is reported without an HTTP error.
func TestTaskExecutionVerifyReportsAllPlanesPG(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("verify-%d", time.Now().UnixNano())
	var companyID int64
	if err := d.QueryRow(`INSERT INTO companies(name, nkey) VALUES ($1,$2) RETURNING id`, tag, tag).
		Scan(&companyID); err != nil {
		d.Close()
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO company_scope(company_id, kind, net, raw, approved_by_operator)
VALUES ($1,'cidr','192.168.204.131/32','192.168.204.131/32',true)`, companyID); err != nil {
		d.Close()
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO company_authorizations(company_id,authorized_by,authorization_ref,starts_at,ends_at)
VALUES ($1,'test',$2,now()-interval '1 hour',now()+interval '1 hour')`, companyID, tag); err != nil {
		d.Close()
		t.Fatal(err)
	}
	task, err := d.CreateTaskWithOptions(tag, "verify", db.TaskCreateOptions{CompanyIDs: []int64{companyID}})
	if err != nil {
		d.Close()
		t.Fatal(err)
	}
	tunnelID := uuid.NewString()
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM audit_events WHERE target=$1`, fmt.Sprintf("task:%d", task.ID))
		_, _ = d.Exec(`DELETE FROM tasks WHERE id=$1`, task.ID)
		_, _ = d.Exec(`DELETE FROM runners WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM company_authorizations WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
		_ = d.Close()
	})
	if _, err := d.Exec(`
INSERT INTO runners(id,name,company_id,status,desired_state,execution_mode,capabilities,capacity)
VALUES ($1,$2,$3,'online','active','tunnel','["proxy"]'::jsonb,4)`, tunnelID, tag+"-tunnel", companyID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`
INSERT INTO runner_reachability(runner_id,kind,value,cidr,source,port,last_verified_at)
VALUES ($1,'cidr','192.168.204.131/32','192.168.204.131/32','probe',0,now())`, tunnelID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.TaskExecution().Preflight(context.Background(), task.ID, db.TaskPreflightRequest{
		TunnelID: tunnelID, LocalWorker: true,
		RequiredCapabilities: []string{"exec", "egress"},
		TTLSeconds:           600, MaxStreams: 2,
	}, "test"); err != nil {
		t.Fatal(err)
	}

	client := &verifyTestClient{
		stubSandboxClient: &stubSandboxClient{},
		files:             map[string][]byte{},
	}
	m := &Manager{pg: d}
	s := &Server{m: m, jwtKey: []byte("task-execution-verify-test-key"), sandboxClient: client}
	h := s.Handler()
	token, err := signJWT(s.jwtKey)
	if err != nil {
		t.Fatal(err)
	}
	send := func(probe string) (*httptest.ResponseRecorder, taskVerifyResponse) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"probe_url": probe, "timeout_seconds": 10})
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/tasks/%d/execution/verify", task.ID), strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out taskVerifyResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	rec, out := send("http://192.168.204.131:19090/")
	if rec.Code != 200 || !out.OK || len(out.Checks) != 3 {
		t.Fatalf("verify = %d %+v", rec.Code, out)
	}
	for _, check := range out.Checks {
		if !check.OK || check.Skipped {
			t.Fatalf("check %s = %+v", check.Name, check)
		}
	}
	if out.Checks[2].Detail != "HTTP:200\ne2e-egress-ok" {
		t.Fatalf("egress detail = %q", out.Checks[2].Detail)
	}

	// A failing egress plane is a 200 with ok=false, not an HTTP error.
	client.execFn = func(_ context.Context, _ string, req sandbox.ExecRequest) (sandbox.ExecResponse, error) {
		if len(req.Argv) > 2 && strings.Contains(req.Argv[2], "curl") {
			return sandbox.ExecResponse{Stdout: "HTTP:403", Stderr: "denied"}, nil
		}
		return sandbox.ExecResponse{Stdout: "uid=10001(exec)\n/workspace"}, nil
	}
	rec, out = send("http://192.168.204.131:19090/")
	if rec.Code != 200 || out.OK {
		t.Fatalf("failing verify = %d %+v", rec.Code, out)
	}
	if out.Checks[2].OK {
		t.Fatalf("egress check should fail: %+v", out.Checks[2])
	}
}
