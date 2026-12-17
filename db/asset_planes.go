package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	AssetPlaneExternal = "external"
	AssetPlaneIntranet = "intranet"
	AssetPlaneCloud    = "cloud"
)

var (
	ErrAssetPlaneNotFound      = errors.New("asset plane item not found")
	ErrAssetOwnerScopeNotFound = errors.New("asset owner scope not found")
	ErrAssetPlaneOwnerConflict = errors.New("asset owner scope conflict")
	ErrIntranetCompanyRequired = errors.New("intranet assets must be assigned to a company")
)

func requireIntranetCompanyScope(db *DB, scopeID int64) error {
	var kind string
	err := db.QueryRow(`SELECT kind FROM asset_owner_scopes WHERE id=$1`, scopeID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAssetOwnerScopeNotFound
	}
	if err != nil {
		return err
	}
	if kind != "company" {
		return ErrIntranetCompanyRequired
	}
	return nil
}

// AssetPlaneStore operates on the intranet/cloud asset read models and their
// shared owner-scope/reference registry.
type AssetPlaneStore struct{ db *DB }

// AssetPlanes returns the resource-plane asset store.
func (d *DB) AssetPlanes() *AssetPlaneStore { return &AssetPlaneStore{db: d} }

type AssetOwnerScope struct {
	ID          int64  `json:"id,omitempty"`
	Kind        string `json:"kind"`
	CompanyID   *int64 `json:"company_id,omitempty"`
	Value       string `json:"value"`
	CompanyName string `json:"company_name,omitempty"`
}

type AssetPlaneCapability struct {
	Key           string         `json:"key"`
	Label         string         `json:"label"`
	State         string         `json:"state"`
	SourceID      *int64         `json:"source_id,omitempty"`
	SourceName    string         `json:"source_name,omitempty"`
	LastSuccessAt *time.Time     `json:"last_success_at,omitempty"`
	StaleAfter    *time.Time     `json:"stale_after,omitempty"`
	LastError     string         `json:"last_error,omitempty"`
	Detail        map[string]any `json:"detail,omitempty"`
}

type AssetPlaneSource struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	SourceKind    string     `json:"source_kind"`
	SourceKey     string     `json:"source_key"`
	Enabled       bool       `json:"enabled"`
	Status        string     `json:"status"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	StaleAfter    *time.Time `json:"stale_after,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

type AssetPlaneNetworkScope struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	ScopeKind   string         `json:"scope_kind"`
	CIDRs       []string       `json:"cidrs"`
	Status      string         `json:"status"`
	Provisional bool           `json:"provisional"`
	SourceKind  string         `json:"source_kind,omitempty"`
	Labels      map[string]any `json:"labels,omitempty"`
}

type AssetPlaneOverview struct {
	Plane         string                   `json:"plane"`
	OwnerScope    AssetOwnerScope          `json:"owner_scope"`
	Counts        map[string]int           `json:"counts"`
	JoinStates    map[string]int           `json:"join_states,omitempty"`
	MissingCount  int                      `json:"missing_count"`
	NetworkScopes []AssetPlaneNetworkScope `json:"network_scopes,omitempty"`
	Capabilities  []AssetPlaneCapability   `json:"capabilities"`
	Sources       []AssetPlaneSource       `json:"sources"`
	GeneratedAt   time.Time                `json:"generated_at"`
}

type AssetPlaneItem struct {
	RefID         int64          `json:"ref_id"`
	Kind          string         `json:"kind"`
	Subtype       string         `json:"subtype,omitempty"`
	Name          string         `json:"name"`
	Secondary     string         `json:"secondary,omitempty"`
	Scope         string         `json:"scope,omitempty"`
	Domain        string         `json:"domain,omitempty"`
	JoinState     string         `json:"join_state,omitempty"`
	Summary       string         `json:"summary,omitempty"`
	Status        string         `json:"status"`
	LastSeen      *time.Time     `json:"last_seen,omitempty"`
	FacetA        string         `json:"facet_a,omitempty"`
	FacetB        string         `json:"facet_b,omitempty"`
	HasMissing    bool           `json:"has_missing"`
	CriticalRoles []string       `json:"critical_roles,omitempty"`
	Services      []string       `json:"services,omitempty"`
	Sources       []string       `json:"sources,omitempty"`
	MissingFields []string       `json:"missing_fields,omitempty"`
	Attrs         map[string]any `json:"attrs,omitempty"`
}

type AssetPlaneFilter struct {
	Plane     string
	Owner     AssetOwnerScope
	Type      string
	Query     string
	JoinState string
	Domain    string
	FacetA    string
	FacetB    string
	Source    string
	Missing   *bool
	RefID     int64
	Limit     int
	Offset    int
}

type AssetPlaneFacetValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type AssetPlaneFacetGroup struct {
	Key    string                 `json:"key"`
	Label  string                 `json:"label"`
	Values []AssetPlaneFacetValue `json:"values"`
}

type AssetPlaneList struct {
	Plane      string                 `json:"plane"`
	OwnerScope AssetOwnerScope        `json:"owner_scope"`
	Items      []AssetPlaneItem       `json:"items"`
	Total      int                    `json:"total"`
	Count      int                    `json:"count"`
	Facets     []AssetPlaneFacetGroup `json:"facets,omitempty"`
}

type AssetPlaneObservation struct {
	SourceKind string         `json:"source_kind"`
	SourceID   string         `json:"source_id,omitempty"`
	Method     string         `json:"method"`
	Confidence float64        `json:"confidence"`
	FirstSeen  time.Time      `json:"first_seen"`
	LastSeen   time.Time      `json:"last_seen"`
	Evidence   map[string]any `json:"evidence,omitempty"`
}

type AssetPlaneRelation struct {
	RelationKind string     `json:"relation_kind"`
	Direction    string     `json:"direction"`
	State        string     `json:"state"`
	SourceKind   string     `json:"source_kind,omitempty"`
	SourceID     string     `json:"source_id,omitempty"`
	Confidence   float64    `json:"confidence"`
	EndpointRole string     `json:"endpoint_role"`
	OtherRefID   int64      `json:"other_ref_id"`
	OtherPlane   string     `json:"other_plane"`
	OtherKind    string     `json:"other_kind"`
	OtherName    string     `json:"other_name"`
	LastSeen     time.Time  `json:"last_seen"`
	ConfirmedAt  *time.Time `json:"confirmed_at,omitempty"`
}

type AssetPlaneDetail struct {
	Plane        string                  `json:"plane"`
	OwnerScope   AssetOwnerScope         `json:"owner_scope"`
	Item         AssetPlaneItem          `json:"item"`
	Fields       map[string]any          `json:"fields"`
	Structured   *AssetPlaneStructured   `json:"structured,omitempty"`
	Observations []AssetPlaneObservation `json:"observations"`
	Relations    []AssetPlaneRelation    `json:"relations"`
}

type AssetPlaneStructured struct {
	ACLs                      []map[string]any `json:"acl_entries,omitempty"`
	ADCSAuthorities           []map[string]any `json:"adcs_authorities,omitempty"`
	ADCSTemplates             []map[string]any `json:"adcs_templates,omitempty"`
	OUs                       []map[string]any `json:"ous,omitempty"`
	GPOs                      []map[string]any `json:"gpos,omitempty"`
	Trusts                    []map[string]any `json:"trusts,omitempty"`
	Addresses                 []map[string]any `json:"addresses,omitempty"`
	DirectoryBindings         []map[string]any `json:"directory_bindings,omitempty"`
	LocalIdentities           []map[string]any `json:"local_identities,omitempty"`
	Services                  []map[string]any `json:"services,omitempty"`
	Apps                      []map[string]any `json:"apps,omitempty"`
	NATViews                  []map[string]any `json:"nat_views,omitempty"`
	PIMAssignments            []map[string]any `json:"pim_assignments,omitempty"`
	ConditionalAccessPolicies []map[string]any `json:"conditional_access_policies,omitempty"`
	RBACAssignments           []map[string]any `json:"rbac_assignments,omitempty"`
	AppPermissionGrants       []map[string]any `json:"app_permission_grants,omitempty"`
	FederationConfigs         []map[string]any `json:"federation_configs,omitempty"`
	ExternalTenants           []map[string]any `json:"external_tenants,omitempty"`
	IntuneRecords             []map[string]any `json:"intune_records,omitempty"`
}

func validAssetPlane(plane string) bool {
	return plane == AssetPlaneIntranet || plane == AssetPlaneCloud
}

func ownerScopeValue(kind string, companyID *int64) string {
	switch kind {
	case "company":
		if companyID != nil {
			return "company:" + strconv.FormatInt(*companyID, 10)
		}
	case "unassigned", "all":
		return kind
	}
	return ""
}

// ResolveOwnerScope resolves the new owner_scope parameter and the legacy
// company_id/unassigned parameters. An empty scope means all real companies.
func (s *AssetPlaneStore) ResolveOwnerScope(raw string, companyID int64, unassigned bool) (AssetOwnerScope, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		switch raw {
		case "all":
			return AssetOwnerScope{Kind: "all", Value: "all"}, nil
		case "unassigned":
			var scope AssetOwnerScope
			scope.Kind = "unassigned"
			scope.Value = "unassigned"
			err := s.db.QueryRow(`SELECT id FROM asset_owner_scopes WHERE kind='unassigned'`).Scan(&scope.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return AssetOwnerScope{}, ErrAssetOwnerScopeNotFound
			}
			return scope, err
		default:
			if !strings.HasPrefix(raw, "company:") {
				return AssetOwnerScope{}, fmt.Errorf("invalid owner_scope %q", raw)
			}
			id, err := strconv.ParseInt(strings.TrimPrefix(raw, "company:"), 10, 64)
			if err != nil || id <= 0 {
				return AssetOwnerScope{}, fmt.Errorf("invalid owner_scope %q", raw)
			}
			companyID = id
			unassigned = false
		}
	}
	if companyID > 0 && unassigned {
		return AssetOwnerScope{}, fmt.Errorf("company_id and unassigned are mutually exclusive")
	}
	if companyID > 0 {
		var scope AssetOwnerScope
		scope.Kind = "company"
		scope.CompanyID = &companyID
		scope.Value = ownerScopeValue("company", &companyID)
		err := s.db.QueryRow(`
			SELECT s.id, c.name
			FROM asset_owner_scopes s
			JOIN companies c ON c.id = s.company_id
			WHERE s.kind='company' AND s.company_id=$1`, companyID).Scan(&scope.ID, &scope.CompanyName)
		if errors.Is(err, sql.ErrNoRows) {
			return AssetOwnerScope{}, ErrAssetOwnerScopeNotFound
		}
		return scope, err
	}
	if unassigned {
		return s.ResolveOwnerScope("unassigned", 0, false)
	}
	return AssetOwnerScope{Kind: "all", Value: "all"}, nil
}

