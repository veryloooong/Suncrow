//go:build linux

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/bishopfox/sliver/protobuf/clientpb"
)

func TestBeaconTiming(t *testing.T) {
	tests := []struct {
		name         string
		intervalNS   int64
		jitterNS     int64
		wantSeconds  int64
		wantJitterPc int64
	}{
		{name: "no jitter", intervalNS: 5_000_000_000, wantSeconds: 5},
		{name: "thirty percent", intervalNS: 5_000_000_000, jitterNS: 1_500_000_000, wantSeconds: 5, wantJitterPc: 30},
		{name: "clamp to one hundred", intervalNS: 5_000_000_000, jitterNS: 9_000_000_000, wantSeconds: 5, wantJitterPc: 100},
		{name: "empty interval", jitterNS: 1_000_000_000},
		{name: "negative", intervalNS: -1, jitterNS: -1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			seconds, percent := beaconTiming(test.intervalNS, test.jitterNS)
			if seconds != test.wantSeconds || percent != test.wantJitterPc {
				t.Fatalf("beaconTiming() = (%d, %d), want (%d, %d)", seconds, percent, test.wantSeconds, test.wantJitterPc)
			}
		})
	}
}

func TestJobSnapshotMirrorsGetJobs(t *testing.T) {
	job := &clientpb.Job{
		ID:          7,
		Name:        "https-prod",
		Description: "company listener",
		Protocol:    "https",
		Port:        443,
		Domains:     []string{"c2.example.test"},
		ProfileName: "prod-profile",
	}
	got := jobSnapshot(job)
	if got.ExternalJobID != "7" || got.Name != "https-prod" || got.Protocol != "https" ||
		got.Port != 443 || got.ProfileName != "prod-profile" {
		t.Fatalf("jobSnapshot() = %+v", got)
	}
	if len(got.Domains) != 1 || got.Domains[0] != "c2.example.test" {
		t.Fatalf("domains = %#v", got.Domains)
	}
	job.Domains[0] = "mutated"
	if got.Domains[0] != "c2.example.test" {
		t.Fatal("jobSnapshot aliases the Sliver job domains")
	}
}

func makeTestTLSBundle(t *testing.T, dnsNames []string, ips []net.IP) (credentialBundle, *x509.Certificate, string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "multiplayer"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "test-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTemplate, caCert, &clientKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	clientKeyDER, err := x509.MarshalPKCS8PrivateKey(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	bundle := credentialBundle{
		Cert:  string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientDER})),
		Key:   string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: clientKeyDER})),
		CA:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		Token: "test-token",
	}
	sum := sha256.Sum256(leafDER)
	return bundle, leafCert, hex.EncodeToString(sum[:])
}

func TestSliverTLSConfigVerification(t *testing.T) {
	bundle, leafNoSAN, fingerprint := makeTestTLSBundle(t, nil, nil)
	verify := func(t *testing.T, serverName string, bundle credentialBundle, mode, fingerprint string, rawCert []byte) error {
		t.Helper()
		cfg, err := buildTLSConfig(serverName, bundle, mode, fingerprint)
		if err != nil {
			t.Fatalf("buildTLSConfig: %v", err)
		}
		return cfg.VerifyPeerCertificate([][]byte{rawCert}, nil)
	}

	t.Run("verify trusts the Sliver bundle CA without hostname matching", func(t *testing.T) {
		if err := verify(t, "sliver-server", bundle, "verify", "", leafNoSAN.Raw); err != nil {
			t.Fatalf("verify = %v", err)
		}
	})

	t.Run("pinned accepts matching fingerprint", func(t *testing.T) {
		if err := verify(t, "sliver-server", bundle, "pinned", fingerprint, leafNoSAN.Raw); err != nil {
			t.Fatalf("pinned = %v", err)
		}
	})

	t.Run("pinned rejects mismatched fingerprint", func(t *testing.T) {
		wrongBytes := []byte(fingerprint)
		if wrongBytes[len(wrongBytes)-1] == '0' {
			wrongBytes[len(wrongBytes)-1] = '1'
		} else {
			wrongBytes[len(wrongBytes)-1] = '0'
		}
		wrong := string(wrongBytes)
		if err := verify(t, "sliver-server", bundle, "pinned", wrong, leafNoSAN.Raw); err == nil {
			t.Fatal("pinned TLS accepted a mismatched fingerprint")
		}
	})

	t.Run("verify accepts Sliver SAN multiplayer for another endpoint host", func(t *testing.T) {
		sliverBundle, sliverLeaf, _ := makeTestTLSBundle(t, []string{"multiplayer"}, nil)
		if err := verify(t, "sliver-server", sliverBundle, "verify", "", sliverLeaf.Raw); err != nil {
			t.Fatalf("Sliver SAN trust = %v", err)
		}
	})

	t.Run("verify rejects certificate from another CA", func(t *testing.T) {
		_, otherLeaf, _ := makeTestTLSBundle(t, nil, nil)
		if err := verify(t, "sliver-server", bundle, "verify", "", otherLeaf.Raw); err == nil {
			t.Fatal("verify accepted a certificate from another CA")
		}
	})
}

