package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// PG test: needs SUNCROW_PG_DSN; skipped without a database.
func TestAssetIngestHooksOutboxPG(t *testing.T) {
	d, err := Open(scratchDSN(t, "asset_ingest_hooks"))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = d.Close() })

	seed := time.Now().UnixNano()
	root := fmt.Sprintf("ingest-hook-%d.example", seed)
	host := "app." + root
	ip := "203.0.113.97"

	store := d.AssetIngestHooks()
	hook, err := store.CreateHook(
		fmt.Sprintf("test-hook-%d", seed),
		"https://collector.example.test/ingest",
		"test-secret",
		map[string]string{"X-Test": "1"},
		[]string{"subdomain"},
		nil,
		5000,
		3,
		true,
		"test",
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.DeleteHook(hook.ID)
		_, _ = d.Exec(`DELETE FROM assets WHERE root_domain=$1 OR domain=$1 OR ip=$2`, root, ip)
	})

	if !hook.HasSecret || !hook.HasHeaders {
		t.Fatalf("expected secret/header presence flags, got %+v", hook)
	}

	as := d.Assets()
	if _, err := as.UpsertRootDomain(UpsertRootDomainReq{Domain: root}); err != nil {
		t.Fatal(err)
	}
	if _, err := as.UpsertSubdomain(UpsertSubdomainReq{
		Domain: host, RecordType: "A", RecordValue: []string{ip},
	}); err != nil {
		t.Fatal(err)
	}

	events, deliveries, err := store.Fanout(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	if events < 2 || deliveries < 1 {
		t.Fatalf("fanout events=%d deliveries=%d, want subdomain event and delivery", events, deliveries)
	}

	claimed, err := store.ClaimDue(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	var found *ClaimedAssetIngestDelivery
	for i := range claimed {
		if claimed[i].HookID == hook.ID && claimed[i].AssetType == "subdomain" {
			found = &claimed[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("subdomain delivery was not claimed: %+v", claimed)
	}
	if found.Secret != "test-secret" || found.Headers["X-Test"] != "1" {
		t.Fatalf("dispatch config was not decrypted: %+v", found)
	}
	if err := store.FinishDelivery(context.Background(), found.ID, true, 204, "", found.MaxAttempts); err != nil {
		t.Fatal(err)
	}

	items, err := store.ListDeliveries(hook.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || items[0].State != "delivered" || items[0].AssetType != "subdomain" {
		t.Fatalf("delivery history = %+v", items)
	}

	disabled := false
	if _, err := store.UpdateHook(hook.ID, AssetIngestHookUpdate{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetHook(hook.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled {
		t.Fatalf("hook was not disabled: %+v", updated)
	}
}
