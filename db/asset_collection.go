package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// AssetDNSRecord is one current DNS record observed for an asset. Records are
// replaced per source on each collection pass; other sources (imports, scanners)
// remain untouched.
type AssetDNSRecord struct {
	ID         int64     `json:"id,omitempty"`
	AssetID    int64     `json:"asset_id"`
	Name       string    `json:"name"`
	RecordType string    `json:"record_type"`
	Value      string    `json:"value"`
	TTL        *int      `json:"ttl,omitempty"`
	Source     string    `json:"source"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
}

// AssetCertificate is one certificate observed for an asset. The same
// certificate can be attached to several assets; it stays queryable by
// fingerprint, issuer and SAN.
type AssetCertificate struct {
	ID                int64     `json:"id,omitempty"`
	AssetID           int64     `json:"asset_id"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	Subject           string    `json:"subject"`
	Issuer            string    `json:"issuer"`
	Serial            string    `json:"serial"`
	SANs              []string  `json:"sans"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
	Chain             []any     `json:"chain"`
	Source            string    `json:"source"`
	FirstSeen         time.Time `json:"first_seen"`
	LastSeen          time.Time `json:"last_seen"`
}

// AssetRedirect is one hop in an HTTP redirect chain.
type AssetRedirect struct {
	From       string `json:"from"`
	To         string `json:"to"`
	StatusCode int    `json:"status_code"`
	Location   string `json:"location,omitempty"`
}

// AssetHTTPDetail is the current HTTP observation for one asset. It is separate
// from scan_observations so the Agent can read the latest complete request
// context without scanning historical runs.
type AssetHTTPDetail struct {
	AssetID         int64             `json:"asset_id"`
	URL             string            `json:"url"`
	FinalURL        string            `json:"final_url"`
	StatusCode      *int              `json:"status_code,omitempty"`
	ContentType     string            `json:"content_type,omitempty"`
	Server          string            `json:"server,omitempty"`
	Headers         map[string]string `json:"headers"`
	RedirectChain   []AssetRedirect   `json:"redirect_chain"`
	SecurityHeaders map[string]string `json:"security_headers"`
	TLS             map[string]any    `json:"tls"`
	BodySHA256      string            `json:"body_sha256,omitempty"`
	ObservedAt      time.Time         `json:"observed_at"`
	Source          string            `json:"source"`
}

// AssetServiceDetail is one port-level observation. It is intentionally
// separate from the assets row: one host can carry many services, each with its
// own banner, product and version.
type AssetServiceDetail struct {
	ID          int64          `json:"id,omitempty"`
	AssetID     int64          `json:"asset_id"`
	IP          string         `json:"ip,omitempty"`
	Port        int            `json:"port"`
	Protocol    string         `json:"protocol"`
	State       string         `json:"state"`
	ServiceName string         `json:"service_name,omitempty"`
	Product     string         `json:"product,omitempty"`
	Version     string         `json:"version,omitempty"`
	CPE         []string       `json:"cpe"`
	Banner      string         `json:"banner,omitempty"`
	OS          string         `json:"os,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`
	Source      string         `json:"source,omitempty"`
	FirstSeen   time.Time      `json:"first_seen"`
	LastSeen    time.Time      `json:"last_seen"`
}

// AssetIdentity is one attribution fact such as an ASN, RDAP registration or a
// cloud provider. kind is part of the unique key so an asset can hold one ASN
// and one registry record without overwriting each other.
type AssetIdentity struct {
	ID        int64          `json:"id,omitempty"`
	AssetID   int64          `json:"asset_id"`
	Kind      string         `json:"kind"`
	Key       string         `json:"key"`
	Value     string         `json:"value"`
	Data      map[string]any `json:"data"`
	Source    string         `json:"source"`
	FirstSeen time.Time      `json:"first_seen"`
	LastSeen  time.Time      `json:"last_seen"`
}

