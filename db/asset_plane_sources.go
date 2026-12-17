package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/assetplane"
)

var (
	ErrAssetPlaneSourceNotFound = errors.New("asset plane source not found")
	ErrAssetPlaneSourceBusy     = errors.New("asset plane source is already syncing")
	ErrNetworkScopeNotFound     = errors.New("network scope not found")
)

type AssetPlaneSourceCapability struct {
	Key           string         `json:"key"`
	State         string         `json:"state"`
	LastSuccessAt *time.Time     `json:"last_success_at,omitempty"`
	LastError     string         `json:"last_error,omitempty"`
	Detail        map[string]any `json:"detail,omitempty"`
}

type AssetPlaneSourceDetail struct {
	ID                   int64                        `json:"id"`
	OwnerScopeID         int64                        `json:"owner_scope_id"`
	Plane                string                       `json:"plane"`
	SourceKind           string                       `json:"source_kind"`
	SourceKey            string                       `json:"source_key"`
	Name                 string                       `json:"name"`
	Config               map[string]any               `json:"config"`
	Enabled              bool                         `json:"enabled"`
	Status               string                       `json:"status"`
	CredentialConfigured bool                         `json:"credential_configured"`
	SyncCursorSet        bool                         `json:"sync_cursor_set"`
	LastAttemptAt        *time.Time                   `json:"last_attempt_at,omitempty"`
	LastSuccessAt        *time.Time                   `json:"last_success_at,omitempty"`
	LastFullSyncAt       *time.Time                   `json:"last_full_sync_at,omitempty"`
	StaleAfter           *time.Time                   `json:"stale_after,omitempty"`
	NextSyncAt           *time.Time                   `json:"next_sync_at,omitempty"`
	LastError            string                       `json:"last_error"`
	SyncIntervalMinutes  int                          `json:"sync_interval_minutes"`
	Capabilities         []AssetPlaneSourceCapability `json:"capabilities"`
}

type AssetPlaneSourceInput struct {
	SourceKey           string            `json:"source_key"`
	SourceKind          string            `json:"source_kind"`
	Name                string            `json:"name"`
	Config              map[string]any    `json:"config"`
	Credentials         map[string]string `json:"credentials"`
	ClearCredentials    bool              `json:"clear_credentials"`
	Enabled             *bool             `json:"enabled"`
	SyncIntervalMinutes int               `json:"sync_interval_minutes"`
}

type AssetPlaneSourceRun struct {
	ID         int64          `json:"id"`
	SourceID   int64          `json:"source_id"`
	Mode       string         `json:"mode"`
	Status     string         `json:"status"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
	DurationMS int            `json:"duration_ms"`
	Counts     map[string]int `json:"counts,omitempty"`
	Error      string         `json:"error"`
}

type AssetPlaneSyncSession struct {
	SourceID     int64
	RunID        int64
	OwnerScopeID int64
	Plane        string
	SourceKind   string
	StartedAt    time.Time
	Runtime      assetplane.SourceRuntime
	SyncInterval int
	LastFullSync *time.Time
}

type AssetPlaneDueSource struct {
	ID           int64
	OwnerScopeID int64
	Plane        string
	SourceKind   string
	SourceKey    string
}

type NetworkScopeInput struct {
	Name        string         `json:"name"`
	ScopeKind   string         `json:"scope_kind"`
	CIDRs       []string       `json:"cidrs"`
	Labels      map[string]any `json:"labels"`
	Provisional bool           `json:"provisional"`
	Status      string         `json:"status"`
}

func validPlaneSourceKind(plane, kind string) bool {
	switch plane + ":" + kind {
	case AssetPlaneIntranet + ":ad_directory",
		AssetPlaneIntranet + ":internal_scan",
		AssetPlaneCloud + ":entra_directory":
		return true
	default:
		return false
	}
}

type sourceCapabilitySpec struct {
	Key       string
	Supported bool
	Reason    string
}

func sourceConfigBoolDefault(value any, fallback bool) bool {
	if value == nil {
		return fallback
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n != 0
		}
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	}
	return fallback
}

func sourceCapabilitySpecs(kind string, config map[string]any) []sourceCapabilitySpec {
	switch kind {
	case "ad_directory":
		return []sourceCapabilitySpec{
			{Key: "ad_directory", Supported: true},
			{Key: "ad_acl", Supported: sourceConfigBoolDefault(config["collect_acl"], true), Reason: "ACL collection disabled in source config"},
			{Key: "ad_adcs", Supported: sourceConfigBoolDefault(config["collect_adcs"], true), Reason: "ADCS collection disabled in source config"},
			{Key: "ad_ou_gpo", Supported: sourceConfigBoolDefault(config["collect_ou_gpo"], true), Reason: "OU/GPO collection disabled in source config"},
		}
	case "internal_scan":
		return []sourceCapabilitySpec{{Key: "internal_scan", Supported: true}}
	case "entra_directory":
		return []sourceCapabilitySpec{
			{Key: "entra_directory", Supported: true},
			{Key: "entra_pim", Supported: sourceConfigBoolDefault(config["collect_pim"], true), Reason: "PIM collection disabled in source config"},
			{Key: "entra_conditional_access", Supported: sourceConfigBoolDefault(config["collect_conditional_access"], true), Reason: "Conditional Access collection disabled in source config"},
			{Key: "entra_rbac", Supported: sourceConfigBoolDefault(config["collect_azure_rbac"], true), Reason: "Azure RBAC collection disabled in source config"},
			{Key: "entra_intune", Supported: sourceConfigBoolDefault(config["collect_intune"], true), Reason: "Intune collection disabled in source config"},
			{Key: "entra_app_grants", Supported: sourceConfigBoolDefault(config["collect_app_grants"], true), Reason: "Application permission grant collection disabled in source config"},
			{Key: "entra_federation", Supported: sourceConfigBoolDefault(config["collect_federation"], true), Reason: "Federation and sync collection disabled in source config"},
			{Key: "entra_external_tenants", Supported: sourceConfigBoolDefault(config["collect_external_tenants"], true), Reason: "External tenant collection disabled in source config"},
		}
	default:
		return nil
	}
}

type storedSourceCapability struct {
	State       string
	LastSuccess sql.NullTime
	LastError   string
	Detail      []byte
}

func nullableTimeValue(value sql.NullTime) any {
	if !value.Valid {
		return nil
	}
	return value.Time
}

// syncSourceCapabilitiesTx keeps capability rows aligned with the source kind,
// configuration, enabled flag and sync lifecycle. Disabled capabilities remain
// present so the UI can distinguish "turned off" from "never configured".
func syncSourceCapabilitiesTx(tx *sql.Tx, sourceID int64, enabled bool, kind string, config map[string]any, reset bool, now time.Time) error {
	specs := sourceCapabilitySpecs(kind, config)
	if len(specs) == 0 {
		return nil
	}
	var sourceLastSuccess, sourceStaleAfter sql.NullTime
	if err := tx.QueryRow(`SELECT last_success_at, stale_after FROM asset_plane_sources WHERE id=$1`, sourceID).
		Scan(&sourceLastSuccess, &sourceStaleAfter); err != nil {
		return err
	}
	existing := map[string]storedSourceCapability{}
	rows, err := tx.Query(`SELECT capability_key, state, last_success_at, last_error, detail FROM asset_plane_capabilities WHERE source_id=$1`, sourceID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var key string
		var item storedSourceCapability
		if scanErr := rows.Scan(&key, &item.State, &item.LastSuccess, &item.LastError, &item.Detail); scanErr != nil {
			rows.Close()
			return scanErr
		}
		existing[key] = item
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	keep := make([]string, 0, len(specs))
	for _, spec := range specs {
		keep = append(keep, spec.Key)
	}
	if _, err := tx.Exec(`DELETE FROM asset_plane_capabilities WHERE source_id=$1 AND NOT (capability_key = ANY($2::text[]))`,
		sourceID, marshalStringArray(keep)); err != nil {
		return err
	}
	for _, spec := range specs {
		previous, hasPrevious := existing[spec.Key]
		state := ""
		lastSuccess := any(nil)
		lastError := ""
		detailRaw := []byte("{}")
		if hasPrevious {
			lastSuccess = nullableTimeValue(previous.LastSuccess)
			lastError = previous.LastError
			if len(previous.Detail) > 0 {
				detailRaw = previous.Detail
			}
		}
		switch {
		case !enabled:
			state = "disabled"
			lastError = ""
		case !spec.Supported:
			state = "unsupported"
			lastError = spec.Reason
		case kind == "internal_scan":
			state = "ready"
			lastSuccess = now
			lastError = ""
			detailRaw = []byte("{}")
		case reset || !hasPrevious:
			state = "configured_not_synced"
			lastSuccess = nil
			lastError = ""
			detailRaw = []byte("{}")
		default:
			state = previous.State
			switch state {
			case "", "not_configured", "disabled", "unsupported":
				if sourceLastSuccess.Valid {
					state = "ready"
					if sourceStaleAfter.Valid && sourceStaleAfter.Time.Before(now) {
						state = "stale"
					}
				} else {
					state = "configured_not_synced"
				}
				lastError = ""
			case "ready", "empty":
				if sourceStaleAfter.Valid && sourceStaleAfter.Time.Before(now) {
					state = "stale"
				}
			}
		}
		if _, err := tx.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, last_error, detail, updated_at)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,now())
ON CONFLICT (source_id, capability_key) DO UPDATE SET
    state=EXCLUDED.state,
    last_success_at=EXCLUDED.last_success_at,
    last_error=EXCLUDED.last_error,
    detail=EXCLUDED.detail,
    updated_at=now()`,
			sourceID, spec.Key, state, lastSuccess, lastError, string(detailRaw)); err != nil {
			return err
		}
	}
	return nil
}

