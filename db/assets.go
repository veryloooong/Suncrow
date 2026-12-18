package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

// =====================================================================
// Unified assets table
// =====================================================================

// Asset is a row in the assets table.
type Asset struct {
	ID         int64   `json:"id"`
	Type       string  `json:"type"`
	CompanyID  *int64  `json:"company_id,omitempty"`
	TaskIDs    []int64 `json:"task_ids"`
	Domain     string  `json:"domain,omitempty"`
	RootDomain string  `json:"root_domain,omitempty"`
	IP         string  `json:"ip,omitempty"`
	CSegment   string  `json:"c_segment,omitempty"`
	Port       *int    `json:"port,omitempty"`
	ICP        string  `json:"icp,omitempty"`
	// ip fields
	BoundDomains []string         `json:"bound_domains,omitempty"`
	OpenPorts    []map[string]any `json:"open_ports,omitempty"`
	// subdomain fields
	RecordType  string   `json:"record_type,omitempty"`
	RecordValue []string `json:"record_value,omitempty"`
	// app fields
	BundleID       string `json:"bundle_id,omitempty"`
	AppName        string `json:"app_name,omitempty"`
	Category       string `json:"category,omitempty"`
	AppDescription string `json:"app_description,omitempty"`
	AppICP         string `json:"app_icp,omitempty"`
	// service fields
	URL            string           `json:"url,omitempty"`
	ServiceType    string           `json:"service_type,omitempty"`
	ServiceName    string           `json:"service_name,omitempty"`
	ServiceProduct string           `json:"service_product,omitempty"`
	ServiceVersion string           `json:"service_version,omitempty"`
	ServiceCPE     []string         `json:"service_cpe,omitempty"`
	FaviconMMH3    string           `json:"favicon_mmh3,omitempty"`
	FaviconURL     string           `json:"favicon_url,omitempty"`
	StatusCode     *int             `json:"status_code,omitempty"`
	ContentLength  *int64           `json:"content_length,omitempty"`
	PageTitle      string           `json:"page_title,omitempty"`
	Technologies   []string         `json:"technologies,omitempty"`
	Auth           []map[string]any `json:"auth,omitempty"`
	// endpoint fields
	Method string           `json:"method,omitempty"`
	Params []map[string]any `json:"params,omitempty"`
	// meta
	Extra                map[string]any  `json:"extra,omitempty"`
	LastSeen             string          `json:"last_seen"`
	FirstSeen            string          `json:"first_seen,omitempty"`
	WebServer            string          `json:"web_server,omitempty"`
	CDNName              string          `json:"cdn_name,omitempty"`
	JARM                 string          `json:"jarm,omitempty"`
	TLS                  json.RawMessage `json:"tls,omitempty"`
	Tags                 []string        `json:"tags,omitempty"`
	ResponseBodyHash     string          `json:"response_body_hash,omitempty"`
	ScreenshotArtifactID *int64          `json:"screenshot_artifact_id,omitempty"`
	ScreenshotAttempts   int             `json:"screenshot_attempts,omitempty"`
	ScreenshotSkipReason string          `json:"screenshot_skip_reason,omitempty"`
	ProbeAttemptedAt     *time.Time      `json:"probe_attempted_at,omitempty"`
	ProbeAttempts        int             `json:"probe_attempts,omitempty"`
	CountryCode          string          `json:"country_code,omitempty"`
	SourceKind           string          `json:"source_kind"`
	SourceRef            string          `json:"source_ref,omitempty"`
	SourceCount          int             `json:"source_count"`
	TaskSource           string          `json:"task_source,omitempty"`
	TaskSourceSummary    string          `json:"task_source_summary,omitempty"`
	TaskSourceNodeID     *int64          `json:"task_source_node_id,omitempty"`
	Quality              string          `json:"quality,omitempty"`
	QualityReason        string          `json:"quality_reason,omitempty"`
	// Priority is the task-independent priority summary attached when the
	// asset is loaded for the asset inventory UI. It is derived from
	// asset_entry_scores and is not stored on the assets row itself.
	Priority *AssetPrioritySummary `json:"priority,omitempty"`
}

// AssetPrioritySummary is the compact asset-facing view of the highest
// scored external entry. Full per-entry explanations remain in
// asset_entry_scores.
type AssetPrioritySummary struct {
	ScoreID             int64      `json:"score_id"`
	EntryKind           string     `json:"entry_kind,omitempty"`
	EntryKey            string     `json:"entry_key,omitempty"`
	PriorityScore       *float64   `json:"priority_score"`
	PriorityBand        string     `json:"priority_band"`
	ScoreStatus         string     `json:"score_status"`
	ProfileCompleteness *float64   `json:"profile_completeness,omitempty"`
	EntryCount          int        `json:"entry_count"`
	ScoredAt            *time.Time `json:"scored_at,omitempty"`
	EvidenceUpdatedAt   *time.Time `json:"evidence_updated_at,omitempty"`
}

// AuthItem is one entry in the auth array.
type AuthItem struct {
	Type        string `json:"type,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	Token       string `json:"token,omitempty"`
	Description string `json:"description,omitempty"`
}

// ParamItem is one entry in the params array.
type ParamItem struct {
	Location string `json:"location"`
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Type     string `json:"type,omitempty"`
}

// PortService is one entry in open_ports: {"port":22,"protocol":"tcp","service":"ssh"}.
// Protocol is omitted for legacy TCP rows.
type PortService struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitempty"`
	Service  string `json:"service,omitempty"`
}

// AssetStore operates on the assets table.
type AssetStore struct {
	db            *DB
	company       *CompanyStore
	tx            *sql.Tx
	source        *AssetProvenanceInput
	fpRules       []WebFingerprintRule
	fpRulesLoaded bool
	fpExprRules   []WebFingerprintExpressionRule
	fpExprLoaded  bool
}

// Assets returns the asset store.
func (d *DB) Assets() *AssetStore {
	return &AssetStore{db: d, company: d.Companies()}
}

// Companies returns the company store associated with this asset store.
func (s *AssetStore) Companies() *CompanyStore { return s.company }

// Scans returns the scan-plane store backed by the same database. Tools that
// already hold an AssetStore use it instead of carrying a second DB handle.
func (s *AssetStore) Scans() *ScanStore {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Scans()
}

// AssetPlanes returns the intranet/cloud resource-plane store backed by the
// same database. Tools that already hold an AssetStore use it instead of
// carrying a second DB handle.
func (s *AssetStore) AssetPlanes() *AssetPlaneStore {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.AssetPlanes()
}

// withCompanyScopeMutation serializes scope resolution and every asset write
// that consumes its result in one transaction. Nested asset side effects reuse
// the same transaction through the scoped store.
func (s *AssetStore) withCompanyScopeMutation(fn func(*AssetStore) (int64, error)) (int64, error) {
	if s.tx != nil {
		return fn(s)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := lockCompanyScopeMutation(tx); err != nil {
		return 0, err
	}
	scoped := &AssetStore{db: s.db, company: s.company, tx: tx, source: s.source}
	id, err := fn(scoped)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *AssetStore) resolveCompanyWithICP(rootDomain, ipStr, icp string) (*int64, error) {
	if s.tx != nil {
		return resolveCompanyWithICP(s.tx, rootDomain, ipStr, icp)
	}
	return s.company.ResolveCompanyWithICP(rootDomain, ipStr, icp)
}

// =====================================================================
// Helpers
// =====================================================================

// calcCSegment computes the /24 (IPv4) or /48 (IPv6) network for an IP string.
func calcCSegment(ipStr string) string {
	if ipStr == "" {
		return ""
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return ""
	}
	if ip.To4() != nil {
		// IPv4 /24
		parts := strings.Split(ipStr, ".")
		if len(parts) == 4 {
			return parts[0] + "." + parts[1] + "." + parts[2] + ".0/24"
		}
		return ""
	}
	// IPv6 /48
	_, ipnet, err := net.ParseCIDR(ipStr + "/48")
	if err != nil {
		return ""
	}
	return ipnet.String()
}

// normalizeURL lowercases scheme and host, drops userinfo (credentials must
// never reach assets.url), and strips trailing slash from bare roots.
func normalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return stripURLUserinfo(raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.User = nil
	// Fold the scheme's default port so https://x:443 and https://x are one
	// asset. Non-default ports stay explicit.
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	}
	s := u.String()
	// Keep template placeholders such as /users/{id} readable instead of
	// persisting /users/%7Bid%7D. Only the path is unescaped; query values keep
	// their original encoding.
	pathEnd := len(s)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		pathEnd = i
	}
	path := strings.NewReplacer("%7B", "{", "%7b", "{", "%7D", "}", "%7d", "}").Replace(s[:pathEnd])
	s = path + s[pathEnd:]
	if strings.HasSuffix(s, "/") && u.Path == "/" && u.RawQuery == "" {
		s = strings.TrimSuffix(s, "/")
	}
	return s
}

