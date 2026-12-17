package postex

import (
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestNormalizeC2ListenerSpecDefaultsAndValidation(t *testing.T) {
	tests := []struct {
		name     string
		in       C2ListenerSpec
		wantPort int
		wantN    int
		wantK    int
		wantErr  string
	}{
		{
			name:     "mtls default",
			in:       C2ListenerSpec{Protocol: "MTLS", Host: " c2.example.test "},
			wantPort: 4444,
		},
		{
			name:     "http default",
			in:       C2ListenerSpec{Protocol: "http", Domains: []string{"C2.Example.Test."}},
			wantPort: 80,
		},
		{
			name:     "https default",
			in:       C2ListenerSpec{Protocol: "https", Domain: "c2.example.test"},
			wantPort: 443,
		},
		{
			name:     "dns default",
			in:       C2ListenerSpec{Protocol: "dns", Domains: []string{"c2.example.test"}},
			wantPort: 53,
		},
		{
			name:     "wg defaults",
			in:       C2ListenerSpec{Protocol: "wg", Host: "10.0.0.5"},
			wantPort: 53,
			wantN:    8888,
			wantK:    1337,
		},
		{
			name:    "mtls rejects domains",
			in:      C2ListenerSpec{Protocol: "mtls", Domain: "c2.example.test"},
			wantErr: "mtls listener does not support",
		},
		{
			name:    "http rejects acme",
			in:      C2ListenerSpec{Protocol: "http", ACME: true},
			wantErr: "ACME is only valid for https",
		},
		{
			name:    "dns requires domain",
			in:      C2ListenerSpec{Protocol: "dns"},
			wantErr: "dns listener requires at least one domain",
		},
		{
			name:    "wg rejects equal ports",
			in:      C2ListenerSpec{Protocol: "wg", WGNPort: 9000, WGKeyPort: 9000},
			wantErr: "must be different",
		},
		{
			name:    "port out of range",
			in:      C2ListenerSpec{Protocol: "http", Port: 70000},
			wantErr: "listener port must be between 1 and 65535",
		},
		{
			name:    "invalid host",
			in:      C2ListenerSpec{Protocol: "http", Host: "http://c2.example.test"},
			wantErr: "listener host contains invalid characters",
		},
		{
			name:    "unsupported protocol",
			in:      C2ListenerSpec{Protocol: "smb"},
			wantErr: "unsupported listener protocol",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeC2ListenerSpec(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("normalizeC2ListenerSpec() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeC2ListenerSpec() error = %v", err)
			}
			if got.Port != tt.wantPort || got.WGNPort != tt.wantN || got.WGKeyPort != tt.wantK {
				t.Fatalf("normalized = %+v, want port=%d nport=%d keyport=%d", got, tt.wantPort, tt.wantN, tt.wantK)
			}
		})
	}
}