func (s *AssetPlaneStore) ownerScopeByID(id int64) (AssetOwnerScope, error) {
	var scope AssetOwnerScope
	var companyID sql.NullInt64
	var companyName sql.NullString
	err := s.db.QueryRow(`
		SELECT s.id, s.kind, s.company_id, COALESCE(c.name, '')
		FROM asset_owner_scopes s
		LEFT JOIN companies c ON c.id = s.company_id
		WHERE s.id = $1`, id).Scan(&scope.ID, &scope.Kind, &companyID, &companyName)
	if errors.Is(err, sql.ErrNoRows) {
		return AssetOwnerScope{}, ErrAssetOwnerScopeNotFound
	}
	if err != nil {
		return AssetOwnerScope{}, err
	}
	if companyID.Valid {
		value := companyID.Int64
		scope.CompanyID = &value
	}
	scope.CompanyName = companyName.String
	scope.Value = ownerScopeValue(scope.Kind, scope.CompanyID)
	return scope, nil
}

func appendOwnerScopePredicate(column string, scope AssetOwnerScope, args *[]any) string {
	switch scope.Kind {
	case "company", "unassigned":
		*args = append(*args, scope.ID)
		return fmt.Sprintf("%s = $%d", column, len(*args))
	case "all":
		return fmt.Sprintf("%s IN (SELECT id FROM asset_owner_scopes WHERE kind='company')", column)
	default:
		return "FALSE"
	}
}

func expectedCapabilities(plane string) map[string]string {
	if plane == AssetPlaneIntranet {
		return map[string]string{
			"ad_directory":  "AD directory",
			"ad_acl":        "AD ACL / delegation",
			"ad_adcs":       "ADCS",
			"ad_ou_gpo":     "OU / GPO",
			"internal_scan": "Internal scan",
		}
	}
	return map[string]string{
		"entra_directory":          "Entra directory",
		"entra_pim":                "Privileged Identity Management",
		"entra_conditional_access": "Conditional Access",
		"entra_rbac":               "Azure RBAC",
		"entra_intune":             "Intune / device compliance",
		"entra_app_grants":         "Application permission grants",
		"entra_federation":         "Federation / hybrid sync",
		"entra_external_tenants":   "External tenants",
	}
}

func capabilityPriority(state string) int {
	switch state {
	case "ready":
		return 10
	case "empty":
		return 9
	case "syncing":
		return 8
	case "stale":
		return 7
	case "error":
		return 6
	case "configured_not_synced":
		return 5
	case "disabled":
		return 4
	case "unsupported":
		return 3
	default:
		return 1
	}
}

func effectiveCapabilityState(state string, staleAfter sql.NullTime, now time.Time) string {
	if (state == "ready" || state == "empty") && staleAfter.Valid && staleAfter.Time.Before(now) {
		return "stale"
	}
	return state
}

