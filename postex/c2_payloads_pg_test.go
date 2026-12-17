package postex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func insertC2TestProvider(t *testing.T, d *db.DB, companyID int64, name string) int64 {
	t.Helper()
	var providerID int64
	if err := d.QueryRow(`
INSERT INTO c2_providers(name, company_id, endpoint)
VALUES ($1,$2,'grpc+tls://127.0.0.1:31337')
RETURNING id`, name, companyID).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	return providerID
}

func TestC2PayloadStoreContentAddressedRefCounting(t *testing.T) {
	d := openPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("C2 Payload Store %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupPostexArtifactCompany(t, d, companyID)
	providerID := insertC2TestProvider(t, d, companyID, fmt.Sprintf("c2-payload-%d", suffix))

	store := NewC2PayloadStore(d, t.TempDir())
	data := []byte("same generated implant bytes")
	input := func(name string) db.C2PayloadInput {
		return db.C2PayloadInput{
			CompanyID:             companyID,
			ProviderID:            providerID,
			Name:                  name,
			ImplantBuildID:        "build-" + name,
			Filename:              name + ".bin",
			Format:                "executable",
			OS:                    "linux",
			Arch:                  "amd64",
			IsBeacon:              true,
			BeaconIntervalSeconds: 60,
			BeaconJitterPercent:   10,
			C2URL:                 "https://c2.example.test:443",
			Source:                "ai",
		}
	}

	first, err := store.Put(ctx, input("first"), data)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Put(ctx, input("second"), data)
	if err != nil {
		t.Fatal(err)
	}
	if first.SHA256 != second.SHA256 || first.StorageURI != second.StorageURI || !strings.HasPrefix(first.StorageURI, "local:") {
		t.Fatalf("shared payload metadata = %+v / %+v", first, second)
	}
	blobPath, err := store.blobPath(first.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("payload blob missing: %v", err)
	}
	reader, err := store.Open(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(data) {
		t.Fatalf("Open() bytes = %q", string(gotBytes))
	}

	if err := store.Delete(ctx, first, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetC2Payload(ctx, first.ID); !errors.Is(err, db.ErrC2PayloadNotFound) {
		t.Fatalf("soft-deleted payload Get = %v, want ErrC2PayloadNotFound", err)
	}
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("blob removed while shared by a live row: %v", err)
	}
	if err := store.Delete(ctx, second, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(blobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blob still exists after last reference deleted: %v", err)
	}
}

func TestC2PayloadStoreConcurrentSameHash(t *testing.T) {
	d := openPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("C2 Payload Race %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupPostexArtifactCompany(t, d, companyID)
	providerID := insertC2TestProvider(t, d, companyID, fmt.Sprintf("c2-race-%d", suffix))
	store := NewC2PayloadStore(d, t.TempDir())
	data := []byte("concurrent payload bytes")

	const count = 8
	payloads := make([]*db.C2Payload, count)
	errs := make([]error, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			payloads[i], errs[i] = store.Put(ctx, db.C2PayloadInput{
				CompanyID:      companyID,
				ProviderID:     providerID,
				Name:           fmt.Sprintf("race-%d", i),
				ImplantBuildID: fmt.Sprintf("build-%d", i),
				Filename:       fmt.Sprintf("race-%d.bin", i),
				Format:         "executable",
				OS:             "linux",
				Arch:           "amd64",
				IsBeacon:       true,
				C2URL:          "https://c2.example.test:443",
				Source:         "ai",
			}, data)
		}(i)
	}
	wg.Wait()
	for i := 0; i < count; i++ {
		if errs[i] != nil {
			t.Fatalf("Put(%d) error: %v", i, errs[i])
		}
	}
	hash := payloads[0].SHA256
	for i := 1; i < count; i++ {
		if payloads[i].SHA256 != hash || payloads[i].StorageURI != payloads[0].StorageURI {
			t.Fatalf("payload %d hash/uri = %s %s, want shared %s", i, payloads[i].SHA256, payloads[i].StorageURI, hash)
		}
	}
	blobPath, err := store.blobPath(hash)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		if err := store.Delete(ctx, payloads[i], "tester"); err != nil {
			t.Fatalf("Delete(%d): %v", i, err)
		}
		if i+1 < count {
			if _, err := os.Stat(blobPath); err != nil {
				t.Fatalf("blob removed after deleting %d/%d refs: %v", i+1, count, err)
			}
		}
	}
	if _, err := os.Stat(blobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blob still exists after last concurrent ref deleted: %v", err)
	}
}