func capabilityDetailInt(detail map[string]any, key string) (int, bool) {
	if detail == nil {
		return 0, false
	}
	value, ok := detail[key]
	if !ok {
		return 0, false
	}
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	default:
		return 0, false
	}
}

func capabilityResultIsEmpty(key string, detail map[string]any) bool {
	switch key {
	case "ad_directory":
		computers, ok1 := capabilityDetailInt(detail, "computers")
		users, ok2 := capabilityDetailInt(detail, "users")
		groups, ok3 := capabilityDetailInt(detail, "groups")
		return (ok1 || ok2 || ok3) && computers+users+groups == 0
	case "entra_directory":
		users, ok1 := capabilityDetailInt(detail, "users")
		groups, ok2 := capabilityDetailInt(detail, "groups")
		sps, ok3 := capabilityDetailInt(detail, "service_principals")
		apps, ok4 := capabilityDetailInt(detail, "applications")
		devices, ok5 := capabilityDetailInt(detail, "devices")
		return (ok1 || ok2 || ok3 || ok4 || ok5) && users+groups+sps+apps+devices == 0
	case "entra_pim":
		eligible, ok1 := capabilityDetailInt(detail, "eligible_count")
		active, ok2 := capabilityDetailInt(detail, "active_count")
		return (ok1 || ok2) && eligible+active == 0
	case "entra_conditional_access":
		count, ok := capabilityDetailInt(detail, "count")
		return ok && count == 0
	case "entra_intune":
		count, ok := capabilityDetailInt(detail, "managed_devices")
		return ok && count == 0
	case "entra_rbac":
		count, ok := capabilityDetailInt(detail, "assignment_count")
		return ok && count == 0
	case "ad_acl":
		count, ok := capabilityDetailInt(detail, "entries")
		return ok && count == 0
	case "ad_adcs":
		authorities, ok1 := capabilityDetailInt(detail, "authorities")
		templates, ok2 := capabilityDetailInt(detail, "templates")
		return (ok1 || ok2) && authorities+templates == 0
	case "ad_ou_gpo":
		ous, ok1 := capabilityDetailInt(detail, "ous")
		gpos, ok2 := capabilityDetailInt(detail, "gpos")
		return (ok1 || ok2) && ous+gpos == 0
	case "entra_app_grants":
		appGrants, ok1 := capabilityDetailInt(detail, "application_grants")
		delegated, ok2 := capabilityDetailInt(detail, "delegated_grants")
		return (ok1 || ok2) && appGrants+delegated == 0
	case "entra_federation":
		count, ok := capabilityDetailInt(detail, "configs")
		return ok && count == 0
	case "entra_external_tenants":
		count, ok := capabilityDetailInt(detail, "external_tenants")
		return ok && count == 0
	default:
		return false
	}
}

func rejectSecretConfig(config map[string]any) error {
	for key, value := range config {
		lower := strings.ToLower(key)
		if !strings.Contains(lower, "password") && !strings.Contains(lower, "secret") &&
			!strings.Contains(lower, "private_key") && !strings.Contains(lower, "token") &&
			!strings.Contains(lower, "api_key") && !strings.Contains(lower, "credential") {
			continue
		}
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		return fmt.Errorf("config.%s contains a secret; send it in credentials and keep it out of source config", key)
	}
	return nil
}

func cleanSourceConfig(config map[string]any) (map[string]any, error) {
	if config == nil {
		return map[string]any{}, nil
	}
	if err := rejectSecretConfig(config); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(config))
	for key, value := range config {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		out[trimmed] = value
	}
	return out, nil
}

func openPlaneCredentials(sealed string) (map[string]string, error) {
	out := map[string]string{}
	sealed = strings.TrimSpace(sealed)
	if sealed == "" {
		return out, nil
	}
	plain, err := openSecret(colAssetPlaneCredential, sealed)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(plain) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(plain), &out); err != nil {
		return nil, fmt.Errorf("parse asset plane credential: %w", err)
	}
	return out, nil
}