// stripURLUserinfo removes scheme://userinfo@ when url.Parse cannot. The
// userinfo is the span before the last @ that still sits in the authority.
func stripURLUserinfo(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw
	}
	rest := raw[i+3:]
	authEnd := len(rest)
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		authEnd = j
	}
	at := strings.LastIndex(rest[:authEnd], "@")
	if at < 0 {
		return raw
	}
	return raw[:i+3] + rest[at+1:]
}

// parseURL extracts domain, port, service_name from a URL.
func parseURL(raw string) (domain string, port int, serviceName string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0, ""
	}
	domain = strings.ToLower(u.Hostname())
	port = defaultPort(strings.ToLower(u.Scheme), u.Port())
	switch strings.ToLower(u.Scheme) {
	case "https":
		serviceName = "HTTPS"
	case "http":
		serviceName = "HTTP"
	default:
		serviceName = strings.ToUpper(u.Scheme)
	}
	return
}

func marshalJSONBArray(items []map[string]any) (string, error) {
	if len(items) == 0 {
		return "{}", nil
	}
	parts := make([]string, len(items))
	for i, m := range items {
		b, err := json.Marshal(m)
		if err != nil {
			return "", err
		}
		// PostgreSQL array literal for jsonb[]: each element must be
		// double-quoted with internal backslashes and double-quotes escaped.
		s := strings.ReplaceAll(string(b), `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		parts[i] = `"` + s + `"`
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func marshalStringArray(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	escaped := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		escaped[i] = `"` + s + `"`
	}
	return "{" + strings.Join(escaped, ",") + "}"
}

func marshalPortServices(ps []PortService) (string, error) {
	items := make([]map[string]any, len(ps))
	for i, p := range ps {
		item := map[string]any{"port": p.Port, "service": p.Service}
		if p.Protocol != "" {
			item["protocol"] = p.Protocol
		}
		items[i] = item
	}
	return marshalJSONBArray(items)
}

// nullableInt64 returns sql.NullInt64.
func nullableInt(v int) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

// =====================================================================
// UpsertRootDomain
// =====================================================================

// UpsertRootDomainReq is the input for UpsertRootDomain.
type UpsertRootDomainReq struct {
	Domain string
	ICP    string
	TaskID int64
}

// UpsertRootDomain idempotently inserts or merges a root domain asset.
func (s *AssetStore) UpsertRootDomain(req UpsertRootDomainReq) (int64, error) {
	domain, err := NormalizeAssetDomain(req.Domain)
	if err != nil {
		return 0, err
	}
	req.ICP = SanitizeAssetText(req.ICP, 64)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertRootDomain(req)
		})
	}
	companyID, err := s.resolveCompanyWithICP(domain, "", req.ICP)
	if err != nil {
		return 0, err
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	var icpVal any
	if req.ICP != "" {
		icpVal = req.ICP
	}

	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	priority := s.provenancePriority(req.TaskID)
	var id int64
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(type, domain, root_domain, icp, company_id, company_source, task_ids)
VALUES ('root_domain', $1, $1, $2, $3, 'scope', $4::bigint[])
ON CONFLICT (domain) WHERE type = 'root_domain' DO UPDATE SET
    icp        = CASE
        WHEN $6::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.icp, assets.icp)
        ELSE COALESCE(assets.icp, EXCLUDED.icp) END,
    company_id = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    extra      = assets.extra || EXCLUDED.extra,
    last_seen  = CASE WHEN $5::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`, domain, icpVal, companyID, taskIDs, bumpLastSeen, priority).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}
	return id, nil
}

// ErrAssetIPInvalid marks a non-address value in an asset's ip field. Both
// insert_assets and the asset API report it per item with the item index, so one
// bad entry never costs the rest of the batch.
var ErrAssetIPInvalid = errors.New("invalid asset ip")

// ValidateAssetIP keeps hostnames out of assets.ip. Network attribution casts
// that column to inet (see try_inet in schema.sql), so a hostname stored here is
// silently invisible to every IP/CIDR scope rule — the asset simply never gets
// attributed and nobody can tell why. The message states the fix rather than
// just the fault, so an agent can correct the item on its next turn. An empty
// value is accepted: the ip field is optional for service and endpoint assets.
func ValidateAssetIP(value string) error {
	if value == "" || net.ParseIP(value) != nil {
		return nil
	}
	return fmt.Errorf(
		"%w: ip must be an IPv4/IPv6 address, got %q. If this is a hostname, use type=subdomain and fill the domain field instead; "+
			"if you really need to register the address, resolve its A/AAAA records first, then fill ip with the resolved address",
		ErrAssetIPInvalid, value)
}

// fakeResolverCIDR is the RFC 2544 benchmarking range. Local proxy stacks
// (Clash/Surge "fake-IP" mode) answer every proxied DNS query with an address
// from this block. Those answers are routing placeholders, never real targets,
// so they must not become asset rows or service addresses.
var fakeResolverCIDR = func() *net.IPNet {
	_, network, err := net.ParseCIDR("198.18.0.0/15")
	if err != nil {
		panic(err)
	}
	return network
}()

// IsFakeResolverIP reports whether value is inside the relay/fake-IP range.
func IsFakeResolverIP(value string) bool {
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip == nil {
		return false
	}
	v4 := ip.To4()
	return v4 != nil && fakeResolverCIDR.Contains(v4)
}

// storedIP blanks relay placeholder addresses before validation and upsert.
func storedIP(value string) string {
	if IsFakeResolverIP(value) {
		return ""
	}
	return strings.TrimSpace(value)
}

// storedRecordValues drops relay placeholder addresses from a DNS record set.
// Legacy callers may pack comma-separated addresses into one element.
func storedRecordValues(values []string) []string {
	if len(values) == 0 {
		return values
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		parts := strings.Split(value, ",")
		kept := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || IsFakeResolverIP(part) {
				continue
			}
			kept = append(kept, part)
		}
		if len(kept) > 0 {
			out = append(out, strings.Join(kept, ","))
		}
	}
	return out
}

// =====================================================================
// UpsertIP
// =====================================================================

// UpsertIPReq is the input for UpsertIP.
type UpsertIPReq struct {
	IP           string
	BoundDomains []string
	OpenPorts    []PortService
	TaskID       int64
}

