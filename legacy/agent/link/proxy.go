package link

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DialContextFunc establishes a TCP connection to the requested address. When
// it is used with a ProxyDialer the returned connection is already tunneled
// through the proxy, but TLS to the target is still the caller's job.
type DialContextFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// ProxyDialer tunnels TCP connections through a SOCKS5 or HTTP CONNECT proxy.
type ProxyDialer struct {
	scheme    string
	host      string
	addr      string
	username  string
	password  string
	hasAuth   bool
	canonical string
	redacted  string
	rootCAs   *x509.CertPool
}

// NormalizeProxy validates a proxy URL and returns its canonical form. Empty
// input and direct/none/off all mean a direct connection and return "". An
// unsupported or malformed URL is rejected rather than silently treated as
// direct.
func NormalizeProxy(raw string) (string, error) {
	dialer, err := ParseProxy(raw)
	if err != nil {
		return "", err
	}
	if dialer == nil {
		return "", nil
	}
	return dialer.canonical, nil
}

// ParseProxy parses a proxy URL. It returns (nil, nil) for empty input or the
// explicit direct aliases ("direct", "none", "off").
func ParseProxy(raw string) (*ProxyDialer, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	switch strings.ToLower(trimmed) {
	case "direct", "none", "off":
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Err != nil {
			return nil, fmt.Errorf("parse proxy URL: %v", urlErr.Err)
		}
		return nil, errors.New("parse proxy URL: invalid URL")
	}
	if u.Opaque != "" {
		return nil, errors.New("proxy URL must use the scheme://[user:pass@]host[:port] form")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "socks5", "socks5h", "http", "https":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (use socks5, socks5h, http, https or direct)", u.Scheme)
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("proxy URL must not contain a path")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("proxy URL must not contain a query or fragment")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("proxy URL is missing a host")
	}
	port := u.Port()
	if port == "" {
		switch scheme {
		case "socks5", "socks5h":
			port = "1080"
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, fmt.Errorf("proxy URL has an invalid port %q", port)
	}
	port = strconv.Itoa(portNumber)

	var username, password string
	hasAuth := u.User != nil
	if hasAuth {
		username = u.User.Username()
		if username == "" {
			return nil, errors.New("proxy URL has an empty username")
		}
		password, _ = u.User.Password()
		if containsControl(username) || containsControl(password) {
			return nil, errors.New("proxy credentials must not contain control characters")
		}
		if scheme == "socks5" || scheme == "socks5h" {
			if len(username) > 255 || len(password) == 0 || len(password) > 255 {
				return nil, errors.New("socks5 username and password must each be 1-255 bytes")
			}
		}
	}

	hostPort := net.JoinHostPort(host, port)
	canonicalURL := &url.URL{Scheme: scheme, Host: hostPort}
	if hasAuth {
		canonicalURL.User = url.UserPassword(username, password)
	}
	redacted := scheme + "://"
	if hasAuth {
		redacted += url.User(username).String() + ":***@"
	}
	redacted += hostPort
	return &ProxyDialer{
		scheme:    scheme,
		host:      host,
		addr:      hostPort,
		username:  username,
		password:  password,
		hasAuth:   hasAuth,
		canonical: canonicalURL.String(),
		redacted:  redacted,
	}, nil
}

// Redacted returns a log-safe representation of raw. Invalid values are never
// echoed because they may contain credentials.
func RedactProxy(raw string) string {
	dialer, err := ParseProxy(raw)
	if err != nil {
		return "<invalid proxy>"
	}
	if dialer == nil {
		return "direct"
	}
	return dialer.Redacted()
}

// Redacted returns the proxy URL with any password masked.
func (p *ProxyDialer) Redacted() string {
	if p == nil {
		return "direct"
	}
	return p.redacted
}

// String implements fmt.Stringer without ever exposing credentials.
func (p *ProxyDialer) String() string {
	return p.Redacted()
}

// DialContext connects to addr through the proxy. TLS to the target is left to
// the caller; only the TCP tunnel is established here.
func (p *ProxyDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if p == nil {
		dialer := &net.Dialer{Timeout: DefaultHandshakeTimeout, KeepAlive: 30 * time.Second}
		return dialer.DialContext(ctx, network, addr)
	}
	switch network {
	case "", "tcp", "tcp4", "tcp6":
	default:
		return nil, fmt.Errorf("proxy %s: unsupported network %q", p.Redacted(), network)
	}
	targetHost, targetPort, err := splitProxyTarget(addr)
	if err != nil {
		return nil, fmt.Errorf("proxy %s: %w", p.Redacted(), err)
	}
	dialer := &net.Dialer{Timeout: DefaultHandshakeTimeout, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return nil, fmt.Errorf("connect proxy %s: %w", p.Redacted(), err)
	}
	rawConn := conn
	deadline := time.Now().Add(DefaultHandshakeTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		rawConn.Close()
		return nil, fmt.Errorf("proxy %s: set handshake deadline: %w", p.Redacted(), err)
	}
	ok := false
	defer func() {
		if !ok {
			rawConn.Close()
		}
	}()
	switch p.scheme {
	case "socks5", "socks5h":
		conn, err = p.handshakeSOCKS5(conn, targetHost, targetPort)
	case "http", "https":
		conn, err = p.handshakeHTTPConnect(ctx, conn, targetHost, targetPort)
	default:
		err = fmt.Errorf("unsupported proxy scheme %q", p.scheme)
	}
	if err != nil {
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("proxy %s: clear handshake deadline: %w", p.Redacted(), err)
	}
	ok = true
	return conn, nil
}

func splitProxyTarget(addr string) (string, string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", "", fmt.Errorf("invalid target address %q: %w", addr, err)
	}
	if host == "" {
		return "", "", errors.New("target host is empty")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", "", fmt.Errorf("invalid target port %q", port)
	}
	return host, strconv.Itoa(number), nil
}