func sealPlaneCredentials(credentials map[string]string) (string, error) {
	clean := map[string]string{}
	for key, value := range credentials {
		key = strings.TrimSpace(key)
		if key == "" || strings.TrimSpace(value) == "" {
			continue
		}
		clean[key] = value
	}
	if len(clean) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "", err
	}
	return sealSecret(colAssetPlaneCredential, string(raw))
}

func sourceKeyForInput(plane, kind string, in AssetPlaneSourceInput) string {
	key := strings.TrimSpace(in.SourceKey)
	if key != "" {
		return key
	}
	switch kind {
	case "ad_directory":
		key = firstAnyString(in.Config["base_dn"], in.Config["url"], in.Config["server"])
	case "entra_directory":
		key = firstAnyString(in.Config["tenant_id"])
	case "internal_scan":
		key = "internal-scan"
	}
	if key == "" {
		key = kind
	}
	key = strings.ToLower(strings.TrimSpace(key))
	if len(key) > 200 {
		key = key[:200]
	}
	return key
}

func firstAnyString(values ...any) string {
	for _, value := range values {
		if value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text != "" {
			return text
		}
	}
	return ""
}

func sourceCredentialScope(kind string, config map[string]any) string {
	var keys []string
	switch kind {
	case "ad_directory":
		keys = []string{"url", "server", "bind_dn"}
	case "entra_directory":
		keys = []string{
			"tenant_id", "client_id", "cloud_environment",
			"token_url", "graph_base_url", "graph_resource",
			"arm_token_url", "arm_base_url", "arm_resource",
		}
	default:
		return kind
	}
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = firstAnyString(config[key])
	}
	raw, _ := json.Marshal(values)
	return kind + ":" + string(raw)
}

func sourceCredentialsReusable(previousKind string, previousConfig []byte, nextKind string, nextConfig map[string]any) bool {
	if previousKind != nextKind {
		return false
	}
	if previousKind == "internal_scan" {
		return true
	}
	oldConfig := map[string]any{}
	if len(previousConfig) > 0 {
		_ = json.Unmarshal(previousConfig, &oldConfig)
	}
	return sourceCredentialScope(previousKind, oldConfig) == sourceCredentialScope(nextKind, nextConfig)
}

func defaultSourceName(kind, key string) string {
	switch kind {
	case "ad_directory":
		return "AD 目录 · " + key
	case "entra_directory":
		return "Entra 目录 · " + key
	case "internal_scan":
		return "内网扫描"
	default:
		return key
	}
}

func (s *AssetPlaneStore) visibleSource(scope AssetOwnerScope, plane string, id int64, allowAll bool) (int64, error) {
	if id <= 0 {
		return 0, ErrAssetPlaneSourceNotFound
	}
	args := []any{id, plane}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	if scope.Kind == "all" && !allowAll {
		return 0, ErrAssetPlaneSourceNotFound
	}
	var scopeID int64
	err := s.db.QueryRow(`SELECT owner_scope_id FROM asset_plane_sources WHERE id=$1 AND plane=$2 AND `+pred, args...).Scan(&scopeID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAssetPlaneSourceNotFound
	}
	return scopeID, err
}

func (s *AssetPlaneStore) loadSourceDetail(queryer interface {
	QueryRow(query string, args ...any) *sql.Row
}, id int64, plane string) (*AssetPlaneSourceDetail, error) {
	var out AssetPlaneSourceDetail
	var configRaw, cursorRaw []byte
	var credential string
	var lastAttempt, lastSuccess, lastFull, staleAfter, nextSync sql.NullTime
	err := queryer.QueryRow(`
SELECT id, owner_scope_id, plane, source_kind, source_key, name, config, credential, enabled, status,
       sync_cursor, last_attempt_at, last_success_at, last_full_sync_at, stale_after, next_sync_at,
       last_error, sync_interval_minutes
FROM asset_plane_sources
WHERE id=$1 AND plane=$2`, id, plane).Scan(
		&out.ID, &out.OwnerScopeID, &out.Plane, &out.SourceKind, &out.SourceKey, &out.Name,
		&configRaw, &credential, &out.Enabled, &out.Status, &cursorRaw,
		&lastAttempt, &lastSuccess, &lastFull, &staleAfter, &nextSync,
		&out.LastError, &out.SyncIntervalMinutes,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneSourceNotFound
	}
	if err != nil {
		return nil, err
	}
	out.Config = map[string]any{}
	_ = json.Unmarshal(configRaw, &out.Config)
	out.CredentialConfigured = strings.TrimSpace(credential) != ""
	var cursor map[string]any
	_ = json.Unmarshal(cursorRaw, &cursor)
	out.SyncCursorSet = len(cursor) > 0
	out.LastAttemptAt = nullTimePtr(lastAttempt)
	out.LastSuccessAt = nullTimePtr(lastSuccess)
	out.LastFullSyncAt = nullTimePtr(lastFull)
	out.StaleAfter = nullTimePtr(staleAfter)
	out.NextSyncAt = nullTimePtr(nextSync)
	out.Capabilities = make([]AssetPlaneSourceCapability, 0)
	rows, err := s.db.Query(`
SELECT capability_key, state, last_success_at, last_error, detail
FROM asset_plane_capabilities WHERE source_id=$1 ORDER BY capability_key`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var item AssetPlaneSourceCapability
			var last sql.NullTime
			var detailRaw []byte
			if scanErr := rows.Scan(&item.Key, &item.State, &last, &item.LastError, &detailRaw); scanErr != nil {
				return nil, scanErr
			}
			item.LastSuccessAt = nullTimePtr(last)
			if len(detailRaw) > 0 {
				item.Detail = map[string]any{}
				_ = json.Unmarshal(detailRaw, &item.Detail)
			}
			if out.Enabled {
				item.State = effectiveCapabilityState(item.State, staleAfter, time.Now().UTC())
			}
			out.Capabilities = append(out.Capabilities, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if out.Status == "ready" && out.StaleAfter != nil && out.StaleAfter.Before(time.Now()) {
		out.Status = "stale"
	}
	return &out, nil
}

func (s *AssetPlaneStore) ListSourceDetails(scope AssetOwnerScope, plane string) ([]AssetPlaneSourceDetail, error) {
	if !validAssetPlane(plane) {
		return nil, fmt.Errorf("invalid asset plane %q", plane)
	}
	args := []any{plane}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	rows, err := s.db.Query(`SELECT id FROM asset_plane_sources WHERE plane=$1 AND `+pred+` ORDER BY name, id`, args...)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]AssetPlaneSourceDetail, 0, len(ids))
	for _, id := range ids {
		detail, err := s.loadSourceDetail(s.db, id, plane)
		if err != nil {
			return nil, err
		}
		out = append(out, *detail)
	}
	return out, nil
}

func (s *AssetPlaneStore) GetSourceDetail(scope AssetOwnerScope, plane string, id int64) (*AssetPlaneSourceDetail, error) {
	if _, err := s.visibleSource(scope, plane, id, true); err != nil {
		return nil, err
	}
	return s.loadSourceDetail(s.db, id, plane)
}

