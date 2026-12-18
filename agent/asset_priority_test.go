package agent

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func TestCPEIdentityParsesModernAndLegacyFormats(t *testing.T) {
	vendor, product, version := cpeIdentity("cpe:2.3:a:apache:http_server:2.4.58:*:*:*:*:*:*:*")
	if vendor != "apache" || product != "http_server" || version != "2.4.58" {
		t.Fatalf("modern CPE = %q/%q/%q", vendor, product, version)
	}
	vendor, product, version = cpeIdentity("cpe:/a:apache:http_server:2.4.58")
	if vendor != "apache" || product != "http_server" || version != "2.4.58" {
		t.Fatalf("legacy CPE = %q/%q/%q", vendor, product, version)
	}
}

func TestPriorityRiskSignalRejectsGenericTokenMatches(t *testing.T) {
	now := time.Now().UTC()
	observed := observedAssetPriorityProducts(&db.Asset{
		Technologies: []string{"Facebook Pixel:2.9.444", "Windows Server"},
		WebServer:    "Microsoft-IIS/10.0",
		ServiceName:  "https",
	})
	for _, cpe := range []string{
		"cpe:2.3:a:google:android_pixel:*:*:*:*:*:*:*",
		"cpe:2.3:a:trueconf:server:*:*:*:*:*:*:*",
		"cpe:2.3:a:vendor:manager:*:*:*:*:*:*:*",
	} {
		signal := db.AssetPriorityRiskSignal{
			CVEID: "CVE-TEST-GENERIC", CVSS: 9.8, KEVAddedAt: "2026-01-01",
			CPEs: []string{cpe}, UpdatedAt: now,
		}
		if match, ok := evaluatePriorityRiskSignal(signal, observed); ok {
			t.Fatalf("generic or unrelated CPE %q matched as %+v", cpe, match)
		}
	}
	azureObserved := observedAssetPriorityProducts(&db.Asset{Technologies: []string{"Azure"}})
	for _, cpe := range []string{
		"cpe:2.3:a:microsoft:azure_api_management:*:*:*:*:*:*:*",
		"cpe:2.3:a:microsoft:azure_portal:*:*:*:*:*:*:*",
	} {
		signal := db.AssetPriorityRiskSignal{
			CVEID: "CVE-TEST-AZURE", CVSS: 9.8, KEVAddedAt: "2026-01-01",
			CPEs: []string{cpe}, UpdatedAt: now,
		}
		if match, ok := evaluatePriorityRiskSignal(signal, azureObserved); ok {
			t.Fatalf("generic Azure platform fingerprint matched specific product %q as %+v", cpe, match)
		}
	}
}

