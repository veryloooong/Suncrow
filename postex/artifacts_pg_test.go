package postex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

func insertPostexTestSession(t *testing.T, d *db.DB, companyID int64, sessionKind, externalID string) int64 {
	t.Helper()
	var providerID int64
	if err := d.QueryRow(`
INSERT INTO c2_providers(name, company_id, endpoint)
VALUES ($1,$2,'grpc+tls://127.0.0.1:31337')
RETURNING id`, "test-"+externalID, companyID).Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	var sessionID int64
	if err := d.QueryRow(`
INSERT INTO postex_sessions
    (kind, session_kind, company_id, c2_provider_id, external_id, status,
     target_host, target_host_source)
VALUES ('c2',$1,$2,$3,$4,'active',$5,'hostname')
RETURNING id`, sessionKind, companyID, providerID, externalID, externalID+".example.test").Scan(&sessionID); err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func cleanupPostexArtifactCompany(t *testing.T, d *db.DB, companyID int64) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM postex_artifacts WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM postex_sessions WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM c2_providers WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM company_scope WHERE company_id=$1`, companyID)
		_, _ = d.Exec(`DELETE FROM companies WHERE id=$1`, companyID)
	})
}

// A content-addressed blob shared by two live artifact rows must survive the
// removal of the first row. Rows are marked deleted before the blob is
// unlinked, so a failure can only leave an orphan, never a live dangling row.
func TestArtifactRemoveKeepsSharedBlobUntilLastReference(t *testing.T) {
	d := openPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Artifact GC %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupPostexArtifactCompany(t, d, companyID)
	sessionID := insertPostexTestSession(t, d, companyID, "beacon", fmt.Sprintf("gc-%d", suffix))

	dir := t.TempDir()
	store := NewArtifactStore(d, dir)
	hash := strings.Repeat("ab", 32)
	path, err := store.blobPath(hash)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("shared evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Hour)
	uri := "local:" + hash
	first, err := d.InsertPostexArtifact(ctx, db.PostexArtifactInput{
		CompanyID: companyID, SessionID: sessionID, Kind: "download",
		Filename: "a.bin", ContentType: "application/octet-stream",
		SizeBytes: 15, SHA256: hash, StorageURI: uri, ExpiresAt: &expired,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.InsertPostexArtifact(ctx, db.PostexArtifactInput{
		CompanyID: companyID, SessionID: sessionID, Kind: "download",
		Filename: "b.bin", ContentType: "application/octet-stream",
		SizeBytes: 15, SHA256: hash, StorageURI: uri, ExpiresAt: &expired,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Remove(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("shared blob removed with a live reference: %v", err)
	}
	var live int
	if err := d.QueryRow(`SELECT count(*) FROM postex_artifacts WHERE company_id=$1 AND deleted_at IS NULL`, companyID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Fatalf("live artifact rows = %d, want 1", live)
	}

	if err := store.Remove(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blob still exists after last reference removed: %v", err)
	}
	for _, artifact := range []*db.PostexArtifact{first, second} {
		row, err := d.GetPostexArtifact(ctx, artifact.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.DeletedAt == nil {
			t.Fatalf("artifact %d row was physically removed; audit row must stay", artifact.ID)
		}
	}
}

// Executed actions keep evidence rows of their own even when their output is
// byte-identical. The blob is still deduplicated by hash.
func TestArtifactPutEvidenceKeepsRowsDistinct(t *testing.T) {
	d := openPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("Artifact Evidence %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupPostexArtifactCompany(t, d, companyID)
	sessionID := insertPostexTestSession(t, d, companyID, "beacon", fmt.Sprintf("evidence-%d", suffix))

	store := NewArtifactStore(d, t.TempDir())
	first, err := store.PutEvidence(ctx, companyID, sessionID, "download", "a.txt", "text/plain", strings.NewReader("same"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.PutEvidence(ctx, companyID, sessionID, "download", "b.txt", "text/plain", strings.NewReader("same"))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatalf("evidence artifact ids are both %d; want distinct rows", first.ID)
	}
	if first.StorageURI != second.StorageURI {
		t.Fatalf("storage URIs differ: %q != %q; want a shared blob", first.StorageURI, second.StorageURI)
	}
}

type recordingC2Adapter struct {
	cancels int
}

func (f *recordingC2Adapter) Test(context.Context, C2Target) (C2Health, error) {
	return C2Health{}, nil
}

func (f *recordingC2Adapter) Sync(context.Context, C2Target) ([]db.C2SessionSnapshot, error) {
	return nil, nil
}

func (f *recordingC2Adapter) SyncListeners(context.Context, C2Target) ([]db.C2ListenerSnapshot, error) {
	return nil, nil
}

func (f *recordingC2Adapter) StartListener(context.Context, C2Target, C2ListenerSpec) (db.C2ListenerSnapshot, error) {
	return db.C2ListenerSnapshot{}, nil
}

func (f *recordingC2Adapter) StopListener(context.Context, C2Target, string) error {
	return nil
}

func (f *recordingC2Adapter) GeneratePayload(context.Context, C2Target, C2PayloadSpec) (C2GeneratedPayload, error) {
	return C2GeneratedPayload{}, nil
}

func (f *recordingC2Adapter) DeletePayloadBuild(context.Context, C2Target, string) error {
	return nil
}

func (f *recordingC2Adapter) Run(context.Context, C2Target, string, string, string, TaskSpec) (C2RunOutcome, error) {
	return C2RunOutcome{}, nil
}

func (f *recordingC2Adapter) Poll(context.Context, C2Target, string, string, string, string) (C2RunOutcome, error) {
	return C2RunOutcome{}, nil
}

func (f *recordingC2Adapter) Cancel(context.Context, C2Target, string, string, string) error {
	f.cancels++
	return nil
}

// Interactive sessions have no provider task queue, so a dispatched action
// cannot be cancelled remotely. It must be refused before the adapter is
// touched instead of being sent CancelBeaconTask.
func TestCancelC2TaskRejectsInteractiveSession(t *testing.T) {
	d := openPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	companyID, _, err := d.Companies().UpsertCompany(fmt.Sprintf("C2 Cancel %d", suffix), "")
	if err != nil {
		t.Fatal(err)
	}
	cleanupPostexArtifactCompany(t, d, companyID)
	sessionID := insertPostexTestSession(t, d, companyID, "interactive", fmt.Sprintf("int-%d", suffix))

	adapter := &recordingC2Adapter{}
	svc := NewService(d, nil)
	svc.C2 = adapter
	err = svc.CancelC2Task(ctx, &db.PostexAction{SessionID: sessionID, ExternalTaskID: "task-1"})
	if !errors.Is(err, ErrCancelUnsupported) {
		t.Fatalf("CancelC2Task error = %v, want ErrCancelUnsupported", err)
	}
	if adapter.cancels != 0 {
		t.Fatalf("adapter cancel calls = %d, want 0", adapter.cancels)
	}
}
