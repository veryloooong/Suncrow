package config

import (
	"strings"
	"testing"
)

func TestRedactBroaderURLAndCredentialForms(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"token-only userinfo", "https://ghp_supersecrettoken@github.com/org/repo"},
		{"token-only userinfo with port", "https://ghp_supersecrettoken@example.com:8443/x"},
		{"api_key query", "https://example.com/api?api_key=supersecret&page=2"},
		{"token query", "https://example.com/cb?token=supersecrettoken&state=abc"},
		{"secret fragment", "https://example.com/#access_token=supersecrettoken&scope=read"},
		{"raw at in malformed password", "https://user:p@ssword@example.com/x?token=supersecrettoken"},
		{"unicode upper token query", "https://example.com/?TOKEN=supersecrettoken&x=1"},
		{"malformed percent secret query", "https://example.com/?token=supersecret%zz&x=1"},
		{"raw dsn token keyword", "host=db token=supersecrettoken user=u dbname=d"},
		{"raw dsn quoted api_key", `host=db api_key='super secret token' dbname=d`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.in)
			for _, secret := range []string{"supersecret", "p@ssword", "super secret token", "ghp_supersecrettoken"} {
				if strings.Contains(got, secret) {
					t.Fatalf("Redact(%q)=%q still contains %q", tc.in, got, secret)
				}
			}
		})
	}
}

func TestRedactKeepsHarmlessQueryAndPath(t *testing.T) {
	in := "postgres://u:secretpw@db.example:5432/app?sslmode=require"
	got := Redact(in)
	if !strings.Contains(got, "sslmode=require") || !strings.Contains(got, "db.example:5432/app") {
		t.Fatalf("Redact(%q)=%q lost harmless parts", in, got)
	}
	if strings.Contains(got, "secretpw") {
		t.Fatalf("Redact(%q)=%q leaked password", in, got)
	}
}