func (s *AssetPlaneStore) listSources(plane string, scope AssetOwnerScope) ([]AssetPlaneSource, error) {
	args := []any{plane}
	pred := appendOwnerScopePredicate("s.owner_scope_id", scope, &args)
	rows, err := s.db.Query(`
		SELECT s.id, s.name, s.source_kind, s.source_key, s.enabled, s.status,
		       s.last_attempt_at, s.last_success_at, s.stale_after, s.last_error
		FROM asset_plane_sources s
		WHERE s.plane=$1 AND `+pred+`
		ORDER BY s.name, s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneSource, 0)
	now := time.Now().UTC()
	for rows.Next() {
		var src AssetPlaneSource
		var lastAttempt, lastSuccess, staleAfter sql.NullTime
		if err := rows.Scan(&src.ID, &src.Name, &src.SourceKind, &src.SourceKey, &src.Enabled, &src.Status,
			&lastAttempt, &lastSuccess, &staleAfter, &src.LastError); err != nil {
			return nil, err
		}
		src.LastAttemptAt = nullTimePtr(lastAttempt)
		src.LastSuccessAt = nullTimePtr(lastSuccess)
		src.StaleAfter = nullTimePtr(staleAfter)
		if src.Enabled {
			src.Status = effectiveCapabilityState(src.Status, staleAfter, now)
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) capabilities(plane string, scope AssetOwnerScope) ([]AssetPlaneCapability, error) {
	expected := expectedCapabilities(plane)
	args := []any{plane}
	pred := appendOwnerScopePredicate("s.owner_scope_id", scope, &args)
	rows, err := s.db.Query(`
		SELECT c.capability_key, c.state, c.last_success_at, c.last_error, c.detail,
		       s.id, s.name, s.stale_after
		FROM asset_plane_capabilities c
		JOIN asset_plane_sources s ON s.id = c.source_id
		WHERE s.plane=$1 AND `+pred+`
		ORDER BY c.capability_key, s.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	best := make(map[string]AssetPlaneCapability)
	for rows.Next() {
		var (
			capability  AssetPlaneCapability
			sourceID    sql.NullInt64
			lastSuccess sql.NullTime
			staleAfter  sql.NullTime
			detailRaw   []byte
		)
		if err := rows.Scan(&capability.Key, &capability.State, &lastSuccess, &capability.LastError, &detailRaw,
			&sourceID, &capability.SourceName, &staleAfter); err != nil {
			return nil, err
		}
		if len(detailRaw) > 0 {
			_ = json.Unmarshal(detailRaw, &capability.Detail)
		}
		if sourceID.Valid {
			id := sourceID.Int64
			capability.SourceID = &id
		}
		capability.LastSuccessAt = nullTimePtr(lastSuccess)
		capability.StaleAfter = nullTimePtr(staleAfter)
		capability.State = effectiveCapabilityState(capability.State, staleAfter, time.Now().UTC())
		existing, ok := best[capability.Key]
		if !ok || capabilityPriority(capability.State) > capabilityPriority(existing.State) {
			best[capability.Key] = capability
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]AssetPlaneCapability, 0, len(expected))
	for key, label := range expected {
		if c, ok := best[key]; ok {
			c.Key = key
			c.Label = label
			out = append(out, c)
			continue
		}
		out = append(out, AssetPlaneCapability{Key: key, Label: label, State: "not_configured"})
	}
	// Serialize capability order deterministically for stable UI snapshots.
	order := []string{}
	if plane == AssetPlaneIntranet {
		order = []string{"ad_directory", "ad_acl", "ad_adcs", "ad_ou_gpo", "internal_scan"}
	} else {
		order = []string{
			"entra_directory", "entra_pim", "entra_conditional_access", "entra_rbac",
			"entra_intune", "entra_app_grants", "entra_federation", "entra_external_tenants",
		}
	}
	ordered := make([]AssetPlaneCapability, 0, len(out))
	for _, key := range order {
		for _, c := range out {
			if c.Key == key {
				ordered = append(ordered, c)
				break
			}
		}
	}
	return ordered, nil
}

func (s *AssetPlaneStore) countScoped(table, predicate string, scope AssetOwnerScope, extra ...any) (int, error) {
	args := append([]any{}, extra...)
	scopePred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	var count int
	where := scopePred
	if predicate != "" {
		where += " AND " + predicate
	}
	err := s.db.QueryRow(`SELECT count(*) FROM `+table+` WHERE `+where, args...).Scan(&count)
	return count, err
}

func (s *AssetPlaneStore) joinStates(scope AssetOwnerScope) (map[string]int, error) {
	args := []any{}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	rows, err := s.db.Query(`SELECT join_state, count(*) FROM intranet_hosts WHERE `+pred+` AND status <> 'deleted' GROUP BY join_state`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var state string
		var count int
		if err := rows.Scan(&state, &count); err != nil {
			return nil, err
		}
		out[state] = count
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) listNetworkScopes(scope AssetOwnerScope) ([]AssetPlaneNetworkScope, error) {
	args := []any{}
	pred := appendOwnerScopePredicate("owner_scope_id", scope, &args)
	rows, err := s.db.Query(`
		SELECT id, name, scope_kind, COALESCE(array_to_json(cidrs)::text, '[]'),
		       status, provisional, source_kind, COALESCE(labels, '{}'::jsonb)::text
		FROM network_scopes
		WHERE `+pred+` AND status <> 'archived'
		ORDER BY name, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneNetworkScope, 0)
	for rows.Next() {
		var ns AssetPlaneNetworkScope
		var cidrsJSON, labelsJSON string
		if err := rows.Scan(&ns.ID, &ns.Name, &ns.ScopeKind, &cidrsJSON, &ns.Status, &ns.Provisional, &ns.SourceKind, &labelsJSON); err != nil {
			return nil, err
		}
		ns.CIDRs = decodeJSONStringArray(cidrsJSON)
		if ns.CIDRs == nil {
			ns.CIDRs = []string{}
		}
		if strings.TrimSpace(labelsJSON) != "" {
			_ = json.Unmarshal([]byte(labelsJSON), &ns.Labels)
		}
		out = append(out, ns)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) missingCount(plane string, scope AssetOwnerScope) (int, error) {
	union, err := s.itemUnion(plane)
	if err != nil {
		return 0, err
	}
	whereSQL, args, _ := buildItemFilterSQL(plane, AssetPlaneFilter{Plane: plane, Owner: scope}, nil)
	var count int
	err = s.db.QueryRow(`SELECT count(*) FROM (`+union+`) q WHERE `+whereSQL+` AND q.has_missing`, args...).Scan(&count)
	return count, err
}

// Overview returns scoped summary counts and data-source capability states.
func (s *AssetPlaneStore) Overview(plane string, scope AssetOwnerScope) (*AssetPlaneOverview, error) {
	if !validAssetPlane(plane) {
		return nil, fmt.Errorf("invalid asset plane %q", plane)
	}
	out := &AssetPlaneOverview{
		Plane:       plane,
		OwnerScope:  scope,
		Counts:      map[string]int{},
		GeneratedAt: time.Now().UTC(),
	}
	if plane == AssetPlaneIntranet {
		host, err := s.countScoped("intranet_hosts", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		dc, err := s.countScoped("intranet_hosts", "status <> 'deleted' AND 'domain_controller' = ANY(critical_roles)", scope)
		if err != nil {
			return nil, err
		}
		domain, err := s.countScoped("ad_domains", "status <> 'deleted' AND COALESCE(extra->>'is_trust','false') <> 'true'", scope)
		if err != nil {
			return nil, err
		}
		identity, err := s.countScoped("intranet_identities", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		adIdentity, err := s.countScoped("intranet_identities", "status <> 'deleted' AND identity_source='ad'", scope)
		if err != nil {
			return nil, err
		}
		localIdentity, err := s.countScoped("intranet_identities", "status <> 'deleted' AND identity_source='local'", scope)
		if err != nil {
			return nil, err
		}
		service, err := s.countScoped("intranet_services", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		app, err := s.countScoped("intranet_apps", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		endpoint, err := s.countScoped("intranet_endpoints", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		out.Counts = map[string]int{
			"host":              host,
			"domain_controller": dc,
			"ad_domain":         domain,
			"identity":          identity,
			"ad_identity":       adIdentity,
			"local_identity":    localIdentity,
			"service":           service,
			"app":               app,
			"endpoint":          endpoint,
			"total":             host + domain + identity + service + app + endpoint,
		}
		states, err := s.joinStates(scope)
		if err != nil {
			return nil, err
		}
		out.JoinStates = states
		networkScopes, err := s.listNetworkScopes(scope)
		if err != nil {
			return nil, err
		}
		out.NetworkScopes = networkScopes
	} else {
		tenant, err := s.countScoped("cloud_tenants", "", scope)
		if err != nil {
			return nil, err
		}
		identity, err := s.countScoped("cloud_identities", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		app, err := s.countScoped("cloud_applications", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		device, err := s.countScoped("cloud_devices", "status <> 'deleted'", scope)
		if err != nil {
			return nil, err
		}
		out.Counts = map[string]int{
			"aad_tenant":         tenant,
			"identity_principal": identity,
			"app_sp":             app,
			"device":             device,
			"total":              tenant + identity + app + device,
		}
	}
	missing, err := s.missingCount(plane, scope)
	if err != nil {
		return nil, err
	}
	out.MissingCount = missing
	sources, err := s.listSources(plane, scope)
	if err != nil {
		return nil, err
	}
	caps, err := s.capabilities(plane, scope)
	if err != nil {
		return nil, err
	}
	out.Sources = sources
	out.Capabilities = caps
	return out, nil
}

func (s *AssetPlaneStore) intranetItemSQL() string {
	return `
SELECT h.owner_scope_id, h.ref_id, 'host' AS kind, 'host' AS subtype,
       COALESCE(NULLIF(h.fqdn,''), NULLIF(h.hostname,''), r.ref_key) AS name,
       COALESCE(NULLIF(h.ip_addresses[1],''), NULLIF(h.fqdn,''), '') AS secondary,
       COALESCE(ns.name,'') AS scope,
       COALESCE(NULLIF(ad_bind.fqdn,''), NULLIF(h.workgroup_name,''), '') AS domain,
       h.join_state,
       COALESCE(NULLIF(CONCAT_WS(' · ', NULLIF(h.operating_system,''), NULLIF(array_to_string(h.critical_roles,' / '),'')),''), h.host_key) AS summary,
       h.status, h.last_seen, h.join_state AS facet_a, '' AS facet_b,
       (cardinality(COALESCE(h.missing_fields,'{}')) > 0) AS has_missing,
       COALESCE(array_to_json(h.critical_roles)::text,'[]') AS critical_roles_json,
       COALESCE((
           SELECT json_agg(svc.label ORDER BY svc.port NULLS LAST)
           FROM (
               SELECT CASE WHEN s.port IS NOT NULL
                           THEN COALESCE(NULLIF(s.service_name,''), NULLIF(s.product,''), NULLIF(s.protocol,''),
                                         NULLIF(s.transport,''), 'service') || ':' || s.port::text
                           ELSE COALESCE(NULLIF(s.service_name,''), NULLIF(s.product,''), NULLIF(s.protocol,''),
                                         NULLIF(s.transport,''), s.sub_type) END AS label,
                      s.port
               FROM intranet_services s
               WHERE s.host_ref_id=h.ref_id AND s.status <> 'deleted'
           ) svc
       ),'[]')::text AS services_json,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=h.ref_id),'[]')::text AS sources_json,
       COALESCE(array_to_json(COALESCE(h.missing_fields,'{}'))::text,'[]') AS missing_json,
       (to_jsonb(h) || jsonb_build_object(
           'ad_domain_fqdn', COALESCE(ad_bind.fqdn,''),
           'entra_tenant_name', COALESCE(cloud_bind.display_name,''),
           'entra_tenant_id', COALESCE(cloud_bind.tenant_id,''),
           'local_identity_count', (
               SELECT count(*) FROM intranet_identities i
               WHERE i.owner_scope_id=h.owner_scope_id AND i.host_ref_id=h.ref_id
                 AND i.identity_source='local' AND i.status <> 'deleted'
           ),
           'local_admin_count', (
               SELECT count(*) FROM intranet_identities i
               WHERE i.owner_scope_id=h.owner_scope_id AND i.host_ref_id=h.ref_id
                 AND i.identity_source='local' AND i.is_admin AND i.status <> 'deleted'
           ),
           'directory_binding_kinds', COALESCE((
               SELECT json_agg(DISTINCT b.binding_kind)
               FROM host_directory_bindings b
               WHERE b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id
           ),'[]'::json)
       ))::text AS attrs_json
FROM intranet_hosts h
JOIN asset_refs r ON r.id = h.ref_id
LEFT JOIN network_scopes ns ON ns.id = h.network_scope_id
LEFT JOIN LATERAL (
    SELECT ad.fqdn
    FROM host_directory_bindings b
    JOIN ad_domains ad ON ad.ref_id = b.ad_domain_ref_id AND ad.owner_scope_id = b.owner_scope_id
    WHERE b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id AND b.binding_kind='ad_domain'
    ORDER BY b.last_seen DESC, b.id DESC
    LIMIT 1
) ad_bind ON TRUE
LEFT JOIN LATERAL (
    SELECT ct.display_name, ct.tenant_id
    FROM host_directory_bindings b
    JOIN cloud_tenants ct ON ct.ref_id = b.cloud_tenant_ref_id AND ct.owner_scope_id = b.owner_scope_id
    WHERE b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id AND b.cloud_tenant_ref_id IS NOT NULL
    ORDER BY b.last_seen DESC, b.id DESC
    LIMIT 1
) cloud_bind ON TRUE
UNION ALL
SELECT d.owner_scope_id, d.ref_id, 'ad_domain', 'ad_domain',
       COALESCE(NULLIF(d.fqdn,''), NULLIF(d.netbios,''), r.ref_key),
       COALESCE(NULLIF(d.domain_sid,''), NULLIF(d.netbios,''), ''),
       COALESCE(f.root_domain,''), d.fqdn, '',
       CASE WHEN f.root_domain IS NOT NULL AND f.root_domain <> '' THEN 'Forest: ' || f.root_domain ELSE 'Standalone domain' END,
       d.status, d.last_seen, '', '',
       (cardinality(COALESCE(d.missing_fields,'{}')) > 0),
       '[]'::text,
       '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=d.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(d.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(d) || jsonb_build_object(
           'forest_root_domain', COALESCE(f.root_domain,''),
           'forest_name', COALESCE(f.name,''),
           'domain_controller_count', (
               SELECT count(DISTINCT h.ref_id)
               FROM host_directory_bindings b
               JOIN intranet_hosts h ON h.ref_id = b.host_ref_id AND h.status <> 'deleted'
               WHERE b.owner_scope_id=d.owner_scope_id AND b.ad_domain_ref_id=d.ref_id
                 AND 'domain_controller' = ANY(COALESCE(h.critical_roles,'{}'))
           ),
           'domain_controllers', COALESCE((
               SELECT json_agg(DISTINCT COALESCE(NULLIF(h.fqdn,''), NULLIF(h.hostname,''), h.host_key))
               FROM host_directory_bindings b
               JOIN intranet_hosts h ON h.ref_id = b.host_ref_id AND h.status <> 'deleted'
               WHERE b.owner_scope_id=d.owner_scope_id AND b.ad_domain_ref_id=d.ref_id
                 AND 'domain_controller' = ANY(COALESCE(h.critical_roles,'{}'))
           ),'[]'::json),
           'adcs_authority_count', (
               SELECT count(*) FROM adcs_authorities ca
               WHERE ca.owner_scope_id=d.owner_scope_id AND ca.domain_ref_id=d.ref_id
                 AND ca.status <> 'deleted'
           ),
           'trust_count', (
               SELECT count(*) FROM asset_relations ar
               WHERE ar.owner_scope_id=d.owner_scope_id AND ar.relation_kind='trusts'
                 AND (ar.from_ref_id=d.ref_id OR ar.to_ref_id=d.ref_id)
           ),
           'trust_partners', COALESCE((
               SELECT json_agg(DISTINCT COALESCE(NULLIF(od.fqdn,''), NULLIF(od.netbios,''), oref.ref_key))
               FROM asset_relations ar
               JOIN ad_domains od
                 ON od.ref_id = CASE WHEN ar.from_ref_id=d.ref_id THEN ar.to_ref_id ELSE ar.from_ref_id END
                AND od.owner_scope_id = ar.owner_scope_id
               JOIN asset_refs oref ON oref.id = od.ref_id
               WHERE ar.owner_scope_id=d.owner_scope_id AND ar.relation_kind='trusts'
                 AND (ar.from_ref_id=d.ref_id OR ar.to_ref_id=d.ref_id)
           ),'[]'::json),
           'federation_config_count', (
               SELECT count(*) FROM cloud_federation_configs fc
               WHERE fc.owner_scope_id=d.owner_scope_id
                 AND lower(fc.identifier)=lower(d.fqdn) AND fc.status='active'
           ),
           'ad_identity_count', (
               SELECT count(*) FROM intranet_identities i
               WHERE i.owner_scope_id=d.owner_scope_id AND i.ad_domain_ref_id=d.ref_id
                 AND i.identity_source='ad' AND i.status <> 'deleted'
           )
       ))::text
FROM ad_domains d
JOIN asset_refs r ON r.id = d.ref_id
LEFT JOIN ad_forests f ON f.ref_id = d.forest_ref_id
WHERE COALESCE(d.extra->>'is_trust','false') <> 'true'
UNION ALL
SELECT i.owner_scope_id, i.ref_id, 'identity', i.identity_source,
       COALESCE(NULLIF(i.upn,''), NULLIF(i.username,''), NULLIF(i.display_name,''), r.ref_key),
       COALESCE(NULLIF(i.display_name,''), NULLIF(i.sid,''), ''),
       COALESCE(NULLIF(d.fqdn,''), NULLIF(h.fqdn,''), NULLIF(h.hostname,''), ''),
       COALESCE(d.fqdn, h.fqdn, h.workgroup_name, ''),
       '',
       COALESCE(NULLIF(i.subtype,''), i.identity_source) || CASE WHEN i.is_admin THEN ' · Admin' ELSE '' END,
       i.status, i.last_seen, i.identity_source, COALESCE(NULLIF(i.subtype,''), i.identity_source),
       (cardinality(COALESCE(i.missing_fields,'{}')) > 0),
       COALESCE(array_to_json(COALESCE(i.roles,'{}'))::text,'[]'),
       '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=i.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(i.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(i) || jsonb_build_object(
           'host_hostname', COALESCE(h.hostname,''),
           'host_fqdn', COALESCE(h.fqdn,''),
           'domain_fqdn', COALESCE(d.fqdn,''),
           'identity_subtype', COALESCE(NULLIF(i.subtype,''), i.identity_source),
           'relation_kinds', COALESCE((
               SELECT json_agg(DISTINCT ar.relation_kind)
               FROM asset_relations ar
               WHERE ar.owner_scope_id=i.owner_scope_id
                 AND (ar.from_ref_id=i.ref_id OR ar.to_ref_id=i.ref_id)
           ),'[]'::json)
       ))::text