// AssetRelationship is one edge between assets, or between an asset and a
// known key that has not been materialized as an asset yet (to_key).
type AssetRelationship struct {
	ID          int64     `json:"id,omitempty"`
	FromAssetID int64     `json:"from_asset_id"`
	ToAssetID   *int64    `json:"to_asset_id,omitempty"`
	ToKey       string    `json:"to_key,omitempty"`
	Relation    string    `json:"relation"`
	Source      string    `json:"source"`
	Confidence  string    `json:"confidence"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
}

// AssetCollection is the complete structured context for one asset.
type AssetCollection struct {
	AssetID       int64                `json:"asset_id"`
	DNS           []AssetDNSRecord     `json:"dns"`
	Certificates  []AssetCertificate   `json:"certificates"`
	HTTP          *AssetHTTPDetail     `json:"http,omitempty"`
	Services      []AssetServiceDetail `json:"services"`
	Identities    []AssetIdentity      `json:"identities"`
	Relationships []AssetRelationship  `json:"relationships"`
}

const assetCollectionSourceEnrich = "enrich"

// ReplaceAssetDNSRecords replaces one source's DNS records for an asset. A
// collection pass returns the complete answer set, so stale records from a
// previous pass must disappear; records owned by imports or scanners do not.
func (s *AssetStore) ReplaceAssetDNSRecords(assetID int64, source string, records []AssetDNSRecord) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	source = sanitizeCollectionSource(source, assetCollectionSourceEnrich)
	clean, err := normalizeDNSRecords(assetID, source, records)
	if err != nil {
		return err
	}
	if s.tx != nil {
		return replaceDNSRecords(s.tx, assetID, source, clean)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceDNSRecords(tx, assetID, source, clean); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceDNSRecords(exec assetExecer, assetID int64, source string, records []AssetDNSRecord) error {
	if _, err := exec.Exec(`DELETE FROM asset_dns_records WHERE asset_id=$1 AND source=$2`, assetID, source); err != nil {
		return err
	}
	for _, r := range records {
		if _, err := exec.Exec(`
INSERT INTO asset_dns_records(asset_id, name, record_type, value, ttl, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5,$6,now(),now())
ON CONFLICT (asset_id, record_type, name, value) DO UPDATE SET
    ttl=EXCLUDED.ttl,
    source=CASE
        WHEN asset_collection_source_priority(EXCLUDED.source) >= asset_collection_source_priority(asset_dns_records.source)
        THEN EXCLUDED.source ELSE asset_dns_records.source END,
    last_seen=now()`,
			r.AssetID, r.Name, r.RecordType, r.Value, r.TTL, r.Source); err != nil {
			return err
		}
	}
	return nil
}

// UpsertAssetDNSRecord adds one observed record without replacing the rest of
// the asset's DNS set. Scanner and index observations usually contain a single
// CNAME or address, while enrich owns the complete answer set for its source.
func (s *AssetStore) UpsertAssetDNSRecord(assetID int64, source string, record AssetDNSRecord) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	source = sanitizeCollectionSource(source, assetCollectionSourceEnrich)
	clean, err := normalizeDNSRecords(assetID, source, []AssetDNSRecord{record})
	if err != nil || len(clean) == 0 {
		return err
	}
	r := clean[0]
	_, err = s.execer().Exec(`
INSERT INTO asset_dns_records(asset_id, name, record_type, value, ttl, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5,$6,now(),now())
ON CONFLICT (asset_id, record_type, name, value) DO UPDATE SET
    ttl=COALESCE(EXCLUDED.ttl, asset_dns_records.ttl),
    source=EXCLUDED.source,
    last_seen=now()
WHERE asset_collection_source_priority(EXCLUDED.source) >= asset_collection_source_priority(asset_dns_records.source)`,
		r.AssetID, r.Name, r.RecordType, r.Value, r.TTL, r.Source)
	return err
}

func normalizeDNSRecords(assetID int64, source string, in []AssetDNSRecord) ([]AssetDNSRecord, error) {
	if len(in) > 500 {
		return nil, fmt.Errorf("too many DNS records: %d", len(in))
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]AssetDNSRecord, 0, len(in))
	for _, r := range in {
		r.AssetID = assetID
		r.Source = source
		r.RecordType = strings.ToUpper(SanitizeAssetText(r.RecordType, 16))
		r.Name = strings.ToLower(SanitizeAssetText(r.Name, 255))
		r.Value = SanitizeAssetText(r.Value, 2048)
		if r.RecordType == "" || r.Value == "" {
			continue
		}
		if r.TTL != nil {
			ttl := *r.TTL
			if ttl < 0 {
				ttl = 0
			}
			r.TTL = &ttl
		}
		key := r.RecordType + "\x00" + r.Name + "\x00" + r.Value
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, r)
	}
	return out, nil
}

// UpsertAssetCertificate records a certificate observed on an asset.
func (s *AssetStore) UpsertAssetCertificate(cert AssetCertificate) error {
	if cert.AssetID <= 0 || strings.TrimSpace(cert.FingerprintSHA256) == "" {
		return fmt.Errorf("asset id and certificate fingerprint are required")
	}
	cert.FingerprintSHA256 = strings.ToLower(SanitizeAssetText(cert.FingerprintSHA256, 128))
	cert.Subject = SanitizeAssetText(cert.Subject, 1024)
	cert.Issuer = SanitizeAssetText(cert.Issuer, 1024)
	cert.Serial = SanitizeAssetText(cert.Serial, 256)
	cert.SANs = SanitizeAssetStringList(cert.SANs, 200, 255)
	cert.Source = sanitizeCollectionSource(cert.Source, "tls")
	chain, err := json.Marshal(cert.Chain)
	if err != nil {
		return err
	}
	_, err = s.execer().Exec(`
INSERT INTO asset_certificates(
    asset_id, fingerprint_sha256, subject, issuer, serial, sans,
    not_before, not_after, chain, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5,$6::text[],$7,$8,$9::jsonb,$10,now(),now())
ON CONFLICT (asset_id, fingerprint_sha256) DO UPDATE SET
    subject=EXCLUDED.subject,
    issuer=EXCLUDED.issuer,
    serial=EXCLUDED.serial,
    sans=EXCLUDED.sans,
    not_before=EXCLUDED.not_before,
    not_after=EXCLUDED.not_after,
    chain=EXCLUDED.chain,
    source=EXCLUDED.source,
    last_seen=now()
WHERE asset_collection_source_priority(EXCLUDED.source) >= asset_collection_source_priority(asset_certificates.source)`,
		cert.AssetID, cert.FingerprintSHA256, cert.Subject, cert.Issuer, cert.Serial, cert.SANs,
		nullTime(cert.NotBefore), nullTime(cert.NotAfter), chain, cert.Source)
	return err
}

// UpsertAssetHTTPDetail replaces the current HTTP observation for an asset.
func (s *AssetStore) UpsertAssetHTTPDetail(detail AssetHTTPDetail) error {
	if detail.AssetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	detail.URL = SanitizeAssetText(detail.URL, 2048)
	detail.FinalURL = SanitizeAssetText(detail.FinalURL, 2048)
	detail.ContentType = SanitizeAssetText(detail.ContentType, 255)
	detail.Server = SanitizeAssetText(detail.Server, 512)
	detail.Headers = sanitizeStringMap(detail.Headers, 100, 4096)
	detail.SecurityHeaders = sanitizeStringMap(detail.SecurityHeaders, 30, 2048)
	detail.TLS = sanitizeAnyMap(detail.TLS)
	detail.BodySHA256 = SanitizeAssetText(detail.BodySHA256, 128)
	detail.Source = sanitizeCollectionSource(detail.Source, assetCollectionSourceEnrich)
	if len(detail.RedirectChain) > 20 {
		detail.RedirectChain = detail.RedirectChain[:20]
	}
	for i := range detail.RedirectChain {
		detail.RedirectChain[i].From = SanitizeAssetText(detail.RedirectChain[i].From, 2048)
		detail.RedirectChain[i].To = SanitizeAssetText(detail.RedirectChain[i].To, 2048)
		detail.RedirectChain[i].Location = SanitizeAssetText(detail.RedirectChain[i].Location, 2048)
	}
	headers, _ := json.Marshal(detail.Headers)
	redirects, _ := json.Marshal(detail.RedirectChain)
	security, _ := json.Marshal(detail.SecurityHeaders)
	tlsRaw, _ := json.Marshal(detail.TLS)
	_, err := s.execer().Exec(`
INSERT INTO asset_http_details(
    asset_id, url, final_url, status_code, content_type, server, headers,
    redirect_chain, security_headers, tls, body_sha256, observed_at, source)
VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,now(),$12)
ON CONFLICT (asset_id) DO UPDATE SET
    url=EXCLUDED.url,
    final_url=EXCLUDED.final_url,
    status_code=EXCLUDED.status_code,
    content_type=EXCLUDED.content_type,
    server=EXCLUDED.server,
    headers=EXCLUDED.headers,
    redirect_chain=EXCLUDED.redirect_chain,
    security_headers=EXCLUDED.security_headers,
    tls=EXCLUDED.tls,
    body_sha256=EXCLUDED.body_sha256,
    observed_at=now(),
    source=EXCLUDED.source