func TestPriorityRiskSignalMatchesProductFamilyAndExactVersion(t *testing.T) {
	now := time.Now().UTC()

	windowsObserved := observedAssetPriorityProducts(&db.Asset{Technologies: []string{"Windows Server"}})
	windowsSignal := db.AssetPriorityRiskSignal{
		CVEID: "CVE-TEST-WINDOWS", CVSS: 8.1, KEVAddedAt: "2026-01-01",
		CPEs: []string{"cpe:2.3:o:microsoft:windows:*:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}
	match, ok := evaluatePriorityRiskSignal(windowsSignal, windowsObserved)
	if !ok || match.Rating != 2 || match.ExactVersion || match.MatchType != "product_family" {
		t.Fatalf("Windows family match = %+v ok=%v", match, ok)
	}

	service := db.AssetServiceDetail{
		Product: "Apache HTTP Server", Version: "2.4.49",
		State: "open", LastSeen: now,
	}
	apacheSignal := db.AssetPriorityRiskSignal{
		CVEID: "CVE-TEST-APACHE", CVSS: 9.8, KEVAddedAt: "2026-01-01",
		CPEs: []string{"cpe:2.3:a:apache:http_server:2.4.49:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}
	match, ok = evaluatePriorityRiskSignal(apacheSignal, observedServicePriorityProducts(service))
	if !ok || match.Rating != 4 || !match.ExactVersion || match.MatchType != "exact_product_version" {
		t.Fatalf("Apache exact version match = %+v ok=%v", match, ok)
	}

	service.Version = "2.4.50"
	if match, ok := evaluatePriorityRiskSignal(apacheSignal, observedServicePriorityProducts(service)); ok {
		t.Fatalf("incompatible Apache version matched: %+v", match)
	}

	service.Product = "nginx"
	service.Version = ""
	nginxSignal := db.AssetPriorityRiskSignal{
		CVEID: "CVE-TEST-NGINX", CVSS: 7.5,
		CPEs: []string{"cpe:2.3:a:nginx:nginx:*:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}
	match, ok = evaluatePriorityRiskSignal(nginxSignal, observedServicePriorityProducts(service))
	if !ok || match.Rating != 3 || match.ExactVersion || match.MatchType != "exact_product" {
		t.Fatalf("nginx exact product match = %+v ok=%v", match, ok)
	}

	iisObserved := observedAssetPriorityProducts(&db.Asset{WebServer: "Microsoft-IIS/10.0"})
	iisSignal := db.AssetPriorityRiskSignal{
		CVEID: "CVE-TEST-IIS", CVSS: 9.8, KEVAddedAt: "2026-01-01",
		CPEs: []string{"cpe:2.3:a:microsoft:internet_information_services_iis:10.0:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}
	match, ok = evaluatePriorityRiskSignal(iisSignal, iisObserved)
	if !ok || match.Rating != 4 || !match.ExactVersion {
		t.Fatalf("IIS alias match = %+v ok=%v", match, ok)
	}
}

func TestScorePriorityEntryUsesConcreteRiskAndCurrentExposure(t *testing.T) {
	now := time.Now().UTC()
	asset := &db.Asset{
		ID: 1, Type: "service", ServiceType: "http",
		URL: "https://example.test", Domain: "example.test",
		Technologies: []string{"Craft CMS"},
	}
	signals := []db.AssetPriorityRiskSignal{{
		CVEID: "CVE-TEST-CRAFT", CVSS: 9.8, KEVAddedAt: "2026-01-01",
		CPEs: []string{"cpe:2.3:a:craft-cms:craft-cms:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}}
	candidate := scorePriorityEntry(asset, "https://example.test", nil, nil, signals, observedAssetPriorityProducts(asset))
	if candidate.PriorityScore != nil || candidate.PriorityBand != "insufficient_data" {
		t.Fatalf("without exposure candidate score=%v band=%s", candidate.PriorityScore, candidate.PriorityBand)
	}
	if priorityComponentRating(candidate.ScoreComponents, "weakness") != 3 || len(candidate.EvidenceRiskSignals) != 1 {
		t.Fatalf("risk component not populated: %+v", candidate.ScoreComponents["weakness"])
	}

	applyPriorityObservedExposure(&candidate, priorityObservedExposure{
		Rating: 3, Applicable: true, ObservedAt: now, Reason: "test exposure",
	})
	if candidate.PriorityScore == nil || math.Abs(*candidate.PriorityScore-60) > 0.001 || candidate.PriorityBand != "high" {
		t.Fatalf("risk+exposure score=%v band=%s, want 60/high", candidate.PriorityScore, candidate.PriorityBand)
	}

	candidate.EntryKind = "asset"
	candidate.EntryKey = "self"
	applyPriorityBusinessImpact(&candidate, map[string]db.AssetPriorityBusinessImpact{
		"1|asset|self": {Rating: 4, Rationale: "core customer portal", UpdatedAt: now, ActorName: "tester"},
	})
	if candidate.PriorityScore == nil || math.Abs(*candidate.PriorityScore-64) > 0.001 {
		t.Fatalf("risk+exposure+impact score=%v, want 64", candidate.PriorityScore)
	}
	setAssetPrioritySelectionReason(&candidate, priorityObservedExposure{Rating: 3, Applicable: true, ObservedAt: now})
	if !strings.Contains(candidate.SelectionReason, "Operator-rated business impact is 4/5.") {
		t.Fatalf("operator impact missing from reason: %q", candidate.SelectionReason)
	}
}

func TestScorePriorityEntryWithoutWeaknessStaysInsufficient(t *testing.T) {
	now := time.Now().UTC()
	asset := &db.Asset{ID: 2, Type: "subdomain", Domain: "plain.example.test"}
	candidate := scorePriorityEntry(asset, asset.Domain, nil, nil, nil, observedAssetPriorityProducts(asset))
	applyPriorityObservedExposure(&candidate, priorityObservedExposure{
		Rating: 3, Applicable: true, ObservedAt: now, Reason: "test exposure",
	})
	if candidate.PriorityScore != nil || candidate.PriorityBand != "insufficient_data" {
		t.Fatalf("exposure-only candidate score=%v band=%s, want nil/insufficient_data", candidate.PriorityScore, candidate.PriorityBand)
	}
}

func TestScorePriorityServiceEntryWithoutCPE(t *testing.T) {
	now := time.Now().UTC()
	asset := &db.Asset{ID: 3, IP: "10.0.0.10", Domain: "service.example.test"}
	service := db.AssetServiceDetail{
		AssetID: 3, IP: "10.0.0.10", Port: 443, Protocol: "tcp", State: "open",
		Product: "Apache HTTP Server", Version: "2.4.49", LastSeen: now,
	}
	signal := db.AssetPriorityRiskSignal{
		CVEID: "CVE-TEST-SERVICE", CVSS: 9.8, KEVAddedAt: "2026-01-01",
		CPEs: []string{"cpe:2.3:a:apache:http_server:2.4.49:*:*:*:*:*:*:*"}, UpdatedAt: now,
	}
	candidate := scorePriorityServiceEntry(asset, service, nil, []db.AssetPriorityRiskSignal{signal})
	if candidate.PriorityScore == nil || *candidate.PriorityScore < 70 || candidate.PriorityBand != "high" {
		t.Fatalf("service without CPE score=%v band=%s", candidate.PriorityScore, candidate.PriorityBand)
	}
	if len(candidate.EvidenceRiskSignals) != 1 || candidate.EvidenceRiskSignals[0]["version_match"] != true {
		t.Fatalf("service risk evidence=%+v", candidate.EvidenceRiskSignals)
	}

	service.Product = "server"
	service.Version = ""
	generic := scorePriorityServiceEntry(asset, service, nil, []db.AssetPriorityRiskSignal{signal})
	if generic.PriorityScore != nil || generic.PriorityBand != "insufficient_data" || len(generic.EvidenceRiskSignals) != 0 {
		t.Fatalf("generic service product produced score=%v band=%s evidence=%+v", generic.PriorityScore, generic.PriorityBand, generic.EvidenceRiskSignals)
	}
}

func TestAssetPriorityExposureUsesCurrentStructuredEvidence(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-45 * 24 * time.Hour)
	status := 200

	stale := assetPriorityExposure(
		db.AssetHTTPDetail{StatusCode: &status, ObservedAt: old}, true,
		[]db.AssetServiceDetail{{Port: 443, Protocol: "tcp", State: "open", LastSeen: old}},
	)
	if stale.Applicable {
		t.Fatalf("stale evidence should not be applicable: %+v", stale)
	}

	httpOnly := assetPriorityExposure(
		db.AssetHTTPDetail{StatusCode: &status, ObservedAt: now}, true,
		[]db.AssetServiceDetail{{Port: 443, Protocol: "tcp", State: "closed", LastSeen: now}},
	)
	if !httpOnly.Applicable || httpOnly.Rating != 2 {
		t.Fatalf("HTTP-only exposure=%+v, want rating 2", httpOnly)
	}

	withService := assetPriorityExposure(
		db.AssetHTTPDetail{StatusCode: &status, ObservedAt: now}, true,
		[]db.AssetServiceDetail{{Port: 443, Protocol: "tcp", State: "open", LastSeen: now}},
	)
	if !withService.Applicable || withService.Rating != 3 {
		t.Fatalf("HTTP+service exposure=%+v, want rating 3", withService)
	}
}
