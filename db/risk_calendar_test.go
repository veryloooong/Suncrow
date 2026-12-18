package db

import (
	"context"
	"fmt"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCleanRiskTextKeepsValidUTF8(t *testing.T) {
	got := cleanRiskText("CVE\xc5\xe2文本")
	if !utf8.ValidString(got) {
		t.Fatalf("cleanRiskText returned invalid UTF-8: %q", got)
	}
}

func TestRiskCalendarAggregatesMonthAndFiltersCompany(t *testing.T) {
	d, err := Open(scratchDSN(t, "risk_calendar"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	ctx := context.Background()
	store := d.RiskCalendar()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("risk-cal-%d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Companies().DeleteCompany(companyID) //nolint:errcheck

	otherID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("risk-cal-other-%d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Companies().DeleteCompany(otherID) //nolint:errcheck

	assetID := seedTreeAsset(t, d, "service", map[string]any{
		"company_id":   companyID,
		"domain":       "risk-calendar.example",
		"root_domain":  "risk-calendar.example",
		"url":          "https://risk-calendar.example",
		"port":         443,
		"service_type": "http",
	})
	defer d.Exec(`DELETE FROM assets WHERE id = $1`, assetID) //nolint:errcheck

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	due := day.AddDate(0, 0, 9)
	cveID := fmt.Sprintf("CVE-TEST-%d", suffix)
	if err := store.UpsertRiskCVE(ctx, RiskCVEWrite{
		CVEID:       cveID,
		Title:       "Risk calendar test",
		Vendor:      "Suncrow",
		Product:     "Calendar",
		Severity:    "high",
		CVSS:        8.1,
		DisclosedAt: day.Format("2006-01-02"),
		KEVAddedAt:  day.Format("2006-01-02"),
		KEVDueAt:    due.Format("2006-01-02"),
		CPEs:        []string{"cpe:2.3:a:suncrow:calendar:*:*:*:*:*:*:*:*"},
		Source:      "test",
	}); err != nil {
		t.Fatal(err)
	}
	defer d.Exec(`DELETE FROM risk_intel_cves WHERE cve_id = $1`, cveID) //nolint:errcheck
	if err := store.SetRiskCVEAssets(ctx, cveID, []int64{assetID}, []int64{companyID}); err != nil {
		t.Fatal(err)
	}
	fingerprints, err := store.RiskIntelRecentForMatch(ctx, day.AddDate(0, 0, -30), 100)
	if err != nil {
		t.Fatal(err)
	}
	foundFingerprint := false
	for _, f := range fingerprints {
		if f.CVEID == cveID {
			foundFingerprint = f.Vendor == "Suncrow" && f.Product == "Calendar" && len(f.CPEs) == 1
		}
	}
	if !foundFingerprint {
		t.Fatalf("recent match fingerprints did not include %s: %+v", cveID, fingerprints)
	}

	task, err := d.CreateTask("risk calendar findings", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteTask(task.ID) //nolint:errcheck
	if _, err := d.AddFinding(task.ID, 0, "sqli", "Risk calendar finding", "high", "", "", "test", []int64{assetID}); err != nil {
		t.Fatal(err)
	}
	defer d.DeleteFindingsByTask(task.ID) //nolint:errcheck

	resp, err := store.Calendar(ctx, companyID, day, day)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Totals.Intel != 1 || resp.Totals.KEV != 1 || resp.Totals.Affected != 1 || resp.Totals.Findings != 1 {
		t.Fatalf("totals = %+v, want one intel/KEV/affected/finding", resp.Totals)
	}
	if resp.Distribution["high"] != 1 {
		t.Fatalf("distribution = %v, want one high", resp.Distribution)
	}
	if len(resp.Events) != 1 || resp.Events[0].AffectedAssets != 1 || len(resp.Events[0].Assets) != 1 {
		t.Fatalf("events = %+v", resp.Events)
	}
	if len(resp.Findings) != 1 || len(resp.Findings[0].Assets) != 1 {
		t.Fatalf("findings = %+v", resp.Findings)
	}
	if len(resp.Upcoming) != 1 || resp.Upcoming[0].Date != due.Format("2006-01-02") || resp.Upcoming[0].KEV != 1 {
		t.Fatalf("upcoming = %+v", resp.Upcoming)
	}

	// All-companies mode must keep a stable argument list (company_id = 0).
	all, err := store.Calendar(ctx, 0, day, day)
	if err != nil {
		t.Fatal(err)
	}
	if all.Totals.Intel != 1 || all.Totals.Findings != 1 {
		t.Fatalf("all-company totals = %+v", all.Totals)
	}

	// Unmatched company sees the finding? It must not: both the intel match and
	// the finding's asset are attributed to the first company.
	other, err := store.Calendar(ctx, otherID, day, day)
	if err != nil {
		t.Fatal(err)
	}
	if other.Totals.Intel != 0 || other.Totals.Findings != 0 {
		t.Fatalf("other-company totals = %+v, want zero", other.Totals)
	}
}