WHERE asset_collection_source_priority(EXCLUDED.source) >= asset_collection_source_priority(asset_http_details.source)`,
		detail.AssetID, detail.URL, detail.FinalURL, detail.StatusCode, detail.ContentType,
		detail.Server, headers, redirects, security, tlsRaw, detail.BodySHA256, detail.Source)
	return err
}

// UpsertAssetService records one port-level observation for an asset.
func (s *AssetStore) UpsertAssetService(svc AssetServiceDetail) error {
	if svc.AssetID <= 0 || svc.Port <= 0 || svc.Port > 65535 {
		return fmt.Errorf("asset id and a valid port are required")
	}
	svc.IP = storedIP(svc.IP)
	if svc.IP != "" {
		if err := ValidateAssetIP(svc.IP); err != nil {
			return err
		}
	}
	svc.Protocol = strings.ToLower(SanitizeAssetText(svc.Protocol, 16))
	if svc.Protocol == "" {
		svc.Protocol = "tcp"
	}
	svc.State = strings.ToLower(SanitizeAssetText(svc.State, 16))
	if svc.State == "" {
		svc.State = "open"
	}
	svc.ServiceName = SanitizeAssetText(svc.ServiceName, 128)
	svc.Product = SanitizeAssetText(svc.Product, 256)
	svc.Version = SanitizeAssetText(svc.Version, 256)
	svc.CPE = SanitizeAssetStringList(svc.CPE, 50, 512)
	svc.Banner = SanitizeAssetText(svc.Banner, 4096)
	svc.OS = SanitizeAssetText(svc.OS, 256)
	svc.Source = sanitizeCollectionSource(svc.Source, assetCollectionSourceEnrich)
	extra, _ := json.Marshal(sanitizeAnyMap(svc.Extra))
	_, err := s.execer().Exec(`