func TestSuggestC2URL(t *testing.T) {
	port := func(v int) *int { return &v }
	tests := []struct {
		name     string
		listener *db.C2Listener
		want     string
		wantErr  string
	}{
		{
			name:     "http uses domain and query",
			listener: &db.C2Listener{Protocol: "http", Host: "0.0.0.0", Port: port(8080), Domains: []string{"c2.example.test"}},
			want:     "http://c2.example.test:8080?force-http=true&poll-timeout=1s",
		},
		{
			name:     "https uses domain",
			listener: &db.C2Listener{Protocol: "https", Host: "0.0.0.0", Port: port(443), Domains: []string{"c2.example.test"}},
			want:     "https://c2.example.test:443",
		},
		{
			name:     "mtls uses host",
			listener: &db.C2Listener{Protocol: "mtls", Host: "10.0.0.5", Port: port(4444)},
			want:     "mtls://10.0.0.5:4444",
		},
		{
			name:     "dns uses first domain",
			listener: &db.C2Listener{Protocol: "dns", Port: port(53), Domains: []string{"dns.example.test", "cdn.example.test"}},
			want:     "dns://dns.example.test",
		},
		{
			name:     "wg uses host and udp port",
			listener: &db.C2Listener{Protocol: "wg", Host: "10.0.0.5", Port: port(53), Spec: map[string]any{"wg_n_port": float64(8888), "wg_key_port": float64(1337)}},
			want:     "wg://10.0.0.5:53",
		},
		{
			name:     "wildcard http requires explicit url",
			listener: &db.C2Listener{Protocol: "http", Host: "0.0.0.0", Port: port(80)},
			wantErr:  "wildcard address",
		},
		{
			name:     "wildcard mtls requires explicit url",
			listener: &db.C2Listener{Protocol: "mtls", Host: "", Port: port(4444)},
			wantErr:  "wildcard address",
		},
		{
			name:     "dns without domain",
			listener: &db.C2Listener{Protocol: "dns"},
			wantErr:  "no domain",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SuggestC2URL(tt.listener)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("SuggestC2URL() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("SuggestC2URL() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("SuggestC2URL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeC2PayloadSpecDefaultsAndValidation(t *testing.T) {
	tests := []struct {
		name         string
		in           C2PayloadSpec
		wantBeacon   bool
		wantInterval int
		wantJitter   int
		wantN        int
		wantK        int
		wantErr      string
	}{
		{
			name:         "beacon default interval",
			in:           C2PayloadSpec{Name: "edge-01", OS: "Linux", Arch: "AMD64", IsBeacon: true, C2URL: "https://c2.example.test:443"},
			wantBeacon:   true,
			wantInterval: 60,
			wantJitter:   0,
		},
		{
			name:       "interactive clears timing",
			in:         C2PayloadSpec{Name: "edge-02", OS: "windows", Arch: "amd64", IsBeacon: false, BeaconIntervalSeconds: 30, BeaconJitterPercent: 20, C2URL: "mtls://10.0.0.5:4444"},
			wantBeacon: false,
		},
		{
			name:         "wg defaults",
			in:           C2PayloadSpec{Name: "wg-01", OS: "linux", Arch: "arm64", IsBeacon: true, C2URL: "wg://10.0.0.5:53"},
			wantBeacon:   true,
			wantInterval: 60,
			wantN:        8888,
			wantK:        1337,
		},
		{
			name:    "reserved wg server ip",
			in:      C2PayloadSpec{Name: "wg-02", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "wg://10.0.0.5:53", WGPeerTunIP: "100.64.0.1"},
			wantErr: "100.64.0.1",
		},
		{
			name:    "wg equal ports",
			in:      C2PayloadSpec{Name: "wg-03", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "wg://10.0.0.5:53", WGNPort: 9000, WGKeyPort: 9000},
			wantErr: "distinct ports",
		},
		{
			name:    "wildcard url",
			in:      C2PayloadSpec{Name: "bad-url", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "https://0.0.0.0:443"},
			wantErr: "wildcard/unspecified",
		},
		{
			name:    "invalid name",
			in:      C2PayloadSpec{Name: "../bad", OS: "linux", Arch: "amd64", IsBeacon: true, C2URL: "https://c2.example.test"},
			wantErr: "payload name",
		},
		{
			name:    "invalid os",
			in:      C2PayloadSpec{Name: "bad-os", OS: "plan9", Arch: "amd64", IsBeacon: true, C2URL: "https://c2.example.test"},
			wantErr: "payload os",
		},
		{
			name:    "invalid format",
			in:      C2PayloadSpec{Name: "bad-format", OS: "linux", Arch: "amd64", Format: "iso", IsBeacon: true, C2URL: "https://c2.example.test"},
			wantErr: "payload format",
		},
		{
			name:    "jitter out of range",
			in:      C2PayloadSpec{Name: "bad-jitter", OS: "linux", Arch: "amd64", IsBeacon: true, BeaconJitterPercent: 101, C2URL: "https://c2.example.test"},
			wantErr: "beacon_jitter_percent",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeC2PayloadSpec(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("normalizeC2PayloadSpec() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeC2PayloadSpec() error = %v", err)
			}
			if got.IsBeacon != tt.wantBeacon || got.BeaconIntervalSeconds != tt.wantInterval ||
				got.BeaconJitterPercent != tt.wantJitter || got.WGNPort != tt.wantN || got.WGKeyPort != tt.wantK {
				t.Fatalf("normalized = %+v", got)
			}
		})
	}
}
