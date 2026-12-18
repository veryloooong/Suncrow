package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceDeniesPlatformPrivateSubdirectories(t *testing.T) {
	dir := t.TempDir()
	privateDirs := []string{
		"traffic/_delete_staging",
		"egress-audit",
		"transcripts",
		"noa",
		"exec-scripts",
	}
	for _, rel := range privateDirs {
		p := filepath.Join(dir, filepath.FromSlash(rel), "private.txt")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("PRIVATE"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := newTestWorkspaceServer(dir)

	for _, rel := range privateDirs {
		if _, ok := s.wsResolveConfined(rel); ok {
			t.Errorf("%q resolved, want a refusal", rel)
		}
		target := url.QueryEscape(rel + "/private.txt")
		for name, h := range map[string]http.HandlerFunc{
			"list":     s.wsList,
			"read":     s.wsRead,
			"download": s.wsDownload,
			"delete":   s.wsDelete,
		} {
			rr := wsDo(t, http.MethodGet, "/api/workspace/"+name+"?path="+target, h)
			if rr.Code != http.StatusBadRequest {
				t.Errorf("%s %q: status=%d, want 400", name, rel, rr.Code)
			}
		}
	}

	// Lookalike names are ordinary workspace directories.
	for _, rel := range []string{"transcripts-old", "noa-notes", "egress-audit-export", "exec-scripts-notes"} {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, ok := s.wsResolveConfined(rel); !ok {
			t.Errorf("%q refused, want an ordinary workspace directory", rel)
		}
	}
}