// UpsertIP idempotently inserts or merges an IP asset.
func (s *AssetStore) UpsertIP(req UpsertIPReq) (int64, error) {
	req.IP = strings.TrimSpace(req.IP)
	if req.IP == "" {
		return 0, fmt.Errorf("ip is required")
	}
	if IsFakeResolverIP(req.IP) {
		// A relay placeholder address carries no asset identity.
		return 0, nil
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.BoundDomains = SanitizeBoundDomains(req.BoundDomains)
	req.OpenPorts = SanitizePortServices(req.OpenPorts)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertIP(req)
		})
	}
	cseg := calcCSegment(req.IP)
	companyID, err := s.resolveIPCompany(req.IP, req.BoundDomains)
	if err != nil {
		return 0, err
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	boundDomains := marshalStringArray(req.BoundDomains)
	openPortsJSON, err := marshalPortServices(req.OpenPorts)
	if err != nil {
		return 0, err
	}

	var csegVal any
	if cseg != "" {
		csegVal = cseg
	}

	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	var id int64
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(type, ip, c_segment, bound_domains, open_ports, company_id, company_source, task_ids)
VALUES ('ip', $1, $2::cidr, $3::text[], $4::jsonb[], $5, 'scope', $6::bigint[])
ON CONFLICT (ip) WHERE type = 'ip' DO UPDATE SET
    bound_domains = (SELECT ARRAY(SELECT DISTINCT unnest(assets.bound_domains || EXCLUDED.bound_domains))),
    open_ports    = (
        SELECT ARRAY(
            SELECT DISTINCT ON ((elem->>'port')::int, COALESCE(NULLIF(elem->>'protocol', ''), 'tcp')) elem
            FROM unnest(assets.open_ports || EXCLUDED.open_ports) AS elem
            ORDER BY (elem->>'port')::int,
                     COALESCE(NULLIF(elem->>'protocol', ''), 'tcp'),
                     CASE WHEN elem->>'service' IS NOT NULL AND elem->>'service' <> '' THEN 0 ELSE 1 END
        )
    ),
    c_segment  = COALESCE(assets.c_segment, EXCLUDED.c_segment),
    company_id = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen  = CASE WHEN $7::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`, req.IP, csegVal, boundDomains, openPortsJSON, companyID, taskIDs, bumpLastSeen).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	s.setCountryCode(id, req.IP)
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}
	return id, nil
}

// resolveIPCompany attributes an IP through its bound domains when they name
// exactly one company, then falls back to the IP/CIDR and ICP rules. Domain
// precedence matches recomputeAttributionTx: a hostname is a stronger statement
// than the network it currently answers from.
func (s *AssetStore) resolveIPCompany(ip string, domains []string) (*int64, error) {
	if s.tx != nil && len(domains) > 0 {
		companyID, err := resolveUniqueCompanyByDomains(s.tx, domains)
		if err != nil || companyID != nil {
			return companyID, err
		}
	}
	return s.resolveCompanyWithICP("", ip, "")
}

// AppendIPPort appends a {port, service} entry to an existing IP asset's open_ports.
func (s *AssetStore) AppendIPPort(ipStr string, port int, serviceName string) error {
	if ipStr == "" || port == 0 {
		return nil
	}
	entry, _ := json.Marshal(map[string]any{"port": port, "service": serviceName})
	_, err := s.db.Exec(`
UPDATE assets SET
    open_ports = (
        SELECT ARRAY(
            SELECT DISTINCT ON ((elem->>'port')::int, COALESCE(NULLIF(elem->>'protocol', ''), 'tcp')) elem
            FROM unnest(open_ports || ARRAY[$1::jsonb]) AS elem
            ORDER BY (elem->>'port')::int,
                     COALESCE(NULLIF(elem->>'protocol', ''), 'tcp'),
                     CASE WHEN elem->>'service' IS NOT NULL AND elem->>'service' <> '' THEN 0 ELSE 1 END
        )
    ),
    last_seen = now()
WHERE type = 'ip' AND ip = $2`, string(entry), ipStr)
	return err
}

// AppendIPBoundDomain appends a domain to an existing IP asset's bound_domains.
func (s *AssetStore) AppendIPBoundDomain(ipStr, domain string) error {
	if ipStr == "" || domain == "" {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE assets SET
    bound_domains = (SELECT ARRAY(SELECT DISTINCT unnest(bound_domains || ARRAY[$1::text]))),
    last_seen = now()
WHERE type = 'ip' AND ip = $2`, domain, ipStr)
	return err
}

// =====================================================================
// UpsertSubdomain
// =====================================================================

// UpsertSubdomainReq is the input for UpsertSubdomain.
type UpsertSubdomainReq struct {
	Domain      string
	RecordType  string
	RecordValue []string
	ICP         string
	TaskID      int64
}

// UpsertSubdomain idempotently inserts or merges a subdomain asset and triggers
// side effects: root_domain upsert + IP bound_domains update.
func (s *AssetStore) UpsertSubdomain(req UpsertSubdomainReq) (id int64, err error) {
	domain, err := NormalizeAssetDomain(req.Domain)
	if err != nil {
		return 0, err
	}
	req.RecordType = strings.ToUpper(SanitizeAssetText(req.RecordType, 16))
	req.RecordValue = SanitizeAssetStringList(storedRecordValues(req.RecordValue), 100, 2048)
	req.ICP = SanitizeAssetText(req.ICP, 64)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertSubdomain(req)
		})
	}

	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	// Resolve by root domain first, then the asset's exact normalized ICP.
	companyID, err := s.resolveCompanyWithICP(rootDomain, "", req.ICP)
	if err != nil {
		return 0, err
	}

	// side effect 1: ensure root domain exists
	_, _ = s.UpsertRootDomain(UpsertRootDomainReq{
		Domain: rootDomain,
		TaskID: req.TaskID,
	})

	// side effect 2: if A/AAAA record, upsert each IP + bind domain.
	// RecordValue is []string; each element may itself be comma-separated (legacy).
	var ipStr string // first valid IP, used for the subdomain row itself
	if req.RecordType == "A" || req.RecordType == "AAAA" {
		for _, rv := range req.RecordValue {
			for part := range strings.SplitSeq(rv, ",") {
				candidate := strings.TrimSpace(part)
				if candidate == "" || net.ParseIP(candidate) == nil {
					continue
				}
				if ipStr == "" {
					ipStr = candidate
				}
				_, _ = s.UpsertIP(UpsertIPReq{
					IP:           candidate,
					BoundDomains: []string{domain},
					TaskID:       req.TaskID,
				})
			}
		}
	}

	cseg := calcCSegment(ipStr)
	if companyID == nil && ipStr != "" {
		companyID, _ = s.resolveCompanyWithICP("", ipStr, "")
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	var icpVal, csegVal, ipVal any
	if req.ICP != "" {
		icpVal = req.ICP
	}
	if cseg != "" {
		csegVal = cseg
	}
	if ipStr != "" {
		ipVal = ipStr
	}
	recordType := req.RecordType
	recordValueArr := marshalStringArray(req.RecordValue)

	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	priority := s.provenancePriority(req.TaskID)
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(type, domain, root_domain, record_type, record_value, ip, c_segment, icp, company_id, company_source, task_ids)
VALUES ('subdomain', $1, $2, $3, $4::text[], $5, $6::cidr, $7, $8, 'scope', $9::bigint[])
ON CONFLICT (domain) WHERE type = 'subdomain' DO UPDATE SET
    ip           = CASE
        WHEN COALESCE(assets.ip,'') = '' AND EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind) THEN
            CASE WHEN EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
                 WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULL
                 ELSE assets.ip END
        ELSE assets.ip END,
    c_segment    = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.c_segment, assets.c_segment)
        ELSE COALESCE(assets.c_segment, EXCLUDED.c_segment) END,
    icp          = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.icp, assets.icp)
        ELSE COALESCE(assets.icp, EXCLUDED.icp) END,
    company_id   = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    task_ids     = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    record_value = (SELECT ARRAY(SELECT DISTINCT unnest(assets.record_value || EXCLUDED.record_value))),
    extra        = assets.extra || EXCLUDED.extra,
    last_seen    = CASE WHEN $10::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`, domain, rootDomain, recordType, recordValueArr, ipVal, csegVal, icpVal, companyID, taskIDs, bumpLastSeen, priority).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	s.setCountryCode(id, ipStr)
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}
	return id, nil
}

// ensureServiceSubdomain records the DNS host behind a service observation as
// a first-class subdomain asset. A URL or open port proves the name exists even
// when subfinder never listed it, so the subdomain tab and asset families stay
// consistent with the service view. Root domains and IP literals already have
// their own rows and are ignored here.
func (s *AssetStore) ensureServiceSubdomain(domain, rootDomain, ip string, taskID int64) error {
	domain = strings.TrimSpace(domain)
	if domain == "" || rootDomain == "" || domain == rootDomain || net.ParseIP(domain) != nil {
		return nil
	}
	// Service ingestion must not fail because a scanner reported a host that is
	// not a valid asset domain (underscores, over-long labels, wildcards). Keep
	// the service row and skip only the subdomain promotion.
	if _, err := NormalizeAssetDomain(domain); err != nil {
		return nil
	}
	req := UpsertSubdomainReq{Domain: domain, TaskID: taskID}
	if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
		req.RecordType = "A"
		if parsed.To4() == nil {
			req.RecordType = "AAAA"
		}
		req.RecordValue = []string{parsed.String()}
	}
	_, err := s.UpsertSubdomain(req)
	return err
}

// =====================================================================
// UpsertApp
// =====================================================================

// UpsertAppReq is the input for UpsertApp.
type UpsertAppReq struct {
	Name        string
	BundleID    string
	Category    string
	Description string
	ICP         string
	CompanyID   *int64 // explicit override; nil = exact ICP auto-attribution when available
	TaskID      int64
	// Extra carries source-specific metadata such as platform, developer,
	// version, icon_url and store_url without widening the assets table.
	Extra map[string]any
}

// UpsertApp idempotently inserts or merges an app asset.
func (s *AssetStore) UpsertApp(req UpsertAppReq) (int64, error) {
	req.Name = SanitizeAssetText(req.Name, 200)
	if req.Name == "" {
		return 0, fmt.Errorf("app name is required")
	}
	req.BundleID = SanitizeAssetText(req.BundleID, 200)
	req.Category = SanitizeAssetText(req.Category, 100)
	req.Description = SanitizeAssetText(req.Description, 4000)
	req.ICP = SanitizeAssetText(req.ICP, 64)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertApp(req)
		})
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	var bundleVal, catVal, descVal, icpVal, companyIDVal any
	companySource := "scope"
	if req.BundleID != "" {
		bundleVal = req.BundleID
	}
	if req.Category != "" {
		catVal = req.Category
	}
	if req.Description != "" {
		descVal = req.Description
	}
	if req.ICP != "" {
		icpVal = req.ICP
	}
	if req.CompanyID != nil {
		companyIDVal = *req.CompanyID
		companySource = "explicit"
	} else {
		companyID, err := s.resolveCompanyWithICP("", "", req.ICP)
		if err != nil {
			return 0, err
		}
		if companyID != nil {
			companyIDVal = *companyID
		}
	}

	var id int64
	var inserted bool
	var err error
	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	priority := s.provenancePriority(req.TaskID)
	extraRaw, err := json.Marshal(req.Extra)
	if err != nil {
		return 0, err
	}
	if string(extraRaw) == "null" {
		extraRaw = []byte(`{}`)
	}

	if req.BundleID != "" {
		err = s.tx.QueryRow(`