INSERT INTO asset_services(
    asset_id, ip, port, protocol, state, service_name, product, version,
    cpe, banner, os, extra, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::text[],$10,$11,$12::jsonb,$13,now(),now())
ON CONFLICT (asset_id, ip, port, protocol) DO UPDATE SET
    state=EXCLUDED.state,
    service_name=EXCLUDED.service_name,
    product=EXCLUDED.product,
    version=EXCLUDED.version,
    cpe=EXCLUDED.cpe,
    banner=EXCLUDED.banner,
    os=EXCLUDED.os,
    extra=EXCLUDED.extra,
    source=EXCLUDED.source,
    last_seen=now()
WHERE asset_collection_source_priority(EXCLUDED.source) >= asset_collection_source_priority(asset_services.source)`,
		svc.AssetID, svc.IP, svc.Port, svc.Protocol, svc.State, svc.ServiceName,
		svc.Product, svc.Version, svc.CPE, svc.Banner, svc.OS, extra, svc.Source)
	return err
}

// UpsertAssetIdentity records one attribution fact. Old rows of the same kind
// remain unless the caller replaces them with ReplaceAssetIdentities.
func (s *AssetStore) UpsertAssetIdentity(identity AssetIdentity) error {
	if identity.AssetID <= 0 || strings.TrimSpace(identity.Kind) == "" {
		return fmt.Errorf("asset id and identity kind are required")
	}
	identity, err := normalizeAssetIdentity(identity.AssetID, identity)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(sanitizeAnyMap(identity.Data))
	_, err = s.execer().Exec(`
