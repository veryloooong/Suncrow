package db

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
	"github.com/LCUstiEcho/suncrow/scan/appstore"
	"github.com/LCUstiEcho/suncrow/scan/fofa"
	"github.com/LCUstiEcho/suncrow/scan/hunter"
	"github.com/LCUstiEcho/suncrow/scan/ingest"
)

const (
	// AssetSourceFOFAKey is the connector id used by configs, queries and runs.
	AssetSourceFOFAKey = "fofa"
	// AssetSourceHunterKey is the second search-engine connector. It reuses the
	// same preview/import pipeline as FOFA; only field normalization differs.
	AssetSourceHunterKey = "hunter"
	// AssetSourceAppStoreKey discovers iOS apps through the public iTunes API.
	AssetSourceAppStoreKey = "appstore"
	// AssetSourceICPKey enriches root domains through an operator-supplied ICP
	// provider. It also accepts manual records when no provider is configured.
	AssetSourceICPKey = "icp"
)

var (
	// ErrAssetSourceNotFound is returned for a missing config/query/run.
	ErrAssetSourceNotFound = errors.New("asset source not found")
	// ErrAssetSourceValidation marks an invalid connector request.
	ErrAssetSourceValidation = errors.New("invalid asset source request")
	// ErrAssetSourceConflict marks an import that would move an explicit asset
	// to another company or reuse a preview in an incompatible way.
	ErrAssetSourceConflict = errors.New("asset source conflict")
)

