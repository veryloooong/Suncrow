package db

import "testing"

func TestC2TargetSourceRejectsShortHostnames(t *testing.T) {
	tests := []struct {
		name       string
		hostname   string
		internalIP string
		externalIP string
		wantHost   string
		wantSource string
	}{
		{name: "short hostname only", hostname: "kali", wantHost: "", wantSource: ""},
		{name: "short hostname with trusted internal ip", hostname: "kali", internalIP: "10.10.2.15", wantHost: "10.10.2.15", wantSource: "internal_ip"},
		{name: "dotted hostname wins over ips", hostname: "kali.lab.example", internalIP: "10.10.2.15", wantHost: "kali.lab.example", wantSource: "hostname"},
		{name: "ip literal", hostname: "192.0.2.10", wantHost: "192.0.2.10", wantSource: "external_ip"},
		{name: "private ip literal", hostname: "10.10.2.15", wantHost: "10.10.2.15", wantSource: "internal_ip"},
		{name: "invalid trusted ip falls through", hostname: "kali", internalIP: "not-an-ip", externalIP: "198.51.100.7", wantHost: "198.51.100.7", wantSource: "external_ip"},
		{name: "invalid dotted hostname", hostname: "kali..lab", wantHost: "", wantSource: ""},
		{name: "userinfo-like hostname", hostname: "user@example.com", wantHost: "", wantSource: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotHost, gotSource := c2TargetSource(tt.hostname, tt.internalIP, tt.externalIP)
			if gotHost != tt.wantHost || gotSource != tt.wantSource {
				t.Fatalf("c2TargetSource() = (%q, %q), want (%q, %q)", gotHost, gotSource, tt.wantHost, tt.wantSource)
			}
		})
	}
}