INSERT INTO assets(type, bundle_id, app_name, category, app_description, app_icp, company_id, company_source, task_ids, extra)
VALUES ('app', $1, $2, $3, $4, $5, $6, $7, $8::bigint[], $9::jsonb)
ON CONFLICT (bundle_id) WHERE type = 'app' AND bundle_id IS NOT NULL DO UPDATE SET
    app_name        = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.app_name, assets.app_name)
        ELSE COALESCE(assets.app_name, EXCLUDED.app_name) END,
    category        = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.category, assets.category)
        ELSE COALESCE(assets.category, EXCLUDED.category) END,
    app_description = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.app_description, assets.app_description)
        ELSE COALESCE(assets.app_description, EXCLUDED.app_description) END,
    app_icp         = CASE
        WHEN $11::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.app_icp, assets.app_icp)
        ELSE COALESCE(assets.app_icp, EXCLUDED.app_icp) END,
    extra           = COALESCE(assets.extra, '{}'::jsonb) || EXCLUDED.extra,
    company_id      = CASE
        WHEN EXCLUDED.company_source = 'explicit' THEN EXCLUDED.company_id
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source  = CASE
        WHEN EXCLUDED.company_source = 'explicit' THEN 'explicit'
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    task_ids        = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen       = CASE WHEN $10::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`, bundleVal, req.Name, catVal, descVal, icpVal, companyIDVal, companySource, taskIDs, extraRaw, bumpLastSeen, priority).Scan(&id, &inserted)
	} else {
		err = s.tx.QueryRow(`
INSERT INTO assets(type, bundle_id, app_name, category, app_description, app_icp, company_id, company_source, task_ids, extra)
VALUES ('app', NULL, $1, $2, $3, $4, $5, $6, $7::bigint[], $8::jsonb)
ON CONFLICT (app_name) WHERE type = 'app' AND bundle_id IS NULL DO UPDATE SET
    category        = CASE
        WHEN $10::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.category, assets.category)
        ELSE COALESCE(assets.category, EXCLUDED.category) END,
    app_description = CASE
        WHEN $10::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.app_description, assets.app_description)
        ELSE COALESCE(assets.app_description, EXCLUDED.app_description) END,
    app_icp         = CASE
        WHEN $10::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.app_icp, assets.app_icp)
        ELSE COALESCE(assets.app_icp, EXCLUDED.app_icp) END,
    extra           = COALESCE(assets.extra, '{}'::jsonb) || EXCLUDED.extra,
    company_id      = CASE
        WHEN EXCLUDED.company_source = 'explicit' THEN EXCLUDED.company_id
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source  = CASE
        WHEN EXCLUDED.company_source = 'explicit' THEN 'explicit'
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    task_ids        = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen       = CASE WHEN $9::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`, req.Name, catVal, descVal, icpVal, companyIDVal, companySource, taskIDs, extraRaw, bumpLastSeen, priority).Scan(&id, &inserted)
	}
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}
	return id, nil
}

// =====================================================================
// UpsertHTTPService
// =====================================================================

// UpsertHTTPServiceReq is the input for UpsertHTTPService.
type UpsertHTTPServiceReq struct {
	URL           string
	Technologies  []string
	StatusCode    *int
	ContentLength *int64
	PageTitle     string
	FaviconMMH3   string
	FaviconURL    string
	Product       string
	Version       string
	CPE           []string
	Auth          []map[string]any
	IP            string // optional, from async DNS
	TaskID        int64
}

// UpsertHTTPService inserts or merges an HTTP service asset. Domain, port,
// service_name, and root_domain are auto-extracted from URL.
func (s *AssetStore) UpsertHTTPService(req UpsertHTTPServiceReq) (int64, error) {
	normURL, err := NormalizeAssetURL(req.URL)
	if err != nil {
		return 0, err
	}
	req.IP = storedIP(req.IP)
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	if err := ValidateAssetStatusCode(req.StatusCode); err != nil {
		return 0, err
	}
	if err := ValidateAssetContentLength(req.ContentLength); err != nil {
		return 0, err
	}
	req.PageTitle = SanitizeAssetText(req.PageTitle, 512)
	req.FaviconMMH3 = SanitizeAssetText(req.FaviconMMH3, 128)
	req.FaviconURL = SanitizeAssetText(req.FaviconURL, 2048)
	req.Product = SanitizeAssetText(req.Product, 128)
	req.Version = SanitizeAssetText(req.Version, 128)
	req.CPE = SanitizeAssetStringList(req.CPE, 8, 128)
	req.Technologies = SanitizeAssetStringList(req.Technologies, 64, 128)
	req.Auth = CapAssetRecords(req.Auth, 32)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertHTTPService(req)
		})
	}
	domain, port, serviceName := parseURL(normURL)
	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	cseg := calcCSegment(req.IP)
	companyID, err := s.resolveCompanyWithICP(rootDomain, req.IP, "")
	if err != nil {
		return 0, err
	}
	// A URL observation proves the DNS name exists even when subfinder or the
	// target scope never listed it (FOFA rows, passive URLs, crawls). Keep the
	// host as a first-class subdomain asset so the subdomain tab and asset
	// families agree with the service view. Root domains and IP literals are
	// already represented by their own rows.
	if err := s.ensureServiceSubdomain(domain, rootDomain, req.IP, req.TaskID); err != nil {
		return 0, err
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	techsArr := marshalStringArray(req.Technologies)
	cpeArr := marshalStringArray(req.CPE)
	authJSON, err := marshalJSONBArray(req.Auth)
	if err != nil {
		return 0, err
	}

	var domainVal, ipVal, csegVal, titleVal, faviconVal any
	if domain != "" {
		domainVal = domain
	}
	if req.IP != "" {
		ipVal = req.IP
	}
	if cseg != "" {
		csegVal = cseg
	}
	if req.PageTitle != "" {
		titleVal = req.PageTitle
	}
	if req.FaviconMMH3 != "" {
		faviconVal = req.FaviconMMH3
	}
	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	priority := s.provenancePriority(req.TaskID)
	var id int64
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, url, service_type, service_name, domain, ip, port, root_domain,
    c_segment, favicon_mmh3, technologies, status_code, content_length, page_title,
    auth, company_id, company_source, task_ids, favicon_url,
    service_product, service_version, service_cpe
)
VALUES (
    'service', $1, 'http', $2, $3, $4, $5, $6,
    $7::cidr, $8, $9::text[], $10, $11, $12,
    $13::jsonb[], $14, 'scope', $15::bigint[], $17, $18, $19, $20::text[]
)
ON CONFLICT (url) WHERE type = 'service' AND service_type = 'http' DO UPDATE SET
    status_code    = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.status_code, assets.status_code)
        ELSE COALESCE(assets.status_code, EXCLUDED.status_code) END,
    content_length = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.content_length, assets.content_length)
        ELSE COALESCE(assets.content_length, EXCLUDED.content_length) END,
    page_title     = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.page_title,''), assets.page_title)
        ELSE COALESCE(NULLIF(assets.page_title,''), EXCLUDED.page_title) END,
    favicon_mmh3   = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.favicon_mmh3,''), assets.favicon_mmh3)
        ELSE COALESCE(NULLIF(assets.favicon_mmh3,''), EXCLUDED.favicon_mmh3) END,
    favicon_url    = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.favicon_url,''), assets.favicon_url)
        ELSE COALESCE(NULLIF(assets.favicon_url,''), EXCLUDED.favicon_url) END,
    service_product = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.service_product,''), assets.service_product)
        ELSE COALESCE(NULLIF(assets.service_product,''), EXCLUDED.service_product) END,
    service_version = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.service_version,''), assets.service_version)
        ELSE COALESCE(NULLIF(assets.service_version,''), EXCLUDED.service_version) END,
    service_cpe = (
        SELECT ARRAY(
            SELECT DISTINCT unnest(assets.service_cpe || EXCLUDED.service_cpe)
        )
    ),
    ip             = CASE
        WHEN COALESCE(assets.ip,'') = '' AND EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind) THEN
            CASE WHEN EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
                 WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULL
                 ELSE assets.ip END
        ELSE assets.ip END,
    c_segment      = CASE
        WHEN $21::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.c_segment, assets.c_segment)
        ELSE COALESCE(assets.c_segment, EXCLUDED.c_segment) END,
    technologies   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.technologies || EXCLUDED.technologies))),
    auth           = (
        SELECT ARRAY(
            SELECT DISTINCT ON (elem::text) elem
            FROM unnest(assets.auth || EXCLUDED.auth) AS elem
        )
    ),
    task_ids       = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    company_id     = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    last_seen      = CASE WHEN $16::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`,
		normURL, serviceName, domainVal, ipVal, nullableInt(port), rootDomain,
		csegVal, faviconVal, techsArr, req.StatusCode, req.ContentLength, titleVal,
		authJSON, companyID, taskIDs, bumpLastSeen, req.FaviconURL,
		req.Product, req.Version, cpeArr, priority,
	).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	s.setCountryCode(id, req.IP)
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}

	// side effects: register root_domain + subdomain as their own assets too
	s.linkHostAssets(domain, rootDomain, req.TaskID)
	if req.IP != "" {
		var boundDomains []string
		if domain != "" {
			boundDomains = []string{domain}
		}
		var openPorts []PortService
		if port > 0 {
			openPorts = []PortService{{Port: port, Service: serviceName}}
		}
		_, _ = s.UpsertIP(UpsertIPReq{
			IP:           req.IP,
			BoundDomains: boundDomains,
			OpenPorts:    openPorts,
			TaskID:       req.TaskID,
		})
	}
	return id, nil
}