func (s *AssetPlaneStore) SaveSource(scope AssetOwnerScope, plane string, id int64, in AssetPlaneSourceInput) (*AssetPlaneSourceDetail, error) {
	if !validAssetPlane(plane) || (scope.Kind != "company" && scope.Kind != "unassigned") {
		return nil, fmt.Errorf("a concrete owner scope is required")
	}
	if plane == AssetPlaneIntranet {
		if scope.Kind != "company" {
			return nil, ErrIntranetCompanyRequired
		}
		if err := requireIntranetCompanyScope(s.db, scope.ID); err != nil {
			return nil, err
		}
	}
	if !validPlaneSourceKind(plane, in.SourceKind) {
		return nil, fmt.Errorf("source_kind %q is not supported in plane %s", in.SourceKind, plane)
	}
	config, err := cleanSourceConfig(in.Config)
	if err != nil {
		return nil, err
	}
	if in.SyncIntervalMinutes < 0 || in.SyncIntervalMinutes > 43200 {
		return nil, errors.New("sync_interval_minutes must be between 0 and 43200")
	}
	sourceKey := sourceKeyForInput(plane, in.SourceKind, in)
	if sourceKey == "" {
		return nil, errors.New("source_key is required")
	}
	existingCreds := map[string]string{}
	var existingSealed string
	var existingScopeID int64
	var (
		existingKind      string
		existingKey       string
		existingStatus    string
		existingConfigRaw []byte
		existingStale     sql.NullTime
	)
	if id > 0 {
		var err error
		existingScopeID, err = s.visibleSource(scope, plane, id, false)
		if err != nil {
			return nil, err
		}
		if err := s.db.QueryRow(`
SELECT credential, source_kind, source_key, status, config, stale_after
FROM asset_plane_sources WHERE id=$1`, id).Scan(
			&existingSealed, &existingKind, &existingKey, &existingStatus,
			&existingConfigRaw, &existingStale,
		); err != nil {
			return nil, err
		}
		existingCreds, err = openPlaneCredentials(existingSealed)
		if err != nil {
			return nil, err
		}
		if !sourceCredentialsReusable(existingKind, existingConfigRaw, in.SourceKind, config) {
			existingCreds = map[string]string{}
		}
	} else {
		existingScopeID = scope.ID
	}
	credentials := map[string]string{}
	if !in.ClearCredentials {
		for k, v := range existingCreds {
			credentials[k] = v
		}
	}
	for k, v := range in.Credentials {
		k = strings.TrimSpace(k)
		if k == "" || strings.TrimSpace(v) == "" {
			continue
		}
		credentials[k] = v
	}
	if in.SourceKind != "internal_scan" && len(credentials) == 0 {
		return nil, errors.New("credentials are required for this source")
	}
	testRuntime := assetplane.SourceRuntime{
		Plane: plane, SourceKind: in.SourceKind, SourceKey: sourceKey, Config: config, Credentials: credentials,
	}
	if in.SourceKind == "ad_directory" {
		if _, err := assetplane.ParseLDAPOptions(testRuntime); err != nil {
			return nil, err
		}
	}
	if in.SourceKind == "entra_directory" {
		if _, err := assetplane.ParseEntraOptions(testRuntime); err != nil {
			return nil, err
		}
	}
	sealed, err := sealPlaneCredentials(credentials)
	if err != nil {
		return nil, err
	}
	configRaw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = defaultSourceName(in.SourceKind, sourceKey)
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := time.Now().UTC()
	materialChanged := id == 0 || existingKind != in.SourceKind || existingKey != sourceKey ||
		!jsonMapsEqual(existingConfigRaw, configRaw) || !stringMapsEqual(existingCreds, credentials)
	if id > 0 && existingStatus == "syncing" && (materialChanged || !enabled) {
		return nil, ErrAssetPlaneSourceBusy
	}
	status := "configured_not_synced"
	if !enabled {
		status = "disabled"
	} else if id > 0 && existingStatus == "syncing" {
		status = "syncing"
	} else if in.SourceKind == "internal_scan" {
		status = "ready"
	} else if id > 0 && !materialChanged && existingStatus != "" && existingStatus != "disabled" {
		status = existingStatus
		if status == "ready" && existingStale.Valid && existingStale.Time.Before(now) {
			status = "stale"
		}
	}
	var nextSync any
	if enabled && in.SyncIntervalMinutes > 0 {
		nextSync = now.Add(time.Duration(in.SyncIntervalMinutes) * time.Minute)
	}
	resetCapabilities := materialChanged || (id > 0 && existingStatus == "disabled" && enabled)
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if id == 0 {
		err = tx.QueryRow(`
INSERT INTO asset_plane_sources(owner_scope_id, plane, source_kind, source_key, name, config, credential,
                                enabled, status, sync_interval_minutes, next_sync_at)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11)
RETURNING id`,
			existingScopeID, plane, in.SourceKind, sourceKey, name, string(configRaw), sealed,
			enabled, status, in.SyncIntervalMinutes, nextSync).Scan(&id)
	} else {
		res, execErr := tx.Exec(`
UPDATE asset_plane_sources
SET source_kind=$2, source_key=$3, name=$4, config=$5::jsonb, credential=$6,
    enabled=$7, status=$8, sync_interval_minutes=$9, next_sync_at=$10,
    sync_cursor=CASE WHEN $12 THEN '{}'::jsonb ELSE sync_cursor END,
    last_success_at=CASE WHEN $12 THEN NULL ELSE last_success_at END,
    last_full_sync_at=CASE WHEN $12 THEN NULL ELSE last_full_sync_at END,
    stale_after=CASE WHEN $12 THEN NULL ELSE stale_after END,
    last_error=CASE WHEN $8='disabled' THEN last_error ELSE '' END,
    updated_at=now()
WHERE id=$1 AND owner_scope_id=$11`,
			id, in.SourceKind, sourceKey, name, string(configRaw), sealed,
			enabled, status, in.SyncIntervalMinutes, nextSync, existingScopeID, materialChanged)
		err = execErr
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				return nil, ErrAssetPlaneSourceNotFound
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if err := syncSourceCapabilitiesTx(tx, id, enabled, in.SourceKind, config, resetCapabilities, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.loadSourceDetail(s.db, id, plane)
}

func jsonMapsEqual(raw []byte, next []byte) bool {
	var left, right map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &left)
	}
	if len(next) > 0 {
		_ = json.Unmarshal(next, &right)
	}
	leftRaw, _ := json.Marshal(left)
	rightRaw, _ := json.Marshal(right)
	return string(leftRaw) == string(rightRaw)
}