// AssetSourceConfig is the public, non-secret view of a connector config.
type AssetSourceConfig struct {
	Source          string          `json:"source"`
	Exists          bool            `json:"exists"`
	Enabled         bool            `json:"enabled"`
	BaseURL         string          `json:"base_url"`
	Configured      bool            `json:"configured"`
	CacheEnabled    bool            `json:"cache_enabled"`
	CacheTTLSeconds int             `json:"cache_ttl_seconds"`
	AccountCount    int             `json:"account_count"`
	Email           string          `json:"email,omitempty"`
	LastInfo        json.RawMessage `json:"last_info,omitempty"`
	LastTestAt      *time.Time      `json:"last_test_at,omitempty"`
	LastTestOK      bool            `json:"last_test_ok"`
	LastError       string          `json:"last_error"`
	UpdatedBy       string          `json:"updated_by,omitempty"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// AssetSourceConfigInput updates one config. Empty Email/APIKey keep the
// existing value; BaseURL empty resets to the default.
type AssetSourceConfigInput struct {
	Enabled         bool
	BaseURL         string
	Email           string
	APIKey          string
	CacheEnabled    bool
	CacheTTLSeconds int
	UpdatedBy       string
}

type assetSourceCredential struct {
	Email  string `json:"email"`
	APIKey string `json:"api_key"`
}

// AssetSourceQuery is a saved FOFA query.
type AssetSourceQuery struct {
	ID        int64     `json:"id"`
	Source    string    `json:"source"`
	CompanyID *int64    `json:"company_id,omitempty"`
	Name      string    `json:"name"`
	Query     string    `json:"query"`
	Fields    string    `json:"fields"`
	Full      bool      `json:"full"`
	PageSize  int       `json:"page_size"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AssetSourceQueryInput creates or updates a saved query.
type AssetSourceQueryInput struct {
	CompanyID int64
	Name      string
	Query     string
	Fields    string
	Full      bool
	PageSize  int
	CreatedBy string
}

// AssetSourceRun is one preview batch. Import uses the run id, never raw rows
// supplied by the browser.
type AssetSourceRun struct {
	ID              int64      `json:"id"`
	Source          string     `json:"source"`
	QueryID         *int64     `json:"query_id,omitempty"`
	CompanyID       *int64     `json:"company_id,omitempty"`
	AccountID       *int64     `json:"account_id,omitempty"`
	RefreshPlanID   *int64     `json:"refresh_plan_id,omitempty"`
	Query           string     `json:"query"`
	QBase64         string     `json:"qbase64"`
	Fields          string     `json:"fields"`
	Full            bool       `json:"full"`
	Page            int        `json:"page"`
	Size            int        `json:"size"`
	Status          string     `json:"status"`
	Total           int        `json:"total"`
	ReturnedCount   int        `json:"returned_count"`
	ImportedCount   int        `json:"imported_count"`
	SkippedCount    int        `json:"skipped_count"`
	ConsumedFPoint  float64    `json:"consumed_fpoint"`
	APIQueryCount   int        `json:"api_query_count"`
	CachedPageCount int        `json:"cached_page_count"`
	CacheHit        bool       `json:"cache_hit"`
	Origin          string     `json:"origin"`
	Error           string     `json:"error"`
	RawURI          string     `json:"raw_uri,omitempty"`
	CreatedBy       string     `json:"created_by"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

// AssetSourceRunItem is one preview row with its normalized/truncated fields.
type AssetSourceRunItem struct {
	ID         int64           `json:"id"`
	RunID      int64           `json:"run_id"`
	Ordinal    int             `json:"ordinal"`
	ExternalID string          `json:"external_id"`
	Host       string          `json:"host"`
	Domain     string          `json:"domain"`
	IP         string          `json:"ip"`
	Port       *int            `json:"port,omitempty"`
	Protocol   string          `json:"protocol"`
	Title      string          `json:"title"`
	Server     string          `json:"server"`
	ObservedAt *time.Time      `json:"observed_at,omitempty"`
	Raw        json.RawMessage `json:"raw"`
	AssetID    *int64          `json:"asset_id,omitempty"`
	Imported   bool            `json:"imported"`
	CreatedAt  time.Time       `json:"created_at"`
}

// CreateAssetSourceRunReq starts a preview batch.
type CreateAssetSourceRunReq struct {
	Source        string
	QueryID       int64
	CompanyID     int64
	Query         string
	Fields        []string
	Full          bool
	Page          int
	Size          int
	CreatedBy     string
	Origin        string
	RefreshPlanID int64
}

// ImportAssetSourceRunReq imports selected rows from a preview batch.
type ImportAssetSourceRunReq struct {
	RunID             int64
	CompanyID         int64
	ExternalIDs       []string
	ConfirmAuthorized bool
	CreatedBy         string
}

// ImportAssetSourceRunResult reports what the import changed.
type ImportAssetSourceRunResult struct {
	Run      *AssetSourceRun `json:"run"`
	Imported int             `json:"imported"`
	Skipped  int             `json:"skipped"`
	AssetIDs []int64         `json:"asset_ids"`
	Targets  []string        `json:"targets"`
}

// AssetSourceStore owns external asset-index config, queries, runs and imports.
type AssetSourceStore struct {
	db *DB
}

// AssetSources returns the external asset-source store.
func (d *DB) AssetSources() *AssetSourceStore {
	return &AssetSourceStore{db: d}
}

func normalizeAssetSource(source string) (string, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	if source == "" {
		source = AssetSourceFOFAKey
	}
	switch source {
	case AssetSourceFOFAKey, AssetSourceHunterKey, AssetSourceAppStoreKey, AssetSourceICPKey:
	default:
		return "", fmt.Errorf("%w: unsupported source %q", ErrAssetSourceValidation, source)
	}
	return source, nil
}

func defaultAssetSourceBaseURL(source string) string {
	switch source {
	case AssetSourceHunterKey:
		return hunter.DefaultBaseURL
	case AssetSourceAppStoreKey:
		return appstore.DefaultBaseURL
	case AssetSourceICPKey:
		return ""
	}
	return fofa.DefaultBaseURL
}

func validateAssetSourceBaseURL(source, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultAssetSourceBaseURL(source), nil
	}
	if source == AssetSourceICPKey {
		probe := strings.ReplaceAll(raw, "{domain}", "example.com")
		u, err := url.Parse(probe)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return "", fmt.Errorf("%w: ICP endpoint must be an http(s) URL and may contain {domain}", ErrAssetSourceValidation)
		}
		if u.User != nil {
			return "", fmt.Errorf("%w: ICP endpoint must not contain credentials", ErrAssetSourceValidation)
		}
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: invalid base URL", ErrAssetSourceValidation)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("%w: base URL must be http or https", ErrAssetSourceValidation)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: base URL must not contain credentials", ErrAssetSourceValidation)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func validateAssetSourceQuery(in AssetSourceQueryInput) (AssetSourceQueryInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" {
		return in, fmt.Errorf("%w: query is required", ErrAssetSourceValidation)
	}
	if len(in.Query) > 2048 {
		return in, fmt.Errorf("%w: query exceeds 2048 bytes", ErrAssetSourceValidation)
	}
	if len(in.Name) > 128 {
		in.Name = in.Name[:128]
	}
	if in.PageSize == 0 {
		in.PageSize = 100
	}
	if in.PageSize < 1 || in.PageSize > 200 {
		return in, fmt.Errorf("%w: page size must be between 1 and 200", ErrAssetSourceValidation)
	}
	fields, err := fofa.NormalizeFields(splitCSV(in.Fields))
	if err != nil {
		return in, fmt.Errorf("%w: %v", ErrAssetSourceValidation, err)
	}
	in.Fields = strings.Join(fields, ",")
	if in.CompanyID < 0 {
		return in, fmt.Errorf("%w: company_id must be positive", ErrAssetSourceValidation)
	}
	return in, nil
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// GetConfig returns the public config. A missing row is not an error: callers
// get a default, unconfigured value.
func (s *AssetSourceStore) GetConfig(source string) (*AssetSourceConfig, error) {
	source, err := normalizeAssetSource(source)
	if err != nil {
		return nil, err
	}
	var (
		cfg        AssetSourceConfig
		credential string
		lastInfo   []byte
		lastTest   sql.NullTime
	)
	err = s.db.QueryRow(`
SELECT source, enabled, base_url, credential, last_test_at, last_test_ok,
       last_error, updated_by, updated_at, last_info, cache_enabled, cache_ttl_seconds
FROM asset_source_configs WHERE source=$1`, source).Scan(
		&cfg.Source, &cfg.Enabled, &cfg.BaseURL, &credential, &lastTest,
		&cfg.LastTestOK, &cfg.LastError, &cfg.UpdatedBy, &cfg.UpdatedAt, &lastInfo,
		&cfg.CacheEnabled, &cfg.CacheTTLSeconds,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &AssetSourceConfig{
			Source:          source,
			BaseURL:         defaultAssetSourceBaseURL(source),
			CacheEnabled:    true,
			CacheTTLSeconds: 900,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if lastTest.Valid {
		cfg.LastTestAt = &lastTest.Time
	}
	cfg.Exists = true
	cred, err := openAssetSourceCredential(credential)
	if err != nil {
		return nil, err
	}
	cfg.Email = cred.Email
	cfg.Configured = cred.APIKey != ""
	if source == AssetSourceAppStoreKey || source == AssetSourceICPKey {
		cfg.Configured = cfg.Enabled && strings.TrimSpace(cfg.BaseURL) != ""
	}
	if len(lastInfo) > 0 && string(lastInfo) != "{}" {
		cfg.LastInfo = json.RawMessage(lastInfo)
	}
	if err := s.db.QueryRow(`
SELECT count(*) FROM asset_source_accounts
WHERE source=$1 AND credential <> ''`, source).Scan(&cfg.AccountCount); err != nil {
		return nil, err
	}
	if cfg.AccountCount > 0 {
		cfg.Configured = true
		if cfg.Email == "" {
			_ = s.db.QueryRow(`
SELECT email FROM asset_source_accounts
WHERE source=$1 AND credential <> '' AND email <> ''
ORDER BY enabled DESC, priority DESC, id LIMIT 1`, source).Scan(&cfg.Email)
		}
	}
	return &cfg, nil
}

func openAssetSourceCredential(sealed string) (assetSourceCredential, error) {
	if strings.TrimSpace(sealed) == "" {
		return assetSourceCredential{}, nil
	}
	plain, err := openSecret(colAssetSourceCredential, sealed)
	if err != nil {
		return assetSourceCredential{}, err
	}
	var cred assetSourceCredential
	if err := json.Unmarshal([]byte(plain), &cred); err != nil {
		return assetSourceCredential{}, fmt.Errorf("parse asset source credential: %w", err)
	}
	return cred, nil
}

// SaveConfig merges the provided values over the current config and seals the
// credential at rest.
func (s *AssetSourceStore) SaveConfig(source string, in AssetSourceConfigInput) (*AssetSourceConfig, error) {
	source, err := normalizeAssetSource(source)
	if err != nil {
		return nil, err
	}
	baseURL, err := validateAssetSourceBaseURL(source, in.BaseURL)
	if err != nil {
		return nil, err
	}
	cacheTTL := in.CacheTTLSeconds
	if cacheTTL == 0 {
		cacheTTL = 900
	}
	if cacheTTL < 0 || cacheTTL > 86400 {
		return nil, fmt.Errorf("%w: cache TTL must be between 0 and 86400 seconds", ErrAssetSourceValidation)
	}
	var existing string
	err = s.db.QueryRow(`SELECT credential FROM asset_source_configs WHERE source=$1`, source).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	cred, err := openAssetSourceCredential(existing)
	if err != nil {
		return nil, err
	}
	if v := strings.TrimSpace(in.Email); v != "" {
		cred.Email = v
	}
	keyChanged := false
	if v := strings.TrimSpace(in.APIKey); v != "" {
		keyChanged = v != cred.APIKey
		cred.APIKey = v
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	sealed, err := sealSecret(colAssetSourceCredential, string(raw))
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec(`
INSERT INTO asset_source_configs(source, enabled, base_url, credential, updated_by, cache_enabled, cache_ttl_seconds)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (source) DO UPDATE SET
    enabled=$2, base_url=$3, credential=$4, updated_by=$5, updated_at=now(),
    cache_enabled=$6, cache_ttl_seconds=$7,
    last_test_ok=CASE WHEN $8 THEN false ELSE asset_source_configs.last_test_ok END,
    last_error=CASE WHEN $8 THEN '' ELSE asset_source_configs.last_error END,
    last_info=CASE WHEN $8 THEN '{}'::jsonb ELSE asset_source_configs.last_info END`,
		source, in.Enabled, baseURL, sealed, strings.TrimSpace(in.UpdatedBy),
		in.CacheEnabled, cacheTTL, keyChanged)
	if err != nil {
		return nil, err
	}
	return s.GetConfig(source)
}

// Credentials decrypts the connector credential for a server-side API call.
func (s *AssetSourceStore) Credentials(source string) (email, apiKey, baseURL string, err error) {
	source, err = normalizeAssetSource(source)
	if err != nil {
		return "", "", "", err
	}
	var sealed string
	err = s.db.QueryRow(`SELECT base_url, credential FROM asset_source_configs WHERE source=$1`, source).
		Scan(&baseURL, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", ErrAssetSourceNotFound
	}
	if err != nil {
		return "", "", "", err
	}
	cred, err := openAssetSourceCredential(sealed)
	if err != nil {
		return "", "", "", err
	}
	return cred.Email, cred.APIKey, baseURL, nil
}

// SetTestResult records the last connection test. info is stored only for a
// successful probe so the UI can show account/quota details between calls.
func (s *AssetSourceStore) SetTestResult(source string, ok bool, testErr string, info any) error {
	source, err := normalizeAssetSource(source)
	if err != nil {
		return err
	}
	if len(testErr) > 1000 {
		testErr = testErr[:1000]
	}
	var raw []byte
	if ok && info != nil {
		raw, err = json.Marshal(info)
		if err != nil {
			return err
		}
	}
	_, err = s.db.Exec(`
UPDATE asset_source_configs
SET last_test_at=now(), last_test_ok=$2, last_error=$3, updated_at=now(),
    last_info=CASE WHEN $4::jsonb IS NULL THEN last_info ELSE $4::jsonb END
WHERE source=$1`, source, ok, testErr, nullJSON(raw))
	return err
}

func nullJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

// ListQueries returns saved queries, newest first.
func (s *AssetSourceStore) ListQueries(companyID int64, limit int) ([]AssetSourceQuery, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := `
SELECT id, source, company_id, name, query, fields, is_full, page_size,
       created_by, created_at, updated_at
FROM asset_source_queries`
	args := []any{}
	if companyID > 0 {
		query += ` WHERE company_id=$1`
		args = append(args, companyID)
	}
	query += ` ORDER BY updated_at DESC, id DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetSourceQuery{}
	for rows.Next() {
		item, err := scanAssetSourceQuery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

const assetSourceQuerySelect = `
SELECT id, source, company_id, name, query, fields, is_full, page_size,
       created_by, created_at, updated_at
FROM asset_source_queries `

func scanAssetSourceQuery(sc interface{ Scan(...any) error }) (*AssetSourceQuery, error) {
	var (
		item      AssetSourceQuery
		companyID sql.NullInt64
	)
	if err := sc.Scan(&item.ID, &item.Source, &companyID, &item.Name, &item.Query,
		&item.Fields, &item.Full, &item.PageSize, &item.CreatedBy,
		&item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAssetSourceNotFound
		}
		return nil, err
	}
	if companyID.Valid {
		item.CompanyID = &companyID.Int64
	}
	return &item, nil
}

// CreateQuery inserts one saved query.
func (s *AssetSourceStore) CreateQuery(in AssetSourceQueryInput) (*AssetSourceQuery, error) {
	in, err := validateAssetSourceQuery(in)
	if err != nil {
		return nil, err
	}
	if in.CompanyID > 0 {
		if err := s.requireCompany(in.CompanyID); err != nil {
			return nil, err
		}
	}
	var id int64
	err = s.db.QueryRow(`
INSERT INTO asset_source_queries(source, company_id, name, query, fields, is_full, page_size, created_by)
VALUES ('fofa', NULLIF($1,0), $2, $3, $4, $5, $6, $7)
RETURNING id`,
		in.CompanyID, in.Name, in.Query, in.Fields, in.Full, in.PageSize, strings.TrimSpace(in.CreatedBy)).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetQuery(id)
}

// GetQuery returns one saved query.
func (s *AssetSourceStore) GetQuery(id int64) (*AssetSourceQuery, error) {
	return scanAssetSourceQuery(s.db.QueryRow(assetSourceQuerySelect+`WHERE id=$1`, id))
}

// UpdateQuery replaces editable fields of one saved query.
func (s *AssetSourceStore) UpdateQuery(id int64, in AssetSourceQueryInput) (*AssetSourceQuery, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: invalid query id", ErrAssetSourceValidation)
	}
	in, err := validateAssetSourceQuery(in)
	if err != nil {
		return nil, err
	}
	if in.CompanyID > 0 {
		if err := s.requireCompany(in.CompanyID); err != nil {
			return nil, err
		}
	}
	res, err := s.db.Exec(`
UPDATE asset_source_queries
SET company_id=NULLIF($2,0), name=$3, query=$4, fields=$5, is_full=$6,
    page_size=$7, updated_at=now()
WHERE id=$1`, id, in.CompanyID, in.Name, in.Query, in.Fields, in.Full, in.PageSize)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrAssetSourceNotFound
	}
	return s.GetQuery(id)
}