// =====================================================================
// UpsertOtherService
// =====================================================================

// UpsertOtherServiceReq is the input for UpsertOtherService.
type UpsertOtherServiceReq struct {
	Domain      string // domain or ip required
	IP          string
	Port        int
	ServiceName string
	Product     string
	Version     string
	CPE         []string
	Auth        []map[string]any
	TaskID      int64
}

// UpsertOtherService inserts or merges a non-HTTP service asset.
func (s *AssetStore) UpsertOtherService(req UpsertOtherServiceReq) (int64, error) {
	req.Domain = strings.TrimSpace(req.Domain)
	req.IP = storedIP(req.IP)
	if req.IP == "" && req.Domain == "" {
		// Only a relay placeholder address was supplied.
		return 0, nil
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	if req.Port == 0 {
		return 0, fmt.Errorf("port is required")
	}
	if req.ServiceName == "" {
		return 0, fmt.Errorf("service_name is required")
	}
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertOtherService(req)
		})
	}
	// normalize service_name (lowercase) so the (domain,ip,port,service_name)
	// dedup key doesn't split "SSH" and "ssh" into separate rows.
	serviceName := strings.ToLower(SanitizeAssetText(req.ServiceName, 64))
	if serviceName == "" {
		return 0, fmt.Errorf("service_name is required")
	}
	product := SanitizeAssetText(req.Product, 128)
	version := SanitizeAssetText(req.Version, 128)
	cpe := SanitizeAssetStringList(req.CPE, 8, 128)
	req.Auth = CapAssetRecords(req.Auth, 32)

	domain := ""
	var err error
	if req.Domain != "" {
		domain, err = NormalizeAssetDomain(req.Domain)
		if err != nil {
			return 0, err
		}
	}
	var rootDomain string
	if domain != "" {
		rootDomain, _ = RootDomain(domain)
		if rootDomain == "" {
			rootDomain = domain
		}
	}

	cseg := calcCSegment(req.IP)
	companyID, err := s.resolveCompanyWithICP(rootDomain, req.IP, "")
	if err != nil {
		return 0, err
	}
	if err := s.ensureServiceSubdomain(domain, rootDomain, req.IP, req.TaskID); err != nil {
		return 0, err
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	authJSON, err := marshalJSONBArray(req.Auth)
	if err != nil {
		return 0, err
	}
	cpeArr := marshalStringArray(cpe)

	var domainVal, rootDomainVal, ipVal, csegVal any
	if domain != "" {
		domainVal = domain
	}
	if rootDomain != "" {
		rootDomainVal = rootDomain
	}
	if req.IP != "" {
		ipVal = req.IP
	}
	if cseg != "" {
		csegVal = cseg
	}

	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	priority := s.provenancePriority(req.TaskID)
	var id int64
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, service_type, service_name, service_product, service_version, service_cpe,
    domain, ip, port, root_domain, c_segment, auth, company_id, company_source, task_ids
)
VALUES ('service', 'other', $1, $2, $3, $4::text[], $5, $6, $7, $8, $9::cidr, $10::jsonb[], $11, 'scope', $12::bigint[])
ON CONFLICT (COALESCE(domain,''), COALESCE(ip,''), port, service_name) WHERE type = 'service' AND service_type = 'other' DO UPDATE SET
    domain     = COALESCE(EXCLUDED.domain,     assets.domain),
    ip         = CASE
        WHEN COALESCE(assets.ip,'') = '' AND EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
        WHEN $14::int >= asset_source_priority(assets.primary_source_kind) THEN
            CASE WHEN EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
                 WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULL
                 ELSE assets.ip END
        ELSE assets.ip END,
    c_segment  = CASE
        WHEN $14::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(EXCLUDED.c_segment, assets.c_segment)
        ELSE COALESCE(assets.c_segment, EXCLUDED.c_segment) END,
    service_product = CASE
        WHEN $14::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.service_product,''), assets.service_product)
        ELSE COALESCE(NULLIF(assets.service_product,''), EXCLUDED.service_product) END,
    service_version = CASE
        WHEN $14::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF(EXCLUDED.service_version,''), assets.service_version)
        ELSE COALESCE(NULLIF(assets.service_version,''), EXCLUDED.service_version) END,
    service_cpe = (
        SELECT ARRAY(
            SELECT DISTINCT unnest(assets.service_cpe || EXCLUDED.service_cpe)
        )
    ),
    auth       = (
        SELECT ARRAY(
            SELECT DISTINCT ON (elem::text) elem
            FROM unnest(assets.auth || EXCLUDED.auth) AS elem
        )
    ),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    company_id = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    last_seen  = CASE WHEN $13::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`,
		serviceName, product, version, cpeArr, domainVal, ipVal, req.Port, rootDomainVal,
		csegVal, authJSON, companyID, taskIDs, bumpLastSeen, priority,
	).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	s.setCountryCode(id, req.IP)
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}

	// side effects
	if req.IP != "" && req.Port > 0 {
		var boundDomains []string
		if domain != "" {
			boundDomains = []string{domain}
		}
		_, _ = s.UpsertIP(UpsertIPReq{
			IP:           req.IP,
			BoundDomains: boundDomains,
			OpenPorts:    []PortService{{Port: req.Port, Service: serviceName}},
			TaskID:       req.TaskID,
		})
	}
	s.linkHostAssets(domain, rootDomain, req.TaskID)
	return id, nil
}

// linkHostAssets ensures a service/endpoint's host is also registered as its own
// root_domain and (when it's a real subdomain, not the apex or an IP) subdomain
// asset — so those asset types stay populated and can anchor task scope. Best-effort.
func (s *AssetStore) linkHostAssets(domain, rootDomain string, taskID int64) {
	if rootDomain != "" {
		_, _ = s.UpsertRootDomain(UpsertRootDomainReq{Domain: rootDomain, TaskID: taskID})
	}
	if domain != "" && domain != rootDomain && net.ParseIP(domain) == nil {
		_, _ = s.UpsertSubdomain(UpsertSubdomainReq{Domain: domain, TaskID: taskID})
	}
}

// =====================================================================
// UpsertEndpoint
// =====================================================================

// UpsertEndpointReq is the input for UpsertEndpoint.
type UpsertEndpointReq struct {
	URL    string
	Method string
	Params []map[string]any
	IP     string // optional
	TaskID int64
}

// UpsertEndpoint inserts or merges an endpoint asset. Domain, port, root_domain
// are auto-extracted from the URL.
func (s *AssetStore) UpsertEndpoint(req UpsertEndpointReq) (int64, error) {
	normURL, err := NormalizeAssetURL(req.URL)
	if err != nil {
		return 0, err
	}
	method, err := NormalizeHTTPMethod(req.Method)
	if err != nil {
		return 0, err
	}
	req.IP = storedIP(req.IP)
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.Params = CapAssetRecords(req.Params, 200)
	if s.tx == nil {
		return s.withCompanyScopeMutation(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertEndpoint(req)
		})
	}
	domain, port, _ := parseURL(normURL)
	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	cseg := calcCSegment(req.IP)
	companyID, err := s.resolveCompanyWithICP(rootDomain, req.IP, "")
	if err != nil {
		return 0, err
	}

	var taskIDs string
	if req.TaskID > 0 {
		taskIDs = fmt.Sprintf("{%d}", req.TaskID)
	} else {
		taskIDs = "{}"
	}

	paramsJSON, err := marshalJSONBArray(req.Params)
	if err != nil {
		return 0, err
	}

	var domainVal, rootDomainVal, ipVal, csegVal any
	if domain != "" {
		domainVal = domain
	}
	if rootDomain != "" {
		rootDomainVal = rootDomain
	}
	if req.IP != "" {
		ipVal = req.IP
	}
	if cseg != "" {
		csegVal = cseg
	}

	bumpLastSeen := s.bumpsLastSeen(req.TaskID)
	var id int64
	var inserted bool
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, url, method, domain, ip, port, root_domain,
    params, company_id, company_source, task_ids, c_segment
)
VALUES ('endpoint', $1, $2, $3, $4, $5, $6, $7::jsonb[], $8, 'scope', $9::bigint[], $10::cidr)
ON CONFLICT (url, method) WHERE type = 'endpoint' DO UPDATE SET
    params     = (
        SELECT ARRAY(
            SELECT DISTINCT ON ((elem->>'location'), (elem->>'name')) elem
            FROM unnest(assets.params || EXCLUDED.params) AS elem
            ORDER BY (elem->>'location'), (elem->>'name'), elem::text DESC
        )
    ),
    ip         = CASE WHEN EXCLUDED.ip IS NOT NULL THEN EXCLUDED.ip
                      WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULL
                      ELSE assets.ip END,
    c_segment  = COALESCE(EXCLUDED.c_segment, assets.c_segment),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    company_id = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN assets.company_id
        ELSE COALESCE(EXCLUDED.company_id, assets.company_id)
    END,
    company_source = CASE
        WHEN assets.company_source = 'explicit' AND assets.company_id IS NOT NULL THEN 'explicit'
        WHEN EXCLUDED.company_id IS NOT NULL THEN 'scope'
        ELSE assets.company_source
    END,
    last_seen  = CASE WHEN $11::boolean THEN now() ELSE assets.last_seen END
RETURNING id, (xmax = 0)`,
		normURL, method, domainVal, ipVal, nullableInt(port), rootDomainVal,
		paramsJSON, companyID, taskIDs, csegVal, bumpLastSeen,
	).Scan(&id, &inserted)
	if err != nil {
		return 0, err
	}
	if err := s.recordDefaultProvenance(id, req.TaskID); err != nil {
		return 0, err
	}
	s.setCountryCode(id, req.IP)
	if inserted {
		s.db.AssetIngestHooks().EnqueueTx(s.tx, id)
	}
	// side effects: endpoint previously registered none — register its host as
	// root_domain + subdomain(+IP) so those asset types get populated too.
	s.linkHostAssets(domain, rootDomain, req.TaskID)
	if req.IP != "" {
		_, _ = s.UpsertIP(UpsertIPReq{IP: req.IP, TaskID: req.TaskID})
	}
	return id, nil
}

