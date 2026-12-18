package linkclient

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/link"
)

func TestEffectiveConnectProxy(t *testing.T) {
	tests := []struct {
		name      string
		cli       string
		persisted string
		want      string
	}{
		{name: "both empty"},
		{name: "cli wins", cli: "http://cli.example:8080", persisted: "socks5://persisted.example:1080", want: "http://cli.example:8080"},
		{name: "persisted fallback", persisted: " socks5://persisted.example:1080 ", want: "socks5://persisted.example:1080"},
		{name: "cli whitespace falls back", cli: "   ", persisted: "http://persisted.example:3128", want: "http://persisted.example:3128"},
		{name: "direct overrides persisted", cli: "direct", persisted: "socks5://persisted.example:1080", want: "direct"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := effectiveConnectProxy(tc.cli, tc.persisted); got != tc.want {
				t.Fatalf("effectiveConnectProxy(%q, %q) = %q, want %q", tc.cli, tc.persisted, got, tc.want)
			}
		})
	}
}

func TestConnectProxyDialer(t *testing.T) {
	for _, raw := range []string{"", "direct", "none", "off"} {
		dialer, dial, err := connectProxyDialer(raw)
		if err != nil || dialer != nil || dial != nil {
			t.Fatalf("connectProxyDialer(%q) = (%v, %v, %v), want (nil, nil, nil)", raw, dialer, dial, err)
		}
	}
	dialer, dial, err := connectProxyDialer("socks5://proxy.example:1080")
	if err != nil || dialer == nil || dial == nil {
		t.Fatalf("connectProxyDialer(valid) = (%v, %v, %v)", dialer, dial, err)
	}
	if got := dialer.Redacted(); got != "socks5://proxy.example:1080" {
		t.Fatalf("dialer.Redacted() = %q", got)
	}
	if _, _, err := connectProxyDialer("ftp://proxy.example:21"); err == nil {
		t.Fatal("connectProxyDialer(ftp) unexpectedly succeeded")
	}
}

