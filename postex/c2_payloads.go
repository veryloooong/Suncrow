package postex

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/LCUstiEcho/suncrow/db"
)

// MaxC2PayloadBytes matches the artifact upload ceiling so a generated payload
// can always be staged and delivered through an existing Access session.
const MaxC2PayloadBytes int64 = MaxArtifactBytes

// C2PayloadStore keeps generated implant binaries in content-addressed files
// outside PostgreSQL. Metadata rows remain in c2_payloads; deletion soft-deletes
// the row first and unlinks the blob only when no live row references it.
type C2PayloadStore struct {
	DB  *db.DB
	Dir string

	mu sync.Mutex
}

func NewC2PayloadStore(store *db.DB, dir string) *C2PayloadStore {
	return &C2PayloadStore{DB: store, Dir: dir}
}

func (s *C2PayloadStore) blobPath(hash string) (string, error) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if len(hash) != 64 {
		return "", errors.New("invalid payload hash")
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", errors.New("invalid payload hash")
	}
	return filepath.Join(s.Dir, "blobs", hash[:2], hash+".bin"), nil
}

func (s *C2PayloadStore) Put(ctx context.Context, in db.C2PayloadInput, data []byte) (*db.C2Payload, error) {
	if s == nil || s.DB == nil || strings.TrimSpace(s.Dir) == "" {
		return nil, errors.New("C2 payload store is not configured")
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: payload is empty", db.ErrC2PayloadInvalid)
	}
	if int64(len(data)) > MaxC2PayloadBytes {
		return nil, fmt.Errorf("%w: payload exceeds %d bytes", db.ErrC2PayloadInvalid, MaxC2PayloadBytes)
	}
	if in.Source == "" {
		in.Source = "human"
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	in.SHA256 = hash
	in.SizeBytes = int64(len(data))
	in.StorageURI = "local:" + hash

	s.mu.Lock()
	defer s.mu.Unlock()

	stage := filepath.Join(s.Dir, ".staging")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(stage, "payload-")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	target, err := s.blobPath(hash)
	if err != nil {
		return nil, err
	}
	createdBlob := false
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return nil, err
	}
	// Link instead of rename so concurrent writers of identical bytes cannot
	// both claim ownership of the same blob and later remove a live reference.
	if err := os.Link(tmpName, target); err == nil {
		createdBlob = true
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	} else if info, statErr := os.Stat(target); statErr != nil || info.Size() != int64(len(data)) {
		if statErr != nil {
			return nil, statErr
		}
		return nil, errors.New("existing C2 payload blob has an unexpected size")
	}

	payload, err := s.DB.InsertC2Payload(ctx, in)
	if err != nil {
		if createdBlob {
			refs, refErr := s.DB.CountLiveC2PayloadBlobRefs(context.WithoutCancel(ctx), in.StorageURI, 0)
			if refErr == nil && refs == 0 {
				_ = os.Remove(target)
			}
		}
		return nil, err
	}
	return payload, nil
}

func (s *C2PayloadStore) Open(_ context.Context, p *db.C2Payload) (io.ReadCloser, error) {
	if s == nil || p == nil || p.DeletedAt != nil {
		return nil, db.ErrC2PayloadNotFound
	}
	hash := strings.TrimPrefix(strings.TrimSpace(p.StorageURI), "local:")
	if hash != p.SHA256 {
		return nil, db.ErrC2PayloadNotFound
	}
	path, err := s.blobPath(hash)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

// Delete soft-deletes the metadata row, then removes the blob if it is no
// longer referenced. An interrupted unlink leaves only an orphan blob.
func (s *C2PayloadStore) Delete(ctx context.Context, p *db.C2Payload, actor string) error {
	if s == nil || s.DB == nil || p == nil {
		return db.ErrC2PayloadNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.DB.SoftDeleteC2Payload(ctx, p.ID, actor); err != nil {
		return err
	}
	refs, err := s.DB.CountLiveC2PayloadBlobRefs(ctx, p.StorageURI, p.ID)
	if err != nil {
		return err
	}
	if refs > 0 {
		return nil
	}
	hash := strings.TrimPrefix(strings.TrimSpace(p.StorageURI), "local:")
	path, err := s.blobPath(hash)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