INSERT INTO asset_identities(asset_id, kind, key, value, data, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5::jsonb,$6,now(),now())
ON CONFLICT (asset_id, kind, key) DO UPDATE SET
    value=EXCLUDED.value,
    data=EXCLUDED.data,
    source=EXCLUDED.source,
    last_seen=now()`,
		identity.AssetID, identity.Kind, identity.Key, identity.Value, data, identity.Source)
	return err
}

// ReplaceAssetIdentities replaces every identity of one kind for an asset. ASN
// data changes when an IP is reassigned, so a successful lookup must not leave
// the previous ASN visible as a second current fact.
func (s *AssetStore) ReplaceAssetIdentities(assetID int64, kind string, identities []AssetIdentity) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	kind = strings.ToLower(SanitizeAssetText(kind, 32))
	if err := validateIdentityKind(kind); err != nil {
		return err
	}
	for i := range identities {
		identities[i].AssetID = assetID
		identities[i].Kind = kind
	}
	return s.replaceAssetIdentities(assetID, []string{kind}, identities)
}

// ReplaceAssetIdentitySet replaces every identity lane represented in the
// input. ASN collection produces both an ASN fact and an organization fact in
// one pass; replacing them together keeps a re-run from leaving a stale
// organization row behind or relabelling it as ASN.
func (s *AssetStore) ReplaceAssetIdentitySet(assetID int64, identities []AssetIdentity) error {
	if assetID <= 0 {
		return fmt.Errorf("asset id is required")
	}
	kinds := make([]string, 0, 2)
	seen := map[string]bool{}
	for i := range identities {
		identities[i].AssetID = assetID
		normalized, err := normalizeAssetIdentity(assetID, identities[i])
		if err != nil {
			return err
		}
		identities[i] = normalized
		if !seen[normalized.Kind] {
			seen[normalized.Kind] = true
			kinds = append(kinds, normalized.Kind)
		}
	}
	return s.replaceAssetIdentities(assetID, kinds, identities)
}

func (s *AssetStore) replaceAssetIdentities(assetID int64, kinds []string, identities []AssetIdentity) error {
	if s.tx != nil {
		return replaceAssetIdentitiesWith(s.tx, assetID, kinds, identities)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceAssetIdentitiesWith(tx, assetID, kinds, identities); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceAssetIdentitiesWith(exec assetExecer, assetID int64, kinds []string, identities []AssetIdentity) error {
	for _, kind := range kinds {
		if _, err := exec.Exec(`DELETE FROM asset_identities WHERE asset_id=$1 AND kind=$2`, assetID, kind); err != nil {
			return err
		}
	}
	for _, identity := range identities {
		identity, err := normalizeAssetIdentity(assetID, identity)
		if err != nil {
			return err
		}
		data, _ := json.Marshal(sanitizeAnyMap(identity.Data))
		if _, err := exec.Exec(`
INSERT INTO asset_identities(asset_id, kind, key, value, data, source, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5::jsonb,$6,now(),now())`,
			assetID, identity.Kind, identity.Key, identity.Value, data, identity.Source); err != nil {
			return err
		}
	}
	return nil
}

func normalizeAssetIdentity(assetID int64, identity AssetIdentity) (AssetIdentity, error) {
	identity.AssetID = assetID
	identity.Kind = strings.ToLower(SanitizeAssetText(identity.Kind, 32))
	if err := validateIdentityKind(identity.Kind); err != nil {
		return identity, err
	}
	identity.Key = SanitizeAssetText(identity.Key, 256)
	identity.Value = SanitizeAssetText(identity.Value, 512)
	identity.Source = sanitizeCollectionSource(identity.Source, assetCollectionSourceEnrich)
	return identity, nil
}

func validateIdentityKind(kind string) error {
	switch kind {
	case "asn", "rdap", "whois", "cloud", "organization":
		return nil
	default:
		return fmt.Errorf("unsupported identity kind %q", kind)
	}
}

// UpsertAssetRelationship records one edge. to_key is normalized so repeated
// CNAME targets collapse into one row.
func (s *AssetStore) UpsertAssetRelationship(rel AssetRelationship) error {
	if rel.FromAssetID <= 0 || strings.TrimSpace(rel.Relation) == "" {
		return fmt.Errorf("from asset id and relation are required")
	}
	if rel.ToAssetID == nil && strings.TrimSpace(rel.ToKey) == "" {
		return fmt.Errorf("relationship needs a target asset or key")
	}
	rel.Relation = strings.ToLower(SanitizeAssetText(rel.Relation, 64))
	rel.ToKey = strings.ToLower(SanitizeAssetText(rel.ToKey, 512))
	rel.Source = sanitizeCollectionSource(rel.Source, assetCollectionSourceEnrich)
	rel.Confidence = strings.ToLower(SanitizeAssetText(rel.Confidence, 16))
	switch rel.Confidence {
	case "observed", "inferred", "candidate":
	default:
		rel.Confidence = "observed"
	}
	if rel.ToAssetID == nil {
		res, err := s.execer().Exec(`