// =====================================================================
// Query helpers
// =====================================================================

// QueryByType returns assets rows of a given type, newest first.
func (s *AssetStore) QueryByType(typ string, limit, offset int) ([]*Asset, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(assetSelectCols+`
WHERE type = $1 AND COALESCE(quality,'ok') = 'ok'
ORDER BY last_seen DESC, id DESC
LIMIT $2 OFFSET $3`, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// CountByType returns the total number of assets of a type (for server-side pagination).
func (s *AssetStore) CountByType(typ string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM assets WHERE type = $1 AND COALESCE(quality,'ok') = 'ok'`, typ).Scan(&n)
	return n, err
}

// QueryByCompany returns assets for a company, optionally filtered by type.
// limit <= 0 means no limit.
func (s *AssetStore) QueryByCompany(companyID int64, typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE company_id = $1 AND COALESCE(quality,'ok') = 'ok'`
	args := []any{companyID}
	if typ != "" {
		args = append(args, typ)
		q += fmt.Sprintf(` AND type = $%d`, len(args))
	}
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

func (s *AssetStore) CountByCompany(companyID int64, typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE company_id = $1 AND COALESCE(quality,'ok') = 'ok'`
	args := []any{companyID}
	if typ != "" {
		args = append(args, typ)
		q += fmt.Sprintf(` AND type = $%d`, len(args))
	}
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

// QueryUnassigned returns assets with no company, optionally filtered by type.
func (s *AssetStore) QueryUnassigned(typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE company_id IS NULL AND COALESCE(quality,'ok') = 'ok'`
	args := []any{}
	if typ != "" {
		args = append(args, typ)
		q += ` AND type = $1`
	}
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// CountUnassigned counts assets with no company, optionally filtered by type.
func (s *AssetStore) CountUnassigned(typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE company_id IS NULL AND COALESCE(quality,'ok') = 'ok'`
	args := []any{}
	if typ != "" {
		args = append(args, typ)
		q += ` AND type = $1`
	}
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

// UpdateAssetTags replaces the operator-managed tags of one asset.
func (s *AssetStore) UpdateAssetTags(assetID int64, tags []string) (*Asset, error) {
	res, err := s.db.Exec(`UPDATE assets SET tags=$1, updated_at=now() WHERE id=$2`, tags, assetID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrAssetNotFound
	}
	items, err := s.GetByIDs([]int64{assetID})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrAssetNotFound
	}
	return items[0], nil
}

func pageClause(args *[]any, limit, offset int) string {
	q := ` ORDER BY last_seen DESC, id DESC`
	if limit > 0 {
		*args = append(*args, limit)
		q += fmt.Sprintf(` LIMIT $%d`, len(*args))
	}
	if offset > 0 {
		*args = append(*args, offset)
		q += fmt.Sprintf(` OFFSET $%d`, len(*args))
	}
	return q
}

// QueryByTask returns assets rows that have a given task_id in task_ids.
func (s *AssetStore) QueryByTask(taskID int64, typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE $1 = ANY(task_ids) AND COALESCE(quality,'ok') = 'ok'`
	args := []any{taskID}
	if typ != "" {
		args = append(args, typ)
		q += fmt.Sprintf(` AND type = $%d`, len(args))
	}
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assets, err := scanAssets(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateTaskAssetSources(taskID, assets); err != nil {
		return nil, err
	}
	return assets, nil
}

func (s *AssetStore) CountByTask(taskID int64, typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE $1 = ANY(task_ids) AND COALESCE(quality,'ok') = 'ok'`
	args := []any{taskID}
	if typ != "" {
		args = append(args, typ)
		q += fmt.Sprintf(` AND type = $%d`, len(args))
	}
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

func (s *AssetStore) CountsByTypeForTask(taskID int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT type, COUNT(*) FROM assets WHERE $1 = ANY(task_ids) AND COALESCE(quality,'ok') = 'ok' GROUP BY type`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

// DeleteByTaskID removes assets owned only by taskID and detaches taskID from
// assets shared with other tasks. Full task deletion uses the coordinated
// transaction in DeleteTaskCascadePrepared; this method remains for callers
// that explicitly manage only asset associations.
func (s *AssetStore) DeleteByTaskID(taskID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM assets WHERE task_ids = ARRAY[$1]::bigint[]`, taskID)
	if err != nil {
		return 0, err
	}
	deleted, _ := res.RowsAffected()
	if _, err := s.db.Exec(`UPDATE assets SET task_ids = array_remove(task_ids, $1) WHERE $1 = ANY(task_ids)`, taskID); err != nil {
		return deleted, err
	}
	return deleted, nil
}

// HostsByTask returns the exact HTTP host candidates attached to a task's
// assets. Domain/IP columns cover root domains, subdomains and non-HTTP
// services; URL covers HTTP services and endpoints.
func (s *AssetStore) HostsByTask(taskID int64) ([]string, error) {
	rows, err := s.db.Query(`
SELECT COALESCE(domain,''), COALESCE(ip,''), COALESCE(url,'')
FROM assets WHERE $1 = ANY(task_ids)`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hosts := make(map[string]struct{})
	add := func(host string) {
		host = strings.TrimSpace(strings.ToLower(host))
		if host != "" {
			hosts[host] = struct{}{}
		}
	}
	for rows.Next() {
		var domain, ip, rawURL string
		if err := rows.Scan(&domain, &ip, &rawURL); err != nil {
			return nil, err
		}
		add(domain)
		add(ip)
		if u, err := url.Parse(rawURL); err == nil {
			add(u.Hostname())
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(hosts))
	for host := range hosts {
		out = append(out, host)
	}
	sort.Strings(out)
	return out, nil
}

// HostsForTaskDeletion returns hosts that belong to the task being deleted and
// are not referenced by any other live task. Current-task candidates include
// both task_ids ownership and exploration anchors so legacy seeded assets (which
// were anchor-only) are covered. Protection is host-wide: if another live task
// references any asset for a candidate host, that host's global traffic remains.
func (s *AssetStore) HostsForTaskDeletion(taskID, explorationID int64) ([]string, error) {
	return hostsForTaskDeletion(s.db, taskID, explorationID)
}

type rowsQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// hostsForTaskDeletion is shared by the read-only AssetStore API and the task
// deletion transaction. Coordinated traffic deletion must call it through the
// transaction path so asset/anchor writes stay locked until the task delete is
// committed.
func hostsForTaskDeletion(q rowsQuerier, taskID, explorationID int64) ([]string, error) {
	rows, err := q.Query(`
WITH current_assets AS (
  SELECT id FROM assets WHERE $1 = ANY(task_ids)
  UNION
  SELECT ea.asset_id
  FROM exploration_anchors ea
  JOIN exploration_nodes n ON n.id=ea.node_id
  WHERE n.exploration_id=$2
),
other_assets AS (
  SELECT DISTINCT a.id
  FROM assets a
  WHERE EXISTS (
    SELECT 1 FROM tasks t
    WHERE t.id<>$1 AND t.deleted_at IS NULL AND t.id=ANY(a.task_ids)
  ) OR EXISTS (
    SELECT 1
    FROM exploration_anchors ea
    JOIN exploration_nodes n ON n.id=ea.node_id
    JOIN tasks t ON t.exploration_id=n.exploration_id
    WHERE ea.asset_id=a.id AND t.id<>$1 AND t.deleted_at IS NULL
  )
)
SELECT COALESCE(a.domain,''), COALESCE(a.ip,''), COALESCE(a.url,''), true
FROM assets a JOIN current_assets c ON c.id=a.id
UNION ALL
SELECT COALESCE(a.domain,''), COALESCE(a.ip,''), COALESCE(a.url,''), false
FROM assets a JOIN other_assets o ON o.id=a.id`, taskID, explorationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := make(map[string]struct{})
	protected := make(map[string]struct{})
	add := func(dst map[string]struct{}, raw string) {
		raw = strings.TrimSpace(strings.ToLower(raw))
		if raw != "" {
			dst[raw] = struct{}{}
		}
	}
	for rows.Next() {
		var domain, ip, rawURL string
		var candidate bool
		if err := rows.Scan(&domain, &ip, &rawURL, &candidate); err != nil {
			return nil, err
		}
		dst := protected
		if candidate {
			dst = candidates
		}
		add(dst, domain)
		add(dst, ip)
		if u, err := url.Parse(rawURL); err == nil {
			add(dst, u.Hostname())
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(candidates))
	for host := range candidates {
		if _, shared := protected[host]; !shared {
			out = append(out, host)
		}
	}
	sort.Strings(out)
	return out, nil
}

const assetSelectCols = `SELECT id, type, company_id, array_to_json(task_ids)::text,
       COALESCE(domain,''), COALESCE(root_domain,''), COALESCE(ip,''),
       COALESCE(c_segment::text,''), port,
       COALESCE(icp,''), array_to_json(bound_domains)::text, array_to_json(open_ports)::text, COALESCE(record_type,''),
       array_to_json(record_value)::text, COALESCE(bundle_id,''), COALESCE(app_name,''),
       COALESCE(category,''), COALESCE(app_description,''), COALESCE(app_icp,''),
       COALESCE(url,''), COALESCE(service_type,''), COALESCE(service_name,''),
       COALESCE(service_product,''), COALESCE(service_version,''), array_to_json(service_cpe)::text,
       COALESCE(favicon_mmh3,''), COALESCE(favicon_url,''), status_code, content_length,
       COALESCE(page_title,''), array_to_json(technologies)::text, array_to_json(auth)::text,
       COALESCE(method,''), array_to_json(params)::text, extra,
       COALESCE(quality,'ok'), COALESCE(quality_reason,''),
       COALESCE(primary_source_kind,'legacy'), COALESCE(primary_source_ref,''), COALESCE(source_count,1),
       last_seen::text, COALESCE(first_seen::text,''),
       COALESCE(web_server,''), COALESCE(cdn_name,''), COALESCE(jarm,''),
       COALESCE(tls,'{}'::jsonb), array_to_json(tags)::text, COALESCE(response_body_hash,''),
       CASE
           WHEN screenshot_artifact_id IS NOT NULL
                AND EXISTS (
                    SELECT 1 FROM scan_artifacts sa
                    WHERE sa.id=assets.screenshot_artifact_id AND sa.size_bytes > 0
                )
           THEN screenshot_artifact_id
       END,
       COALESCE(country_code,''),
       screenshot_attempts, COALESCE(screenshot_skip_reason,''),
       probe_attempted_at, probe_attempts
FROM assets`

// GetByIDs returns assets with the given ids (order preserved by id array order).
func (s *AssetStore) GetByIDs(ids []int64) ([]*Asset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	sql := assetSelectCols + " WHERE id IN (" + strings.Join(placeholders, ",") + ") ORDER BY last_seen DESC"
	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// DeleteByCompanyID hard-deletes all assets belonging to a company. Returns rows deleted.
func (s *AssetStore) DeleteByCompanyID(companyID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM assets WHERE company_id = $1`, companyID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteByHost hard-deletes every asset whose host exactly matches the given value:
// root_domain / subdomain / service / endpoint (they carry the host in domain or
// root_domain) plus an ip asset and its services/endpoints (ip column). The host is
// normalized the same way it is stored (DomainKey: lowercase/trim/strip trailing dot)
// so matching is exact, not fuzzy. Passing a root domain also removes its subdomains
// and their services/endpoints (they carry root_domain = that host); passing a
// subdomain/IP removes only that host's own assets. Referencing exploration_anchors
// rows are cleaned by ON DELETE CASCADE. Returns rows deleted, grouped by type.
func (s *AssetStore) DeleteByHost(host string) (map[string]int64, error) {
	h := DomainKey(host)
	if h == "" {
		return nil, fmt.Errorf("host is required")
	}
	rows, err := s.db.Query(`
DELETE FROM assets
WHERE domain = $1 OR root_domain = $1 OR ip = $1
RETURNING type`, h)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		counts[t]++
	}
	return counts, rows.Err()
}

// DeleteByIDs hard-deletes assets by their IDs. Returns the number of rows deleted.
func (s *AssetStore) DeleteByIDs(ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	res, err := s.db.Exec("DELETE FROM assets WHERE id IN ("+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CountsByType returns asset counts per type.
func (s *AssetStore) CountsByType() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT type, COUNT(*) FROM assets WHERE COALESCE(quality,'ok') = 'ok' GROUP BY type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

// CountsByTypeForCompany returns asset counts per type for one company.
func (s *AssetStore) CountsByTypeForCompany(companyID int64) (map[string]int, error) {
	rows, err := s.db.Query(
		`SELECT type, COUNT(*) FROM assets WHERE company_id = $1 AND COALESCE(quality,'ok') = 'ok' GROUP BY type`,
		companyID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

// CountsByTypeUnassigned returns per-type counts for assets with no company.
func (s *AssetStore) CountsByTypeUnassigned() (map[string]int, error) {
	rows, err := s.db.Query(
		`SELECT type, COUNT(*) FROM assets WHERE company_id IS NULL AND COALESCE(quality,'ok') = 'ok' GROUP BY type`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

// AssetCompanyCount is one company's visible asset total for the overview.
type AssetCompanyCount struct {
	CompanyID int64  `json:"company_id"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
}

// AssetOverview is the aggregate shown on the assets page landing tab. It
// deliberately excludes suspicious rows, matching the counts and list views.
type AssetOverview struct {
	Total             int                 `json:"total"`
	Assigned          int                 `json:"assigned"`
	Unassigned        int                 `json:"unassigned"`
	Companies         int                 `json:"companies"`
	NewLast7Days      int                 `json:"new_last_7_days"`
	StaleLast30Days   int                 `json:"stale_last_30_days"`
	ServiceTotal      int                 `json:"service_total"`
	ScreenshotReady   int                 `json:"screenshot_ready"`
	ScreenshotMissing int                 `json:"screenshot_missing"`
	HTTPFailed        int                 `json:"http_failed"`
	DNSPending        int                 `json:"dns_pending"`
	ByType            map[string]int      `json:"by_type"`
	BySource          map[string]int      `json:"by_source"`
	TopCompanies      []AssetCompanyCount `json:"top_companies"`
}

// Overview aggregates the current company/unassigned scope in one request.
func (s *AssetStore) Overview(companyID int64, unassigned bool) (*AssetOverview, error) {
	where, args := assetOverviewScope(companyID, unassigned)
	out := &AssetOverview{
		ByType:       map[string]int{},
		BySource:     map[string]int{},
		TopCompanies: []AssetCompanyCount{},
	}
	if err := s.db.QueryRow(`
SELECT count(*),
       count(*) FILTER (WHERE company_id IS NOT NULL),
       count(*) FILTER (WHERE company_id IS NULL),
       count(DISTINCT company_id),
       count(*) FILTER (WHERE created_at >= now() - interval '7 days'),
       count(*) FILTER (WHERE last_seen < now() - interval '30 days'),
       count(*) FILTER (WHERE type = 'service' AND COALESCE(url,'') ~* '^https?://'),
       count(*) FILTER (
           WHERE type = 'service' AND COALESCE(url,'') ~* '^https?://'
             AND EXISTS (
                 SELECT 1 FROM scan_artifacts sa
                 WHERE sa.id = assets.screenshot_artifact_id AND sa.size_bytes > 0
             )
       ),
       count(*) FILTER (
           WHERE type = 'service' AND COALESCE(url,'') ~* '^https?://'
             AND NOT EXISTS (
                 SELECT 1 FROM scan_artifacts sa
                 WHERE sa.id = assets.screenshot_artifact_id AND sa.size_bytes > 0
             )
       ),
       count(*) FILTER (
           WHERE EXISTS (
               SELECT 1 FROM asset_completion c
               WHERE c.asset_id = assets.id AND c.kind = 'http' AND c.state = 'failed'
           )
       ),
       count(*) FILTER (
           WHERE EXISTS (
               SELECT 1 FROM asset_completion c
               WHERE c.asset_id = assets.id AND c.kind = 'dns'
                 AND c.state IN ('pending','queued','running','failed')
           )
       )
FROM assets
WHERE `+where, args...).Scan(
		&out.Total, &out.Assigned, &out.Unassigned, &out.Companies,
		&out.NewLast7Days, &out.StaleLast30Days,
		&out.ServiceTotal, &out.ScreenshotReady, &out.ScreenshotMissing,
		&out.HTTPFailed, &out.DNSPending,
	); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(`SELECT type, count(*) FROM assets WHERE `+where+` GROUP BY type`, args...)
	if err != nil {
		return nil, err
	}
	counts, err := scanTypeCounts(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}
	out.ByType = counts

	rows, err = s.db.Query(`
SELECT primary_source_kind, count(*)
FROM assets
WHERE `+where+`
GROUP BY primary_source_kind`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var source string
		var count int
		if err := rows.Scan(&source, &count); err != nil {
			rows.Close()
			return nil, err
		}
		out.BySource[source] = count
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	rows, err = s.db.Query(`
SELECT a.company_id, c.name, count(*)
FROM assets a
JOIN companies c ON c.id = a.company_id
WHERE `+where+` AND a.company_id IS NOT NULL
GROUP BY a.company_id, c.name
ORDER BY count(*) DESC, c.name
LIMIT 8`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AssetCompanyCount
		if err := rows.Scan(&item.CompanyID, &item.Name, &item.Count); err != nil {
			return nil, err
		}
		out.TopCompanies = append(out.TopCompanies, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func assetOverviewScope(companyID int64, unassigned bool) (string, []any) {
	where := "COALESCE(quality,'ok') = 'ok'"
	var args []any
	switch {
	case companyID > 0:
		where += " AND company_id = $1"
		args = append(args, companyID)
	case unassigned:
		where += " AND company_id IS NULL"
	}
	return where, args
}

func scanTypeCounts(rows *sql.Rows) (map[string]int, error) {
	out := map[string]int{}
	for rows.Next() {
		var typ string
		var cnt int
		if err := rows.Scan(&typ, &cnt); err != nil {
			return nil, err
		}
		out[typ] = cnt
	}
	return out, rows.Err()
}

// scanAssets scans the wide SELECT that covers all type columns.
func scanAssets(rows *sql.Rows) ([]*Asset, error) {
	var out []*Asset
	for rows.Next() {
		a := &Asset{}
		var taskIDsRaw, boundDomainsRaw, openPortsRaw, recordValueRaw, techsRaw, authRaw, paramsRaw, extraRaw, tlsRaw, tagsRaw, serviceCPERaw []byte
		var port, statusCode, screenshotArtifactID, screenshotAttempts, probeAttempts sql.NullInt64
		var contentLength sql.NullInt64
		var companyID sql.NullInt64
		var probeAttemptedAt sql.NullTime
		if err := rows.Scan(
			&a.ID, &a.Type, &companyID, &taskIDsRaw,
			&a.Domain, &a.RootDomain, &a.IP, &a.CSegment, &port,
			&a.ICP, &boundDomainsRaw, &openPortsRaw, &a.RecordType,
			&recordValueRaw, &a.BundleID, &a.AppName,
			&a.Category, &a.AppDescription, &a.AppICP,
			&a.URL, &a.ServiceType, &a.ServiceName,
			&a.ServiceProduct, &a.ServiceVersion, &serviceCPERaw,
			&a.FaviconMMH3, &a.FaviconURL, &statusCode, &contentLength,
			&a.PageTitle, &techsRaw, &authRaw,
			&a.Method, &paramsRaw, &extraRaw, &a.Quality, &a.QualityReason,
			&a.SourceKind, &a.SourceRef, &a.SourceCount, &a.LastSeen,
			&a.FirstSeen, &a.WebServer, &a.CDNName, &a.JARM, &tlsRaw, &tagsRaw, &a.ResponseBodyHash, &screenshotArtifactID,
			&a.CountryCode, &screenshotAttempts, &a.ScreenshotSkipReason,
			&probeAttemptedAt, &probeAttempts,
		); err != nil {
			return nil, err
		}
		if companyID.Valid {
			cid := companyID.Int64
			a.CompanyID = &cid
		}
		if port.Valid {
			p := int(port.Int64)
			a.Port = &p
		}
		if statusCode.Valid {
			sc := int(statusCode.Int64)
			a.StatusCode = &sc
		}
		if contentLength.Valid {
			cl := contentLength.Int64
			a.ContentLength = &cl
		}
		if screenshotArtifactID.Valid {
			id := screenshotArtifactID.Int64
			a.ScreenshotArtifactID = &id
		}
		if screenshotAttempts.Valid {
			a.ScreenshotAttempts = int(screenshotAttempts.Int64)
		}
		if probeAttempts.Valid {
			a.ProbeAttempts = int(probeAttempts.Int64)
		}
		if probeAttemptedAt.Valid {
			t := probeAttemptedAt.Time
			a.ProbeAttemptedAt = &t
		}
		// parse arrays
		if len(taskIDsRaw) > 0 {
			_ = json.Unmarshal(taskIDsRaw, &a.TaskIDs)
		}
		if len(boundDomainsRaw) > 0 {
			_ = json.Unmarshal(boundDomainsRaw, &a.BoundDomains)
		}
		if len(openPortsRaw) > 0 {
			_ = json.Unmarshal(openPortsRaw, &a.OpenPorts)
		}
		if len(recordValueRaw) > 0 {
			_ = json.Unmarshal(recordValueRaw, &a.RecordValue)
		}
		if len(techsRaw) > 0 {
			_ = json.Unmarshal(techsRaw, &a.Technologies)
		}
		if len(serviceCPERaw) > 0 {
			_ = json.Unmarshal(serviceCPERaw, &a.ServiceCPE)
		}
		if len(authRaw) > 0 {
			_ = json.Unmarshal(authRaw, &a.Auth)
		}
		if len(paramsRaw) > 0 {
			_ = json.Unmarshal(paramsRaw, &a.Params)
		}
		if len(extraRaw) > 0 {
			_ = json.Unmarshal(extraRaw, &a.Extra)
		}
		if len(tlsRaw) > 0 && string(tlsRaw) != "{}" {
			a.TLS = append(json.RawMessage(nil), tlsRaw...)
		}
		if len(tagsRaw) > 0 {
			_ = json.Unmarshal(tagsRaw, &a.Tags)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