// DeleteQuery removes one saved query. Historical runs keep their query text.
func (s *AssetSourceStore) DeleteQuery(id int64) error {
	res, err := s.db.Exec(`DELETE FROM asset_source_queries WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAssetSourceNotFound
	}
	return nil
}

// DeleteRun removes one preview batch and its rows. Imported assets keep their
// provenance independently, so clearing history never removes assets that were
// already written into the library.
func (s *AssetSourceStore) DeleteRun(id int64) error {
	res, err := s.db.Exec(`DELETE FROM asset_source_runs WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAssetSourceNotFound
	}
	return nil
}

// DeleteRuns clears preview history, optionally scoped to one company.
func (s *AssetSourceStore) DeleteRuns(companyID int64) (int64, error) {
	if companyID < 0 {
		return 0, fmt.Errorf("%w: company_id must be positive", ErrAssetSourceValidation)
	}
	var res sql.Result
	var err error
	if companyID > 0 {
		res, err = s.db.Exec(`DELETE FROM asset_source_runs WHERE company_id=$1`, companyID)
	} else {
		res, err = s.db.Exec(`DELETE FROM asset_source_runs`)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *AssetSourceStore) requireCompany(companyID int64) error {
	var exists bool
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM companies WHERE id=$1)`, companyID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: company not found", ErrAssetSourceValidation)
	}
	return nil
}

// CreateRun records a preview batch before the FOFA call so failures are
// auditable too.
func (s *AssetSourceStore) CreateRun(in CreateAssetSourceRunReq) (*AssetSourceRun, error) {
	source, err := normalizeAssetSource(in.Source)
	if err != nil {
		return nil, err
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" {
		return nil, fmt.Errorf("%w: query is required", ErrAssetSourceValidation)
	}
	var fields []string
	switch source {
	case AssetSourceFOFAKey:
		fields, err = fofa.NormalizeFields(in.Fields)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrAssetSourceValidation, err)
		}
	default:
		fields = in.Fields
	}
	if in.Page < 1 || in.Page > 100 {
		return nil, fmt.Errorf("%w: page must be between 1 and 100", ErrAssetSourceValidation)
	}
	if in.Size < 1 || in.Size > 200 {
		return nil, fmt.Errorf("%w: size must be between 1 and 200", ErrAssetSourceValidation)
	}
	if in.CompanyID < 0 {
		return nil, fmt.Errorf("%w: company_id must be positive", ErrAssetSourceValidation)
	}
	if in.CompanyID > 0 {
		if err := s.requireCompany(in.CompanyID); err != nil {
			return nil, err
		}
	}
	if in.QueryID > 0 {
		saved, err := s.GetQuery(in.QueryID)
		if err != nil {
			return nil, err
		}
		if saved.CompanyID != nil && in.CompanyID > 0 && *saved.CompanyID != in.CompanyID {
			return nil, fmt.Errorf("%w: saved query belongs to another company", ErrAssetSourceConflict)
		}
	}
	origin := strings.TrimSpace(in.Origin)
	if origin == "" {
		origin = "manual"
	}
	var id int64
	err = s.db.QueryRow(`
INSERT INTO asset_source_runs(
    source, query_id, company_id, query, qbase64, fields, full_search, page, size, created_by,
    origin, refresh_plan_id
) VALUES (
    $12, NULLIF($1,0), NULLIF($2,0), $3, $4, $5, $6, $7, $8, $9,
    $10, NULLIF($11,0)
) RETURNING id`,
		in.QueryID, in.CompanyID, in.Query, encodeFOFAQuery(in.Query),
		strings.Join(fields, ","), in.Full, in.Page, in.Size, strings.TrimSpace(in.CreatedBy),
		origin, in.RefreshPlanID, source).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetRun(id)
}

func encodeFOFAQuery(query string) string {
	return base64.StdEncoding.EncodeToString([]byte(query))
}

// InsertRunItems stores preview rows in request order.
func (s *AssetSourceStore) InsertRunItems(runID int64, items []fofa.Item) error {
	return s.InsertRunItemsFrom(runID, 0, items)
}

// InsertRunItemsFrom stores a page of preview rows starting at ordinal. It is
// used by multi-page syncs so later pages do not collide with earlier ones.
func (s *AssetSourceStore) InsertRunItemsFrom(runID int64, startOrdinal int, items []fofa.Item) error {
	if runID <= 0 {
		return fmt.Errorf("%w: run id is required", ErrAssetSourceValidation)
	}
	if startOrdinal < 0 {
		return fmt.Errorf("%w: ordinal must not be negative", ErrAssetSourceValidation)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for i, item := range items {
		raw, err := json.Marshal(item.Raw)
		if err != nil {
			return err
		}
		if len(raw) > 16<<10 {
			raw = []byte(`{"truncated":true}`)
		}
		var port any
		if item.Port > 0 {
			port = item.Port
		}
		if _, err := tx.Exec(`
INSERT INTO asset_source_run_items(
    run_id, ordinal, external_id, host, domain, ip, port, protocol,
    title, server, observed_at, raw
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb)
ON CONFLICT (run_id, ordinal) DO NOTHING`,
			runID, startOrdinal+i, item.ExternalID, item.Host, item.Domain, item.IP,
			port, item.Protocol, item.Title, item.Server, item.ObservedAt, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpdateRunFields records the effective field list after the client dropped
// fields the account is not allowed to query.
func (s *AssetSourceStore) UpdateRunFields(runID int64, fields []string) error {
	_, err := s.db.Exec(`UPDATE asset_source_runs SET fields=$2 WHERE id=$1`,
		runID, strings.Join(fields, ","))
	return err
}

// FinishRun records a successful search page.
func (s *AssetSourceStore) FinishRun(runID int64, total, returned int, consumed float64, rawURI string) error {
	return s.FinishRunWithStats(runID, total, returned, consumed, rawURI, 0, 0)
}

// FinishRunWithStats records cache and API usage for one completed run.
func (s *AssetSourceStore) FinishRunWithStats(runID int64, total, returned int, consumed float64, rawURI string, apiQueries, cachedPages int) error {
	if apiQueries < 0 {
		apiQueries = 0
	}
	if cachedPages < 0 {
		cachedPages = 0
	}
	_, err := s.db.Exec(`
UPDATE asset_source_runs
SET status='succeeded', total=$2, returned_count=$3, consumed_fpoint=$4,
    raw_uri=$5, api_query_count=$6, cached_page_count=$7,
    cache_hit=($6=0 AND $7>0), finished_at=now()
WHERE id=$1`, runID, total, returned, consumed, strings.TrimSpace(rawURI), apiQueries, cachedPages)
	return err
}

// FailRun records a failed search page.
func (s *AssetSourceStore) FailRun(runID int64, runErr error) error {
	message := ""
	if runErr != nil {
		message = runErr.Error()
	}
	if len(message) > 2000 {
		message = message[:2000]
	}
	_, err := s.db.Exec(`
UPDATE asset_source_runs
SET status='failed', error=$2, finished_at=now()
WHERE id=$1`, runID, message)
	return err
}

const assetSourceRunSelect = `
SELECT id, source, query_id, company_id, account_id, refresh_plan_id,
       query, qbase64, fields, full_search, page, size,
       status, total, returned_count, imported_count, skipped_count,
       consumed_fpoint, api_query_count, cached_page_count, cache_hit, origin,
       error, raw_uri, created_by, started_at, finished_at
FROM asset_source_runs `

func scanAssetSourceRun(sc interface{ Scan(...any) error }) (*AssetSourceRun, error) {
	var (
		item                     AssetSourceRun
		queryID, companyID       sql.NullInt64
		accountID, refreshPlanID sql.NullInt64
		finished                 sql.NullTime
	)
	if err := sc.Scan(&item.ID, &item.Source, &queryID, &companyID, &accountID, &refreshPlanID,
		&item.Query, &item.QBase64, &item.Fields, &item.Full, &item.Page, &item.Size, &item.Status,
		&item.Total, &item.ReturnedCount, &item.ImportedCount, &item.SkippedCount,
		&item.ConsumedFPoint, &item.APIQueryCount, &item.CachedPageCount, &item.CacheHit, &item.Origin,
		&item.Error, &item.RawURI, &item.CreatedBy,
		&item.StartedAt, &finished); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAssetSourceNotFound
		}
		return nil, err
	}
	if queryID.Valid {
		item.QueryID = &queryID.Int64
	}
	if companyID.Valid {
		item.CompanyID = &companyID.Int64
	}
	if accountID.Valid {
		item.AccountID = &accountID.Int64
	}
	if refreshPlanID.Valid {
		item.RefreshPlanID = &refreshPlanID.Int64
	}
	if finished.Valid {
		item.FinishedAt = &finished.Time
	}
	return &item, nil
}

// GetRun returns one preview batch.
func (s *AssetSourceStore) GetRun(id int64) (*AssetSourceRun, error) {
	return scanAssetSourceRun(s.db.QueryRow(assetSourceRunSelect+`WHERE id=$1`, id))
}

// ListRuns returns preview batches newest first.
func (s *AssetSourceStore) ListRuns(companyID int64, limit int) ([]AssetSourceRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := assetSourceRunSelect
	args := []any{}
	if companyID > 0 {
		query += `WHERE company_id=$1 `
		args = append(args, companyID)
	}
	query += `ORDER BY started_at DESC, id DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetSourceRun{}
	for rows.Next() {
		item, err := scanAssetSourceRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

// ListRunItems returns one page of preview rows.
func (s *AssetSourceStore) ListRunItems(runID int64, limit, offset int) ([]AssetSourceRunItem, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(`
SELECT id, run_id, ordinal, external_id, host, domain, ip, port, protocol,
       title, server, observed_at, raw, asset_id, imported, created_at
FROM asset_source_run_items
WHERE run_id=$1
ORDER BY ordinal, id
LIMIT $2 OFFSET $3`, runID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AssetSourceRunItem{}
	for rows.Next() {
		var (
			item     AssetSourceRunItem
			port     sql.NullInt64
			assetID  sql.NullInt64
			observed sql.NullTime
		)
		if err := rows.Scan(&item.ID, &item.RunID, &item.Ordinal, &item.ExternalID,
			&item.Host, &item.Domain, &item.IP, &port, &item.Protocol,
			&item.Title, &item.Server, &observed, &item.Raw, &assetID,
			&item.Imported, &item.CreatedAt); err != nil {
			return nil, 0, err
		}
		if port.Valid {
			n := int(port.Int64)
			item.Port = &n
		}
		if assetID.Valid {
			item.AssetID = &assetID.Int64
		}
		if observed.Valid {
			item.ObservedAt = &observed.Time
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := s.db.QueryRow(`SELECT count(*) FROM asset_source_run_items WHERE run_id=$1`, runID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// ImportRun writes selected preview rows into the asset library. Rows come
// from the persisted run; the browser cannot substitute asset JSON.
func (s *AssetSourceStore) ImportRun(in ImportAssetSourceRunReq) (*ImportAssetSourceRunResult, error) {
	if !in.ConfirmAuthorized {
		return nil, fmt.Errorf("%w: operator authorization confirmation is required", ErrAssetSourceValidation)
	}
	if in.RunID <= 0 || in.CompanyID <= 0 {
		return nil, fmt.Errorf("%w: run_id and company_id are required", ErrAssetSourceValidation)
	}
	if err := s.requireCompany(in.CompanyID); err != nil {
		return nil, err
	}
	run, err := s.GetRun(in.RunID)
	if err != nil {
		return nil, err
	}
	if run.CompanyID != nil && *run.CompanyID != in.CompanyID {
		return nil, fmt.Errorf("%w: run belongs to another company", ErrAssetSourceConflict)
	}
	if run.Status == "running" || run.Status == "failed" {
		return nil, fmt.Errorf("%w: run is not importable", ErrAssetSourceConflict)
	}
	selected := map[string]bool{}
	for _, id := range in.ExternalIDs {
		if id = strings.TrimSpace(id); id != "" {
			selected[id] = true
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	rows, err := tx.Query(`
SELECT id, ordinal, external_id, host, domain, ip, port, protocol,
       title, server, observed_at, raw, asset_id, imported
FROM asset_source_run_items
WHERE run_id=$1
ORDER BY ordinal, id
FOR UPDATE`, in.RunID)
	if err != nil {
		return nil, err
	}
	type runRow struct {
		item AssetSourceRunItem
		raw  []byte
	}
	var pending []runRow
	for rows.Next() {
		var (
			item     AssetSourceRunItem
			port     sql.NullInt64
			assetID  sql.NullInt64
			observed sql.NullTime
			raw      []byte
		)
		if err := rows.Scan(&item.ID, &item.Ordinal, &item.ExternalID, &item.Host,
			&item.Domain, &item.IP, &port, &item.Protocol, &item.Title,
			&item.Server, &observed, &raw, &assetID, &item.Imported); err != nil {
			rows.Close()
			return nil, err
		}
		if port.Valid {
			n := int(port.Int64)
			item.Port = &n
		}
		if assetID.Valid {
			item.AssetID = &assetID.Int64
		}
		if observed.Valid {
			item.ObservedAt = &observed.Time
		}
		if len(selected) > 0 && !selected[item.ExternalID] {
			continue
		}
		pending = append(pending, runRow{item: item, raw: raw})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(pending) == 0 {
		return nil, fmt.Errorf("%w: no matching rows selected", ErrAssetSourceValidation)
	}

	result := &ImportAssetSourceRunResult{AssetIDs: []int64{}, Targets: []string{}}
	seenAssets := map[int64]bool{}
	for _, row := range pending {
		assetID, target, importErr := importSourceRow(s.db, tx, in.CompanyID, in.RunID, run.Source, run.Query, row.item, row.raw)
		if importErr != nil {
			result.Skipped++
			continue
		}
		if _, err := tx.Exec(`
UPDATE asset_source_run_items
SET asset_id=$2, imported=true,
    collection_materialized_at=COALESCE(collection_materialized_at, now())
WHERE id=$1`, row.item.ID, assetID); err != nil {
			return nil, err
		}
		result.Imported++
		if !seenAssets[assetID] {
			seenAssets[assetID] = true
			result.AssetIDs = append(result.AssetIDs, assetID)
		}
		if target != "" {
			result.Targets = append(result.Targets, target)
		}
	}
	var totalRows, importedRows int
	if err := tx.QueryRow(`
SELECT count(*), count(*) FILTER (WHERE imported)
FROM asset_source_run_items WHERE run_id=$1`, in.RunID).Scan(&totalRows, &importedRows); err != nil {
		return nil, err
	}
	status := "succeeded"
	if importedRows > 0 {
		status = "partial"
	}
	if totalRows > 0 && importedRows == totalRows {
		status = "imported"
	}
	if importedRows == 0 && result.Skipped > 0 {
		status = "partial"
	}
	if _, err := tx.Exec(`
UPDATE asset_source_runs
SET status=$2, imported_count=$3, skipped_count=$4, finished_at=COALESCE(finished_at, now())
WHERE id=$1`, in.RunID, status, importedRows, result.Skipped); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	result.Run, err = s.GetRun(in.RunID)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func importSourceRow(d *DB, tx *sql.Tx, companyID, runID int64, runSource, runQuery string, item AssetSourceRunItem, raw []byte) (int64, string, error) {
	sourceKind := AssetSourceFOFA
	if runSource == AssetSourceHunterKey {
		sourceKind = AssetSourceHunter
	}
	host, hostDomain, ip, port, scheme, target, err := normalizeFOFAHost(item)
	if err != nil {
		return 0, "", err
	}
	if host == "" && ip == "" && item.Domain == "" {
		return 0, "", errors.New("empty FOFA row")
	}
	rawValues := map[string]string{}
	_ = json.Unmarshal(raw, &rawValues)
	metadata := map[string]any{
		"run_id":   runID,
		"source":   runSource,
		"query":    runQuery,
		"host":     item.Host,
		"ip":       item.IP,
		"port":     item.Port,
		"protocol": item.Protocol,
	}
	for _, key := range []string{"link", "cname", "country", "province", "city", "os", "icon_hash", "jarm"} {
		if v := strings.TrimSpace(rawValues[key]); v != "" {
			metadata[key] = v
		}
	}
	as := &AssetStore{
		db: d,
		tx: tx,
		source: &AssetProvenanceInput{
			SourceKind:       sourceKind,
			SourceRef:        fmt.Sprintf("%s:run:%d", runSource, runID),
			Engine:           runSource,
			ExternalID:       item.ExternalID,
			SourceObservedAt: item.ObservedAt,
			Confidence:       "indexed",
			Metadata:         metadata,
		},
	}
	rootDomain := ""
	if hostDomain != "" {
		rootDomain = hostDomain
		if root, _ := RootDomain(hostDomain); root != "" {
			rootDomain = root
		}
		// FOFA's domain column sometimes repeats the full host. Only trust it
		// when it names a parent domain that actually contains the host.
		if d := strings.ToLower(strings.TrimSuffix(item.Domain, ".")); d != "" &&
			d != hostDomain && strings.HasSuffix(hostDomain, "."+d) {
			rootDomain = d
		}
	}
	var assetID int64
	switch {
	case hostDomain != "" && (scheme == "http" || scheme == "https"):
		statusCode, contentLength := parseFOFAHTTPHeader(rawValues["header"])
		assetID, err = as.UpsertHTTPService(UpsertHTTPServiceReq{
			URL:           target,
			IP:            ip,
			StatusCode:    statusCode,
			ContentLength: contentLength,
			PageTitle:     item.Title,
			FaviconMMH3:   rawValues["icon_hash"],
		})
	case hostDomain != "":
		if rootDomain == hostDomain {
			assetID, err = as.UpsertRootDomain(UpsertRootDomainReq{Domain: hostDomain, ICP: rawValues["icp"]})
		} else {
			var records []string
			if ip != "" {
				records = []string{ip}
			}
			assetID, err = as.UpsertSubdomain(UpsertSubdomainReq{
				Domain: hostDomain, RecordType: "A", RecordValue: records, ICP: rawValues["icp"],
			})
		}
	case ip != "":
		var ports []PortService
		if port > 0 {
			ports = []PortService{{Port: port, Service: item.Protocol}}
		}
		var domains []string
		if item.Domain != "" {
			domains = []string{item.Domain}
		}
		assetID, err = as.UpsertIP(UpsertIPReq{IP: ip, BoundDomains: domains, OpenPorts: ports})
	}
	if err != nil {
		return 0, "", err
	}
	if assetID == 0 {
		return 0, "", errors.New("FOFA row did not map to an asset")
	}
	enrichment := AssetEnrichment{
		WebServer:   item.Server,
		JARM:        rawValues["jarm"],
		FaviconMMH3: rawValues["icon_hash"],
		ICP:         rawValues["icp"],
		CountryCode: fofaCountryCode(rawValues["country"]),
		Metadata:    map[string]any{},
	}
	if cname := strings.TrimSpace(rawValues["cname"]); cname != "" {
		enrichment.RecordValues = []string{cname}
		enrichment.Metadata["cname"] = cname
	}
	for _, key := range []string{"country", "province", "city", "os", "icon_hash", "jarm"} {
		if v := strings.TrimSpace(rawValues[key]); v != "" {
			enrichment.Metadata["fofa_"+key] = v
		}
	}
	if err := as.UpdateAssetEnrichment(assetID, enrichment); err != nil {
		return 0, "", err
	}
	if err := materializeFOFASourceCollectionTx(as, assetID, runSource, runQuery, item, rawValues, hostDomain, ip, port, scheme, target); err != nil {
		return 0, "", err
	}
	ok, err := assignAssetCompanyExplicit(tx, assetID, companyID)
	if err != nil {
		return 0, "", err
	}
	if !ok {
		return 0, "", fmt.Errorf("%w: asset %d is explicitly assigned to another company", ErrAssetSourceConflict, assetID)
	}
	if err := assignFOFADerivedCompany(tx, companyID, hostDomain, rootDomain, ip); err != nil {
		return 0, "", err
	}
	return assetID, target, nil
}

// parseFOFAHTTPHeader extracts the status code and Content-Length from the raw
// response header FOFA returns for the "header" field. Imported rows often have
// no linked task, so the normal HTTP completion lane cannot probe them under a
// task target scope; recording what FOFA already observed keeps status and size
// useful without an extra request.
func parseFOFAHTTPHeader(raw string) (*int, *int64) {
	status, contentLength, _, _ := parseFOFAHTTPResponse(raw)
	return status, contentLength
}

// assignFOFADerivedCompany gives the host wrapper assets (root domain and
// subdomain) and the IP asset created as side effects of a FOFA row the same
// explicit company as the primary asset. Assets explicitly owned by another
// company are left untouched: shared hosting can legitimately belong to
// another company, and that must not fail the import row.
func assignFOFADerivedCompany(tx *sql.Tx, companyID int64, hostDomain, rootDomain, ip string) error {
	var ids []int64
	collect := func(query string, args ...any) error {
		rows, err := tx.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}
	if hostDomain != "" {
		if err := collect(`SELECT id FROM assets WHERE type IN ('root_domain','subdomain') AND domain=$1`, hostDomain); err != nil {
			return err
		}
	}
	if rootDomain != "" && rootDomain != hostDomain {
		if err := collect(`SELECT id FROM assets WHERE type='root_domain' AND domain=$1`, rootDomain); err != nil {
			return err
		}
	}
	if ip != "" {
		if err := collect(`SELECT id FROM assets WHERE type='ip' AND ip=$1`, ip); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if _, err := assignAssetCompanyExplicit(tx, id, companyID); err != nil {
			return err
		}
	}
	return nil
}

func normalizeFOFAHost(item AssetSourceRunItem) (host, domain, ip string, port int, scheme, target string, err error) {
	host = strings.TrimSpace(item.Host)
	if host == "" {
		host = strings.TrimSpace(item.IP)
	}
	if host == "" {
		host = strings.TrimSpace(item.Domain)
	}
	if host == "" {
		return "", "", "", 0, "", "", nil
	}
	host = strings.TrimSuffix(host, ".")
	ip = strings.TrimSpace(item.IP)
	if item.Port != nil {
		port = *item.Port
	}
	if strings.Contains(host, "://") {
		u, parseErr := url.Parse(host)
		if parseErr != nil || u.Hostname() == "" {
			return "", "", "", 0, "", "", fmt.Errorf("invalid FOFA URL %q", host)
		}
		scheme = strings.ToLower(u.Scheme)
		host = u.Hostname()
		if p := u.Port(); p != "" {
			if n, convErr := strconv.Atoi(p); convErr == nil {
				port = n
			}
		}
	} else if h, p, splitErr := net.SplitHostPort(host); splitErr == nil {
		host = h
		if n, convErr := strconv.Atoi(p); convErr == nil {
			port = n
		}
	}
	host = strings.ToLower(host)
	if net.ParseIP(host) != nil {
		if ip == "" {
			ip = host
		}
	} else if host != "" {
		domain = strings.TrimPrefix(host, "*.")
	}
	if item.Protocol != "" {
		p := strings.ToLower(item.Protocol)
		if p == "http" || p == "https" {
			scheme = p
		}
	}
	if scheme == "" && port == 443 {
		scheme = "https"
	}
	if scheme == "" && port == 80 {
		scheme = "http"
	}
	if domain != "" && scheme != "" {
		hostport := domain
		if port > 0 && !((scheme == "http" && port == 80) || (scheme == "https" && port == 443)) {
			hostport = net.JoinHostPort(domain, strconv.Itoa(port))
		}
		target = scheme + "://" + hostport
	} else if domain != "" {
		target = domain
	} else {
		target = ip
		if port > 0 {
			target = net.JoinHostPort(ip, strconv.Itoa(port))
		}
	}
	return host, domain, ip, port, scheme, target, nil
}

// fofaCountryCode accepts both ISO codes and the Chinese country names FOFA
// commonly returns. Unknown values stay empty; the MMDB lookup still fills the
// code from the asset IP.
func fofaCountryCode(raw string) string {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if v == "" {
		return ""
	}
	if len(v) == 2 {
		for i := 0; i < len(v); i++ {
			if v[i] < 'A' || v[i] > 'Z' {
				return ""
			}
		}
		return v
	}
	names := map[string]string{
		"中国": "CN", "中国大陆": "CN", "香港": "HK", "中国香港": "HK", "澳门": "MO", "中国澳门": "MO",
		"台湾": "TW", "中国台湾": "TW", "美国": "US", "日本": "JP", "韩国": "KR", "新加坡": "SG",
		"英国": "GB", "德国": "DE", "法国": "FR", "俄罗斯": "RU", "加拿大": "CA", "澳大利亚": "AU",
		"印度": "IN", "荷兰": "NL", "越南": "VN", "泰国": "TH", "马来西亚": "MY", "印度尼西亚": "ID",
	}
	return names[strings.TrimSpace(raw)]
}

func assignAssetCompanyExplicit(tx *sql.Tx, assetID, companyID int64) (bool, error) {
	var (
		existing sql.NullInt64
		source   string
	)
	if err := tx.QueryRow(`SELECT company_id, company_source FROM assets WHERE id=$1 FOR UPDATE`, assetID).
		Scan(&existing, &source); err != nil {
		return false, err
	}
	if source == "explicit" && existing.Valid && existing.Int64 != companyID {
		return false, nil
	}
	_, err := tx.Exec(`UPDATE assets SET company_id=$2, company_source='explicit' WHERE id=$1`, assetID, companyID)
	return err == nil, err
}

// ValidateFOFAScanScope ensures a FOFA-sourced ScanJob only targets rows that
// were imported from the referenced preview run into the same company.
func (s *AssetSourceStore) ValidateFOFAScanScope(runID, companyID int64, scope scan.Scope) error {
	if runID <= 0 {
		return fmt.Errorf("%w: target_source_ref.run_id is required", ErrAssetSourceValidation)
	}
	var (
		runCompany sql.NullInt64
		status     string
		imported   int
	)
	err := s.db.QueryRow(`
SELECT company_id, status, imported_count
FROM asset_source_runs WHERE id=$1`, runID).Scan(&runCompany, &status, &imported)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: FOFA run %d not found", ErrAssetSourceNotFound, runID)
	}
	if err != nil {
		return err
	}
	if runCompany.Valid && companyID > 0 && runCompany.Int64 != companyID {
		return fmt.Errorf("%w: FOFA run belongs to another company", ErrAssetSourceConflict)
	}
	if imported <= 0 || (status != "imported" && status != "partial") {
		return fmt.Errorf("%w: FOFA run has no imported targets", ErrAssetSourceValidation)
	}
	rows, err := s.db.Query(`
SELECT host, domain, ip, port, protocol
FROM asset_source_run_items
WHERE run_id=$1 AND imported=true`, runID)
	if err != nil {
		return err
	}
	defer rows.Close()
	domains := map[string]bool{}
	ips := map[string]bool{}
	urls := map[string]bool{}
	for rows.Next() {
		var (
			item AssetSourceRunItem
			port sql.NullInt64
		)
		if err := rows.Scan(&item.Host, &item.Domain, &item.IP, &port, &item.Protocol); err != nil {
			return err
		}
		if port.Valid {
			n := int(port.Int64)
			item.Port = &n
		}
		_, domain, ip, _, _, target, err := normalizeFOFAHost(item)
		if err != nil {
			continue
		}
		if domain != "" {
			domains[domain] = true
		}
		if ip != "" {
			ips[ip] = true
		}
		if target != "" {
			if normalized, _ := ingest.URL(target); normalized != "" {
				urls[normalized] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(scope.CIDRs) > 0 {
		return fmt.Errorf("%w: FOFA runs do not import CIDR targets", ErrAssetSourceValidation)
	}
	for _, domain := range append(append([]string{}, scope.RootDomains...), scope.Subdomains...) {
		domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
		if !domains[domain] {
			return fmt.Errorf("%w: domain %q was not imported from FOFA run %d", ErrAssetSourceValidation, domain, runID)
		}
	}
	for _, ip := range scope.IPs {
		if !ips[strings.TrimSpace(ip)] {
			return fmt.Errorf("%w: IP %q was not imported from FOFA run %d", ErrAssetSourceValidation, ip, runID)
		}
	}
	for _, rawURL := range scope.URLs {
		normalized, _ := ingest.URL(rawURL)
		if normalized == "" || !urls[normalized] {
			return fmt.Errorf("%w: URL %q was not imported from FOFA run %d", ErrAssetSourceValidation, rawURL, runID)
		}
	}
	return nil
}