func (p *ProxyDialer) handshakeSOCKS5(conn net.Conn, targetHost, targetPort string) (net.Conn, error) {
	methods := []byte{0x00}
	if p.hasAuth {
		methods = append(methods, 0x02)
	}
	greeting := append([]byte{0x05, byte(len(methods))}, methods...)
	if _, err := conn.Write(greeting); err != nil {
		return nil, fmt.Errorf("socks5 greeting: %w", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return nil, fmt.Errorf("socks5 greeting reply: %w", err)
	}
	if reply[0] != 0x05 {
		return nil, fmt.Errorf("socks5: unexpected protocol version %d", reply[0])
	}
	switch reply[1] {
	case 0x00:
	case 0x02:
		if !p.hasAuth {
			return nil, errors.New("socks5: proxy requires username/password authentication")
		}
		if err := p.socks5Authenticate(conn); err != nil {
			return nil, err
		}
	case 0xff:
		return nil, errors.New("socks5: proxy rejected all authentication methods")
	default:
		return nil, fmt.Errorf("socks5: proxy selected unsupported authentication method 0x%02x", reply[1])
	}

	portNumber, _ := strconv.Atoi(targetPort)
	request := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(targetHost); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			request = append(request, 0x01)
			request = append(request, ip4...)
		} else {
			request = append(request, 0x04)
			request = append(request, ip.To16()...)
		}
	} else {
		if len(targetHost) > 255 {
			return nil, errors.New("socks5: target hostname exceeds 255 bytes")
		}
		request = append(request, 0x03, byte(len(targetHost)))
		request = append(request, targetHost...)
	}
	request = binary.BigEndian.AppendUint16(request, uint16(portNumber))
	if _, err := conn.Write(request); err != nil {
		return nil, fmt.Errorf("socks5 CONNECT request: %w", err)
	}

	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return nil, fmt.Errorf("socks5 CONNECT reply: %w", err)
	}
	if head[0] != 0x05 {
		return nil, fmt.Errorf("socks5 CONNECT reply: unexpected protocol version %d", head[0])
	}
	if head[1] != 0x00 {
		return nil, fmt.Errorf("socks5 CONNECT rejected: %s", socks5ReplyMessage(head[1]))
	}
	switch head[3] {
	case 0x01:
		if _, err := io.CopyN(io.Discard, conn, 4+2); err != nil {
			return nil, fmt.Errorf("socks5 CONNECT reply: %w", err)
		}
	case 0x04:
		if _, err := io.CopyN(io.Discard, conn, 16+2); err != nil {
			return nil, fmt.Errorf("socks5 CONNECT reply: %w", err)
		}
	case 0x03:
		var length [1]byte
		if _, err := io.ReadFull(conn, length[:]); err != nil {
			return nil, fmt.Errorf("socks5 CONNECT reply: %w", err)
		}
		if _, err := io.CopyN(io.Discard, conn, int64(length[0])+2); err != nil {
			return nil, fmt.Errorf("socks5 CONNECT reply: %w", err)
		}
	default:
		return nil, fmt.Errorf("socks5 CONNECT reply: unsupported address type 0x%02x", head[3])
	}
	return conn, nil
}

