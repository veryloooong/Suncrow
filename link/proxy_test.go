package link

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNormalizeAndParseProxy(t *testing.T) {
	for _, raw := range []string{"", "direct", "DIRECT", "none", "off"} {
		normalized, err := NormalizeProxy(raw)
		if err != nil || normalized != "" {
			t.Fatalf("NormalizeProxy(%q) = (%q, %v), want (\"\", nil)", raw, normalized, err)
		}
		dialer, err := ParseProxy(raw)
		if err != nil || dialer != nil {
			t.Fatalf("ParseProxy(%q) = (%v, %v), want (nil, nil)", raw, dialer, err)
		}
	}

	valid := []struct {
		raw       string
		canonical string
		redacted  string
	}{
		{"socks5://proxy.example", "socks5://proxy.example:1080", "socks5://proxy.example:1080"},
		{"socks5h://user:secret@proxy.example:1081", "socks5h://user:secret@proxy.example:1081", "socks5h://user:***@proxy.example:1081"},
		{"http://user:p%40ss@proxy.example:8080/", "http://user:p%40ss@proxy.example:8080", "http://user:***@proxy.example:8080"},
		{"https://proxy.example", "https://proxy.example:443", "https://proxy.example:443"},
		{"socks5://[::1]:1080", "socks5://[::1]:1080", "socks5://[::1]:1080"},
	}
	for _, tc := range valid {
		normalized, err := NormalizeProxy(tc.raw)
		if err != nil {
			t.Fatalf("NormalizeProxy(%q): %v", tc.raw, err)
		}
		if normalized != tc.canonical {
			t.Errorf("NormalizeProxy(%q) = %q, want %q", tc.raw, normalized, tc.canonical)
		}
		if got := RedactProxy(tc.raw); got != tc.redacted {
			t.Errorf("RedactProxy(%q) = %q, want %q", tc.raw, got, tc.redacted)
		}
		dialer, err := ParseProxy(tc.raw)
		if err != nil || dialer == nil {
			t.Fatalf("ParseProxy(%q) = (%v, %v)", tc.raw, dialer, err)
		}
		if dialer.String() != tc.redacted {
			t.Errorf("dialer.String() = %q, want %q", dialer.String(), tc.redacted)
		}
	}

	invalid := []string{
		"ftp://proxy.example:21",
		"proxy.example:1080",
		"socks5://",
		"http://proxy.example:8080/path",
		"http://proxy.example:8080?x=1",
		"http://proxy.example:8080#frag",
		"http://:8080",
		"http://proxy.example:99999",
		"socks5://user@proxy.example:1080",
		"socks5://user:pass%0A@proxy.example:1080",
		"http://user%0D:pass@proxy.example:8080",
		"http://user:supersecret@proxy.example:8080/%zz",
		"socks5://user:supersecret@proxy.example:%zz",
	}
	for _, raw := range invalid {
		_, err := NormalizeProxy(raw)
		if err == nil {
			t.Errorf("NormalizeProxy(%q) unexpectedly succeeded", raw)
		}
		if err != nil && strings.Contains(err.Error(), "supersecret") {
			t.Errorf("NormalizeProxy(%q) leaked credentials in error: %v", raw, err)
		}
		if got := RedactProxy(raw); strings.Contains(got, "pass") && strings.Contains(got, "secret") {
			t.Errorf("RedactProxy(%q) leaked credentials: %q", raw, got)
		}
	}
}

func TestHTTPConnectErrorDoesNotLeakCredentials(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = http.ReadRequest(bufio.NewReader(conn))
		body := "bad password s3cret"
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
	}()

	dialer, err := ParseProxy("http://ops:s3cret@" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = dialer.DialContext(ctx, "tcp", "127.0.0.1:443")
	if err == nil {
		t.Fatal("DialContext unexpectedly succeeded")
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("error leaked proxy credentials: %v", err)
	}
}