UPDATE asset_relationships
SET source=$4, confidence=$5, last_seen=now()
WHERE from_asset_id=$1 AND relation=$2 AND to_asset_id IS NULL AND to_key=$3`,
			rel.FromAssetID, rel.Relation, rel.ToKey, rel.Source, rel.Confidence)
		if err != nil {
			return err
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			return nil
		}
	}
	_, err := s.execer().Exec(`
INSERT INTO asset_relationships(
    from_asset_id, to_asset_id, to_key, relation, source, confidence, first_seen, last_seen)
VALUES($1,$2,$3,$4,$5,$6,now(),now())
ON CONFLICT (from_asset_id, relation, to_asset_id, to_key) DO UPDATE SET
    source=EXCLUDED.source,
    confidence=EXCLUDED.confidence,
    last_seen=now()`,
		rel.FromAssetID, rel.ToAssetID, rel.ToKey, rel.Relation, rel.Source, rel.Confidence)
	return err
}

// GetAssetCollection returns the structured details for one asset.
func (s *AssetStore) GetAssetCollection(assetID int64) (*AssetCollection, error) {
	if assetID <= 0 {
		return nil, fmt.Errorf("asset id is required")
	}
	out := &AssetCollection{AssetID: assetID}
	var err error
	if out.DNS, err = s.ListAssetDNSRecords(assetID); err != nil {
		return nil, err
	}
	if out.Certificates, err = s.ListAssetCertificates(assetID); err != nil {
		return nil, err
	}
	if out.HTTP, err = s.GetAssetHTTPDetail(assetID); err != nil {
		return nil, err
	}
	if out.Services, err = s.ListAssetServices(assetID); err != nil {
		return nil, err
	}
	if out.Identities, err = s.ListAssetIdentities(assetID); err != nil {
		return nil, err
	}
	if out.Relationships, err = s.ListAssetRelationships(assetID); err != nil {
		return nil, err
	}
	return out, nil
}

// ListAssetDNSRecords returns current DNS records ordered by type and value.
func (s *AssetStore) ListAssetDNSRecords(assetID int64) ([]AssetDNSRecord, error) {
	rows, err := s.db.Query(`
SELECT id, asset_id, name, record_type, value, ttl, source, first_seen, last_seen
FROM asset_dns_records
WHERE asset_id=$1
ORDER BY record_type, name, value`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetDNSRecord{}
	for rows.Next() {
		var r AssetDNSRecord
		var ttl *int
		if err := rows.Scan(&r.ID, &r.AssetID, &r.Name, &r.RecordType, &r.Value, &ttl,
			&r.Source, &r.FirstSeen, &r.LastSeen); err != nil {
			return nil, err
		}
		r.TTL = ttl
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListAssetCertificates returns certificates newest-expiry first.
func (s *AssetStore) ListAssetCertificates(assetID int64) ([]AssetCertificate, error) {
	rows, err := s.db.Query(`
SELECT id, asset_id, fingerprint_sha256, subject, issuer, serial,
       COALESCE(array_to_json(sans)::text,'[]'), not_before, not_after,
       COALESCE(chain,'[]'::jsonb), source, first_seen, last_seen
FROM asset_certificates
WHERE asset_id=$1
ORDER BY not_after DESC NULLS LAST, id DESC`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetCertificate{}
	for rows.Next() {
		var c AssetCertificate
		var sansRaw, chainRaw []byte
		var notBefore, notAfter sql.NullTime
		if err := rows.Scan(&c.ID, &c.AssetID, &c.FingerprintSHA256, &c.Subject, &c.Issuer,
			&c.Serial, &sansRaw, &notBefore, &notAfter, &chainRaw, &c.Source,
			&c.FirstSeen, &c.LastSeen); err != nil {
			return nil, err
		}
		if notBefore.Valid {
			c.NotBefore = notBefore.Time
		}
		if notAfter.Valid {
			c.NotAfter = notAfter.Time
		}
		_ = json.Unmarshal(sansRaw, &c.SANs)
		_ = json.Unmarshal(chainRaw, &c.Chain)
		if c.SANs == nil {
			c.SANs = []string{}
		}
		if c.Chain == nil {
			c.Chain = []any{}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetAssetHTTPDetail returns the current HTTP observation, or nil.
func (s *AssetStore) GetAssetHTTPDetail(assetID int64) (*AssetHTTPDetail, error) {
	var d AssetHTTPDetail
	var headersRaw, redirectsRaw, securityRaw, tlsRaw []byte
	var status sql.NullInt64
	err := s.db.QueryRow(`
