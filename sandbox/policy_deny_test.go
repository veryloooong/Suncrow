package sandbox

import (
	"context"
	"net/netip"
	"testing"
)

func TestEgressPolicyDenyTakesPrecedenceOverAllow(t *testing.T) {
	pol, err := NewEgressPolicyWithDeny(
		"task-deny",
		[]string{"example.test"},
		[]string{"203.0.113.0/24"},
		[]string{"blocked.example.test"},
		[]string{"203.0.113.9", "198.51.100.0/24"},
		nil,
	)
	if err != nil {
		t.Fatalf("NewEgressPolicyWithDeny: %v", err)
	}
	ctx := WithResolver(context.Background(), func(_ context.Context, host string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.10")}, nil
	})
	if !pol.AllowsHost("example.test") {
		t.Fatal("allowed host refused")
	}
	if pol.AllowsHost("blocked.example.test") || pol.AllowsHost("sub.blocked.example.test") {
		t.Fatal("operator deny domain did not override the allow domain")
	}
	if pol.AllowsHost("203.0.113.9") {
		t.Fatal("operator deny IP did not override the allow CIDR")
	}
	if err := pol.CheckURL(ctx, "http://example.test/"); err != nil {
		t.Fatalf("allowed URL refused: %v", err)
	}
	if err := pol.CheckURL(ctx, "http://blocked.example.test/"); err == nil {
		t.Fatal("denied domain accepted")
	}
	if err := pol.CheckURL(ctx, "http://203.0.113.9/"); err == nil {
		t.Fatal("denied IP accepted")
	}
	if pol.AllowsResolvedTarget("example.test", netip.MustParseAddr("203.0.113.9")) {
		t.Fatal("denied resolved IP accepted")
	}
	if pol.AllowsHost("198.51.100.5") {
		t.Fatal("denied CIDR accepted")
	}
}

func TestEgressPolicyDenyParseFailureIsError(t *testing.T) {
	for _, tc := range []struct {
		domains, cidrs []string
	}{
		{[]string{"bad domain!"}, nil},
		{nil, []string{"not-a-cidr"}},
		{[]string{""}, nil},
	} {
		if _, err := NewEgressPolicyWithDeny("t", nil, nil, tc.domains, tc.cidrs, nil); err == nil {
			t.Fatalf("invalid deny rule %v/%v silently accepted", tc.domains, tc.cidrs)
		}
	}
}

func TestValidateExecRequestRejectsInvalidDenyRules(t *testing.T) {
	req := ExecRequest{Argv: []string{"true"}, DenyDomains: []string{"not a domain"}}
	if err := ValidateExecRequest(&req); err == nil {
		t.Fatal("invalid deny domain accepted")
	}
	req = ExecRequest{Argv: []string{"true"}, DenyCIDRs: []string{"999.1.1.1/99"}}
	if err := ValidateExecRequest(&req); err == nil {
		t.Fatal("invalid deny CIDR accepted")
	}
	req = ExecRequest{Argv: []string{"true"}, DenyDomains: []string{"*.Blocked.Example."}, DenyCIDRs: []string{"198.51.100.7"}}
	if err := ValidateExecRequest(&req); err != nil {
		t.Fatalf("valid deny rules refused: %v", err)
	}
	if len(req.DenyDomains) != 1 || req.DenyDomains[0] != "blocked.example." {
		t.Fatalf("deny domain not canonicalized: %#v", req.DenyDomains)
	}
}
