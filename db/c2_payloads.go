package db

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrC2PayloadInvalid  = errors.New("invalid C2 payload")
	ErrC2PayloadNotFound = errors.New("C2 payload not found")
	ErrC2PayloadConflict = errors.New("C2 payload already exists")
)

// C2Payload is the metadata row for one generated implant binary. The binary
// itself lives in the C2 payload blob store; StorageURI is never exposed over
// the API.
type C2Payload struct {
	ID                    int64          `json:"id"`
	CompanyID             int64          `json:"company_id"`
	CompanyName           string         `json:"company_name,omitempty"`
	ProviderID            int64          `json:"provider_id"`
	ProviderName          string         `json:"provider_name,omitempty"`
	ListenerID            *int64         `json:"listener_id,omitempty"`
	ListenerLabel         string         `json:"listener_label,omitempty"`
	Name                  string         `json:"name"`
	ImplantBuildID        string         `json:"implant_build_id"`
	Filename              string         `json:"filename"`
	Format                string         `json:"format"`
	OS                    string         `json:"os"`
	Arch                  string         `json:"arch"`
	IsBeacon              bool           `json:"is_beacon"`
	BeaconIntervalSeconds int            `json:"beacon_interval_seconds"`
	BeaconJitterPercent   int            `json:"beacon_jitter_percent"`
	C2URL                 string         `json:"c2_url"`
	SizeBytes             int64          `json:"size_bytes"`
	SHA256                string         `json:"sha256"`
	StorageURI            string         `json:"-"`
	Config                map[string]any `json:"config,omitempty"`
	CreatedBy             string         `json:"created_by"`
	CreatedByUserID       *int64         `json:"created_by_user_id,omitempty"`
	Source                string         `json:"source"`
	TaskID                *int64         `json:"task_id,omitempty"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
	DeletedAt             *time.Time     `json:"deleted_at,omitempty"`
	DeletedBy             string         `json:"deleted_by,omitempty"`
}

type C2PayloadInput struct {
	CompanyID             int64
	ProviderID            int64
	ListenerID            *int64
	Name                  string
	ImplantBuildID        string
	Filename              string
	Format                string
	OS                    string
	Arch                  string
	IsBeacon              bool
	BeaconIntervalSeconds int
	BeaconJitterPercent   int
	C2URL                 string
	SizeBytes             int64
	SHA256                string
	StorageURI            string
	Config                map[string]any
	CreatedBy             string
	CreatedByUserID       *int64
	Source                string
	TaskID                *int64
}

type C2PayloadFilter struct {
	ID             int64
	CompanyID      int64
	ProviderID     int64
	ListenerID     int64
	IncludeDeleted bool
	Limit          int
}

func (in C2PayloadInput) validate() error {
	if in.CompanyID <= 0 || in.ProviderID <= 0 {
		return fmt.Errorf("%w: company and provider are required", ErrC2PayloadInvalid)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 128 {
		return fmt.Errorf("%w: name is required and must be <= 128 bytes", ErrC2PayloadInvalid)
	}
	if strings.ContainsFunc(in.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return fmt.Errorf("%w: name contains control characters", ErrC2PayloadInvalid)
	}
	if strings.TrimSpace(in.Filename) == "" || strings.TrimSpace(in.Format) == "" ||
		strings.TrimSpace(in.OS) == "" || strings.TrimSpace(in.Arch) == "" ||
		strings.TrimSpace(in.C2URL) == "" {
		return fmt.Errorf("%w: filename, format, os, arch and c2_url are required", ErrC2PayloadInvalid)
	}
	if in.SizeBytes <= 0 {
		return fmt.Errorf("%w: size_bytes must be positive", ErrC2PayloadInvalid)
	}
	hash := strings.ToLower(strings.TrimSpace(in.SHA256))
	if len(hash) != 64 {
		return fmt.Errorf("%w: sha256 must be 64 hex characters", ErrC2PayloadInvalid)
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return fmt.Errorf("%w: invalid sha256", ErrC2PayloadInvalid)
	}
	if strings.TrimSpace(in.StorageURI) == "" {
		return fmt.Errorf("%w: storage_uri is required", ErrC2PayloadInvalid)
	}
	if in.BeaconIntervalSeconds < 0 || in.BeaconJitterPercent < 0 || in.BeaconJitterPercent > 100 {
		return fmt.Errorf("%w: invalid beacon timing", ErrC2PayloadInvalid)
	}
	if in.Source != "human" && in.Source != "ai" {
		return fmt.Errorf("%w: source must be human or ai", ErrC2PayloadInvalid)
	}
	return nil
}

func (d *DB) InsertC2Payload(ctx context.Context, in C2PayloadInput) (*C2Payload, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Source = strings.ToLower(strings.TrimSpace(in.Source))
	if in.Source == "" {
		in.Source = "human"
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	var providerCompany int64
	if err := d.QueryRowContext(ctx, `SELECT company_id FROM c2_providers WHERE id=$1`, in.ProviderID).Scan(&providerCompany); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrC2ProviderNotFound
		}
		return nil, err
	}
	if providerCompany != in.CompanyID {
		return nil, fmt.Errorf("%w: payload company must match its provider", ErrC2PayloadInvalid)
	}
	if in.ListenerID != nil && *in.ListenerID > 0 {
		var listenerID int64
		var providerID, companyID int64
		err := d.QueryRowContext(ctx, `
SELECT id, provider_id, company_id FROM c2_listeners WHERE id=$1`, *in.ListenerID).Scan(&listenerID, &providerID, &companyID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrC2ListenerNotFound
			}
			return nil, err
		}
		if providerID != in.ProviderID || companyID != in.CompanyID {
			return nil, fmt.Errorf("%w: listener does not belong to this provider", ErrC2PayloadInvalid)
		}
	}
	if in.Config == nil {
		in.Config = map[string]any{}
	}
	configRaw, err := json.Marshal(in.Config)
	if err != nil {
		return nil, err
	}
	var id int64
	err = d.QueryRowContext(ctx, `
INSERT INTO c2_payloads (
    company_id, provider_id, listener_id, name, implant_build_id, filename, format,
    os, arch, is_beacon, beacon_interval_seconds, beacon_jitter_percent, c2_url,
    size_bytes, sha256, storage_uri, config, created_by, created_by_user_id,
    source, task_id
) VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17::jsonb,
    $18,$19,$20,$21
)
RETURNING id`,
		in.CompanyID, in.ProviderID, in.ListenerID, strings.TrimSpace(in.Name),
		cleanC2ListenerText(in.ImplantBuildID, 256), cleanC2ListenerText(in.Filename, 256),
		cleanC2ListenerText(in.Format, 64), cleanC2ListenerText(in.OS, 32),
		cleanC2ListenerText(in.Arch, 32), in.IsBeacon, in.BeaconIntervalSeconds,
		in.BeaconJitterPercent, strings.TrimSpace(in.C2URL), in.SizeBytes,
		strings.ToLower(strings.TrimSpace(in.SHA256)), strings.TrimSpace(in.StorageURI),
		string(configRaw), cleanC2ListenerText(in.CreatedBy, 256), in.CreatedByUserID,
		in.Source, in.TaskID,
	).Scan(&id)
	if isUniqueViolation(err) {
		return nil, fmt.Errorf("%w: a payload with this name already exists for the provider", ErrC2PayloadConflict)
	}
	if err != nil {
		return nil, err
	}
	return d.GetC2Payload(ctx, id)
}

func (d *DB) ListC2Payloads(ctx context.Context, f C2PayloadFilter) ([]*C2Payload, error) {
	args := []any{}
	where := []string{"1=1"}
	if f.ID > 0 {
		args = append(args, f.ID)
		where = append(where, fmt.Sprintf("p.id=$%d", len(args)))
	}
	if f.CompanyID > 0 {
		args = append(args, f.CompanyID)
		where = append(where, fmt.Sprintf("p.company_id=$%d", len(args)))
	}
	if f.ProviderID > 0 {
		args = append(args, f.ProviderID)
		where = append(where, fmt.Sprintf("p.provider_id=$%d", len(args)))
	}
	if f.ListenerID > 0 {
		args = append(args, f.ListenerID)
		where = append(where, fmt.Sprintf("p.listener_id=$%d", len(args)))
	}
	if !f.IncludeDeleted {
		where = append(where, "p.deleted_at IS NULL")
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	rows, err := d.QueryContext(ctx, `
SELECT p.id, p.company_id, COALESCE(c.name,''), p.provider_id, COALESCE(pr.name,''),
       p.listener_id, COALESCE(l.label, l.name, ''),
       p.name, p.implant_build_id, p.filename, p.format, p.os, p.arch,
       p.is_beacon, p.beacon_interval_seconds, p.beacon_jitter_percent,
       p.c2_url, p.size_bytes, p.sha256, p.storage_uri, p.config::text,
       p.created_by, p.created_by_user_id, p.source, p.task_id,
       p.created_at, p.updated_at, p.deleted_at, p.deleted_by