func TestProxyDialerThroughSOCKS5(t *testing.T) {
	panel := startProxyTLSPanel(t)
	echoAddr := startTCPEcho(t)

	cases := []struct {
		name     string
		auth     bool
		username string
		password string
	}{
		{name: "no auth"},
		{name: "userpass", auth: true, username: "ops", password: "s3cret"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proxy := startTestSOCKS5Proxy(t, tc.username, tc.password, tc.auth)
			raw := "socks5://" + proxy.addr
			if tc.auth {
				raw = "socks5h://" + tc.username + ":" + tc.password + "@" + proxy.addr
			}
			dialer, err := ParseProxy(raw)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, err := DialUpgradeWithDialer(ctx, panel.server.URL, panel.clientConfig(), dialer.DialContext)
			if err != nil {
				t.Fatalf("DialUpgradeWithDialer: %v", err)
			}
			defer conn.Close()
			if _, err := conn.Write([]byte("ping")); err != nil {
				t.Fatal(err)
			}
			var reply [4]byte
			if _, err := io.ReadFull(conn, reply[:]); err != nil {
				t.Fatal(err)
			}
			if string(reply[:]) != "pong" {
				t.Fatalf("tunnel reply = %q, want pong", reply[:])
			}

			client, err := HTTPClientWithDialer(5*time.Second, panel.clientConfig(), dialer.DialContext)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Get(panel.server.URL + "/v1/agent/enroll")
			if err != nil {
				t.Fatalf("enroll via proxy: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true}` {
				t.Fatalf("enroll response = %d %q", resp.StatusCode, body)
			}

			// A hostname target must be sent to the proxy as a domain, not
			// resolved locally.
			_, port, err := net.SplitHostPort(echoAddr)
			if err != nil {
				t.Fatal(err)
			}
			conn2, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("localhost", port))
			if err != nil {
				t.Fatalf("domain target via proxy: %v", err)
			}
			conn2.Close()
			proxy.mu.Lock()
			targets := append([]string(nil), proxy.targets...)
			proxy.mu.Unlock()
			foundDomain := false
			for _, target := range targets {
				if strings.HasPrefix(target, "localhost:"+port) {
					foundDomain = true
				}
			}
			if !foundDomain {
				t.Fatalf("proxy targets = %v, want localhost:%s", targets, port)
			}
		})
	}
}

func TestProxyDialerThroughHTTPConnect(t *testing.T) {
	panel := startProxyTLSPanel(t)
	for _, tc := range []struct {
		name     string
		auth     bool
		username string
		password string
	}{
		{name: "no auth"},
		{name: "basic", auth: true, username: "ops", password: "s3cret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := startTestHTTPConnectProxy(t, tc.username, tc.password, tc.auth)
			raw := "http://" + proxy.addr
			if tc.auth {
				raw = "http://" + tc.username + ":" + tc.password + "@" + proxy.addr
			}
			dialer, err := ParseProxy(raw)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, err := DialUpgradeWithDialer(ctx, panel.server.URL, panel.clientConfig(), dialer.DialContext)
			if err != nil {
				t.Fatalf("DialUpgradeWithDialer: %v", err)
			}
			defer conn.Close()
			if _, err := conn.Write([]byte("ping")); err != nil {
				t.Fatal(err)
			}
			var reply [4]byte
			if _, err := io.ReadFull(conn, reply[:]); err != nil {
				t.Fatal(err)
			}
			if string(reply[:]) != "pong" {
				t.Fatalf("tunnel reply = %q, want pong", reply[:])
			}
			client, err := HTTPClientWithDialer(5*time.Second, panel.clientConfig(), dialer.DialContext)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Get(panel.server.URL + "/v1/agent/enroll")
			if err != nil {
				t.Fatalf("enroll via proxy: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("enroll status = %d", resp.StatusCode)
			}
		})
	}
}