func stringMapsEqual(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func (s *AssetPlaneStore) SetSourceEnabled(scope AssetOwnerScope, plane string, id int64, enabled bool) (*AssetPlaneSourceDetail, error) {
	scopeID, err := s.visibleSource(scope, plane, id, false)
	if err != nil {
		return nil, err
	}
	var (
		existingStatus string
		sourceKind     string
		configRaw      []byte
		lastSuccess    sql.NullTime
		staleAfter     sql.NullTime
	)
	if err := s.db.QueryRow(`
SELECT status, source_kind, config, last_success_at, stale_after
FROM asset_plane_sources WHERE id=$1 AND owner_scope_id=$2`, id, scopeID).
		Scan(&existingStatus, &sourceKind, &configRaw, &lastSuccess, &staleAfter); err != nil {
		return nil, err
	}
	if existingStatus == "syncing" {
		return nil, ErrAssetPlaneSourceBusy
	}
	now := time.Now().UTC()
	status := "configured_not_synced"
	if !enabled {
		status = "disabled"
	} else if sourceKind == "internal_scan" {
		status = "ready"
	} else if lastSuccess.Valid {
		status = "ready"
		if staleAfter.Valid && staleAfter.Time.Before(now) {
			status = "stale"
		}
	}
	config := map[string]any{}
	if len(configRaw) > 0 {
		_ = json.Unmarshal(configRaw, &config)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`
UPDATE asset_plane_sources
SET enabled=$2, status=$3,
    next_sync_at=CASE WHEN $2 AND sync_interval_minutes > 0
                      THEN $5::timestamptz + make_interval(mins => sync_interval_minutes)
                      ELSE NULL END,
    updated_at=now()
WHERE id=$1 AND owner_scope_id=$4`, id, enabled, status, scopeID, now); err != nil {
		return nil, err
	}
	if err := syncSourceCapabilitiesTx(tx, id, enabled, sourceKind, config, false, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.loadSourceDetail(s.db, id, plane)
}

func (s *AssetPlaneStore) sourceRuntimeFromRow(id int64, scopeID int64, plane, kind, key, name string, enabled bool, configRaw, cursorRaw []byte, sealed string) (assetplane.SourceRuntime, error) {
	runtime := assetplane.SourceRuntime{
		ID: id, OwnerScopeID: scopeID, Plane: plane, SourceKind: kind, SourceKey: key, Name: name,
		Enabled: enabled, Config: map[string]any{}, Cursor: map[string]any{},
	}
	if len(configRaw) > 0 {
		_ = json.Unmarshal(configRaw, &runtime.Config)
	}
	if len(cursorRaw) > 0 {
		_ = json.Unmarshal(cursorRaw, &runtime.Cursor)
	}
	creds, err := openPlaneCredentials(sealed)
	if err != nil {
		return runtime, err
	}
	runtime.Credentials = creds
	runtime.CredentialSet = len(creds) > 0
	return runtime, nil
}

func (s *AssetPlaneStore) LoadSourceRuntime(scope AssetOwnerScope, plane string, id int64) (*assetplane.SourceRuntime, error) {
	scopeID, err := s.visibleSource(scope, plane, id, false)
	if err != nil {
		return nil, err
	}
	return s.loadSourceRuntimeByID(id, scopeID, plane)
}

func (s *AssetPlaneStore) loadSourceRuntimeByID(id, scopeID int64, plane string) (*assetplane.SourceRuntime, error) {
	var kind, key, name string
	var enabled bool
	var configRaw, cursorRaw []byte
	var sealed string
	err := s.db.QueryRow(`
SELECT source_kind, source_key, name, enabled, config, sync_cursor, credential
FROM asset_plane_sources WHERE id=$1 AND owner_scope_id=$2 AND plane=$3`, id, scopeID, plane).
		Scan(&kind, &key, &name, &enabled, &configRaw, &cursorRaw, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneSourceNotFound
	}
	if err != nil {
		return nil, err
	}
	runtime, err := s.sourceRuntimeFromRow(id, scopeID, plane, kind, key, name, enabled, configRaw, cursorRaw, sealed)
	if err != nil {
		return nil, err
	}
	return &runtime, nil
}

func (s *AssetPlaneStore) BeginSourceSync(scope AssetOwnerScope, plane string, id int64, mode string) (*AssetPlaneSyncSession, error) {
	scopeID, err := s.visibleSource(scope, plane, id, false)
	if err != nil {
		return nil, err
	}
	return s.beginSourceSyncByID(scopeID, plane, id, mode)
}

func (s *AssetPlaneStore) BeginScheduledSourceSync(ref AssetPlaneDueSource) (*AssetPlaneSyncSession, error) {
	return s.beginSourceSyncByID(ref.OwnerScopeID, ref.Plane, ref.ID, "scheduled")
}

func (s *AssetPlaneStore) beginSourceSyncByID(scopeID int64, plane string, id int64, mode string) (*AssetPlaneSyncSession, error) {
	if mode == "" {
		mode = "manual"
	}
	if mode != "manual" && mode != "scheduled" && mode != "full" && mode != "incremental" {
		return nil, fmt.Errorf("invalid sync mode %q", mode)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	var (
		enabled              bool
		status               string
		kind, key, name      string
		configRaw, cursorRaw []byte
		credential           string
		interval             int
		lastFull             sql.NullTime
	)
	err = tx.QueryRow(`
SELECT enabled, status, source_kind, source_key, name, config, sync_cursor, credential,
       sync_interval_minutes, last_full_sync_at
FROM asset_plane_sources
WHERE id=$1 AND owner_scope_id=$2 AND plane=$3
FOR UPDATE`, id, scopeID, plane).Scan(&enabled, &status, &kind, &key, &name, &configRaw, &cursorRaw, &credential, &interval, &lastFull)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneSourceNotFound
	}
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, errors.New("source is disabled")
	}
	if status == "syncing" {
		return nil, ErrAssetPlaneSourceBusy
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(`
UPDATE asset_plane_sources
SET status='syncing', last_attempt_at=$2, last_error='', next_sync_at=NULL, updated_at=now()
WHERE id=$1`, id, now); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_capabilities
SET state='syncing', last_error='', updated_at=now()
WHERE source_id=$1 AND state NOT IN ('disabled', 'unsupported')`, id); err != nil {
		return nil, err
	}
	var runID int64
	if err := tx.QueryRow(`
INSERT INTO asset_plane_source_runs(source_id, mode, status, started_at)
VALUES ($1,$2,'running',$3) RETURNING id`, id, mode, now).Scan(&runID); err != nil {
		return nil, err
	}
	runtime, err := s.sourceRuntimeFromRow(id, scopeID, plane, kind, key, name, enabled, configRaw, cursorRaw, credential)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &AssetPlaneSyncSession{
		SourceID: id, RunID: runID, OwnerScopeID: scopeID, Plane: plane, SourceKind: kind,
		StartedAt: now, Runtime: runtime, SyncInterval: interval, LastFullSync: nullTimePtr(lastFull),
	}, nil
}

// RecoverInterruptedSourceSyncs clears a permanent "syncing" state left by a
// process crash or restart. Completed snapshots and cursors are preserved.
func (s *AssetPlaneStore) RecoverInterruptedSourceSyncs() (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	const reason = "sync interrupted by server restart"
	if _, err := tx.Exec(`
UPDATE asset_plane_source_runs
SET status='failed', finished_at=now(),
    duration_ms=GREATEST(0, (EXTRACT(EPOCH FROM (now()-started_at))*1000)::int),
    error=CASE WHEN error='' THEN $1 ELSE error END
WHERE status='running'`, reason); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_capabilities
SET state='error', last_error=$1, updated_at=now()
WHERE state='syncing'
  AND source_id IN (SELECT id FROM asset_plane_sources WHERE status='syncing')`, reason); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`
UPDATE asset_plane_sources
SET status=CASE
        WHEN last_success_at IS NULL THEN 'configured_not_synced'
        WHEN stale_after IS NOT NULL AND stale_after < now() THEN 'stale'
        ELSE 'ready'
    END,
    last_error=CASE WHEN last_error='' THEN $1 ELSE last_error END,
    next_sync_at=CASE WHEN sync_interval_minutes > 0
                      THEN now() + make_interval(mins => sync_interval_minutes)
                      ELSE NULL END,
    updated_at=now()
WHERE status='syncing'`, reason)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(affected), nil
}