FROM c2_payloads p
JOIN c2_providers pr ON pr.id=p.provider_id
LEFT JOIN companies c ON c.id=p.company_id
LEFT JOIN c2_listeners l ON l.id=p.listener_id
WHERE `+strings.Join(where, " AND ")+`
ORDER BY p.created_at DESC, p.id DESC
LIMIT $`+fmt.Sprintf("%d", len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*C2Payload{}
	for rows.Next() {
		var item C2Payload
		var listenerID, createdByUserID, taskID sql.NullInt64
		var configRaw string
		var deletedAt sql.NullTime
		if err := rows.Scan(
			&item.ID, &item.CompanyID, &item.CompanyName, &item.ProviderID, &item.ProviderName,
			&listenerID, &item.ListenerLabel, &item.Name, &item.ImplantBuildID, &item.Filename,
			&item.Format, &item.OS, &item.Arch, &item.IsBeacon, &item.BeaconIntervalSeconds,
			&item.BeaconJitterPercent, &item.C2URL, &item.SizeBytes, &item.SHA256,
			&item.StorageURI, &configRaw, &item.CreatedBy, &createdByUserID, &item.Source,
			&taskID, &item.CreatedAt, &item.UpdatedAt, &deletedAt, &item.DeletedBy,
		); err != nil {
			return nil, err
		}
		if listenerID.Valid {
			v := listenerID.Int64
			item.ListenerID = &v
		}
		if createdByUserID.Valid {
			v := createdByUserID.Int64
			item.CreatedByUserID = &v
		}
		if taskID.Valid {
			v := taskID.Int64
			item.TaskID = &v
		}
		if deletedAt.Valid {
			t := deletedAt.Time
			item.DeletedAt = &t
		}
		item.Config = map[string]any{}
		if configRaw != "" && configRaw != "{}" {
			_ = json.Unmarshal([]byte(configRaw), &item.Config)
		}
		out = append(out, &item)
	}
	return out, rows.Err()
}

func (d *DB) GetC2Payload(ctx context.Context, id int64) (*C2Payload, error) {
	if id <= 0 {
		return nil, ErrC2PayloadNotFound
	}
	items, err := d.ListC2Payloads(ctx, C2PayloadFilter{ID: id, Limit: 1})
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return nil, ErrC2PayloadNotFound
}

func (d *DB) C2PayloadNameTaken(ctx context.Context, providerID int64, name string) (bool, error) {
	name = strings.TrimSpace(name)
	if providerID <= 0 || name == "" {
		return false, nil
	}
	var taken bool
	err := d.QueryRowContext(ctx, `