func TestProxyAuthenticationAndPinFailures(t *testing.T) {
	panel := startProxyTLSPanel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	socksProxy := startTestSOCKS5Proxy(t, "ops", "right", true)
	socksDialer, err := ParseProxy("socks5://ops:wrong@" + socksProxy.addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DialUpgradeWithDialer(ctx, panel.server.URL, panel.clientConfig(), socksDialer.DialContext); err == nil ||
		!strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("socks5 wrong password error = %v", err)
	}

	httpProxy := startTestHTTPConnectProxy(t, "ops", "right", true)
	httpDialer, err := ParseProxy("http://ops:wrong@" + httpProxy.addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DialUpgradeWithDialer(ctx, panel.server.URL, panel.clientConfig(), httpDialer.DialContext); err == nil ||
		!strings.Contains(err.Error(), "407") {
		t.Fatalf("http connect wrong password error = %v", err)
	}

	otherCA, err := LoadOrCreateCA(filepath.Join(t.TempDir(), "other-ca"))
	if err != nil {
		t.Fatal(err)
	}
	goodProxy := startTestSOCKS5Proxy(t, "", "", false)
	goodDialer, err := ParseProxy("socks5://" + goodProxy.addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := panel.clientConfig()
	cfg.CAPin = otherCA.Fingerprint()
	if _, err := DialUpgradeWithDialer(ctx, panel.server.URL, cfg, goodDialer.DialContext); err == nil ||
		!strings.Contains(err.Error(), "pinned agent CA") {
		t.Fatalf("wrong CA pin error = %v", err)
	}
}

func TestProxyDialerSOCKS5IPv6Target(t *testing.T) {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(conn)
		}
	}()
	proxy := startTestSOCKS5Proxy(t, "", "", false)
	dialer, err := ParseProxy("socks5://" + proxy.addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("DialContext IPv6 target: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatal(err)
	}
	if string(reply[:]) != "ping" {
		t.Fatalf("IPv6 echo = %q", reply[:])
	}
	proxy.mu.Lock()
	targets := append([]string(nil), proxy.targets...)
	proxy.mu.Unlock()
	if len(targets) == 0 || targets[0] != ln.Addr().String() {
		t.Fatalf("proxy targets = %v, want %s", targets, ln.Addr().String())
	}
}

func TestProxyDialerSOCKS5ReplyErrors(t *testing.T) {
	cases := []struct {
		code byte
		want string
	}{
		{0x01, "general SOCKS server failure"},
		{0x02, "connection not allowed by ruleset"},
		{0x03, "network unreachable"},
		{0x04, "host unreachable"},
		{0x05, "connection refused"},
		{0x06, "TTL expired"},
		{0x07, "command not supported"},
		{0x08, "address type not supported"},
		{0x09, "reply code 0x09"},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("0x%02x", tc.code), func(t *testing.T) {
			addr := startSOCKS5ScriptedProxy(t, func(conn net.Conn) {
				readSOCKS5Request(t, conn)
				_, _ = conn.Write([]byte{0x05, tc.code, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			})
			dialer, err := ParseProxy("socks5://" + addr)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, err := dialer.DialContext(ctx, "tcp", "127.0.0.1:443")
			if conn != nil {
				conn.Close()
				t.Fatal("DialContext returned a connection on SOCKS5 error")
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("DialContext error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestProxyDialerSOCKS5TruncatedReplies(t *testing.T) {
	t.Run("greeting eof", func(t *testing.T) {
		addr := startSOCKS5ScriptedProxy(t, func(conn net.Conn) {
			var greeting [2]byte
			if _, err := io.ReadFull(conn, greeting[:]); err != nil {
				return
			}
			_, _ = io.CopyN(io.Discard, conn, int64(greeting[1]))
		})
		assertProxyDialFails(t, "socks5://"+addr, "socks5 greeting reply: EOF")
	})
	t.Run("greeting truncated", func(t *testing.T) {
		addr := startSOCKS5ScriptedProxy(t, func(conn net.Conn) {
			var greeting [2]byte
			if _, err := io.ReadFull(conn, greeting[:]); err != nil {
				return
			}
			if _, err := io.CopyN(io.Discard, conn, int64(greeting[1])); err != nil {
				return
			}
			_, _ = conn.Write([]byte{0x05})
		})
		assertProxyDialFails(t, "socks5://"+addr, "socks5 greeting reply: unexpected EOF")
	})
	t.Run("connect reply truncated", func(t *testing.T) {
		addr := startSOCKS5ScriptedProxy(t, func(conn net.Conn) {
			readSOCKS5Request(t, conn)
			_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127})
		})
		assertProxyDialFails(t, "socks5://"+addr, "socks5 CONNECT reply")
	})
	t.Run("auth required but not configured", func(t *testing.T) {
		addr := startSOCKS5ScriptedProxy(t, func(conn net.Conn) {
			var greeting [2]byte
			if _, err := io.ReadFull(conn, greeting[:]); err != nil {
				return
			}
			_, _ = io.CopyN(io.Discard, conn, int64(greeting[1]))
			_, _ = conn.Write([]byte{0x05, 0x02})
		})
		assertProxyDialFails(t, "socks5://"+addr, "proxy requires username/password authentication")
	})
}

func TestProxyDialerHTTPConnectErrors(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusBadGateway} {
		t.Run(fmt.Sprintf("%d", status), func(t *testing.T) {
			addr := startFixedHTTPProxy(t, status, "blocked s3cret")
			dialer, err := ParseProxy("http://ops:s3cret@" + addr)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, err := dialer.DialContext(ctx, "tcp", "127.0.0.1:443")
			if conn != nil {
				conn.Close()
				t.Fatal("DialContext returned a connection on HTTP error")
			}
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) {
				t.Fatalf("DialContext error = %v, want HTTP %d", err, status)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Fatalf("error leaked credentials: %v", err)
			}
		})
	}
}

func TestProxyDialerHTTPConnectPreservesBufferedBytes(t *testing.T) {
	addr := startRawTCPHandler(t, func(conn net.Conn) {
		reader := bufio.NewReader(conn)
		if _, err := http.ReadRequest(reader); err != nil {
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\nhello"); err != nil {
			return
		}
		_, _ = io.Copy(conn, reader)
	})
	dialer, err := ParseProxy("http://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", "127.0.0.1:443")
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	defer conn.Close()
	var hello [5]byte
	if _, err := io.ReadFull(conn, hello[:]); err != nil {
		t.Fatalf("read buffered bytes: %v", err)
	}
	if string(hello[:]) != "hello" {
		t.Fatalf("buffered bytes = %q, want hello", hello[:])
	}
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatal(err)
	}
	if string(reply[:]) != "ping" {
		t.Fatalf("echo = %q, want ping", reply[:])
	}
}

func TestProxyDialerHTTPSProxyTLSVerification(t *testing.T) {
	echoAddr := startTCPEcho(t)
	ca, err := LoadOrCreateCA(filepath.Join(t.TempDir(), "proxy-ca"))
	if err != nil {
		t.Fatal(err)
	}
	cert, _, err := ca.IssueServerCertificate([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	proxyAddr := startHTTPSConnectProxy(t, "ops", "s3cret", true, cert)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM()) {
		t.Fatal("append proxy CA failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dialer, err := ParseProxy("https://ops:s3cret@" + proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	dialer.rootCAs = pool
	conn, err := dialer.DialContext(ctx, "tcp", echoAddr)
	if err != nil {
		t.Fatalf("HTTPS proxy DialContext: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatal(err)
	}
	if string(reply[:]) != "ping" {
		t.Fatalf("echo = %q, want ping", reply[:])
	}

	untrusted, err := ParseProxy("https://" + proxyAddr)
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := untrusted.DialContext(ctx, "tcp", echoAddr); err == nil {
		if conn != nil {
			conn.Close()
		}
		t.Fatal("HTTPS proxy with untrusted certificate unexpectedly succeeded")
	} else if !strings.Contains(err.Error(), "TLS handshake") {
		t.Fatalf("untrusted HTTPS proxy error = %v, want TLS handshake failure", err)
	}
}

type proxyTLSPanel struct {
	server *httptest.Server
	ca     *CA
}

func (p *proxyTLSPanel) clientConfig() TLSClientConfig {
	return TLSClientConfig{CAPEM: p.ca.CertPEM(), CAPin: p.ca.Fingerprint()}
}

func startProxyTLSPanel(t *testing.T) *proxyTLSPanel {
	t.Helper()
	ca, err := LoadOrCreateCA(filepath.Join(t.TempDir(), "ca"))
	if err != nil {
		t.Fatal(err)
	}
	cert, _, err := ca.IssueServerCertificate([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/agent/enroll" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true}`)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\n", UpgradeProtocol); err != nil {
			return
		}
		if err := rw.Flush(); err != nil {
			return
		}
		var ping [4]byte
		if _, err := io.ReadFull(conn, ping[:]); err != nil {
			return
		}
		_, _ = conn.Write([]byte("pong"))
	}))
	ts.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"http/1.1"},
	}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return &proxyTLSPanel{server: ts, ca: ca}
}

func startTCPEcho(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(conn, conn)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

type testSOCKS5Proxy struct {
	addr        string
	username    string
	password    string
	requireAuth bool
	ln          net.Listener
	mu          sync.Mutex
	targets     []string
}

func startTestSOCKS5Proxy(t *testing.T, username, password string, requireAuth bool) *testSOCKS5Proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxy := &testSOCKS5Proxy{
		addr:        ln.Addr().String(),
		username:    username,
		password:    password,
		requireAuth: requireAuth,
		ln:          ln,
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go proxy.handle(conn)
		}
	}()
	return proxy
}

func (p *testSOCKS5Proxy) record(target string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets = append(p.targets, target)
}

func (p *testSOCKS5Proxy) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	var greeting [2]byte
	if _, err := io.ReadFull(conn, greeting[:]); err != nil || greeting[0] != 0x05 {
		return
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	if p.requireAuth {
		offered := false
		for _, method := range methods {
			if method == 0x02 {
				offered = true
			}
		}
		if !offered {
			_, _ = conn.Write([]byte{0x05, 0xff})
			return
		}
		_, _ = conn.Write([]byte{0x05, 0x02})
		var version [1]byte
		if _, err := io.ReadFull(conn, version[:]); err != nil || version[0] != 0x01 {
			return
		}
		var ulen [1]byte
		if _, err := io.ReadFull(conn, ulen[:]); err != nil {
			return
		}
		user := make([]byte, int(ulen[0]))
		if _, err := io.ReadFull(conn, user); err != nil {
			return
		}
		var plen [1]byte
		if _, err := io.ReadFull(conn, plen[:]); err != nil {
			return
		}
		pass := make([]byte, int(plen[0]))
		if _, err := io.ReadFull(conn, pass); err != nil {
			return
		}
		if string(user) != p.username || string(pass) != p.password {
			_, _ = conn.Write([]byte{0x01, 0x01})
			return
		}
		_, _ = conn.Write([]byte{0x01, 0x00})
	} else {
		_, _ = conn.Write([]byte{0x05, 0x00})
	}

	var request [4]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil || request[0] != 0x05 || request[1] != 0x01 {
		_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	var host string
	switch request[3] {
	case 0x01:
		raw := make([]byte, 4)
		if _, err := io.ReadFull(conn, raw); err != nil {
			return
		}
		host = net.IP(raw).String()
	case 0x04:
		raw := make([]byte, 16)
		if _, err := io.ReadFull(conn, raw); err != nil {
			return
		}
		host = net.IP(raw).String()
	case 0x03:
		var length [1]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return
		}
		raw := make([]byte, int(length[0]))
		if _, err := io.ReadFull(conn, raw); err != nil {
			return
		}
		host = string(raw)
	default:
		_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	var portBytes [2]byte
	if _, err := io.ReadFull(conn, portBytes[:]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(portBytes[:])
	targetAddr := net.JoinHostPort(host, strconv.Itoa(int(port)))
	p.record(targetAddr)
	upstream, err := net.DialTimeout("tcp", targetAddr, 3*time.Second)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	_ = conn.SetDeadline(time.Time{})
	relay(conn, upstream)
}

type testHTTPConnectProxy struct {
	addr        string
	username    string
	password    string
	requireAuth bool
	ln          net.Listener
	mu          sync.Mutex
	targets     []string
}

func startTestHTTPConnectProxy(t *testing.T, username, password string, requireAuth bool) *testHTTPConnectProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxy := &testHTTPConnectProxy{
		addr:        ln.Addr().String(),
		username:    username,
		password:    password,
		requireAuth: requireAuth,
		ln:          ln,
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go proxy.handle(conn)
		}
	}()
	return proxy
}

func (p *testHTTPConnectProxy) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	reader := bufio.NewReader(conn)
	req, err := http.ReadRequest(reader)
	if err != nil || req.Method != http.MethodConnect {
		_, _ = io.WriteString(conn, "HTTP/1.1 405 Method Not Allowed\r\nContent-Length: 0\r\n\r\n")
		return
	}
	target := req.Host
	if target == "" && req.URL != nil {
		target = req.URL.Host
	}
	if target == "" {
		target = req.RequestURI
	}
	p.mu.Lock()
	p.targets = append(p.targets, target)
	p.mu.Unlock()
	if p.requireAuth {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(p.username+":"+p.password))
		if req.Header.Get("Proxy-Authorization") != want {
			_, _ = io.WriteString(conn, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"test\"\r\nContent-Length: 0\r\n\r\n")
			return
		}
	}
	upstream, err := net.DialTimeout("tcp", target, 3*time.Second)
	if err != nil {
		_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		return
	}
	defer upstream.Close()
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	_ = conn.SetDeadline(time.Time{})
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
}