func writeConnectProxyIdentity(t *testing.T, dir string) *Identity {
	t.Helper()
	ca, err := link.LoadOrCreateCA(filepath.Join(t.TempDir(), "ca"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, cert, err := ca.IssueClientCertificate(&key.PublicKey, "runner-proxy", "edge-proxy", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		certFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}),
		keyFile:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		caFile:   ca.CertPEM(),
	}
	for name, raw := range files {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	identity := &Identity{
		PanelURL:      "https://panel.example:8443",
		RunnerID:      "runner-proxy",
		Name:          "edge-proxy",
		CompanyID:     7,
		ExecutionMode: "tunnel",
		BuildChannel:  "modern",
		CAPin:         ca.Fingerprint(),
		Capacity:      4,
		EnrolledAt:    time.Unix(1, 0).UTC(),
	}
	if err := saveIdentity(dir, identity); err != nil {
		t.Fatal(err)
	}
	return identity
}

func TestSaveConnectProxyPersistsAndClears(t *testing.T) {
	dir := t.TempDir()
	original := writeConnectProxyIdentity(t, dir)

	if err := SaveConnectProxy(dir, "SOCKS5://ops:secret@proxy.example"); err != nil {
		t.Fatalf("SaveConnectProxy: %v", err)
	}
	identity, _, _, err := loadIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	const want = "socks5://ops:secret@proxy.example:1080"
	if identity.ConnectProxy != want {
		t.Fatalf("connect_proxy = %q, want %q", identity.ConnectProxy, want)
	}
	if identity.PanelURL != original.PanelURL || identity.RunnerID != original.RunnerID || identity.CAPin != original.CAPin {
		t.Fatalf("identity fields changed: %+v", identity)
	}
	raw, err := os.ReadFile(filepath.Join(dir, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["connect_proxy"] != want {
		t.Fatalf("agent.json connect_proxy = %v, want %q", stored["connect_proxy"], want)
	}

	if err := SaveConnectProxy(dir, "direct"); err != nil {
		t.Fatalf("clear SaveConnectProxy: %v", err)
	}
	identity, _, _, err = loadIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if identity.ConnectProxy != "" {
		t.Fatalf("connect_proxy after direct = %q, want empty", identity.ConnectProxy)
	}
	raw, err = os.ReadFile(filepath.Join(dir, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	var cleared map[string]any
	if err := json.Unmarshal(raw, &cleared); err != nil {
		t.Fatal(err)
	}
	if _, ok := cleared["connect_proxy"]; ok {
		t.Fatalf("agent.json still has connect_proxy after direct: %v", cleared["connect_proxy"])
	}
}

func TestSaveConnectProxyRejectsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	writeConnectProxyIdentity(t, dir)
	path := filepath.Join(dir, identityFile)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "   ", "ftp://proxy.example:21", "socks5://", "http://proxy.example:99999"} {
		if err := SaveConnectProxy(dir, raw); err == nil {
			t.Errorf("SaveConnectProxy(%q) unexpectedly succeeded", raw)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("invalid SaveConnectProxy input modified agent.json")
	}
}

func TestEnrollProxyValidation(t *testing.T) {
	_, err := Enroll(context.Background(), EnrollOptions{DataDir: t.TempDir(), PersistProxy: true})
	if err == nil || !strings.Contains(err.Error(), "--persist-proxy requires") {
		t.Fatalf("Enroll(persist without proxy) = %v", err)
	}
	_, err = Enroll(context.Background(), EnrollOptions{DataDir: t.TempDir(), Proxy: "ftp://proxy.example:21"})
	if err == nil || !strings.Contains(err.Error(), "--proxy") {
		t.Fatalf("Enroll(invalid proxy) = %v", err)
	}
}

func TestEnrollThroughHTTPConnectProxy(t *testing.T) {
	for _, persist := range []bool{false, true} {
		t.Run(fmt.Sprintf("persist=%t", persist), func(t *testing.T) {
			panel, ca := startTestEnrollPanel(t)
			proxyAddr, targets := startTestConnectProxy(t)
			dir := t.TempDir()
			identity, err := Enroll(context.Background(), EnrollOptions{
				PanelURL:      panel.URL,
				Token:         "sc_enroll_test_token_0123456789abcdef",
				CAPin:         ca.Fingerprint(),
				DataDir:       dir,
				ExecutionMode: "tunnel",
				BuildChannel:  "modern",
				Version:       "test",
				Proxy:         "http://ops:s3cret@" + proxyAddr,
				PersistProxy:  persist,
			})
			if err != nil {
				t.Fatalf("Enroll: %v", err)
			}
			select {
			case target := <-targets:
				if want := strings.TrimPrefix(panel.URL, "https://"); target != want {
					t.Fatalf("proxy target = %q, want %q", target, want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("proxy did not receive CONNECT")
			}
			wantProxy := ""
			if persist {
				wantProxy = "http://ops:s3cret@" + proxyAddr
			}
			if identity.ConnectProxy != wantProxy {
				t.Fatalf("identity.ConnectProxy = %q, want %q", identity.ConnectProxy, wantProxy)
			}
			if identity.RunnerID != "runner-proxy-test" || identity.CAPin != ca.Fingerprint() {
				t.Fatalf("unexpected identity: %+v", identity)
			}
			stored, _, _, err := loadIdentity(dir)
			if err != nil {
				t.Fatalf("loadIdentity: %v", err)
			}
			if stored.ConnectProxy != wantProxy {
				t.Fatalf("stored connect_proxy = %q, want %q", stored.ConnectProxy, wantProxy)
			}
		})
	}
}

func startTestEnrollPanel(t *testing.T) (*httptest.Server, *link.CA) {
	t.Helper()
	ca, err := link.LoadOrCreateCA(filepath.Join(t.TempDir(), "ca"))
	if err != nil {
		t.Fatal(err)
	}
	cert, _, err := ca.IssueServerCertificate([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/agent/enroll" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req link.EnrollRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		csr, err := link.ParseCSR([]byte(req.CSRPEM))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, issued, err := ca.IssueClientCertificate(csr.PublicKey, "runner-proxy-test", "proxy-test", time.Hour)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issued.Raw})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(link.EnrollResponse{
			RunnerID:      "runner-proxy-test",
			Name:          "proxy-test",
			CompanyID:     7,
			CertPEM:       string(certPEM),
			CAPEM:         string(ca.CertPEM()),
			CertNotAfter:  issued.NotAfter,
			Status:        "pending",
			ExecutionMode: "tunnel",
			BuildChannel:  "modern",
			Capacity:      1,
		})
	}))
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"http/1.1"}}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts, ca
}

func startTestConnectProxy(t *testing.T) (string, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	targets := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				req, err := http.ReadRequest(reader)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				targets <- req.Host
				upstream, err := net.DialTimeout("tcp", req.Host, 3*time.Second)
				if err != nil {
					_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
					return
				}
				defer upstream.Close()
				if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
					return
				}
				done := make(chan struct{}, 2)
				go func() {
					_, _ = io.Copy(upstream, reader)
					done <- struct{}{}
				}()
				go func() {
					_, _ = io.Copy(conn, upstream)
					done <- struct{}{}
				}()
				<-done
			}(conn)
		}
	}()
	return ln.Addr().String(), targets
}
