package db

import (
	"fmt"
	"testing"
	"time"
)

func priorityTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestGlobalAssetPriorityQueriesAreCompanyScoped(t *testing.T) {
	d := priorityTestDB(t)
	store := d.Assets()
	marker := fmt.Sprintf("asset-priority-global-%d", time.Now().UnixNano())

	createCompany := func(suffix string) int64 {
		t.Helper()
		var id int64
		if err := d.QueryRow(`INSERT INTO companies(name,nkey) VALUES($1,$1) RETURNING id`, marker+"-"+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, id) })
		return id
	}
	createAsset := func(suffix string, companyID *int64) int64 {
		t.Helper()
		var id int64
		domain := marker + "-" + suffix + ".example.test"
		if err := d.QueryRow(`INSERT INTO assets(type,domain,root_domain,company_id) VALUES('subdomain',$1,$1,$2) RETURNING id`,
			domain, companyID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, id) })
		return id
	}

	companyA := createCompany("a")
	companyB := createCompany("b")
	assetA := createAsset("a", &companyA)
	assetB := createAsset("b", &companyB)
	assetUnassigned := createAsset("u", nil)

	upsert := func(assetID int64, score float64) int64 {
		t.Helper()
		now := time.Now().UTC()
		scoreID, err := store.UpsertAssetEntryScore(AssetEntryScoreInput{
			AssetID: assetID, EntryKind: "asset", EntryKey: "self",
			PriorityScore: &score, PriorityBand: "normal", Confidence: &score,
			ProfileCompleteness: &score, ProfileStatus: "incomplete", ScoreStatus: "current",
			Components: map[string]any{"weakness": map[string]any{"rating": 3}},
			Reasons: []map[string]any{{
				"selection_reason": "global entry priority test",
			}},
			MissingData: []string{}, ModelVersion: "test-priority",
			ProfileModelVersion: "test-profile", EvidenceUpdatedAt: &now,
		})
		if err != nil {
			t.Fatal(err)
		}
		return scoreID
	}
	scoreA := upsert(assetA, 100)
	scoreB := upsert(assetB, 100)
	scoreUnassigned := upsert(assetUnassigned, 100)
	if _, err := d.Exec(`UPDATE asset_entry_scores SET scored_at=now()+interval '1 day' WHERE score_id=ANY($1::bigint[])`,
		[]int64{scoreA, scoreB, scoreUnassigned}); err != nil {
		t.Fatal(err)
	}

	containsAsset := func(items []CoverageAsset, assetID int64) bool {
		for _, item := range items {
			if item.ID == assetID {
				return true
			}
		}
		return false
	}

	inventory, total, err := store.ListGlobalAssetPriorityInventory(&companyA, false, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(inventory) != 1 || inventory[0].ID != assetA {
		t.Fatalf("company A inventory total=%d items=%+v, want only asset %d", total, inventory, assetA)
	}
	unassignedInventory, _, err := store.ListGlobalAssetPriorityInventory(nil, true, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !containsAsset(unassignedInventory, assetUnassigned) ||
		containsAsset(unassignedInventory, assetA) || containsAsset(unassignedInventory, assetB) {
		t.Fatalf("unassigned inventory leaked or omitted test assets: %+v", unassignedInventory)
	}

	companyEntries, companyTotal, err := store.ListGlobalAssetPriorityExplanations(&companyA, false, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if companyTotal != 1 || len(companyEntries) != 1 || companyEntries[0].ScoreID != scoreA {
		t.Fatalf("company A entries total=%d items=%+v, want score %d", companyTotal, companyEntries, scoreA)
	}
	if companyEntries[0].AssetID != assetA {
		t.Fatalf("company A entry asset=%d, want %d", companyEntries[0].AssetID, assetA)
	}

	impact, err := store.SetGlobalAssetPriorityBusinessImpact(scoreA, 5, "customer-facing admin console", nil, "priority-test")
	if err != nil {
		t.Fatal(err)
	}
	if impact.Rating != 5 || impact.Rationale != "customer-facing admin console" {
		t.Fatalf("unexpected impact: %+v", impact)
	}
	gotImpact, err := store.GetGlobalAssetPriorityBusinessImpact(scoreA)
	if err != nil {
		t.Fatal(err)
	}
	if gotImpact == nil || gotImpact.Rating != 5 {
		t.Fatalf("global impact=%+v, want rating 5", gotImpact)
	}
	if _, err := store.SetGlobalAssetPriorityBusinessImpact(scoreA, 4, "lower after review", nil, "priority-test"); err != nil {
		t.Fatal(err)
	}
	impactHistory, err := store.ListGlobalAssetPriorityBusinessImpactHistory(scoreA, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(impactHistory) != 2 || impactHistory[0].Rating != 4 || impactHistory[1].Rating != 5 {
		t.Fatalf("impact history=%+v, want newest first [4,5]", impactHistory)
	}
	var scoreStatus string
	if err := d.QueryRow(`SELECT score_status FROM asset_entry_scores WHERE score_id=$1`, scoreA).Scan(&scoreStatus); err != nil {
		t.Fatal(err)
	}
	if scoreStatus != "stale" {
		t.Fatalf("score status after impact update=%q, want stale", scoreStatus)
	}
	scoreHistory, err := store.ListGlobalAssetPriorityHistory(scoreA, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(scoreHistory) != 1 {
		t.Fatalf("score history length=%d, want one initial snapshot", len(scoreHistory))
	}
	if rescored := upsert(assetA, 92); rescored != scoreA {
		t.Fatalf("rescored id=%d, want %d", rescored, scoreA)
	}
	scoreHistory, err = store.ListGlobalAssetPriorityHistory(scoreA, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(scoreHistory) != 2 {
		t.Fatalf("score history length=%d, want two snapshots after recompute", len(scoreHistory))
	}
	if _, err := d.Exec(`UPDATE asset_entry_scores SET scored_at=now()+interval '2 days' WHERE score_id=ANY($1::bigint[])`,
		[]int64{scoreA, scoreB, scoreUnassigned}); err != nil {
		t.Fatal(err)
	}

	allEntries, _, err := store.ListGlobalAssetPriorityExplanations(nil, false, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, entry := range allEntries {
		seen[entry.ScoreID] = true
	}
	for _, scoreID := range []int64{scoreA, scoreB, scoreUnassigned} {
		if !seen[scoreID] {
			t.Errorf("all-company entries omitted score %d", scoreID)
		}
	}

	singleEntries, err := store.ListGlobalAssetPriorityExplanationsForAsset(assetB)
	if err != nil {
		t.Fatal(err)
	}
	if len(singleEntries) != 1 || singleEntries[0].ScoreID != scoreB {
		t.Fatalf("asset-specific entries=%+v, want score %d", singleEntries, scoreB)
	}
	inventoryAsset, err := store.GetGlobalAssetPriorityInventoryAsset(assetB)
	if err != nil {
		t.Fatal(err)
	}
	if inventoryAsset == nil || inventoryAsset.ID != assetB {
		t.Fatalf("inventory asset=%+v, want asset %d", inventoryAsset, assetB)
	}
	missingInventory, err := store.GetGlobalAssetPriorityInventoryAsset(999999999999)
	if err != nil {
		t.Fatal(err)
	}
	if missingInventory != nil {
		t.Fatalf("missing inventory asset=%+v, want nil", missingInventory)
	}

	loaded := []*Asset{{ID: assetA}, {ID: assetB}, {ID: assetUnassigned}}
	if err := store.AttachAssetPriorities(loaded); err != nil {
		t.Fatal(err)
	}
	for _, asset := range loaded {
		if asset.Priority == nil || asset.Priority.PriorityScore == nil || asset.Priority.EntryCount != 1 {
			t.Fatalf("asset %d priority summary=%+v, want one scored entry", asset.ID, asset.Priority)
		}
	}
	if got := *loaded[0].Priority.PriorityScore; got != 92 {
		t.Fatalf("asset A summary score=%v, want 92", got)
	}
}