func relay(client, upstream net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, client)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		done <- struct{}{}
	}()
	<-done
}

func startSOCKS5ScriptedProxy(t *testing.T, fn func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				fn(conn)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func readSOCKS5Request(t *testing.T, conn net.Conn) error {
	t.Helper()
	var greeting [2]byte
	if _, err := io.ReadFull(conn, greeting[:]); err != nil {
		return err
	}
	if greeting[0] != 0x05 {
		return fmt.Errorf("unexpected SOCKS version %d", greeting[0])
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return err
	}
	var request [4]byte
	if _, err := io.ReadFull(conn, request[:]); err != nil {
		return err
	}
	if request[0] != 0x05 || request[1] != 0x01 {
		return fmt.Errorf("unexpected SOCKS request %v", request)
	}
	switch request[3] {
	case 0x01:
		_, err := io.CopyN(io.Discard, conn, 4+2)
		return err
	case 0x04:
		_, err := io.CopyN(io.Discard, conn, 16+2)
		return err
	case 0x03:
		var length [1]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return err
		}
		_, err := io.CopyN(io.Discard, conn, int64(length[0])+2)
		return err
	default:
		return fmt.Errorf("unexpected SOCKS address type 0x%02x", request[3])
	}
}

func assertProxyDialFails(t *testing.T, raw, wantSubstr string) {
	t.Helper()
	dialer, err := ParseProxy(raw)
	if err != nil {
		t.Fatalf("ParseProxy(%q): %v", raw, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", "127.0.0.1:443")
	if conn != nil {
		conn.Close()
		t.Fatal("DialContext returned a connection, want error")
	}
	if err == nil {
		t.Fatalf("DialContext succeeded, want error containing %q", wantSubstr)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("DialContext error = %v, want substring %q", err, wantSubstr)
	}
}

func startFixedHTTPProxy(t *testing.T, status int, body string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = fmt.Fprintf(conn, "HTTP/1.1 %d %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
					status, http.StatusText(status), len(body), body)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func startRawTCPHandler(t *testing.T, fn func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				fn(conn)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func startHTTPSConnectProxy(t *testing.T, username, password string, requireAuth bool, cert tls.Certificate) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"http/1.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				reader := bufio.NewReader(conn)
				req, err := http.ReadRequest(reader)
				if err != nil || req.Method != http.MethodConnect {
					_, _ = io.WriteString(conn, "HTTP/1.1 405 Method Not Allowed\r\nContent-Length: 0\r\n\r\n")
					return
				}
				if requireAuth {
					want := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
					if req.Header.Get("Proxy-Authorization") != want {
						_, _ = io.WriteString(conn, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"test\"\r\nContent-Length: 0\r\n\r\n")
						return
					}
				}
				target := req.Host
				if target == "" && req.URL != nil {
					target = req.URL.Host
				}
				upstream, err := net.DialTimeout("tcp", target, 3*time.Second)
				if err != nil {
					_, _ = io.WriteString(conn, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
					return
				}
				defer upstream.Close()
				if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
					return
				}
				_ = conn.SetDeadline(time.Time{})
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
	return ln.Addr().String()
}