FROM intranet_identities i
JOIN asset_refs r ON r.id = i.ref_id
LEFT JOIN intranet_hosts h ON h.ref_id = i.host_ref_id
LEFT JOIN ad_domains d ON d.ref_id = i.ad_domain_ref_id
UNION ALL
SELECT s.owner_scope_id, s.ref_id, 'service', s.sub_type,
       COALESCE(NULLIF(s.service_name,''), NULLIF(s.product,''), NULLIF(CONCAT_WS(':', NULLIF(s.protocol,''), NULLIF(s.port::text,'')), ''), r.ref_key),
       COALESCE(NULLIF(s.product,''), NULLIF(s.version,''), ''),
       COALESCE(ns.name,''),
       COALESCE(NULLIF(ad_bind.fqdn,''), NULLIF(h.workgroup_name,''), ''),
       '',
       CONCAT_WS(' · ', NULLIF(s.service_name,''), NULLIF(s.protocol,''), NULLIF(s.port::text,''), NULLIF(s.product,'')),
       s.status, s.last_seen, s.sub_type, s.protocol,
       (cardinality(COALESCE(s.missing_fields,'{}')) > 0),
       '[]'::text,
       CASE WHEN s.protocol <> '' OR s.port IS NOT NULL
            THEN json_build_array(TRIM(BOTH ':' FROM CONCAT_WS(':', NULLIF(s.protocol,''), NULLIF(s.port::text,''))))::text
            ELSE '[]'::text END,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=s.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(s.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(s) || jsonb_build_object(
           'host_hostname', COALESCE(h.hostname,''),
           'host_fqdn', COALESCE(h.fqdn,''),
           'network_scope', COALESCE(ns.name,''),
           'ad_domain_fqdn', COALESCE(ad_bind.fqdn,'')
       ))::text
FROM intranet_services s
JOIN asset_refs r ON r.id = s.ref_id
JOIN intranet_hosts h ON h.ref_id = s.host_ref_id
LEFT JOIN network_scopes ns ON ns.id = h.network_scope_id
LEFT JOIN LATERAL (
    SELECT ad.fqdn
    FROM host_directory_bindings b
    JOIN ad_domains ad ON ad.ref_id = b.ad_domain_ref_id AND ad.owner_scope_id = b.owner_scope_id
    WHERE b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id AND b.binding_kind='ad_domain'
    ORDER BY b.last_seen DESC, b.id DESC
    LIMIT 1
) ad_bind ON TRUE
UNION ALL
SELECT a.owner_scope_id, a.ref_id, 'app', a.sub_type,
       COALESCE(NULLIF(a.name,''), NULLIF(a.url,''), r.ref_key),
       a.url, COALESCE(ns.name,''), COALESCE(NULLIF(ad_bind.fqdn,''), NULLIF(h.workgroup_name,''), ''), '',
       COALESCE(NULLIF(array_to_string(a.tech_stack,' / '),''), NULLIF(a.auth_method,''), ''),
       a.status, a.last_seen, a.sub_type, a.auth_method,
       (cardinality(COALESCE(a.missing_fields,'{}')) > 0),
       '[]'::text,
       '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=a.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(a.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(a) || jsonb_build_object(
           'host_hostname', COALESCE(h.hostname,''),
           'host_fqdn', COALESCE(h.fqdn,''),
           'network_scope', COALESCE(ns.name,''),
           'ad_domain_fqdn', COALESCE(ad_bind.fqdn,''),
           'service_name', COALESCE(NULLIF(svc.service_name,''), NULLIF(svc.product,''), ''),
           'service_port', svc.port,
           'service_protocol', COALESCE(NULLIF(svc.protocol,''), NULLIF(svc.transport,''), '')
       ))::text
FROM intranet_apps a
JOIN asset_refs r ON r.id = a.ref_id
LEFT JOIN intranet_hosts h ON h.ref_id = a.host_ref_id
LEFT JOIN intranet_services svc ON svc.ref_id = a.service_ref_id
LEFT JOIN network_scopes ns ON ns.id = h.network_scope_id
LEFT JOIN LATERAL (
    SELECT ad.fqdn
    FROM host_directory_bindings b
    JOIN ad_domains ad ON ad.ref_id = b.ad_domain_ref_id AND ad.owner_scope_id = b.owner_scope_id
    WHERE h.ref_id IS NOT NULL AND b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id
      AND b.binding_kind='ad_domain'
    ORDER BY b.last_seen DESC, b.id DESC
    LIMIT 1
) ad_bind ON TRUE
UNION ALL
SELECT e.owner_scope_id, e.ref_id, 'endpoint', COALESCE(NULLIF(e.method,''), 'ANY'),
       COALESCE(NULLIF(e.path,''), NULLIF(e.url,''), r.ref_key),
       e.url, COALESCE(ns.name,''), COALESCE(NULLIF(ad_bind.fqdn,''), NULLIF(h.workgroup_name,''), ''), '',
       COALESCE(NULLIF(a.name,''), '') || COALESCE(' · ' || NULLIF(e.method,''), ''),
       e.status, e.last_seen, COALESCE(NULLIF(e.method,''), 'ANY'), e.auth_method,
       (cardinality(COALESCE(e.missing_fields,'{}')) > 0),
       '[]'::text,
       '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=e.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(e.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(e) || jsonb_build_object(
           'app_name', COALESCE(a.name,''),
           'app_sub_type', COALESCE(a.sub_type,''),
           'host_hostname', COALESCE(h.hostname,''),
           'host_fqdn', COALESCE(h.fqdn,''),
           'network_scope', COALESCE(ns.name,''),
           'ad_domain_fqdn', COALESCE(ad_bind.fqdn,'')
       ))::text
FROM intranet_endpoints e
JOIN asset_refs r ON r.id = e.ref_id
JOIN intranet_apps a ON a.ref_id = e.app_ref_id
LEFT JOIN intranet_hosts h ON h.ref_id = a.host_ref_id
LEFT JOIN network_scopes ns ON ns.id = h.network_scope_id
LEFT JOIN LATERAL (
    SELECT ad.fqdn
    FROM host_directory_bindings b
    JOIN ad_domains ad ON ad.ref_id = b.ad_domain_ref_id AND ad.owner_scope_id = b.owner_scope_id
    WHERE h.ref_id IS NOT NULL AND b.owner_scope_id=h.owner_scope_id AND b.host_ref_id=h.ref_id
      AND b.binding_kind='ad_domain'
    ORDER BY b.last_seen DESC, b.id DESC
    LIMIT 1
) ad_bind ON TRUE`
}

func (s *AssetPlaneStore) cloudItemSQL() string {
	return `
SELECT t.owner_scope_id, t.ref_id, 'aad_tenant' AS kind, t.cloud_environment AS subtype,
       COALESCE(NULLIF(t.display_name,''), t.tenant_id, r.ref_key) AS name,
       t.tenant_id AS secondary,
       COALESCE(t.verified_domains[1],'') AS scope,
       COALESCE(t.verified_domains[1],'') AS domain,
       '' AS join_state,
       COALESCE(NULLIF(array_to_string(t.verified_domains,', '),''), t.sync_status) AS summary,
       t.sync_status AS status, t.last_seen, t.sync_status AS facet_a, t.cloud_environment AS facet_b,
       FALSE AS has_missing,
       '[]'::text AS critical_roles_json, '[]'::text AS services_json,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=t.ref_id),'[]')::text AS sources_json,
       '[]'::text AS missing_json,
       (to_jsonb(t) || jsonb_build_object(
           'identity_count', (SELECT count(*) FROM cloud_identities ci WHERE ci.cloud_tenant_ref_id=t.ref_id AND ci.status <> 'deleted'),
           'app_count', (SELECT count(*) FROM cloud_applications ca WHERE ca.cloud_tenant_ref_id=t.ref_id AND ca.status <> 'deleted'),
           'device_count', (SELECT count(*) FROM cloud_devices cd WHERE cd.cloud_tenant_ref_id=t.ref_id AND cd.status <> 'deleted'),
           'linked_ad_domains', COALESCE((
               SELECT json_agg(DISTINCT ad.fqdn)
               FROM asset_relations ar
               JOIN ad_domains ad
                 ON ad.ref_id = ar.to_ref_id AND ad.owner_scope_id = ar.owner_scope_id
                AND ad.status <> 'deleted'
               WHERE ar.owner_scope_id=t.owner_scope_id AND ar.from_ref_id=t.ref_id
                 AND ar.relation_kind IN ('federates_with', 'domain_config')
           ),'[]'::json),
           'linked_ad_domain_count', (
               SELECT count(DISTINCT ad.ref_id)
               FROM asset_relations ar
               JOIN ad_domains ad
                 ON ad.ref_id = ar.to_ref_id AND ad.owner_scope_id = ar.owner_scope_id
                AND ad.status <> 'deleted'
               WHERE ar.owner_scope_id=t.owner_scope_id AND ar.from_ref_id=t.ref_id
                 AND ar.relation_kind IN ('federates_with', 'domain_config')
           )
       ))::text AS attrs_json
FROM cloud_tenants t
JOIN asset_refs r ON r.id = t.ref_id
UNION ALL
SELECT i.owner_scope_id, i.ref_id, 'identity_principal', i.identity_kind,
       COALESCE(NULLIF(i.display_name,''), NULLIF(i.upn,''), i.object_id, r.ref_key),
       COALESCE(NULLIF(i.upn,''), i.object_id, ''),
       COALESCE(NULLIF(t.display_name,''), t.tenant_id, ''),
       COALESCE(t.verified_domains[1],''), '',
       CONCAT_WS(' · ', NULLIF(i.origin,''), NULLIF(array_to_string(i.roles,' / '),''), NULLIF(i.pim_state,'')),
       i.status, i.last_seen, i.origin AS facet_a, i.identity_kind AS facet_b,
       (cardinality(COALESCE(i.missing_fields,'{}')) > 0),
       COALESCE(array_to_json(COALESCE(i.roles,'{}'))::text,'[]'),
       '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=i.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(i.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(i) || jsonb_build_object(
           'tenant_id', t.tenant_id,
           'tenant_name', t.display_name,
           'tenant_verified_domain', COALESCE(t.verified_domains[1],''),
           'tenant_last_sync_at', t.last_sync_at,
           'on_prem_synced', (i.on_prem_immutable_id <> '' OR i.on_prem_sid <> ''),
           'external_or_guest', (i.origin IN ('guest', 'external'))
       ))::text
