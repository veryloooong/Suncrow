package link

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TLSClientConfig carries the bootstrap or long-lived agent identity.
type TLSClientConfig struct {
	CAPEM       []byte
	CAPin       string
	ServerName  string
	Certificate tls.Certificate
}

// NewTLSClientConfig builds a client configuration that verifies the server
// chain and requires the pinned private CA. Hostname verification is replaced
// by CA pinning because the bootstrap command runs before the agent has a CA
// file, and because the internal panel may be reached by IP or DNS alias.
func NewTLSClientConfig(cfg TLSClientConfig) (*tls.Config, error) {
	pin, err := NormalizeFingerprint(cfg.CAPin)
	if err != nil {
		return nil, err
	}
	caPEM := append([]byte(nil), cfg.CAPEM...)
	out := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // chain and pin are verified explicitly below
		ServerName:         strings.TrimSpace(cfg.ServerName),
		NextProtos:         []string{"http/1.1"},
		Certificates:       nil,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyPinnedServer(rawCerts, caPEM, pin)
		},
	}
	if cfg.Certificate.Certificate != nil {
		out.Certificates = []tls.Certificate{cfg.Certificate}
	}
	return out, nil
}

func verifyPinnedServer(rawCerts [][]byte, caPEM []byte, pin string) error {
	if len(rawCerts) == 0 {
		return errors.New("server did not present a certificate")
	}
	leaf, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return fmt.Errorf("parse server certificate: %w", err)
	}
	roots := x509.NewCertPool()
	if len(caPEM) > 0 {
		for len(caPEM) > 0 {
			block, rest := pem.Decode(caPEM)
			if block == nil {
				return errors.New("stored agent CA PEM is invalid")
			}
			caPEM = rest
			if block.Type != "CERTIFICATE" {
				continue
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return fmt.Errorf("parse stored agent CA: %w", err)
			}
			roots.AddCert(cert)
		}
	} else {
		root, err := x509.ParseCertificate(rawCerts[len(rawCerts)-1])
		if err != nil {
			return fmt.Errorf("parse pinned server root: %w", err)
		}
		roots.AddCert(root)
	}
	intermediates := x509.NewCertPool()
	for _, raw := range rawCerts[1:] {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			continue
		}
		intermediates.AddCert(cert)
	}
	chains, err := leaf.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return fmt.Errorf("verify server certificate chain: %w", err)
	}
	want, err := NormalizeFingerprint(pin)
	if err != nil {
		return err
	}
	for _, chain := range chains {
		if len(chain) == 0 {
			continue
		}
		root := chain[len(chain)-1]
		got, err := NormalizeFingerprint(CertificateFingerprint(root))
		if err == nil && got == want {
			return nil
		}
	}
	return errors.New("server certificate is not signed by the pinned agent CA")
}

// UpgradeError reports a non-101 HTTP response before the tunnel starts.
type UpgradeError struct {
	StatusCode int
	Body       string
}

func (e *UpgradeError) Error() string {
	body := strings.TrimSpace(e.Body)
	if body == "" {
		return fmt.Sprintf("agent link upgrade failed: HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("agent link upgrade failed: HTTP %d: %s", e.StatusCode, body)
}

// DialUpgrade performs TLS, then GET /v1/agent/link with the link Upgrade
// token, and returns the raw duplex stream after 101.
func DialUpgrade(ctx context.Context, endpoint string, cfg TLSClientConfig) (net.Conn, error) {
	return DialUpgradeWithDialer(ctx, endpoint, cfg, nil)
}

// DialUpgradeWithDialer is DialUpgrade with an optional dial function. A nil
// dial function connects directly; a proxy dialer tunnels the TCP connection
// before the same TLS and HTTP upgrade handshake runs.
func DialUpgradeWithDialer(ctx context.Context, endpoint string, cfg TLSClientConfig, dial DialContextFunc) (net.Conn, error) {
	u, err := normalizeLinkURL(endpoint)
	if err != nil {
		return nil, err
	}
	if cfg.ServerName == "" {
		cfg.ServerName = u.Hostname()
	}
	tlsConfig, err := NewTLSClientConfig(cfg)
	if err != nil {
		return nil, err
	}
	var raw net.Conn
	if dial == nil {
		dialer := &net.Dialer{Timeout: DefaultHandshakeTimeout}
		raw, err = dialer.DialContext(ctx, "tcp", u.Host)
	} else {
		raw, err = dial(ctx, "tcp", u.Host)
	}
	if err != nil {
		return nil, fmt.Errorf("dial agent link: %w", err)
	}
	conn := tls.Client(raw, tlsConfig)
	handshakeCtx, cancel := context.WithTimeout(ctx, DefaultHandshakeTimeout)
	defer cancel()
	if err := conn.HandshakeContext(handshakeCtx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("agent link TLS: %w", err)
	}
	req := &http.Request{
		Method:     http.MethodGet,
		URL:        u,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Host:       u.Host,
		Header: http.Header{
			"Connection":         []string{"Upgrade"},
			"Upgrade":            []string{UpgradeProtocol},
			"User-Agent":         []string{"suncrow-runner/link"},
			"X-Suncrow-Protocol": []string{ProtocolVersion},
		},
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("write link upgrade: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("read link upgrade: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		conn.Close()
		return nil, &UpgradeError{StatusCode: resp.StatusCode, Body: string(body)}
	}
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

func normalizeLinkURL(endpoint string) (*url.URL, error) {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return nil, errors.New("agent link endpoint is empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse agent link endpoint: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return nil, errors.New("agent link endpoint must be https")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/agent/link"
	}
	return u, nil
}

// NormalizeEndpoint validates the base URL the panel advertises to an agent
// for its next reconnect. Agent links always use TLS; the private Agent CA is
// pinned separately, so no public certificate or DNS name is required. A path,
// query or user-info component would make the link URL ambiguous and is
// rejected rather than silently rewritten.
func NormalizeEndpoint(endpoint string) (string, error) {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return "", errors.New("agent link endpoint is empty")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse agent link endpoint: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return "", errors.New("agent link endpoint must be https")
	}
	if u.User != nil {
		return "", errors.New("agent link endpoint must not contain user info")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("agent link endpoint must not contain a path")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("agent link endpoint must not contain a query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

// HTTPClient returns an HTTP/1.1-only client using the same pinned TLS config.
func HTTPClient(timeout time.Duration, cfg TLSClientConfig) (*http.Client, error) {
	return HTTPClientWithDialer(timeout, cfg, nil)
}

// HTTPClientWithDialer is HTTPClient with an optional dial function for the
// TCP leg to the panel. The transport still performs its own pinned TLS
// handshake after the dial function returns.
func HTTPClientWithDialer(timeout time.Duration, cfg TLSClientConfig, dial DialContextFunc) (*http.Client, error) {
	tlsConfig, err := NewTLSClientConfig(cfg)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		Proxy:             nil,
		ForceAttemptHTTP2: false,
		TLSClientConfig:   tlsConfig,
	}
	if dial != nil {
		tr.DialContext = dial
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}
