package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestRecomputeGlobalAssetPrioritiesIsTaskIndependent(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	marker := fmt.Sprintf("global-priority-%d", time.Now().UnixNano())

	var companyID int64
	if err := d.QueryRow(`INSERT INTO companies(name,nkey) VALUES($1,$1) RETURNING id`, marker).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID) })

	var assetID int64
	domain := marker + ".example.test"
	if err := d.QueryRow(`INSERT INTO assets(type,domain,root_domain,company_id) VALUES('subdomain',$1,$1,$2) RETURNING id`,
		domain, companyID).Scan(&assetID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM assets WHERE id=$1`, assetID) })

	result, err := RecomputeGlobalAssetPriorities(context.Background(), d.Assets(), &companyID, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.AssetCount != 1 || result.EntryCount < 1 {
		t.Fatalf("refresh result=%+v, want one asset and at least one entry", result)
	}

	entries, total, err := d.Assets().ListGlobalAssetPriorityExplanations(&companyID, false, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total < 1 || len(entries) < 1 {
		t.Fatalf("persisted global entries total=%d len=%d, want at least one", total, len(entries))
	}
	var stored *json.RawMessage
	for i := range entries {
		if entries[i].AssetID == assetID {
			stored = &entries[i].Reasons
			break
		}
	}
	if stored == nil {
		t.Fatalf("refreshed score for asset %d was not persisted", assetID)
	}
	var reasons []map[string]any
	if err := json.Unmarshal(*stored, &reasons); err != nil {
		t.Fatal(err)
	}
	if len(reasons) == 0 {
		t.Fatal("global score has no selection reason")
	}
	if _, ok := reasons[0]["recommended_actions"]; ok {
		t.Fatalf("task-specific recommended_actions leaked into global score: %s", string(*stored))
	}

	single, err := RecomputeGlobalAssetPriorityByID(context.Background(), d.Assets(), assetID)
	if err != nil {
		t.Fatal(err)
	}
	if single.AssetCount != 1 || single.EntryCount < 1 {
		t.Fatalf("single-asset refresh result=%+v, want one asset and at least one entry", single)
	}
	if _, err := RecomputeGlobalAssetPriorityByID(context.Background(), d.Assets(), 999999999999); !errors.Is(err, ErrAssetPriorityNotFound) {
		t.Fatalf("missing asset error=%v, want ErrAssetPriorityNotFound", err)
	}
}
