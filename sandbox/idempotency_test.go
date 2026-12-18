package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type idempotentBackend struct {
	mu       sync.Mutex
	calls    int
	fail     error
	started  chan struct{}
	release  chan struct{}
	signaled bool
}

func (b *idempotentBackend) Ping(context.Context) error           { return nil }
func (b *idempotentBackend) Recover(context.Context) (int, error) { return 0, nil }
func (b *idempotentBackend) WorkerCount() int                     { return 0 }
func (b *idempotentBackend) Kill(context.Context, string) error   { return nil }
func (b *idempotentBackend) Delete(context.Context, string) error { return nil }

func (b *idempotentBackend) Exec(_ context.Context, taskID string, req ExecRequest) (ExecResponse, error) {
	b.mu.Lock()
	b.calls++
	n := b.calls
	fail := b.fail
	started, release := b.started, b.release
	if started != nil && !b.signaled {
		b.signaled = true
		close(started)
	}
	b.mu.Unlock()
	if release != nil {
		<-release
	}
	if fail != nil {
		return ExecResponse{}, fail
	}
	return ExecResponse{
		ExitCode:   0,
		Stdout:     fmt.Sprintf("%s/%s call=%d", taskID, req.ExecID, n),
		DurationMS: 1,
	}, nil
}

func newIdempotentRunner(t *testing.T, be Backend) (*RunnerServer, string) {
	t.Helper()
	rs, err := NewRunnerServer("test-token", "test", be)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rs.Handler())
	t.Cleanup(srv.Close)
	return rs, srv.URL
}

func TestExecIdempotencyReplaysCompletedResult(t *testing.T) {
	be := &idempotentBackend{}
	_, url := newIdempotentRunner(t, be)
	cl := NewClient(url, "test-token")

	req := ExecRequest{ExecID: "toolu_1", Argv: []string{"true"}}
	first, err := cl.Exec(context.Background(), "42", req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached {
		t.Fatalf("first call reported cached: %+v", first)
	}
	second, err := cl.Exec(context.Background(), "42", req)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached {
		t.Fatalf("replay not marked cached: %+v", second)
	}
	if first.Stdout != second.Stdout || first.ExitCode != second.ExitCode {
		t.Fatalf("replay mismatch: first=%+v second=%+v", first, second)
	}
	if be.calls != 1 {
		t.Fatalf("backend calls = %d, want 1", be.calls)
	}
}

func TestExecIdempotencyDifferentTasksAndIDsRunSeparately(t *testing.T) {
	be := &idempotentBackend{}
	_, url := newIdempotentRunner(t, be)
	cl := NewClient(url, "test-token")

	calls := []struct {
		task string
		id   string
	}{
		{"42", "toolu_1"},
		{"42", "toolu_2"},
		{"43", "toolu_1"},
		{"42", ""},
		{"42", ""},
	}
	for _, c := range calls {
		if _, err := cl.Exec(context.Background(), c.task, ExecRequest{ExecID: c.id, Argv: []string{"true"}}); err != nil {
			t.Fatal(err)
		}
	}
	if be.calls != len(calls) {
		t.Fatalf("backend calls = %d, want %d (empty exec_id must not dedup)", be.calls, len(calls))
	}
}

func TestExecIdempotencyConcurrentDuplicateRunsOnce(t *testing.T) {
	be := &idempotentBackend{started: make(chan struct{}), release: make(chan struct{})}
	_, url := newIdempotentRunner(t, be)
	cl := NewClient(url, "test-token")

	const n = 8
	var wg sync.WaitGroup
	results := make([]ExecResponse, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = cl.Exec(context.Background(), "42", ExecRequest{
				ExecID: "toolu_concurrent",
				Argv:   []string{"true"},
			})
		}(i)
	}
	select {
	case <-be.started:
	case <-time.After(5 * time.Second):
		t.Fatal("backend was never called")
	}
	// Give the other requests time to join the in-flight entry.
	time.Sleep(100 * time.Millisecond)
	close(be.release)
	wg.Wait()

	if be.calls != 1 {
		t.Fatalf("backend calls = %d, want 1", be.calls)
	}
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("call %d: %v", i, errs[i])
		}
		if results[i].Stdout != results[0].Stdout {
			t.Fatalf("call %d output %q != %q", i, results[i].Stdout, results[0].Stdout)
		}
	}
}

