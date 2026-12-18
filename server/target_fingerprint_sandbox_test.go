package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

func fingerprintResolver(ips ...string) (context.Context, func() int64) {
	var calls atomic.Int64
	ctx := sandbox.WithResolver(context.Background(), func(_ context.Context, host string) ([]netip.Addr, error) {
		n := calls.Add(1)
		i := int(n - 1)
		if i >= len(ips) {
			i = len(ips) - 1
		}
		addr, err := netip.ParseAddr(ips[i])
		if err != nil {
			return nil, fmt.Errorf("parse resolver answer for %s: %w", host, err)
		}
		return []netip.Addr{addr}, nil
	})
	return ctx, calls.Load
}

func addTaskScope(t *testing.T, g *gateServer, task *Task, kind, value string) {
	t.Helper()
	id, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.m.pg.Assets().AddOperatorScope(id, kind, value, "test operator approval"); err != nil {
		t.Fatalf("AddOperatorScope(%s, %s): %v", kind, value, err)
	}
}

func newFingerprintHTTPServer(t *testing.T, hits *atomic.Int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/next", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>sandbox fingerprint</title></head><body>ok</body></html>"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFingerprintSandboxEgressEnforcedWithTargetGateOff(t *testing.T) {
	g := newGateServer(t)
	withSandboxRequired(t)

	var hits atomic.Int64
	srv := newFingerprintHTTPServer(t, &hits)
	port := strings.TrimPrefix(srv.URL, "http://127.0.0.1:")
	allowedURL := "http://allowed.test:" + port + "/"

	t.Run("missing scope fails closed", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		ctx, _ := fingerprintResolver("127.0.0.1")
		fp, _, err := g.s.FingerprintTarget(ctx, task, allowedURL)
		if err == nil || fp != nil || !strings.Contains(err.Error(), "sandbox target_fingerprint blocked") || !strings.Contains(err.Error(), "egress denied") {
			t.Fatalf("fp=%+v err=%v, want sandbox egress refusal", fp, err)
		}
		if hits.Load() != 0 {
			t.Fatalf("out-of-scope fingerprint reached the target %d times", hits.Load())
		}
	})

	t.Run("missing task egress policy fails closed", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		ctx, _ := fingerprintResolver("127.0.0.1")
		s := &Server{m: &Manager{}, ctx: ctx}
		fp, _, err := s.FingerprintTarget(ctx, task, allowedURL)
		if err == nil || fp != nil || !strings.Contains(err.Error(), "missing task egress policy") {
			t.Fatalf("fp=%+v err=%v, want missing policy refusal", fp, err)
		}
		if hits.Load() != 0 {
			t.Fatalf("fingerprint without a policy reached the target %d times", hits.Load())
		}
	})

	t.Run("approved scope reaches target", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		addTaskScope(t, g, task, "root_domain", "allowed.test")
		addTaskScope(t, g, task, "cidr", "127.0.0.0/8")
		ctx, _ := fingerprintResolver("127.0.0.1")
		fp, _, err := g.s.FingerprintTarget(ctx, task, allowedURL)
		if err != nil || fp == nil || fp.Status != http.StatusOK || hits.Load() != 1 {
			t.Fatalf("fp=%+v err=%v hits=%d, want one successful fetch", fp, err, hits.Load())
		}
	})

	t.Run("out-of-scope host is refused", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		addTaskScope(t, g, task, "root_domain", "allowed.test")
		addTaskScope(t, g, task, "cidr", "127.0.0.0/8")
		ctx, _ := fingerprintResolver("127.0.0.1")
		before := hits.Load()
		fp, _, err := g.s.FingerprintTarget(ctx, task, "http://denied.test:"+port+"/")
		if err == nil || fp != nil || !strings.Contains(err.Error(), "egress denied") {
			t.Fatalf("fp=%+v err=%v, want egress refusal", fp, err)
		}
		if hits.Load() != before {
			t.Fatalf("denied host reached the target")
		}
	})

	t.Run("rebound address at dial is refused", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		addTaskScope(t, g, task, "root_domain", "allowed.test")
		addTaskScope(t, g, task, "cidr", "127.0.0.0/8")
		// The initial CheckURL and the dial resolve separately. Let the first
		// lookup pass and rebind the dial to an address outside the scope.
		ctx, _ := fingerprintResolver("127.0.0.1", "10.0.0.1")
		before := hits.Load()
		fp, _, err := g.s.FingerprintTarget(ctx, task, allowedURL)
		if err == nil || fp != nil || !strings.Contains(err.Error(), "egress denied") {
			t.Fatalf("fp=%+v err=%v, want dial-time egress refusal", fp, err)
		}
		if hits.Load() != before {
			t.Fatalf("rebound dial reached the target")
		}
	})

	t.Run("redirect revalidation refuses rebound address", func(t *testing.T) {
		task := g.newTask(t, db.TaskCreateOptions{})
		addTaskScope(t, g, task, "root_domain", "allowed.test")
		addTaskScope(t, g, task, "cidr", "127.0.0.0/8")
		// First CheckURL and dial pass; the redirect re-check sees a rebound
		// private address and must refuse before the next connection.
		ctx, _ := fingerprintResolver("127.0.0.1", "127.0.0.1", "10.0.0.1")
		fp, _, err := g.s.FingerprintTarget(ctx, task, "http://allowed.test:"+port+"/redirect")
		if err == nil || fp != nil || !strings.Contains(err.Error(), "blocked redirect") || !strings.Contains(err.Error(), "egress denied") {
			t.Fatalf("fp=%+v err=%v, want redirect egress refusal", fp, err)
		}
	})
}