func (p *ProxyDialer) socks5Authenticate(conn net.Conn) error {
	auth := []byte{0x01, byte(len(p.username))}
	auth = append(auth, p.username...)
	auth = append(auth, byte(len(p.password)))
	auth = append(auth, p.password...)
	if _, err := conn.Write(auth); err != nil {
		return fmt.Errorf("socks5 authentication: %w", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return fmt.Errorf("socks5 authentication reply: %w", err)
	}
	if reply[0] != 0x01 {
		return fmt.Errorf("socks5 authentication: unexpected subnegotiation version %d", reply[0])
	}
	if reply[1] != 0x00 {
		return fmt.Errorf("socks5 authentication failed (status 0x%02x)", reply[1])
	}
	return nil
}

func socks5ReplyMessage(code byte) string {
	switch code {
	case 0x01:
		return "general SOCKS server failure"
	case 0x02:
		return "connection not allowed by ruleset"
	case 0x03:
		return "network unreachable"
	case 0x04:
		return "host unreachable"
	case 0x05:
		return "connection refused"
	case 0x06:
		return "TTL expired"
	case 0x07:
		return "command not supported"
	case 0x08:
		return "address type not supported"
	default:
		return fmt.Sprintf("reply code 0x%02x", code)
	}
}

func (p *ProxyDialer) handshakeHTTPConnect(ctx context.Context, conn net.Conn, targetHost, targetPort string) (net.Conn, error) {
	if p.scheme == "https" {
		tlsConn := tls.Client(conn, &tls.Config{
			ServerName: p.host,
			MinVersion: tls.VersionTLS12,
			RootCAs:    p.rootCAs,
		})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return nil, fmt.Errorf("proxy %s: TLS handshake: %w", p.Redacted(), err)
		}
		conn = tlsConn
	}
	target := net.JoinHostPort(targetHost, targetPort)
	var request strings.Builder
	request.WriteString("CONNECT ")
	request.WriteString(target)
	request.WriteString(" HTTP/1.1\r\nHost: ")
	request.WriteString(target)
	request.WriteString("\r\nProxy-Connection: Keep-Alive\r\nUser-Agent: suncrow-runner/link\r\n")
	if p.hasAuth {
		credentials := base64.StdEncoding.EncodeToString([]byte(p.username + ":" + p.password))
		request.WriteString("Proxy-Authorization: Basic ")
		request.WriteString(credentials)
		request.WriteString("\r\n")
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return nil, fmt.Errorf("proxy %s: write CONNECT: %w", p.Redacted(), err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, fmt.Errorf("proxy %s: read CONNECT response: %w", p.Redacted(), err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		if response.StatusCode == http.StatusProxyAuthRequired {
			return nil, fmt.Errorf("proxy %s: CONNECT failed: HTTP 407 proxy authentication required", p.Redacted())
		}
		return nil, fmt.Errorf("proxy %s: CONNECT failed: HTTP %d", p.Redacted(), response.StatusCode)
	}
	if reader.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: reader}, nil
	}
	return conn, nil
}

func containsControl(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] == 0x7f {
			return true
		}
	}
	return false
}