SELECT asset_id, url, final_url, status_code, content_type, server,
       COALESCE(headers,'{}'::jsonb), COALESCE(redirect_chain,'[]'::jsonb),
       COALESCE(security_headers,'{}'::jsonb), COALESCE(tls,'{}'::jsonb),
       body_sha256, observed_at, source
FROM asset_http_details WHERE asset_id=$1`, assetID).Scan(
		&d.AssetID, &d.URL, &d.FinalURL, &status, &d.ContentType, &d.Server,
		&headersRaw, &redirectsRaw, &securityRaw, &tlsRaw, &d.BodySHA256, &d.ObservedAt, &d.Source)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if status.Valid {
		code := int(status.Int64)
		d.StatusCode = &code
	}
	d.Headers = map[string]string{}
	d.SecurityHeaders = map[string]string{}
	d.TLS = map[string]any{}
	d.RedirectChain = []AssetRedirect{}
	_ = json.Unmarshal(headersRaw, &d.Headers)
	_ = json.Unmarshal(redirectsRaw, &d.RedirectChain)
	_ = json.Unmarshal(securityRaw, &d.SecurityHeaders)
	_ = json.Unmarshal(tlsRaw, &d.TLS)
	return &d, nil
}

// HasAssetHTTPDetail reports whether the structured HTTP table has a row for
// this asset. Summary fields on assets are not enough to mark the HTTP lane
// complete.
func (s *AssetStore) HasAssetHTTPDetail(assetID int64) (bool, error) {
	if assetID <= 0 {
		return false, nil
	}
	var exists bool
	if err := s.queryRow(`SELECT EXISTS (SELECT 1 FROM asset_http_details WHERE asset_id=$1)`, assetID).
		Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func (s *AssetStore) queryRow(query string, args ...any) *sql.Row {
	if s.tx != nil {
		return s.tx.QueryRow(query, args...)
	}
	return s.db.QueryRow(query, args...)
}

// ListAssetServices returns port-level details ordered by port.
func (s *AssetStore) ListAssetServices(assetID int64) ([]AssetServiceDetail, error) {
	rows, err := s.db.Query(`
SELECT id, asset_id, ip, port, protocol, state, service_name, product, version,
       COALESCE(array_to_json(cpe)::text,'[]'), banner, os, COALESCE(extra,'{}'::jsonb),
       COALESCE(source,'enrich'), first_seen, last_seen
FROM asset_services
WHERE asset_id=$1
ORDER BY port, protocol`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetServiceDetail{}
	for rows.Next() {
		var svc AssetServiceDetail
		var cpeRaw, extraRaw []byte
		if err := rows.Scan(&svc.ID, &svc.AssetID, &svc.IP, &svc.Port, &svc.Protocol, &svc.State,
			&svc.ServiceName, &svc.Product, &svc.Version, &cpeRaw, &svc.Banner, &svc.OS,
			&extraRaw, &svc.Source, &svc.FirstSeen, &svc.LastSeen); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(cpeRaw, &svc.CPE)
		_ = json.Unmarshal(extraRaw, &svc.Extra)
		if svc.CPE == nil {
			svc.CPE = []string{}
		}
		out = append(out, svc)
	}
	return out, rows.Err()
}

// ListAssetIdentities returns ASN/RDAP/cloud attribution for one asset.
func (s *AssetStore) ListAssetIdentities(assetID int64) ([]AssetIdentity, error) {
	rows, err := s.db.Query(`
SELECT id, asset_id, kind, key, value, COALESCE(data,'{}'::jsonb), source, first_seen, last_seen
FROM asset_identities
WHERE asset_id=$1
ORDER BY kind, key`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetIdentity{}
	for rows.Next() {
		var identity AssetIdentity
		var dataRaw []byte
		if err := rows.Scan(&identity.ID, &identity.AssetID, &identity.Kind, &identity.Key,
			&identity.Value, &dataRaw, &identity.Source, &identity.FirstSeen, &identity.LastSeen); err != nil {
			return nil, err
		}
		identity.Data = map[string]any{}
		_ = json.Unmarshal(dataRaw, &identity.Data)
		out = append(out, identity)
	}
	return out, rows.Err()
}

// ListAssetRelationships returns outgoing and incoming edges.
func (s *AssetStore) ListAssetRelationships(assetID int64) ([]AssetRelationship, error) {
	rows, err := s.db.Query(`
