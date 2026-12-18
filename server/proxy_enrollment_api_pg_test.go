package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
)

func TestProxyEnrollmentTokenAPIProxyOptionsPG(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	stamp := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("proxy-enroll-%d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	node, err := d.ProxyNodes().Create(ctx, db.ProxyNodeCreate{
		Name:          fmt.Sprintf("proxy-enroll-node-%d", stamp),
		CompanyID:     companyID,
		ExecutionMode: "tunnel",
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM runners WHERE id=$1`, node.ID)
		_, _ = d.Companies().DeleteCompanyWithAssets(companyID, true)
	})

	s := &Server{
		m:               &Manager{pg: d},
		keyDir:          t.TempDir(),
		agentListenAddr: ":8443",
		jwtKey:          []byte("proxy-enroll-api-test-key"),
	}

	call := func(body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/proxy/nodes/"+node.ID+"/enrollment-token", strings.NewReader(body))
		req.Host = "panel.example:8443"
		req.SetPathValue("id", node.ID)
		rec := httptest.NewRecorder()
		s.proxyEnrollmentToken(rec, req)
		var payload map[string]any
		if rec.Body.Len() > 0 {
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response %d: %v (body=%s)", rec.Code, err, rec.Body.String())
			}
		}
		return rec.Code, payload
	}
	enrollmentCount := func() int {
		t.Helper()
		var count int
		if err := d.QueryRow(`SELECT count(*) FROM runner_enrollments WHERE runner_id=$1`, node.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}

	t.Run("invalid proxy rejected without creating token", func(t *testing.T) {
		for _, body := range []string{
			`{"proxy_url":"ftp://proxy.example:21"}`,
			`{"proxy_url":"socks5://"}`,
			`{"proxy_url":"http://proxy.example:8080/path"}`,
			`{"proxy_url":"socks5://user@proxy.example:1080"}`,
		} {
			code, payload := call(body)
			if code != http.StatusBadRequest {
				t.Fatalf("%s: status = %d, want 400 (payload=%v)", body, code, payload)
			}
			if msg, _ := payload["error"].(string); !strings.Contains(msg, "invalid proxy_url") {
				t.Fatalf("%s: error = %q, want invalid proxy_url", body, msg)
			}
			if count := enrollmentCount(); count != 0 {
				t.Fatalf("%s: created %d enrollment token(s), want 0", body, count)
			}
		}
	})

	t.Run("direct or empty proxy stays direct", func(t *testing.T) {
		for _, body := range []string{`{"proxy_url":"direct"}`, ``} {
			code, payload := call(body)
			if code != http.StatusCreated {
				t.Fatalf("%s: status = %d, want 201 (payload=%v)", body, code, payload)
			}
			for _, field := range []string{
				"one_click_linux", "one_click_windows",
				"setup_command_linux", "setup_command_windows",
				"direct_run_command_linux", "direct_run_command_windows",
			} {
				text, _ := payload[field].(string)
				if strings.Contains(text, "--proxy") || strings.Contains(text, "--persist-proxy") {
					t.Fatalf("%s: %s unexpectedly contains proxy flags: %s", body, field, text)
				}
			}
			token, _ := payload["token"].(string)
			if token == "" {
				t.Fatalf("%s: missing token in response", body)
			}
			if got := s.agentEnrollProxies.get(link.TokenHash(token)); got != "" {
				t.Fatalf("%s: cached proxy = %q, want empty", body, got)
			}
		}
	})

	t.Run("valid proxy reaches commands and memory cache", func(t *testing.T) {
		const proxyURL = "socks5://ops:secret@10.0.0.10:1080"
		code, payload := call(`{"proxy_url":"` + proxyURL + `"}`)
		if code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (payload=%v)", code, payload)
		}
		token, _ := payload["token"].(string)
		if token == "" {
			t.Fatal("missing token in response")
		}
		hash := link.TokenHash(token)
		if got := s.agentEnrollProxies.get(hash); got != proxyURL {
			t.Fatalf("cached proxy = %q, want %q", got, proxyURL)
		}

		linuxDirect, _ := payload["direct_run_command_linux"].(string)
		requireContains(t, "linux direct run", linuxDirect,
			`--proxy '`+proxyURL+`'`,
		)
		requireNotContains(t, "linux direct run", linuxDirect, "--persist-proxy")
		requireContains(t, "linux one-click", fmt.Sprint(payload["one_click_linux"]),
			`--proxy '`+proxyURL+`' --persist-proxy`,
		)
		requireContains(t, "windows setup", fmt.Sprint(payload["setup_command_windows"]),
			`--proxy "`+proxyURL+`" --persist-proxy`,
		)
		for _, field := range []string{"one_click_linux", "one_click_windows", "setup_command_linux", "setup_command_windows"} {
			text := fmt.Sprint(payload[field])
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(line, "install-service") {
					requireNotContains(t, field+" install-service line", line, "--proxy", "--persist-proxy")
				}
			}
		}

		var stored string
		if err := d.QueryRow(`SELECT token_hash FROM runner_enrollments WHERE runner_id=$1 ORDER BY id DESC LIMIT 1`, node.ID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != hash {
			t.Fatalf("stored token_hash = %q, want %q", stored, hash)
		}
		if stored == token {
			t.Fatal("plaintext token persisted in runner_enrollments")
		}
	})
}
