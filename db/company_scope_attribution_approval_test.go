package db

import (
	"fmt"
	"testing"
	"time"
)

func TestScopeDerivedAttributionRequiresOperatorApproval(t *testing.T) {
	d, err := Open(scratchDSN(t, "attr_approval"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })

	cs := d.Companies()
	as := d.Assets()
	suffix := time.Now().UnixNano()
	domain := fmt.Sprintf("attr-approval-%d.example", suffix)
	ip := "203.0.113.211"
	icp := fmt.Sprintf("ICP Approval %d", suffix)

	companyID, _, err := cs.UpsertCompany(fmt.Sprintf("Attribution Approval %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}

	// Agent-style writes are stored for review but must not affect ownership.
	added, invalid, _, errs := cs.AddScopeInputs(companyID, []ScopeInput{
		{Kind: "domain", Value: domain},
		{Kind: "ip", Value: ip},
		{Kind: "icp", Value: icp},
	}, "agent proposal", false)
	if err != nil || added != 3 || invalid != 0 || len(errs) != 0 {
		t.Fatalf("add unapproved scope: added=%d invalid=%d errs=%v err=%v", added, invalid, errs, err)
	}

	if got, err := cs.ResolveCompanyWithICP(domain, ip, icp); err != nil || got != nil {
		t.Fatalf("unapproved scope resolved company=%v err=%v, want nil", got, err)
	}

	rootID, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: domain})
	if err != nil {
		t.Fatal(err)
	}
	ipID, err := as.UpsertIP(UpsertIPReq{IP: ip, BoundDomains: []string{domain}})
	if err != nil {
		t.Fatal(err)
	}
	appID, err := as.UpsertApp(UpsertAppReq{Name: fmt.Sprintf("Attr Approval App %d", suffix), ICP: icp})
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.RecomputeAttribution(); err != nil {
		t.Fatal(err)
	}
	assertUnowned := func(name string, id int64) {
		t.Helper()
		var got *int64
		if err := d.QueryRow(`SELECT company_id FROM assets WHERE id=$1`, id).Scan(&got); err != nil {
			t.Fatalf("read %s company: %v", name, err)
		}
		if got != nil {
			t.Fatalf("%s attributed to %d by unapproved scope", name, *got)
		}
	}
	assertUnowned("domain", rootID)
	assertUnowned("ip", ipID)
	assertUnowned("icp app", appID)

	// The same rules become effective only after operator approval.
	added, invalid, _, errs = cs.AddScopeInputs(companyID, []ScopeInput{
		{Kind: "domain", Value: domain},
		{Kind: "ip", Value: ip},
		{Kind: "icp", Value: icp},
	}, "operator approval", true)
	if err != nil || added != 3 || invalid != 0 || len(errs) != 0 {
		t.Fatalf("approve scope: added=%d invalid=%d errs=%v err=%v", added, invalid, errs, err)
	}
	if err := cs.RecomputeAttribution(); err != nil {
		t.Fatal(err)
	}
	if got, err := cs.ResolveCompanyWithICP(domain, ip, icp); err != nil || got == nil || *got != companyID {
		t.Fatalf("approved scope resolved company=%v err=%v, want %d", got, err, companyID)
	}
	assertOwned := func(name string, id int64) {
		t.Helper()
		var got *int64
		if err := d.QueryRow(`SELECT company_id FROM assets WHERE id=$1`, id).Scan(&got); err != nil {
			t.Fatalf("read %s company: %v", name, err)
		}
		if got == nil || *got != companyID {
			t.Fatalf("%s company=%v, want %d after approval", name, got, companyID)
		}
	}
	assertOwned("domain", rootID)
	assertOwned("ip", ipID)
	assertOwned("icp app", appID)
}