func (s *AssetPlaneStore) FailSourceSync(session *AssetPlaneSyncSession, syncErr error, counts map[string]int, duration time.Duration) error {
	if session == nil {
		return errors.New("sync session is required")
	}
	msg := ""
	if syncErr != nil {
		msg = syncErr.Error()
	}
	msg = assetplane.RedactSecrets(msg, session.Runtime.Credentials)
	rawCounts, _ := json.Marshal(counts)
	if len(rawCounts) == 0 {
		rawCounts = []byte("{}")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`
UPDATE asset_plane_sources
SET status='error', last_error=$2,
    next_sync_at=CASE WHEN sync_interval_minutes > 0
                      THEN now() + make_interval(mins => sync_interval_minutes)
                      ELSE NULL END,
    updated_at=now()
WHERE id=$1`, session.SourceID, msg); err != nil {
		return err
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_source_runs
SET status='failed', finished_at=now(), duration_ms=$2, counts=$3::jsonb, error=$4
WHERE id=$1`, session.RunID, int(duration.Milliseconds()), string(rawCounts), msg); err != nil {
		return err
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_capabilities
SET state='error', last_error=$2, updated_at=now()
WHERE source_id=$1 AND state NOT IN ('disabled', 'unsupported')`, session.SourceID, msg); err != nil {
		return err
	}
	for _, spec := range sourceCapabilitySpecs(session.SourceKind, session.Runtime.Config) {
		state, lastErr := "error", msg
		if !spec.Supported {
			state, lastErr = "unsupported", spec.Reason
		}
		if _, err := tx.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_error, updated_at)
VALUES ($1,$2,$3,$4,now())
ON CONFLICT (source_id, capability_key) DO UPDATE SET
    state=EXCLUDED.state, last_error=EXCLUDED.last_error, updated_at=now()`,
			session.SourceID, spec.Key, state, lastErr); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *AssetPlaneStore) CompleteSourceSync(session *AssetPlaneSyncSession, mode string, counts map[string]int, cursor map[string]any, caps []assetplane.CapabilityResult, duration time.Duration) (*AssetPlaneSourceDetail, error) {
	if session == nil {
		return nil, errors.New("sync session is required")
	}
	if mode == "" {
		mode = "manual"
	}
	now := time.Now().UTC()
	rawCounts, _ := json.Marshal(counts)
	if len(rawCounts) == 0 {
		rawCounts = []byte("{}")
	}
	cursorRaw, _ := json.Marshal(cursor)
	if len(cursorRaw) == 0 || string(cursorRaw) == "null" {
		cursorRaw = []byte("{}")
	}
	staleWindow := 24 * time.Hour
	if session.SyncInterval > 0 {
		window := time.Duration(session.SyncInterval) * time.Minute * 2
		if window > staleWindow {
			staleWindow = window
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	var nextSync any
	if session.SyncInterval > 0 {
		nextSync = now.Add(time.Duration(session.SyncInterval) * time.Minute)
	}
	fullAt := any(nil)
	if mode == "full" {
		fullAt = now
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_sources
SET status='ready', last_success_at=$2, stale_after=$3, last_error='',
    sync_cursor=$4::jsonb, last_full_sync_at=COALESCE($5::timestamptz, last_full_sync_at),
    next_sync_at=$6, updated_at=now()
WHERE id=$1`, session.SourceID, now, now.Add(staleWindow), string(cursorRaw), fullAt, nextSync); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_source_runs
SET status='succeeded', finished_at=now(), duration_ms=$2, counts=$3::jsonb, cursor=$4::jsonb, error=''
WHERE id=$1`, session.RunID, int(duration.Milliseconds()), string(rawCounts), string(cursorRaw)); err != nil {
		return nil, err
	}
	capByKey := map[string]assetplane.CapabilityResult{}
	for _, cap := range caps {
		capByKey[cap.Key] = cap
	}
	specs := sourceCapabilitySpecs(session.SourceKind, session.Runtime.Config)
	keep := make([]string, 0, len(specs))
	for _, spec := range specs {
		keep = append(keep, spec.Key)
	}
	if len(keep) > 0 {
		if _, err := tx.Exec(`DELETE FROM asset_plane_capabilities WHERE source_id=$1 AND NOT (capability_key = ANY($2::text[]))`,
			session.SourceID, marshalStringArray(keep)); err != nil {
			return nil, err
		}
	}
	for _, spec := range specs {
		key := spec.Key
		cap, ok := capByKey[key]
		if !ok {
			cap = assetplane.CapabilityResult{Key: key, State: "ready"}
		}
		state := cap.State
		if state == "" {
			state = "ready"
		}
		if !spec.Supported {
			state = "unsupported"
			if cap.LastError == "" {
				cap.LastError = spec.Reason
			}
		} else if key != "internal_scan" && state == "ready" && capabilityResultIsEmpty(key, cap.Detail) {
			state = "empty"
		}
		if key == "internal_scan" {
			state = "ready"
		}
		var lastSuccess any
		if state == "ready" || state == "empty" {
			lastSuccess = now
		}
		detailRaw, _ := json.Marshal(cap.Detail)
		if len(detailRaw) == 0 || string(detailRaw) == "null" {
			detailRaw = []byte("{}")
		}
		lastError := assetplane.RedactSecrets(cap.LastError, session.Runtime.Credentials)
		if _, err := tx.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, last_error, detail, updated_at)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,now())
ON CONFLICT (source_id, capability_key) DO UPDATE SET
    state=EXCLUDED.state,
    last_success_at=CASE WHEN EXCLUDED.last_success_at IS NOT NULL THEN EXCLUDED.last_success_at ELSE asset_plane_capabilities.last_success_at END,
    last_error=EXCLUDED.last_error,
    detail=EXCLUDED.detail,
    updated_at=now()`,
			session.SourceID, key, state, lastSuccess, lastError, string(detailRaw)); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.loadSourceDetail(s.db, session.SourceID, session.Plane)
}