SELECT EXISTS(
    SELECT 1 FROM c2_payloads
    WHERE provider_id=$1 AND lower(name)=lower($2) AND deleted_at IS NULL
)`, providerID, name).Scan(&taken)
	return taken, err
}

func (d *DB) SoftDeleteC2Payload(ctx context.Context, id int64, actor string) (*C2Payload, error) {
	item, err := d.GetC2Payload(ctx, id)
	if err != nil {
		return nil, err
	}
	tag, err := d.ExecContext(ctx, `
UPDATE c2_payloads
SET deleted_at=now(), deleted_by=$2, updated_at=now()
WHERE id=$1 AND deleted_at IS NULL`, id, cleanC2ListenerText(actor, 256))
	if err != nil {
		return nil, err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return nil, ErrC2PayloadNotFound
	}
	now := time.Now()
	item.DeletedAt = &now
	item.DeletedBy = cleanC2ListenerText(actor, 256)
	return item, nil
}

func (d *DB) CountLiveC2PayloadBlobRefs(ctx context.Context, storageURI string, excludeID int64) (int64, error) {
	var refs int64
	err := d.QueryRowContext(ctx, `
SELECT count(*) FROM c2_payloads
WHERE storage_uri=$1 AND deleted_at IS NULL AND id<>$2`, storageURI, excludeID).Scan(&refs)
	return refs, err
}