FROM cloud_identities i
JOIN asset_refs r ON r.id = i.ref_id
JOIN cloud_tenants t ON t.ref_id = i.cloud_tenant_ref_id
UNION ALL
SELECT a.owner_scope_id, a.ref_id, 'app_sp', a.app_sub_type,
       COALESCE(NULLIF(a.display_name,''), a.app_id, r.ref_key),
       a.app_id,
       COALESCE(NULLIF(t.display_name,''), t.tenant_id, ''),
       COALESCE(t.verified_domains[1],''), '',
       CONCAT_WS(' · ', NULLIF(a.consent_state,''), NULLIF(a.credential_status,'')),
       a.status, a.last_seen, a.app_sub_type AS facet_a, a.consent_state AS facet_b,
       (cardinality(COALESCE(a.missing_fields,'{}')) > 0),
       '[]'::text, '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=a.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(a.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(a) || jsonb_build_object(
           'tenant_id', t.tenant_id,
           'tenant_name', t.display_name,
           'tenant_verified_domain', COALESCE(t.verified_domains[1],''),
           'permission_grant_count', (
               SELECT count(*) FROM cloud_app_permission_grants g
               WHERE g.owner_scope_id=a.owner_scope_id AND g.app_ref_id=a.ref_id
                 AND g.status <> 'deleted'
           )
       ))::text
FROM cloud_applications a
JOIN asset_refs r ON r.id = a.ref_id
JOIN cloud_tenants t ON t.ref_id = a.cloud_tenant_ref_id
UNION ALL
SELECT d.owner_scope_id, d.ref_id, 'device', d.join_type,
       COALESCE(NULLIF(d.display_name,''), NULLIF(d.hostname,''), d.device_id, r.ref_key),
       COALESCE(NULLIF(d.device_id,''), NULLIF(d.hostname,''), ''),
       COALESCE(NULLIF(t.display_name,''), t.tenant_id, ''),
       COALESCE(NULLIF(d.hostname,''), d.ip_addresses[1], ''), '',
       CONCAT_WS(' · ', NULLIF(d.join_type,''), NULLIF(d.management_state,''), NULLIF(d.compliance_state,'')),
       d.status, d.last_seen, d.join_type AS facet_a, d.management_state AS facet_b,
       (cardinality(COALESCE(d.missing_fields,'{}')) > 0),
       '[]'::text, '[]'::text,
       COALESCE((SELECT json_agg(DISTINCT o.source_kind) FROM asset_observations o WHERE o.asset_ref_id=d.ref_id),'[]')::text,
       COALESCE(array_to_json(COALESCE(d.missing_fields,'{}'))::text,'[]'),
       (to_jsonb(d) || jsonb_build_object(
           'tenant_id', t.tenant_id,
           'tenant_name', t.display_name,
           'tenant_verified_domain', COALESCE(t.verified_domains[1],''),
           'linked_hosts', COALESCE((
               SELECT json_agg(DISTINCT COALESCE(NULLIF(h.fqdn,''), NULLIF(h.hostname,''), h.host_key))
               FROM asset_relations ar
               JOIN intranet_hosts h
                 ON h.ref_id = CASE WHEN ar.from_ref_id=d.ref_id THEN ar.to_ref_id ELSE ar.from_ref_id END
                AND h.owner_scope_id = ar.owner_scope_id
               WHERE ar.owner_scope_id=d.owner_scope_id AND ar.relation_kind='corresponds_to'
                 AND (ar.from_ref_id=d.ref_id OR ar.to_ref_id=d.ref_id)
           ),'[]'::json),
           'linked_host_count', (
               SELECT count(DISTINCT h.ref_id)
               FROM asset_relations ar
               JOIN intranet_hosts h
                 ON h.ref_id = CASE WHEN ar.from_ref_id=d.ref_id THEN ar.to_ref_id ELSE ar.from_ref_id END
                AND h.owner_scope_id = ar.owner_scope_id
               WHERE ar.owner_scope_id=d.owner_scope_id AND ar.relation_kind='corresponds_to'
                 AND (ar.from_ref_id=d.ref_id OR ar.to_ref_id=d.ref_id)
           )
       ))::text
FROM cloud_devices d
JOIN asset_refs r ON r.id = d.ref_id
JOIN cloud_tenants t ON t.ref_id = d.cloud_tenant_ref_id`
}

func (s *AssetPlaneStore) itemUnion(plane string) (string, error) {
	switch plane {
	case AssetPlaneIntranet:
		return s.intranetItemSQL(), nil
	case AssetPlaneCloud:
		return s.cloudItemSQL(), nil
	default:
		return "", fmt.Errorf("invalid asset plane %q", plane)
	}
}

func normalizePlaneType(plane, kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" || kind == "all" || kind == "overview" {
		return ""
	}
	allowed := map[string]map[string]bool{
		AssetPlaneIntranet: {"host": true, "ad_domain": true, "identity": true, "service": true, "app": true, "endpoint": true},
		AssetPlaneCloud:    {"aad_tenant": true, "identity_principal": true, "app_sp": true, "device": true},
	}
	if allowed[plane][kind] {
		return kind
	}
	return ""
}

func buildItemFilterSQL(plane string, filter AssetPlaneFilter, baseArgs []any) (string, []any, string) {
	args := append([]any{}, baseArgs...)
	where := []string{"q.status <> 'deleted'"}
	scopePred := appendOwnerScopePredicate("q.owner_scope_id", filter.Owner, &args)
	where = append(where, scopePred)
	kind := normalizePlaneType(plane, filter.Type)
	if kind != "" {
		args = append(args, kind)
		where = append(where, fmt.Sprintf("q.kind = $%d", len(args)))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(q.name ILIKE $%d OR q.secondary ILIKE $%d OR q.scope ILIKE $%d OR q.domain ILIKE $%d OR q.summary ILIKE $%d)", n, n, n, n, n))
	}
	if filter.RefID > 0 {
		args = append(args, filter.RefID)
		where = append(where, fmt.Sprintf("q.ref_id = $%d", len(args)))
	}
	if v := strings.TrimSpace(filter.JoinState); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf("q.join_state = $%d", len(args)))
	}
	if v := strings.TrimSpace(filter.Domain); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf("lower(q.domain) = lower($%d)", len(args)))
	}
	if v := strings.TrimSpace(filter.FacetA); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf("q.facet_a = $%d", len(args)))
	}
	if v := strings.TrimSpace(filter.FacetB); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf("q.facet_b = $%d", len(args)))
	}
	if v := strings.TrimSpace(filter.Source); v != "" {
		args = append(args, v)
		where = append(where, fmt.Sprintf("EXISTS (SELECT 1 FROM asset_observations o WHERE o.asset_ref_id=q.ref_id AND o.source_kind=$%d)", len(args)))
	}
	if filter.Missing != nil {
		if *filter.Missing {
			where = append(where, "q.has_missing")
		} else {
			where = append(where, "NOT q.has_missing")
		}
	}
	whereSQL := strings.Join(where, " AND ")
	order := "q.last_seen DESC NULLS LAST, q.name ASC, q.ref_id DESC"
	return whereSQL, args, order
}

func decodeJSONStringArray(raw string) []string {
	if raw == "" || raw == "null" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func decodeJSONMap(raw string) map[string]any {
	if raw == "" || raw == "null" {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// ListItems returns a filtered, paginated list from one resource plane.
func (s *AssetPlaneStore) ListItems(filter AssetPlaneFilter) (*AssetPlaneList, error) {
	if !validAssetPlane(filter.Plane) {
		return nil, fmt.Errorf("invalid asset plane %q", filter.Plane)
	}
	union, err := s.itemUnion(filter.Plane)
	if err != nil {
		return nil, err
	}
	whereSQL, args, order := buildItemFilterSQL(filter.Plane, filter, nil)
	var total int
	if err := s.db.QueryRow(`SELECT count(*) FROM (`+union+`) q WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	pageArgs := append([]any{}, args...)
	pageArgs = append(pageArgs, limit, offset)
	rows, err := s.db.Query(fmt.Sprintf(`
		SELECT q.ref_id, q.kind, q.subtype, q.name, q.secondary, q.scope, q.domain,
		       q.join_state, q.summary, q.status, q.last_seen, q.facet_a, q.facet_b,
		       q.has_missing, q.critical_roles_json, q.services_json, q.sources_json,
		       q.missing_json, q.attrs_json
		FROM (%s) q
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d`, union, whereSQL, order, len(args)+1, len(args)+2), pageArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AssetPlaneItem, 0)
	for rows.Next() {
		var (
			item                                         AssetPlaneItem
			subtype, secondary, scope, domain, joinState sql.NullString
			summary, facetA, facetB                      string
			lastSeen                                     sql.NullTime
			hasMissing                                   bool
			criticalJSON, servicesJSON, sourcesJSON      string
			missingJSON, attrsJSON                       string
		)
		if err := rows.Scan(&item.RefID, &item.Kind, &subtype, &item.Name, &secondary, &scope, &domain,
			&joinState, &summary, &item.Status, &lastSeen, &facetA, &facetB, &hasMissing,
			&criticalJSON, &servicesJSON, &sourcesJSON, &missingJSON, &attrsJSON); err != nil {
			return nil, err
		}
		item.Subtype = subtype.String
		item.Secondary = secondary.String
		item.Scope = scope.String
		item.Domain = domain.String
		item.JoinState = joinState.String
		item.Summary = summary
		item.LastSeen = nullTimePtr(lastSeen)
		item.FacetA = facetA
		item.FacetB = facetB
		item.HasMissing = hasMissing
		item.CriticalRoles = decodeJSONStringArray(criticalJSON)
		item.Services = decodeJSONStringArray(servicesJSON)
		item.Sources = decodeJSONStringArray(sourcesJSON)
		item.MissingFields = decodeJSONStringArray(missingJSON)
		item.Attrs = decodeJSONMap(attrsJSON)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &AssetPlaneList{
		Plane:      filter.Plane,
		OwnerScope: filter.Owner,
		Items:      items,
		Total:      total,
		Count:      len(items),
	}, nil
}

func facetLabel(plane, kind, key string) string {
	if key == "join_state" {
		return "Join state"
	}
	if key == "domain" {
		if plane == AssetPlaneCloud {
			return "Verified domain"
		}
		return "Domain / workgroup"
	}
	if key == "source" {
		return "Source"
	}
	if key == "completeness" {
		return "Completeness"
	}
	if key == "facet_a" {
		switch plane + ":" + kind {
		case "intranet:host":
			return "Join state"
		case "intranet:identity":
			return "Identity source"
		case "intranet:service", "intranet:app":
			return "Subtype"
		case "intranet:endpoint":
			return "Method"
		case "cloud:aad_tenant":
			return "Sync state"
		case "cloud:identity_principal":
			return "Origin"
		case "cloud:app_sp":
			return "App subtype"
		case "cloud:device":
			return "Join type"
		default:
			return "Type-specific filter"
		}
	}
	if key == "facet_b" {
		switch plane + ":" + kind {
		case "intranet:identity":
			return "Identity subtype"
		case "intranet:service":
			return "Protocol"
		case "intranet:app", "intranet:endpoint":
			return "Auth method"
		case "cloud:identity_principal":
			return "Identity kind"
		case "cloud:app_sp":
			return "Consent state"
		case "cloud:device":
			return "Management state"
		default:
			return "Secondary filter"
		}
	}
	return key
}