func TestJobProtocol(t *testing.T) {
	tests := []struct {
		name string
		job  *clientpb.Job
		want string
	}{
		{name: "nil", job: nil, want: ""},
		{name: "name wins when protocol", job: &clientpb.Job{Name: " HTTPS ", Protocol: "tcp"}, want: "https"},
		{name: "protocol fallback", job: &clientpb.Job{Name: "prod-listener", Protocol: " MTLS "}, want: "mtls"},
		{name: "empty", job: &clientpb.Job{}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := jobProtocol(tt.job); got != tt.want {
				t.Fatalf("jobProtocol() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHTTPListenerRequestOTPDefault(t *testing.T) {
	spec, err := normalizeListenerSpec(listenerSpec{
		Protocol:          "HTTPS",
		Host:              "0.0.0.0",
		Domain:            "C2.Example.Test.",
		LongPollTimeoutMS: 2500,
		LongPollJitterMS:  500,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httpListenerRequest(spec, true)
	if !req.GetSecure() || !req.GetEnforceOTP() {
		t.Fatalf("secure=%v enforce_otp=%v, want true/true", req.GetSecure(), req.GetEnforceOTP())
	}
	if req.GetDomain() != "c2.example.test" || req.GetPort() != 443 {
		t.Fatalf("domain=%q port=%d", req.GetDomain(), req.GetPort())
	}
	if req.GetLongPollTimeout() != int64(2500*time.Millisecond) ||
		req.GetLongPollJitter() != int64(500*time.Millisecond) {
		t.Fatalf("long-poll timeout=%v jitter=%v", req.GetLongPollTimeout(), req.GetLongPollJitter())
	}

	spec.DisableOTP = true
	if httpListenerRequest(spec, false).GetEnforceOTP() {
		t.Fatal("DisableOTP did not clear EnforceOTP")
	}
}

func TestNormalizeListenerSpec(t *testing.T) {
	tests := []struct {
		name     string
		in       listenerSpec
		wantPort int
		wantN    int
		wantK    int
		wantErr  string
	}{
		{
			name:     "mtls default",
			in:       listenerSpec{Protocol: " MTLS ", Host: " 10.0.0.5 "},
			wantPort: 4444,
		},
		{
			name:     "http default",
			in:       listenerSpec{Protocol: "http", Domains: []string{"C2.Example.Test.", "c2.example.test"}, Domain: "c2.example.test"},
			wantPort: 80,
		},
		{
			name:     "https default acme",
			in:       listenerSpec{Protocol: "https", Domain: "c2.example.test", ACME: true},
			wantPort: 443,
		},
		{
			name:     "dns default",
			in:       listenerSpec{Protocol: "dns", Domains: []string{"c2.example.test", "cdn.example.test"}},
			wantPort: 53,
		},
		{
			name:     "wg defaults",
			in:       listenerSpec{Protocol: "wg", Host: "10.0.0.5"},
			wantPort: 53,
			wantN:    8888,
			wantK:    1337,
		},
		{
			name:    "wg equal ports",
			in:      listenerSpec{Protocol: "wg", WGNPort: 9000, WGKeyPort: 9000},
			wantErr: "must be different",
		},
		{
			name:    "wg port out of range",
			in:      listenerSpec{Protocol: "wg", WGNPort: 70000},
			wantErr: "between 1 and 65535",
		},
		{
			name:    "https acme only",
			in:      listenerSpec{Protocol: "http", ACME: true},
			wantErr: "ACME is only valid for https",
		},
		{
			name:    "dns requires domain",
			in:      listenerSpec{Protocol: "dns"},
			wantErr: "requires at least one domain",
		},
		{
			name:    "mtls rejects domain",
			in:      listenerSpec{Protocol: "mtls", Domain: "c2.example.test"},
			wantErr: "domains are only valid",
		},
		{
			name:    "invalid host",
			in:      listenerSpec{Protocol: "http", Host: "http://c2.example.test"},
			wantErr: "invalid characters",
		},
		{
			name:    "unsupported protocol",
			in:      listenerSpec{Protocol: "smb"},
			wantErr: "unsupported listener protocol",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeListenerSpec(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("normalizeListenerSpec() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeListenerSpec() error = %v", err)
			}
			if got.Port != tt.wantPort || got.WGNPort != tt.wantN || got.WGKeyPort != tt.wantK {
				t.Fatalf("normalized = %+v, want port=%d nport=%d keyport=%d", got, tt.wantPort, tt.wantN, tt.wantK)
			}
		})
	}
}

func TestNormalizePayloadSpec(t *testing.T) {
	tests := []struct {
		name         string
		in           payloadSpec
		wantBeacon   bool
		wantInterval int
		wantJitter   int
		wantN        int
		wantK        int
		wantErr      string
	}{
		{
			name:         "beacon defaults",
			in:           payloadSpec{Name: "edge-01", OS: "Linux", Arch: "AMD64", IsBeacon: true, C2URL: "https://c2.example.test:443"},
			wantBeacon:   true,
			wantInterval: 60,
		},
		{
			name:       "interactive clears timing",
			in:         payloadSpec{Name: "edge-02", OS: "windows", Arch: "amd64", IsBeacon: false, BeaconIntervalSeconds: 30, BeaconJitterPercent: 20, C2URL: "mtls://10.0.0.5:4444"},
			wantBeacon: false,
		},
		{
			name:         "wg defaults",
			in:           payloadSpec{Name: "wg-01", OS: "linux", Arch: "arm64", IsBeacon: true, C2URL: "wg://10.0.0.5:53"},
			wantBeacon:   true,
			wantInterval: 60,
			wantN:        8888,
			wantK:        1337,
		},
		{
			name:    "reserved peer ip",
			in:      payloadSpec{Name: "wg-02", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "wg://10.0.0.5:53", WGPeerTunIP: "100.64.0.1"},
			wantErr: "100.64.0.1",
		},
		{
			name:    "wg equal ports",
			in:      payloadSpec{Name: "wg-03", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "wg://10.0.0.5:53", WGNPort: 9000, WGKeyPort: 9000},
			wantErr: "distinct ports",
		},
		{
			name:    "wildcard url",
			in:      payloadSpec{Name: "bad-url", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "https://0.0.0.0:443"},
			wantErr: "wildcard/unspecified",
		},
		{
			name:    "invalid name",
			in:      payloadSpec{Name: "../bad", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "https://c2.example.test"},
			wantErr: "payload name",
		},
		{
			name:    "invalid format",
			in:      payloadSpec{Name: "bad-format", OS: "linux", Arch: "amd64", Format: "iso", IsBeacon: true, C2URL: "https://c2.example.test"},
			wantErr: "payload format",
		},
		{
			name:    "jitter out of range",
			in:      payloadSpec{Name: "bad-jitter", OS: "linux", Arch: "amd64", IsBeacon: true, BeaconJitterPercent: 101, C2URL: "https://c2.example.test"},
			wantErr: "beacon_jitter_percent",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizePayloadSpec(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("normalizePayloadSpec() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizePayloadSpec() error = %v", err)
			}
			if got.IsBeacon != tt.wantBeacon || got.BeaconIntervalSeconds != tt.wantInterval ||
				got.BeaconJitterPercent != tt.wantJitter || got.WGNPort != tt.wantN || got.WGKeyPort != tt.wantK {
				t.Fatalf("normalized = %+v", got)
			}
		})
	}
}

func TestBuildImplantConfig(t *testing.T) {
	tests := []struct {
		name        string
		in          payloadSpec
		wantInclude func(*clientpb.ImplantConfig) bool
		wantFormat  clientpb.OutputFormat
		wantFlag    func(*clientpb.ImplantConfig) bool
	}{
		{
			name: "http beacon",
			in:   payloadSpec{Name: "http-beacon", OS: "windows", Arch: "amd64", Format: "executable", IsBeacon: true, BeaconIntervalSeconds: 90, BeaconJitterPercent: 20, C2URL: "https://c2.example.test:443"},
			wantInclude: func(c *clientpb.ImplantConfig) bool {
				return c.GetIncludeHTTP() && !c.GetIncludeMTLS() && !c.GetIncludeDNS() && !c.GetIncludeWG()
			},
			wantFormat: clientpb.OutputFormat_EXECUTABLE,
			wantFlag: func(c *clientpb.ImplantConfig) bool {
				return c.GetIsBeacon() && !c.GetIsSharedLib() && !c.GetIsService() && !c.GetIsShellcode()
			},
		},
		{
			name:        "https shellcode",
			in:          payloadSpec{Name: "https-sc", OS: "linux", Arch: "arm64", Format: "shellcode", IsBeacon: false, C2URL: "https://c2.example.test:443"},
			wantInclude: func(c *clientpb.ImplantConfig) bool { return c.GetIncludeHTTP() },
			wantFormat:  clientpb.OutputFormat_SHELLCODE,
			wantFlag:    func(c *clientpb.ImplantConfig) bool { return c.GetIsShellcode() && !c.GetIsBeacon() },
		},
		{
			name:        "mtls shared lib",
			in:          payloadSpec{Name: "mtls-lib", OS: "linux", Arch: "amd64", Format: "shared_lib", IsBeacon: true, C2URL: "mtls://c2.example.test:4444"},
			wantInclude: func(c *clientpb.ImplantConfig) bool { return c.GetIncludeMTLS() && !c.GetIncludeHTTP() },
			wantFormat:  clientpb.OutputFormat_SHARED_LIB,
			wantFlag:    func(c *clientpb.ImplantConfig) bool { return c.GetIsSharedLib() && !c.GetIsService() },
		},
		{
			name:        "dns service",
			in:          payloadSpec{Name: "dns-svc", OS: "windows", Arch: "amd64", Format: "service", IsBeacon: true, C2URL: "dns://c2.example.test"},
			wantInclude: func(c *clientpb.ImplantConfig) bool { return c.GetIncludeDNS() && !c.GetIncludeHTTP() },
			wantFormat:  clientpb.OutputFormat_SERVICE,
			wantFlag:    func(c *clientpb.ImplantConfig) bool { return c.GetIsService() },
		},
		{
			name: "wg beacon",
			in:   payloadSpec{Name: "wg-01", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "wg://10.0.0.5:53", WGPeerTunIP: "100.64.0.10"},
			wantInclude: func(c *clientpb.ImplantConfig) bool {
				return c.GetIncludeWG() && c.GetWGTcpCommsPort() == 8888 && c.GetWGKeyExchangePort() == 1337
			},
			wantFormat: clientpb.OutputFormat_EXECUTABLE,
			wantFlag:   func(c *clientpb.ImplantConfig) bool { return c.GetWGPeerTunIP() == "100.64.0.10" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			normalized, cfg, err := buildImplantConfig(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if normalized.Name != tt.in.Name || normalized.OS != strings.ToLower(tt.in.OS) || normalized.Arch != strings.ToLower(tt.in.Arch) {
				t.Fatalf("normalized = %+v", normalized)
			}
			if cfg.GetGOOS() != normalized.OS || cfg.GetGOARCH() != normalized.Arch {
				t.Fatalf("GOOS/GOARCH = %s/%s", cfg.GetGOOS(), cfg.GetGOARCH())
			}
			if cfg.GetFormat() != tt.wantFormat {
				t.Fatalf("format = %v, want %v", cfg.GetFormat(), tt.wantFormat)
			}
			if !tt.wantInclude(cfg) || !tt.wantFlag(cfg) {
				t.Fatalf("config flags = %+v", cfg)
			}
			if len(cfg.GetC2()) != 1 || cfg.GetC2()[0].GetURL() != normalized.C2URL {
				t.Fatalf("C2 = %+v, want %q", cfg.GetC2(), normalized.C2URL)
			}
			if normalized.IsBeacon {
				interval := time.Duration(normalized.BeaconIntervalSeconds) * time.Second
				jitter := interval * time.Duration(normalized.BeaconJitterPercent) / 100
				if cfg.GetBeaconInterval() != int64(interval) || cfg.GetBeaconJitter() != int64(jitter) {
					t.Fatalf("beacon interval/jitter = %d/%d", cfg.GetBeaconInterval(), cfg.GetBeaconJitter())
				}
			} else if cfg.GetBeaconInterval() != 0 || cfg.GetBeaconJitter() != 0 {
				t.Fatalf("interactive config has timing = %d/%d", cfg.GetBeaconInterval(), cfg.GetBeaconJitter())
			}
		})
	}
}