func (s *AssetPlaneStore) ListSourceRuns(scope AssetOwnerScope, plane string, sourceID int64, limit int) ([]AssetPlaneSourceRun, error) {
	if _, err := s.visibleSource(scope, plane, sourceID, true); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`
SELECT id, source_id, mode, status, started_at, finished_at, duration_ms, counts, error
FROM asset_plane_source_runs
WHERE source_id=$1
ORDER BY started_at DESC, id DESC
LIMIT $2`, sourceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneSourceRun, 0)
	for rows.Next() {
		var run AssetPlaneSourceRun
		var finished sql.NullTime
		var countsRaw []byte
		if err := rows.Scan(&run.ID, &run.SourceID, &run.Mode, &run.Status, &run.StartedAt, &finished, &run.DurationMS, &countsRaw, &run.Error); err != nil {
			return nil, err
		}
		run.FinishedAt = nullTimePtr(finished)
		run.Counts = map[string]int{}
		_ = json.Unmarshal(countsRaw, &run.Counts)
		out = append(out, run)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) NextDueSources(now time.Time, limit int) ([]AssetPlaneDueSource, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.db.Query(`
SELECT id, owner_scope_id, plane, source_kind, source_key
FROM asset_plane_sources
WHERE enabled AND status <> 'syncing' AND sync_interval_minutes > 0
  AND (next_sync_at IS NULL OR next_sync_at <= $1)
ORDER BY COALESCE(next_sync_at, now()), id
LIMIT $2`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneDueSource, 0)
	for rows.Next() {
		var item AssetPlaneDueSource
		if err := rows.Scan(&item.ID, &item.OwnerScopeID, &item.Plane, &item.SourceKind, &item.SourceKey); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) MarkSourceCapability(scopeID int64, plane, sourceKind, capabilityKey, state, lastErr string) error {
	if state == "" {
		state = "ready"
	}
	var lastSuccess any
	if state == "ready" {
		lastSuccess = time.Now().UTC()
	}
	_, err := s.db.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, last_error, updated_at)
SELECT id, $4, $5, $6, $7, now()
FROM asset_plane_sources
WHERE owner_scope_id=$1 AND plane=$2 AND source_kind=$3
ORDER BY enabled DESC, id
LIMIT 1
ON CONFLICT (source_id, capability_key) DO UPDATE SET
    state=EXCLUDED.state, last_success_at=COALESCE(EXCLUDED.last_success_at, asset_plane_capabilities.last_success_at),
    last_error=EXCLUDED.last_error, updated_at=now()`,
		scopeID, plane, sourceKind, capabilityKey, state, lastSuccess, lastErr)
	return err
}

func ensureInternalScanSourceTx(tx *sql.Tx, scopeID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(`
SELECT id FROM asset_plane_sources
WHERE owner_scope_id=$1 AND plane='intranet' AND source_kind='internal_scan' AND source_key='internal-scan'
ORDER BY id LIMIT 1`, scopeID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	now := time.Now().UTC()
	if err := tx.QueryRow(`
INSERT INTO asset_plane_sources(owner_scope_id, plane, source_kind, source_key, name, config, enabled, status,
                                last_attempt_at, last_success_at, stale_after)
VALUES ($1,'intranet','internal_scan','internal-scan','内网扫描','{}'::jsonb,true,'ready',$2,$2,$3)
ON CONFLICT (owner_scope_id, plane, source_kind, source_key) DO UPDATE SET
    enabled=true, status='ready', last_attempt_at=EXCLUDED.last_attempt_at,
    last_success_at=EXCLUDED.last_success_at, stale_after=EXCLUDED.stale_after,
    last_error='', updated_at=now()
RETURNING id`, scopeID, now, now.Add(24*time.Hour)).Scan(&id); err != nil {
		return 0, err
	}
	_, _ = tx.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, updated_at)
VALUES ($1,'internal_scan','ready',$2,now())
ON CONFLICT (source_id, capability_key) DO UPDATE SET state='ready', last_success_at=$2, updated_at=now()`, id, now)
	return id, nil
}

func validateNetworkCIDRs(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q", raw)
		}
		normalized := network.String()
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		out = append(out, normalized)
	}
	sort.Strings(out)
	return out, nil
}

func networkScopeKey(name string, cidrs []string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.Join(cidrs, ",")))
	return "scope:" + hex.EncodeToString(sum[:12])
}