SELECT id, from_asset_id, to_asset_id, COALESCE(to_key,''), relation, source, confidence,
       first_seen, last_seen
FROM asset_relationships
WHERE from_asset_id=$1 OR to_asset_id=$1
ORDER BY relation, id`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetRelationship{}
	for rows.Next() {
		var rel AssetRelationship
		var toAsset sql.NullInt64
		if err := rows.Scan(&rel.ID, &rel.FromAssetID, &toAsset, &rel.ToKey,
			&rel.Relation, &rel.Source, &rel.Confidence, &rel.FirstSeen, &rel.LastSeen); err != nil {
			return nil, err
		}
		if toAsset.Valid {
			id := toAsset.Int64
			rel.ToAssetID = &id
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

// ResolveAssetRelationships links stored CNAME/redirect keys to the asset row
// once that target exists. Collection often observes a CNAME or redirect before
// the target subdomain/service is upserted, so resolution runs separately and
// repeatedly instead of being a one-shot at relationship-insert time.
func (s *AssetStore) ResolveAssetRelationships(limit int) (int, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	total := 0
	for _, query := range []string{
		`
UPDATE asset_relationships r
SET to_asset_id = matched.asset_id
FROM (
    SELECT rel.id AS rel_id, (
        SELECT a.id
        FROM assets a
        WHERE a.id <> rel.from_asset_id
          AND rel.to_key <> ''
          AND rel.to_key !~* '^https?://'
          AND (a.domain = rel.to_key OR a.root_domain = rel.to_key)
        ORDER BY CASE WHEN a.type = 'subdomain' THEN 0 ELSE 1 END, a.id
        LIMIT 1
    ) AS asset_id
    FROM asset_relationships rel
    WHERE rel.to_asset_id IS NULL
      AND rel.to_key <> ''
      AND rel.to_key !~* '^https?://'
    ORDER BY rel.id
    LIMIT $1
) matched
WHERE r.id = matched.rel_id
  AND matched.asset_id IS NOT NULL`,
		`
UPDATE asset_relationships r
SET to_asset_id = matched.asset_id
FROM (
    SELECT rel.id AS rel_id, (
        SELECT a.id
        FROM assets a
        WHERE a.id <> rel.from_asset_id
          AND rel.to_key ~* '^https?://'
          AND (
              lower(a.url) = lower(rel.to_key)
              OR lower(a.url) = lower(rel.to_key) || '/'
              OR lower(a.url) || '/' = lower(rel.to_key)
          )
        ORDER BY CASE WHEN a.type = 'service' THEN 0 ELSE 1 END, a.id
        LIMIT 1
    ) AS asset_id
    FROM asset_relationships rel
    WHERE rel.to_asset_id IS NULL
      AND rel.to_key ~* '^https?://'
    ORDER BY rel.id
    LIMIT $1
) matched
WHERE r.id = matched.rel_id
  AND matched.asset_id IS NOT NULL`,
	} {
		res, err := s.execer().Exec(query, limit)
		if err != nil {
			return total, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += int(n)
		}
	}
	return total, nil
}

func sanitizeCollectionSource(source, fallback string) string {
	source = strings.ToLower(SanitizeAssetText(source, 32))
	if source == "" {
		return fallback
	}
	return source
}

func sanitizeStringMap(in map[string]string, maxEntries, maxValue int) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	if len(in) > maxEntries {
		keys := make([]string, 0, len(in))
		for k := range in {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		keys = keys[:maxEntries]
		out := make(map[string]string, len(keys))
		for _, k := range keys {
			out[SanitizeAssetText(k, 256)] = SanitizeAssetText(in[k], maxValue)
		}
		return out
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[SanitizeAssetText(k, 256)] = SanitizeAssetText(v, maxValue)
	}
	return out
}

func sanitizeAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(in)
	if err != nil || len(raw) > 1<<20 {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}