func TestExecIdempotencyDoesNotCacheErrors(t *testing.T) {
	be := &idempotentBackend{fail: fmt.Errorf("%w: docker gone", ErrDockerUnavailable)}
	_, url := newIdempotentRunner(t, be)
	cl := NewClient(url, "test-token")

	req := ExecRequest{ExecID: "toolu_err", Argv: []string{"true"}}
	if _, err := cl.Exec(context.Background(), "42", req); !errors.Is(err, ErrDockerUnavailable) {
		t.Fatalf("first err = %v, want ErrDockerUnavailable", err)
	}
	be.mu.Lock()
	be.fail = nil
	be.mu.Unlock()
	if _, err := cl.Exec(context.Background(), "42", req); err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
	if be.calls != 2 {
		t.Fatalf("backend calls = %d, want 2", be.calls)
	}
}

func TestExecIdempotencyTTLAndEviction(t *testing.T) {
	be := &idempotentBackend{}
	rs, url := newIdempotentRunner(t, be)
	rs.execs = newExecResultCache(20*time.Millisecond, 1, 1<<20)
	cl := NewClient(url, "test-token")

	req := ExecRequest{ExecID: "toolu_ttl", Argv: []string{"true"}}
	if _, err := cl.Exec(context.Background(), "42", req); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if _, err := cl.Exec(context.Background(), "42", req); err != nil {
		t.Fatal(err)
	}
	if be.calls != 2 {
		t.Fatalf("calls after expiry = %d, want 2", be.calls)
	}

	// Capacity 1: the second id evicts the first, so the first runs again.
	if _, err := cl.Exec(context.Background(), "42", ExecRequest{ExecID: "toolu_a", Argv: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Exec(context.Background(), "42", ExecRequest{ExecID: "toolu_b", Argv: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Exec(context.Background(), "42", ExecRequest{ExecID: "toolu_a", Argv: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if be.calls != 5 {
		t.Fatalf("calls after eviction = %d, want 5", be.calls)
	}
}

func TestExecIdempotencySpoolSurvivesRunnerRestart(t *testing.T) {
	dir := t.TempDir()
	first := &idempotentBackend{}
	rs1, url1 := newIdempotentRunner(t, first)
	if err := rs1.EnableExecSpool(dir, time.Hour, 1<<20); err != nil {
		t.Fatal(err)
	}
	cl1 := NewClient(url1, "test-token")
	req := ExecRequest{ExecID: "toolu_persist", Argv: []string{"true"}}
	original, err := cl1.Exec(context.Background(), "42", req)
	if err != nil {
		t.Fatal(err)
	}

	// A new RunnerServer with a fresh in-memory cache, as after an agent
	// process restart, must replay from the spool.
	second := &idempotentBackend{}
	rs2, url2 := newIdempotentRunner(t, second)
	if err := rs2.EnableExecSpool(dir, time.Hour, 1<<20); err != nil {
		t.Fatal(err)
	}
	cl2 := NewClient(url2, "test-token")
	replayed, err := cl2.Exec(context.Background(), "42", req)
	if err != nil {
		t.Fatal(err)
	}
	if !replayed.Cached || replayed.Stdout != original.Stdout {
		t.Fatalf("replayed = %+v, want cached copy of %+v", replayed, original)
	}
	if second.calls != 0 {
		t.Fatalf("backend calls after restart = %d, want 0", second.calls)
	}

	// Deleting the task drops its spool so task data does not outlive it.
	if _, err := cl2.Delete(context.Background(), "42"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "42")); !os.IsNotExist(err) {
		t.Fatalf("task spool dir still exists after delete: %v", err)
	}
}

func TestExecSpoolExpiresAndRejectsTraversal(t *testing.T) {
	sp, err := newExecSpool(t.TempDir(), 5*time.Millisecond, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.store("42", "toolu_1", ExecResponse{Stdout: "x"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, ok := sp.load("42", "toolu_1", time.Now()); ok {
		t.Fatal("expired spool entry was returned")
	}
	if _, ok := sp.load("42", "../../etc/passwd", time.Now()); ok {
		t.Fatal("path traversal exec_id was accepted")
	}
}

func TestValidateExecRequestExecID(t *testing.T) {
	ok := ExecRequest{ExecID: "toolu_01ABC-def", Argv: []string{"true"}}
	if err := ValidateExecRequest(&ok); err != nil {
		t.Fatalf("valid exec_id rejected: %v", err)
	}
	for _, id := range []string{"has space", "a/b", "..", ".", `a\b`} {
		bad := ExecRequest{ExecID: id, Argv: []string{"true"}}
		if err := ValidateExecRequest(&bad); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("exec_id %q err = %v, want ErrBadRequest", id, err)
		}
	}
	long := ExecRequest{ExecID: string(make([]byte, MaxExecIDBytes+1)), Argv: []string{"true"}}
	if err := ValidateExecRequest(&long); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("oversized exec_id err = %v, want ErrBadRequest", err)
	}
}