func (s *AssetPlaneStore) facetValues(union, whereSQL string, args []any, column string, limit int) ([]AssetPlaneFacetValue, error) {
	if limit <= 0 {
		limit = 50
	}
	query := fmt.Sprintf(`
		SELECT COALESCE(q.%s,'') AS value, count(*) AS count
		FROM (%s) q
		WHERE %s AND q.%s <> ''
		GROUP BY 1
		ORDER BY count DESC, value ASC
		LIMIT %d`, column, union, whereSQL, column, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneFacetValue, 0)
	for rows.Next() {
		var v AssetPlaneFacetValue
		if err := rows.Scan(&v.Value, &v.Count); err != nil {
			return nil, err
		}
		v.Label = v.Value
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) facetBoolValues(union, whereSQL string, args []any, column string) ([]AssetPlaneFacetValue, error) {
	rows, err := s.db.Query(fmt.Sprintf(`
		SELECT q.%s::text AS value, count(*) AS count
		FROM (%s) q
		WHERE %s
		GROUP BY 1
		ORDER BY count DESC, value ASC`, column, union, whereSQL), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneFacetValue, 0, 2)
	for rows.Next() {
		var v AssetPlaneFacetValue
		if err := rows.Scan(&v.Value, &v.Count); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) facetSourceValues(union, whereSQL string, args []any) ([]AssetPlaneFacetValue, error) {
	rows, err := s.db.Query(fmt.Sprintf(`
		SELECT o.source_kind, count(DISTINCT q.ref_id) AS count
		FROM (%s) q
		JOIN asset_observations o ON o.asset_ref_id = q.ref_id
		WHERE %s
		GROUP BY o.source_kind
		ORDER BY count DESC, o.source_kind ASC`, union, whereSQL), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneFacetValue, 0)
	for rows.Next() {
		var v AssetPlaneFacetValue
		if err := rows.Scan(&v.Value, &v.Count); err != nil {
			return nil, err
		}
		v.Label = v.Value
		out = append(out, v)
	}
	return out, rows.Err()
}

// Facets computes the filter groups for the current plane/type and owner scope.
func (s *AssetPlaneStore) Facets(filter AssetPlaneFilter) ([]AssetPlaneFacetGroup, error) {
	if !validAssetPlane(filter.Plane) {
		return nil, fmt.Errorf("invalid asset plane %q", filter.Plane)
	}
	union, err := s.itemUnion(filter.Plane)
	if err != nil {
		return nil, err
	}
	// Facets ignore the active field filters but keep plane/type/owner/q.
	f := filter
	f.JoinState, f.Domain, f.FacetA, f.FacetB, f.Source, f.Missing = "", "", "", "", "", nil
	whereSQL, args, _ := buildItemFilterSQL(filter.Plane, f, nil)
	kind := normalizePlaneType(filter.Plane, filter.Type)
	groups := make([]AssetPlaneFacetGroup, 0, 5)
	if kind == "" {
		rows, err := s.db.Query(fmt.Sprintf(`
			SELECT q.kind, count(*) FROM (%s) q WHERE %s GROUP BY q.kind ORDER BY count(*) DESC, q.kind ASC`, union, whereSQL), args...)
		if err != nil {
			return nil, err
		}
		vals := make([]AssetPlaneFacetValue, 0)
		for rows.Next() {
			var v AssetPlaneFacetValue
			if err := rows.Scan(&v.Value, &v.Count); err != nil {
				rows.Close()
				return nil, err
			}
			v.Label = v.Value
			vals = append(vals, v)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if len(vals) > 0 {
			groups = append(groups, AssetPlaneFacetGroup{Key: "kind", Label: "Type", Values: vals})
		}
	}
	addGroup := func(key, column string) error {
		values, err := s.facetValues(union, whereSQL, args, column, 50)
		if err != nil {
			return err
		}
		if len(values) == 0 {
			return nil
		}
		groups = append(groups, AssetPlaneFacetGroup{
			Key:    key,
			Label:  facetLabel(filter.Plane, kind, key),
			Values: values,
		})
		return nil
	}
	if kind == "" || kind == "host" || kind == "device" {
		if err := addGroup("join_state", "join_state"); err != nil {
			return nil, err
		}
	}
	if kind == "identity" || kind == "service" || kind == "app" || kind == "endpoint" ||
		kind == "aad_tenant" || kind == "identity_principal" || kind == "app_sp" || kind == "device" {
		if err := addGroup("facet_a", "facet_a"); err != nil {
			return nil, err
		}
		if err := addGroup("facet_b", "facet_b"); err != nil {
			return nil, err
		}
	}
	if err := addGroup("domain", "domain"); err != nil {
		return nil, err
	}
	sourceValues, err := s.facetSourceValues(union, whereSQL, args)
	if err != nil {
		return nil, err
	}
	if len(sourceValues) > 0 {
		groups = append(groups, AssetPlaneFacetGroup{Key: "source", Label: facetLabel(filter.Plane, kind, "source"), Values: sourceValues})
	}
	completeness, err := s.facetBoolValues(union, whereSQL, args, "has_missing")
	if err != nil {
		return nil, err
	}
	for i := range completeness {
		if completeness[i].Value == "true" {
			completeness[i].Label = "Pending fields"
		} else {
			completeness[i].Label = "Complete"
		}
	}
	if len(completeness) > 0 {
		groups = append(groups, AssetPlaneFacetGroup{Key: "completeness", Label: facetLabel(filter.Plane, kind, "completeness"), Values: completeness})
	}
	return groups, nil
}

func detailTable(plane, kind string) (string, bool) {
	tables := map[string]map[string]string{
		AssetPlaneIntranet: {
			"host":      "intranet_hosts",
			"ad_domain": "ad_domains",
			"identity":  "intranet_identities",
			"service":   "intranet_services",
			"app":       "intranet_apps",
			"endpoint":  "intranet_endpoints",
		},
		AssetPlaneCloud: {
			"aad_tenant":         "cloud_tenants",
			"identity_principal": "cloud_identities",
			"app_sp":             "cloud_applications",
			"device":             "cloud_devices",
		},
	}
	table, ok := tables[plane][kind]
	return table, ok
}

// Detail returns one plane item, its full structured fields, observations and
// relation summary. Caller must pass the item's ref_id.
func (s *AssetPlaneStore) Detail(plane string, owner AssetOwnerScope, refID int64) (*AssetPlaneDetail, error) {
	if !validAssetPlane(plane) {
		return nil, fmt.Errorf("invalid asset plane %q", plane)
	}
	var rowOwner int64
	var kind string
	err := s.db.QueryRow(`SELECT owner_scope_id, kind FROM asset_refs WHERE id=$1 AND plane=$2`, refID, plane).Scan(&rowOwner, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneNotFound
	}
	if err != nil {
		return nil, err
	}
	itemOwner, err := s.ownerScopeByID(rowOwner)
	if err != nil {
		return nil, err
	}
	// Enforce the same owner-scope visibility rules as list queries.
	args := []any{refID, plane}
	pred := appendOwnerScopePredicate("r.owner_scope_id", owner, &args)
	var allowed int
	err = s.db.QueryRow(`SELECT 1 FROM asset_refs r WHERE r.id=$1 AND r.plane=$2 AND `+pred, args...).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneNotFound
	}
	if err != nil {
		return nil, err
	}
	list, err := s.ListItems(AssetPlaneFilter{Plane: plane, Owner: owner, RefID: refID, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(list.Items) == 0 {
		return nil, ErrAssetPlaneNotFound
	}
	table, ok := detailTable(plane, kind)
	if !ok {
		return nil, ErrAssetPlaneNotFound
	}
	var rawFields []byte
	if err := s.db.QueryRow(`SELECT to_jsonb(t) FROM `+table+` t WHERE t.ref_id=$1`, refID).Scan(&rawFields); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAssetPlaneNotFound
		}
		return nil, err
	}
	fields := map[string]any{}
	_ = json.Unmarshal(rawFields, &fields)
	obs, err := s.observations(refID)
	if err != nil {
		return nil, err
	}
	rels, err := s.relations(refID, owner)
	if err != nil {
		return nil, err
	}
	structured, err := s.structuredDetail(plane, kind, rowOwner, refID)
	if err != nil {
		return nil, err
	}
	return &AssetPlaneDetail{
		Plane:        plane,
		OwnerScope:   itemOwner,
		Item:         list.Items[0],
		Fields:       fields,
		Structured:   structured,
		Observations: obs,
		Relations:    rels,
	}, nil
}

func (s *AssetPlaneStore) structuredDetail(plane, kind string, ownerScopeID, refID int64) (*AssetPlaneStructured, error) {
	out := &AssetPlaneStructured{}
	var err error
	switch plane {
	case AssetPlaneIntranet:
		switch kind {
		case "ad_domain":
			if out.ACLs, err = s.structuredRows("ad_acl_entries", "owner_scope_id=$1 AND domain_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.ADCSAuthorities, err = s.structuredRows("adcs_authorities", "owner_scope_id=$1 AND domain_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.ADCSTemplates, err = s.structuredRows("adcs_templates", "owner_scope_id=$1 AND domain_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.OUs, err = s.structuredRows("ad_ous", "owner_scope_id=$1 AND domain_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.GPOs, err = s.structuredRows("ad_gpos", "owner_scope_id=$1 AND domain_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.Trusts, err = s.structuredTrusts(ownerScopeID, refID); err != nil {
				return nil, err
			}
		case "identity":
			if out.ACLs, err = s.structuredRows("ad_acl_entries", "owner_scope_id=$1 AND (object_ref_id=$2 OR trustee_ref_id=$2)", ownerScopeID, refID); err != nil {
				return nil, err
			}
		case "host":
			if out.ACLs, err = s.structuredRows("ad_acl_entries", "owner_scope_id=$1 AND (object_ref_id=$2 OR trustee_ref_id=$2)", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.Addresses, err = s.structuredRowsRaw("intranet_host_addresses", "owner_scope_id=$1 AND host_ref_id=$2", "last_seen DESC, id DESC", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.DirectoryBindings, err = s.structuredRowsRaw("host_directory_bindings", "owner_scope_id=$1 AND host_ref_id=$2", "last_seen DESC, id DESC", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.LocalIdentities, err = s.structuredRows("intranet_identities", "owner_scope_id=$1 AND host_ref_id=$2 AND identity_source='local'", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.Services, err = s.structuredRows("intranet_services", "owner_scope_id=$1 AND host_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.Apps, err = s.structuredRows("intranet_apps", "owner_scope_id=$1 AND host_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.NATViews, err = s.structuredRows("intranet_nat_views", "owner_scope_id=$1 AND host_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
		}
	case AssetPlaneCloud:
		switch kind {
		case "aad_tenant":
			if out.PIMAssignments, err = s.structuredRows("cloud_pim_assignments", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.ConditionalAccessPolicies, err = s.structuredRows("cloud_conditional_access_policies", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.RBACAssignments, err = s.structuredRows("cloud_rbac_assignments", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.AppPermissionGrants, err = s.structuredRows("cloud_app_permission_grants", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.FederationConfigs, err = s.structuredRows("cloud_federation_configs", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.ExternalTenants, err = s.structuredRows("cloud_external_tenants", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.IntuneRecords, err = s.structuredRows("cloud_intune_records", "owner_scope_id=$1 AND cloud_tenant_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
		case "identity_principal":
			if out.PIMAssignments, err = s.structuredRows("cloud_pim_assignments", "owner_scope_id=$1 AND principal_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
			if out.RBACAssignments, err = s.structuredRows("cloud_rbac_assignments", "owner_scope_id=$1 AND principal_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
		case "app_sp":
			if out.AppPermissionGrants, err = s.structuredRows("cloud_app_permission_grants", "owner_scope_id=$1 AND app_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
		case "device":
			if out.IntuneRecords, err = s.structuredRows("cloud_intune_records", "owner_scope_id=$1 AND device_ref_id=$2", ownerScopeID, refID); err != nil {
				return nil, err
			}
		}
	}
	if len(out.ACLs) == 0 && len(out.ADCSAuthorities) == 0 && len(out.ADCSTemplates) == 0 &&
		len(out.OUs) == 0 && len(out.GPOs) == 0 && len(out.Trusts) == 0 &&
		len(out.Addresses) == 0 && len(out.DirectoryBindings) == 0 && len(out.LocalIdentities) == 0 &&
		len(out.Services) == 0 && len(out.Apps) == 0 && len(out.NATViews) == 0 &&
		len(out.PIMAssignments) == 0 &&
		len(out.ConditionalAccessPolicies) == 0 && len(out.RBACAssignments) == 0 &&
		len(out.AppPermissionGrants) == 0 && len(out.FederationConfigs) == 0 &&
		len(out.ExternalTenants) == 0 && len(out.IntuneRecords) == 0 {
		return nil, nil
	}
	return out, nil
}

func (s *AssetPlaneStore) structuredRowsRaw(table, predicate, order string, args ...any) ([]map[string]any, error) {
	if strings.TrimSpace(order) == "" {
		order = structuredRowOrderKey(table) + " DESC"
	}
	rows, err := s.db.Query(`
SELECT to_jsonb(t)
FROM `+table+` t
WHERE `+predicate+`
ORDER BY `+order+`
LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := map[string]any{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &item); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) structuredTrusts(ownerScopeID, domainRefID int64) ([]map[string]any, error) {
	rows, err := s.db.Query(`
SELECT to_jsonb(other_d) ||
       jsonb_build_object(
           'relation_role', CASE WHEN r.from_ref_id=$2 THEN 'outgoing' ELSE 'incoming' END,
           'stored_direction', COALESCE(r.evidence->>'direction', ''),
           'relation_direction', CASE
               WHEN dir.raw_direction IN ('bidirectional', 'both') THEN 'bidirectional'
               WHEN dir.raw_direction IN ('inbound', 'incoming') THEN
                   CASE WHEN r.from_ref_id=$2 THEN 'inbound' ELSE 'outbound' END
               WHEN dir.raw_direction IN ('outbound', 'outgoing') THEN
                   CASE WHEN r.from_ref_id=$2 THEN 'outbound' ELSE 'inbound' END
               ELSE COALESCE(r.evidence->>'direction', '')
           END,
           'trust_type', COALESCE(r.evidence->>'type', ''),
           'trust_attributes', COALESCE(r.evidence->>'attributes', ''),
           'relation_state', r.state,
           'relation_last_seen', r.last_seen
       )
FROM asset_relations r
JOIN ad_domains other_d
  ON other_d.owner_scope_id = r.owner_scope_id
 AND other_d.ref_id = CASE WHEN r.from_ref_id=$2 THEN r.to_ref_id ELSE r.from_ref_id END
CROSS JOIN LATERAL (
    SELECT lower(COALESCE(r.evidence->>'direction', '')) AS raw_direction
) dir
WHERE r.owner_scope_id=$1
  AND (r.from_ref_id=$2 OR r.to_ref_id=$2)
  AND r.relation_kind='trusts'
ORDER BY r.last_seen DESC, r.id DESC
LIMIT 200`, ownerScopeID, domainRefID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := map[string]any{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &item); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) structuredRows(table, predicate string, args ...any) ([]map[string]any, error) {
	orderKey := structuredRowOrderKey(table)
	rows, err := s.db.Query(`
SELECT to_jsonb(t)
FROM `+table+` t
WHERE t.status IN ('active','stale') AND (`+predicate+`)
ORDER BY t.last_seen DESC, `+orderKey+` DESC
LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := map[string]any{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &item); err != nil {
				return nil, err
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Most resource-plane tables use a surrogate id, while the six primary asset
// tables are keyed by the shared asset_refs id. Keep structured aggregation
// safe for both schemas without embedding untrusted identifiers in SQL.
func structuredRowOrderKey(table string) string {
	switch table {
	case "intranet_identities", "intranet_services", "intranet_apps", "intranet_endpoints":
		return "t.ref_id"
	default:
		return "t.id"
	}
}

func (s *AssetPlaneStore) observations(refID int64) ([]AssetPlaneObservation, error) {
	rows, err := s.db.Query(`
		SELECT source_kind, source_id, method, confidence, first_seen, last_seen, evidence
		FROM asset_observations
		WHERE asset_ref_id=$1
		ORDER BY last_seen DESC, id DESC`, refID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneObservation, 0)
	for rows.Next() {
		var (
			obs      AssetPlaneObservation
			evidence []byte
		)
		if err := rows.Scan(&obs.SourceKind, &obs.SourceID, &obs.Method, &obs.Confidence, &obs.FirstSeen, &obs.LastSeen, &evidence); err != nil {
			return nil, err
		}
		if len(evidence) > 0 {
			_ = json.Unmarshal(evidence, &obs.Evidence)
		}
		out = append(out, obs)
	}
	return out, rows.Err()
}

func (s *AssetPlaneStore) relations(refID int64, owner AssetOwnerScope) ([]AssetPlaneRelation, error) {
	args := []any{refID}
	scopePredicate := appendOwnerScopePredicate("r.owner_scope_id", owner, &args)
	rows, err := s.db.Query(`
		SELECT r.relation_kind, r.direction, r.state, r.source_kind, r.source_id,
		       r.confidence,
		       CASE WHEN r.from_ref_id=$1 THEN 'outgoing' ELSE 'incoming' END AS endpoint_role,
		       other.id, other.plane, other.kind,
		       COALESCE(NULLIF(other.display_name,''), other.ref_key),
		       r.last_seen, r.confirmed_at
		FROM asset_relations r
		JOIN asset_refs other
		  ON other.id = CASE WHEN r.from_ref_id=$1 THEN r.to_ref_id ELSE r.from_ref_id END
		 AND other.owner_scope_id = r.owner_scope_id
		WHERE (r.from_ref_id=$1 OR r.to_ref_id=$1) AND `+scopePredicate+`
		ORDER BY r.last_seen DESC, r.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AssetPlaneRelation, 0)
	for rows.Next() {
		var (
			rel       AssetPlaneRelation
			lastSeen  time.Time
			confirmed sql.NullTime
		)
		if err := rows.Scan(&rel.RelationKind, &rel.Direction, &rel.State, &rel.SourceKind, &rel.SourceID,
			&rel.Confidence, &rel.EndpointRole, &rel.OtherRefID, &rel.OtherPlane, &rel.OtherKind,
			&rel.OtherName, &lastSeen, &confirmed); err != nil {
			return nil, err
		}
		rel.LastSeen = lastSeen
		rel.ConfirmedAt = nullTimePtr(confirmed)
		out = append(out, rel)
	}
	return out, rows.Err()
}

// SetCapability updates or inserts one capability state for a source.
func (s *AssetPlaneStore) SetCapability(sourceID int64, capabilityKey, state, lastError string, lastSuccess *time.Time) error {
	if state == "" {
		state = "not_configured"
	}
	_, err := s.db.Exec(`
		INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, last_error)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (source_id, capability_key) DO UPDATE SET
		    state=EXCLUDED.state, last_success_at=EXCLUDED.last_success_at,
		    last_error=EXCLUDED.last_error, updated_at=now()`,
		sourceID, capabilityKey, state, lastSuccess, lastError)
	return err
}

type planeRefRow struct {
	ID     int64
	Kind   string
	RefKey string
	Name   string
}

func loadPlaneRef(tx *sql.Tx, refID int64) (planeRefRow, error) {
	var ref planeRefRow
	err := tx.QueryRow(`
		SELECT id, kind, ref_key, COALESCE(NULLIF(display_name, ''), ref_key)
		FROM asset_refs WHERE id=$1`, refID).Scan(&ref.ID, &ref.Kind, &ref.RefKey, &ref.Name)
	return ref, err
}

func dependentPlaneRefs(tx *sql.Tx, kind string, id int64) ([]planeRefRow, error) {
	var query string
	switch kind {
	case "host":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_identities i JOIN asset_refs r ON r.id=i.ref_id
WHERE i.host_ref_id=$1 AND i.identity_source='local'
UNION ALL
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_services s JOIN asset_refs r ON r.id=s.ref_id
WHERE s.host_ref_id=$1
UNION ALL
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_apps a JOIN asset_refs r ON r.id=a.ref_id
WHERE a.host_ref_id=$1`
	case "ad_forest":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM ad_domains d JOIN asset_refs r ON r.id=d.ref_id
WHERE d.forest_ref_id=$1`
	case "ad_domain":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_identities i JOIN asset_refs r ON r.id=i.ref_id
WHERE i.ad_domain_ref_id=$1`
	case "service":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_apps a JOIN asset_refs r ON r.id=a.ref_id
WHERE a.service_ref_id=$1`
	case "app":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM intranet_endpoints e JOIN asset_refs r ON r.id=e.ref_id
WHERE e.app_ref_id=$1`
	case "aad_tenant":
		query = `
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM cloud_identities i JOIN asset_refs r ON r.id=i.ref_id
WHERE i.cloud_tenant_ref_id=$1
UNION ALL
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM cloud_applications a JOIN asset_refs r ON r.id=a.ref_id
WHERE a.cloud_tenant_ref_id=$1
UNION ALL
SELECT r.id, r.kind, r.ref_key, COALESCE(NULLIF(r.display_name,''), r.ref_key)
FROM cloud_devices d JOIN asset_refs r ON r.id=d.ref_id
WHERE d.cloud_tenant_ref_id=$1`
	default:
		return nil, nil
	}
	rows, err := tx.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]planeRefRow, 0)
	for rows.Next() {
		var ref planeRefRow
		if err := rows.Scan(&ref.ID, &ref.Kind, &ref.RefKey, &ref.Name); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

func planeRefConflictQuery(plane, kind string) string {
	switch plane + ":" + kind {
	case "intranet:host":
		return `SELECT ref_id FROM intranet_hosts WHERE owner_scope_id=$1 AND host_key=$2 AND ref_id<>$3 LIMIT 1`
	case "intranet:ad_domain":
		return `SELECT ref_id FROM ad_domains WHERE owner_scope_id=$1 AND domain_key=$2 AND ref_id<>$3 LIMIT 1`
	case "intranet:ad_forest":
		return `SELECT ref_id FROM ad_forests WHERE owner_scope_id=$1 AND forest_key=$2 AND ref_id<>$3 LIMIT 1`
	case "intranet:identity":
		return `SELECT ref_id FROM intranet_identities WHERE owner_scope_id=$1 AND identity_key=$2 AND ref_id<>$3 LIMIT 1`
	case "intranet:app":
		return `SELECT ref_id FROM intranet_apps WHERE owner_scope_id=$1 AND app_key=$2 AND ref_id<>$3 LIMIT 1`
	case "cloud:aad_tenant":
		return `SELECT ref_id FROM cloud_tenants WHERE owner_scope_id=$1 AND tenant_id=$2 AND ref_id<>$3 LIMIT 1`
	default:
		return ""
	}
}

func planeObjectTable(plane, kind string) string {
	if table, ok := detailTable(plane, kind); ok {
		return table
	}
	if plane == AssetPlaneIntranet && kind == "ad_forest" {
		return "ad_forests"
	}
	return ""
}

type planeReassignPlan struct {
	refs       []planeRefRow
	movedIDs   []int64
	hostIDs    []int64
	movedArray string
	hostArray  string
}

func collectPlaneReassignPlanTx(tx *sql.Tx, roots ...int64) (*planeReassignPlan, error) {
	refs := make([]planeRefRow, 0, 8)
	seen := map[int64]bool{}
	queue := make([]int64, 0, len(roots))
	for _, root := range roots {
		if root > 0 && !seen[root] {
			queue = append(queue, root)
		}
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current] {
			continue
		}
		seen[current] = true
		ref, err := loadPlaneRef(tx, current)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, err
		}
		refs = append(refs, ref)
		deps, err := dependentPlaneRefs(tx, ref.Kind, ref.ID)
		if err != nil {
			return nil, err
		}
		for _, dep := range deps {
			if !seen[dep.ID] {
				queue = append(queue, dep.ID)
			}
		}
	}
	plan := &planeReassignPlan{refs: refs}
	for _, ref := range refs {
		plan.movedIDs = append(plan.movedIDs, ref.ID)
		if ref.Kind == "host" {
			plan.hostIDs = append(plan.hostIDs, ref.ID)
		}
	}
	plan.movedArray = marshalInt64Array(plan.movedIDs)
	plan.hostArray = marshalInt64Array(plan.hostIDs)
	return plan, nil
}

func (s *AssetPlaneStore) checkPlaneReassignConflictsTx(tx *sql.Tx, plane string, refs []planeRefRow, targetScopeID int64) error {
	for _, ref := range refs {
		conflict, err := s.refConflictTarget(tx, plane, ref, targetScopeID)
		if err != nil {
			return err
		}
		if conflict > 0 {
			return fmt.Errorf("%w: target scope already contains %s %q (ref %d)", ErrAssetPlaneOwnerConflict, ref.Kind, ref.Name, conflict)
		}
	}
	return nil
}

func applyPlaneOwnerMoveTx(tx *sql.Tx, plane string, plan *planeReassignPlan, targetScopeID int64) (int64, error) {
	for _, ref := range plan.refs {
		if _, err := tx.Exec(`UPDATE asset_refs SET owner_scope_id=$1, updated_at=now() WHERE id=$2`, targetScopeID, ref.ID); err != nil {
			return 0, err
		}
		table := planeObjectTable(plane, ref.Kind)
		if table == "" {
			continue
		}
		if _, err := tx.Exec(`UPDATE `+table+` SET owner_scope_id=$1, updated_at=now() WHERE ref_id=$2`, targetScopeID, ref.ID); err != nil {
			return 0, err
		}
	}
	if len(plan.hostIDs) > 0 {
		if _, err := tx.Exec(`UPDATE intranet_host_addresses SET owner_scope_id=$1, updated_at=now() WHERE host_ref_id = ANY($2::bigint[])`, targetScopeID, plan.hostArray); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`UPDATE host_directory_bindings SET owner_scope_id=$1, updated_at=now() WHERE host_ref_id = ANY($2::bigint[])`, targetScopeID, plan.hostArray); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`UPDATE asset_observations SET owner_scope_id=$1 WHERE asset_ref_id = ANY($2::bigint[])`, targetScopeID, plan.movedArray); err != nil {
		return 0, err
	}
	relRes, err := tx.Exec(`
		DELETE FROM asset_relations
		WHERE (from_ref_id = ANY($1::bigint[]) OR to_ref_id = ANY($1::bigint[]))
		  AND NOT (from_ref_id = ANY($1::bigint[]) AND to_ref_id = ANY($1::bigint[]))`, plan.movedArray)
	if err != nil {
		return 0, err
	}
	droppedRelations, _ := relRes.RowsAffected()
	if _, err := tx.Exec(`
		UPDATE asset_relations
		SET owner_scope_id=$1, updated_at=now()
		WHERE from_ref_id = ANY($2::bigint[]) AND to_ref_id = ANY($2::bigint[])`, targetScopeID, plan.movedArray); err != nil {
		return 0, err
	}
	return droppedRelations, nil
}

func (s *AssetPlaneStore) refConflictTarget(tx *sql.Tx, plane string, ref planeRefRow, targetScopeID int64) (int64, error) {
	var existing int64
	err := tx.QueryRow(`
		SELECT id FROM asset_refs
		WHERE owner_scope_id=$1 AND plane=$2 AND kind=$3 AND ref_key=$4 AND id<>$5
		LIMIT 1`, targetScopeID, plane, ref.Kind, ref.RefKey, ref.ID).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	query := planeRefConflictQuery(plane, ref.Kind)
	if query == "" {
		return 0, nil
	}
	table := planeObjectTable(plane, ref.Kind)
	if table == "" {
		return 0, nil
	}
	keyColumn := "host_key"
	switch plane + ":" + ref.Kind {
	case "intranet:ad_domain":
		keyColumn = "domain_key"
	case "intranet:ad_forest":
		keyColumn = "forest_key"
	case "intranet:identity":
		keyColumn = "identity_key"
	case "intranet:app":
		keyColumn = "app_key"
	case "cloud:aad_tenant":
		keyColumn = "tenant_id"
	}
	var key string
	if err := tx.QueryRow(`SELECT `+keyColumn+` FROM `+table+` WHERE ref_id=$1`, ref.ID).Scan(&key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	err = tx.QueryRow(query, targetScopeID, key, ref.ID).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return 0, err
}

// ReassignOwner moves an intranet/cloud asset reference (and the dependent
// refs that travel with it, such as local identities/services for a host) to
// another owner scope. The object ref_id is preserved. When the target scope
// already contains the same object, the move is refused with
// ErrAssetPlaneOwnerConflict instead of overwriting or duplicating it.
func (s *AssetPlaneStore) ReassignOwner(plane string, currentOwner AssetOwnerScope, refID int64, target AssetOwnerScope, actor string) (*AssetPlaneDetail, error) {
	if !validAssetPlane(plane) {
		return nil, fmt.Errorf("invalid asset plane %q", plane)
	}
	if plane == AssetPlaneIntranet && target.Kind != "company" {
		return nil, ErrIntranetCompanyRequired
	}
	if target.Kind != "company" && target.Kind != "unassigned" {
		return nil, fmt.Errorf("target owner scope must be a company or unassigned")
	}
	if plane == AssetPlaneIntranet {
		if err := requireIntranetCompanyScope(s.db, target.ID); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	var fromOwner int64
	var kind string
	err = tx.QueryRow(`SELECT owner_scope_id, kind FROM asset_refs WHERE id=$1 AND plane=$2 FOR UPDATE`, refID, plane).
		Scan(&fromOwner, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneNotFound
	}
	if err != nil {
		return nil, err
	}

	// Enforce the same visibility contract as read queries.
	args := []any{refID, plane}
	pred := appendOwnerScopePredicate("r.owner_scope_id", currentOwner, &args)
	var visible int
	err = tx.QueryRow(`SELECT 1 FROM asset_refs r WHERE r.id=$1 AND r.plane=$2 AND `+pred, args...).Scan(&visible)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAssetPlaneNotFound
	}
	if err != nil {
		return nil, err
	}

	if currentOwner.Kind == target.Kind && currentOwner.ID == target.ID {
		// Idempotent request: nothing to change.
		_ = tx.Rollback()
		return s.Detail(plane, target, refID)
	}
	if target.Kind != "unassigned" && target.ID <= 0 {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM asset_owner_scopes WHERE id=$1 AND kind=$2)`, target.ID, target.Kind).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrAssetOwnerScopeNotFound
		}
	}

	// Collect the root and all dependent references, following the ownership
	// tree so moving a host/domain/tenant never strands child objects behind.
	plan, err := collectPlaneReassignPlanTx(tx, refID)
	if err != nil {
		return nil, err
	}
	if err := s.checkPlaneReassignConflictsTx(tx, plane, plan.refs, target.ID); err != nil {
		return nil, err
	}
	droppedRelations, err := applyPlaneOwnerMoveTx(tx, plane, plan, target.ID)
	if err != nil {
		return nil, err
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "api"
	}
	scopeChanges, err := reconcileMovedHostNetworkScopesTx(
		tx, fromOwner, target.ID, plan.hostIDs, nil, actor, refID,
	)
	if err != nil {
		return nil, err
	}
	detailMap := map[string]any{
		"plane":             plane,
		"moved_refs":        len(plan.movedIDs),
		"dropped_relations": droppedRelations,
	}
	if len(scopeChanges) > 0 {
		detailMap["network_scopes"] = scopeChanges
	}
	detail, err := json.Marshal(detailMap)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
		INSERT INTO asset_scope_audit(entity_ref_id, action, from_owner_scope_id, to_owner_scope_id, actor, detail)
		VALUES ($1, 'reassign', $2, $3, $4, $5::jsonb)`,
		refID, fromOwner, target.ID, actor, string(detail)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Detail(plane, target, refID)
}