func (s *AssetPlaneStore) ListNetworkScopes(scope AssetOwnerScope, includeArchived bool) ([]AssetPlaneNetworkScope, error) {
	args := []any{}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	if !includeArchived {
		pred += " AND status <> 'archived'"
	}
	rows, err := s.db.Query(`
SELECT id, name, scope_kind, COALESCE(array_to_json(cidrs)::text, '[]'),
       status, provisional, source_kind, COALESCE(labels, '{}'::jsonb)::text
FROM network_scopes
WHERE `+pred+`
ORDER BY provisional DESC, name, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneNetworkScope, 0)
	for rows.Next() {
		var item AssetPlaneNetworkScope
		var cidrsRaw, labelsRaw string
		if err := rows.Scan(&item.ID, &item.Name, &item.ScopeKind, &cidrsRaw, &item.Status, &item.Provisional, &item.SourceKind, &labelsRaw); err != nil {
			return nil, err
		}
		item.CIDRs = decodeJSONStringArray(cidrsRaw)
		if item.CIDRs == nil {
			item.CIDRs = []string{}
		}
		if strings.TrimSpace(labelsRaw) != "" {
			_ = json.Unmarshal([]byte(labelsRaw), &item.Labels)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) SaveNetworkScope(scope AssetOwnerScope, id int64, in NetworkScopeInput) (*AssetPlaneNetworkScope, error) {
	if scope.Kind != "company" && scope.Kind != "unassigned" {
		return nil, errors.New("a concrete owner scope is required")
	}
	if scope.Kind != "company" {
		return nil, ErrIntranetCompanyRequired
	}
	if err := requireIntranetCompanyScope(s.db, scope.ID); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errors.New("name is required")
	}
	if len(name) > 200 {
		name = name[:200]
	}
	scopeKind := strings.TrimSpace(in.ScopeKind)
	if scopeKind == "" {
		scopeKind = "manual"
	}
	switch scopeKind {
	case "site", "vlan", "vrf", "scan_source", "manual", "unknown":
	default:
		return nil, fmt.Errorf("invalid scope_kind %q", scopeKind)
	}
	cidrs, err := validateNetworkCIDRs(in.CIDRs)
	if err != nil {
		return nil, err
	}
	if len(cidrs) == 0 {
		return nil, errors.New("at least one CIDR is required")
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		if in.Provisional {
			status = "needs_confirmation"
		} else {
			status = "active"
		}
	}
	if status != "active" && status != "needs_confirmation" && status != "archived" {
		return nil, fmt.Errorf("invalid network scope status %q", status)
	}
	var labelsArg any
	if in.Labels != nil {
		labelsRaw, _ := json.Marshal(in.Labels)
		if len(labelsRaw) == 0 || string(labelsRaw) == "null" {
			labelsRaw = []byte("{}")
		}
		labelsArg = string(labelsRaw)
	}
	created := id == 0
	if created {
		key := networkScopeKey(name, cidrs)
		err = s.db.QueryRow(`
INSERT INTO network_scopes(owner_scope_id, scope_key, name, scope_kind, cidrs, labels, provisional, status, source_kind, source_ref)
VALUES ($1,$2,$3,$4,$5::text[],COALESCE($6::jsonb,'{}'::jsonb),$7,$8,'manual','')
ON CONFLICT (owner_scope_id, scope_key) DO UPDATE SET
    name=EXCLUDED.name, scope_kind=EXCLUDED.scope_kind, cidrs=EXCLUDED.cidrs,
    labels=COALESCE($6::jsonb, network_scopes.labels), provisional=EXCLUDED.provisional,
    status=EXCLUDED.status, updated_at=now()
RETURNING id`,
			scope.ID, key, name, scopeKind, marshalStringArray(cidrs), labelsArg, in.Provisional, status).Scan(&id)
	} else {
		res, execErr := s.db.Exec(`
UPDATE network_scopes
SET name=$2, scope_kind=$3, cidrs=$4::text[], labels=COALESCE($5::jsonb, labels),
    provisional=$6, status=$7, updated_at=now()
WHERE id=$1 AND owner_scope_id=$8`,
			id, name, scopeKind, marshalStringArray(cidrs), labelsArg, in.Provisional, status, scope.ID)
		err = execErr
		if err == nil {
			if n, _ := res.RowsAffected(); n == 0 {
				return nil, ErrNetworkScopeNotFound
			}
		}
	}
	if err != nil {
		return nil, err
	}
	action := "network_scope_create"
	if !created {
		action = "network_scope_update"
	}
	detail, _ := json.Marshal(map[string]any{"name": name, "cidrs": cidrs, "status": status})
	_, _ = s.db.Exec(`
INSERT INTO asset_scope_audit(action, to_owner_scope_id, actor, detail)
VALUES ($1,$2,'api',$3::jsonb)`, action, scope.ID, string(detail))
	scopes, err := s.ListNetworkScopes(scope, true)
	if err != nil {
		return nil, err
	}
	for i := range scopes {
		if scopes[i].ID == id {
			return &scopes[i], nil
		}
	}
	return nil, ErrNetworkScopeNotFound
}

func (s *AssetPlaneStore) ConfirmNetworkScope(scope AssetOwnerScope, id int64, in NetworkScopeInput) (*AssetPlaneNetworkScope, error) {
	existing, err := s.GetNetworkScope(scope, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = existing.Name
	}
	if len(in.CIDRs) == 0 {
		in.CIDRs = existing.CIDRs
	}
	if strings.TrimSpace(in.ScopeKind) == "" {
		in.ScopeKind = existing.ScopeKind
	}
	if in.Status == "" {
		in.Status = "active"
	}
	in.Provisional = false
	if in.Status == "needs_confirmation" {
		in.Status = "active"
	}
	saved, err := s.SaveNetworkScope(scope, id, in)
	if err != nil {
		return nil, err
	}
	detail, _ := json.Marshal(map[string]any{"name": saved.Name, "cidrs": saved.CIDRs})
	_, _ = s.db.Exec(`
INSERT INTO asset_scope_audit(action, to_owner_scope_id, actor, detail)
VALUES ('network_scope_confirm',$1,'api',$2::jsonb)`, scope.ID, string(detail))
	return saved, nil
}

func (s *AssetPlaneStore) GetNetworkScope(scope AssetOwnerScope, id int64) (*AssetPlaneNetworkScope, error) {
	if id <= 0 || (scope.Kind != "company" && scope.Kind != "unassigned" && scope.Kind != "all") {
		return nil, ErrNetworkScopeNotFound
	}
	args := []any{id}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	var item AssetPlaneNetworkScope
	var cidrsRaw string
	var labelsRaw []byte
	err := s.db.QueryRow(`
SELECT id, name, scope_kind, COALESCE(array_to_json(cidrs)::text, '[]'),
       status, provisional, source_kind, labels
FROM network_scopes
WHERE id=$1 AND `+pred, args...).Scan(
		&item.ID, &item.Name, &item.ScopeKind, &cidrsRaw, &item.Status,
		&item.Provisional, &item.SourceKind, &labelsRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNetworkScopeNotFound
	}
	if err != nil {
		return nil, err
	}
	item.CIDRs = decodeJSONStringArray(cidrsRaw)
	if item.CIDRs == nil {
		item.CIDRs = []string{}
	}
	item.Labels = map[string]any{}
	_ = json.Unmarshal(labelsRaw, &item.Labels)
	return &item, nil
}

func resolveNetworkScopeTx(tx *sql.Tx, scopeID int64, ip string, sourceKind, sourceRef, suggestedCIDR string) (int64, error) {
	parsedIP := net.ParseIP(strings.TrimSpace(ip))
	if parsedIP == nil {
		return 0, nil
	}
	var id int64
	err := tx.QueryRow(`
SELECT id FROM network_scopes
WHERE owner_scope_id=$1 AND status <> 'archived'
  AND EXISTS (
      SELECT 1 FROM unnest(cidrs) c
      WHERE $2::inet <<= c::cidr
  )
ORDER BY (
  SELECT max(masklen(c::cidr)) FROM unnest(cidrs) c WHERE $2::inet <<= c::cidr
) DESC, id
LIMIT 1`, scopeID, parsedIP.String()).Scan(&id)
	if err == nil {
		_, _ = tx.Exec(`UPDATE network_scopes SET last_seen=GREATEST(last_seen,$2), updated_at=now() WHERE id=$1`, id, time.Now().UTC())
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	cidr := ""
	if raw := strings.TrimSpace(suggestedCIDR); raw != "" {
		if _, network, parseErr := net.ParseCIDR(raw); parseErr == nil {
			cidr = network.String()
		}
	}
	if cidr == "" {
		if parsedIP.To4() != nil {
			cidr = parsedIP.Mask(net.CIDRMask(24, 32)).String() + "/24"
		} else {
			cidr = parsedIP.Mask(net.CIDRMask(64, 128)).String() + "/64"
		}
	}
	key := "provisional:" + cidr
	name := "待确认网段 " + cidr
	return upsertProvisionalNetworkScopeTx(
		tx, scopeID, key, name, []string{cidr}, sourceKind, sourceRef, time.Now().UTC(),
	)
}
