package db

import (
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/LCUstiEcho/suncrow/scan"
	"github.com/LCUstiEcho/suncrow/scan/ingest"
)

const (
	assetOfflineBackfillBatch = 500
)

// applyObservationCollectionTx persists structured details carried by one
// scanner observation. Summary fields were already written to assets by the
// caller; this fills the child tables the Agent and detail drawer read.
func applyObservationCollectionTx(as *AssetStore, assetID int64, payload *scan.ObservationPayload, engine, source string) error {
	if as == nil || assetID <= 0 || payload == nil || payload.Asset == nil {
		return nil
	}
	a := payload.Asset
	source = sanitizeCollectionSource(source, "scan")
	if engine != "" && source == "scan" {
		source = sanitizeCollectionSource(engine, "scan")
	}

	for _, record := range a.DNSRecords {
		name := strings.TrimSpace(record.Name)
		if name == "" {
			name = strings.TrimSpace(a.Domain)
		}
		if name == "" {
			name = collectionURLHost(a.URL)
		}
		if name == "" || strings.TrimSpace(record.RecordType) == "" || strings.TrimSpace(record.Value) == "" {
			continue
		}
		if err := as.UpsertAssetDNSRecord(assetID, source, AssetDNSRecord{
			Name:       name,
			RecordType: record.RecordType,
			Value:      record.Value,
			TTL:        record.TTL,
		}); err != nil {
			return err
		}
		if strings.EqualFold(strings.TrimSpace(record.RecordType), "CNAME") {
			if err := as.UpsertAssetRelationship(AssetRelationship{
				FromAssetID: assetID,
				ToKey:       strings.TrimSpace(record.Value),
				Relation:    "cname_to",
				Source:      source,
				Confidence:  "observed",
			}); err != nil {
				return err
			}
		}
	}

	headers := flattenScanHeaders(a.ResponseHeaders)
	headers = sanitizeStoredHeaders(headers)
	security := securityHeadersFromFlat(headers)
	tlsMap, certs := collectionTLS(payload.TLS, a.TLS)
	observedAt := time.Now().UTC()
	if payload.FirstSeen != nil && !payload.FirstSeen.IsZero() {
		observedAt = payload.FirstSeen.UTC()
	}

	if collectionIsHTTPURL(a.URL) {
		hasStructuredHTTP := len(headers) > 0 || len(tlsMap) > 0 || strings.TrimSpace(a.ContentType) != "" || strings.TrimSpace(a.FinalURL) != ""
		if hasStructuredHTTP {
			finalURL := strings.TrimSpace(a.FinalURL)
			if finalURL == "" {
				finalURL = a.URL
			}
			detail := AssetHTTPDetail{
				AssetID:         assetID,
				URL:             a.URL,
				FinalURL:        finalURL,
				StatusCode:      a.StatusCode,
				ContentType:     collectionFirstNonEmpty(a.ContentType, headers["content-type"]),
				Server:          collectionFirstNonEmpty(a.WebServer, headers["server"]),
				Headers:         headers,
				RedirectChain:   []AssetRedirect{},
				SecurityHeaders: security,
				TLS:             tlsMap,
				Source:          source,
			}
			if collectionLooksSHA256(payload.ResponseBodyHash) {
				detail.BodySHA256 = strings.ToLower(strings.TrimSpace(payload.ResponseBodyHash))
			}
			if err := as.UpsertAssetHTTPDetail(detail); err != nil {
				return err
			}
			if finalURL != "" && !collectionSameURL(a.URL, finalURL) {
				if err := as.UpsertAssetRelationship(AssetRelationship{
					FromAssetID: assetID,
					ToKey:       finalURL,
					Relation:    "redirects_to",
					Source:      source,
					Confidence:  "observed",
				}); err != nil {
					return err
				}
			}
		}
		for _, cert := range certs {
			cert.AssetID = assetID
			cert.Source = source
			if err := as.UpsertAssetCertificate(cert); err != nil {
				return err
			}
		}
	} else {
		for _, cert := range certs {
			cert.AssetID = assetID
			cert.Source = source
			if err := as.UpsertAssetCertificate(cert); err != nil {
				return err
			}
		}
	}

	if err := applyObservationServicesTx(as, assetID, a, source, headers, observedAt); err != nil {
		return err
	}
	return nil
}

func applyObservationServicesTx(as *AssetStore, assetID int64, a *ingest.Asset, source string, headers map[string]string, observedAt time.Time) error {
	if as == nil || assetID <= 0 || a == nil {
		return nil
	}
	switch a.Type {
	case "service":
		port, protocol, serviceName := collectionServiceEndpoint(a)
		if port <= 0 {
			return nil
		}
		product, version := collectionSplitServer(a.ServiceProduct, a.ServiceVersion, a.WebServer)
		if product == "" {
			product = collectionFirstNonEmpty(headers["server"], a.WebServer)
		}
		extra := map[string]any{}
		if strings.TrimSpace(a.WebServer) != "" {
			extra["web_server"] = a.WebServer
		}
		if strings.TrimSpace(a.JARM) != "" {
			extra["jarm"] = a.JARM
		}
		if strings.TrimSpace(a.CDNName) != "" {
			extra["cdn_name"] = a.CDNName
		}
		if len(a.Technologies) > 0 {
			extra["technologies"] = append([]string(nil), a.Technologies...)
		}
		if strings.TrimSpace(a.ContentType) != "" {
			extra["content_type"] = a.ContentType
		}
		if len(extra) == 0 {
			extra = nil
		}
		return as.UpsertAssetService(AssetServiceDetail{
			AssetID:     assetID,
			IP:          collectionFirstNonEmpty(a.IP, a.ServiceIP),
			Port:        port,
			Protocol:    protocol,
			State:       "open",
			ServiceName: serviceName,
			Product:     product,
			Version:     version,
			CPE:         a.ServiceCPE,
			Banner:      collectionFirstNonEmpty(a.ServiceVersion, headers["server"]),
			OS:          a.OperatingSystem,
			Extra:       extra,
			Source:      source,
		})
	case "ip":
		if len(a.OpenPorts) == 0 {
			return nil
		}
		for i, p := range a.OpenPorts {
			if i >= 200 || p.Port <= 0 || p.Port > 65535 {
				continue
			}
			protocol := strings.ToLower(strings.TrimSpace(p.Protocol))
			if protocol == "" {
				protocol = "tcp"
			}
			if err := as.UpsertAssetService(AssetServiceDetail{
				AssetID:     assetID,
				IP:          a.IP,
				Port:        p.Port,
				Protocol:    protocol,
				State:       "open",
				ServiceName: p.Service,
				Source:      source,
			}); err != nil {
				return err
			}
		}
	}
	_ = observedAt
	return nil
}

func collectionServiceEndpoint(a *ingest.Asset) (port int, protocol, serviceName string) {
	protocol = strings.ToLower(strings.TrimSpace(a.Proto))
	if protocol == "" {
		protocol = "tcp"
	}
	serviceName = strings.TrimSpace(a.ServiceName)
	scheme := ""
	if a.Port > 0 && a.Port <= 65535 {
		port = a.Port
	}
	if a.URL != "" {
		if u, err := url.Parse(strings.TrimSpace(a.URL)); err == nil && u.Hostname() != "" {
			scheme = strings.ToLower(u.Scheme)
			if port <= 0 {
				if p, err := strconv.Atoi(u.Port()); err == nil {
					port = p
				}
			}
		}
	}
	if port <= 0 {
		switch scheme {
		case "http":
			port = 80
		case "https":
			port = 443
		}
	}
	if serviceName == "" {
		serviceName = scheme
	}
	if serviceName == "" && port > 0 {
		serviceName = strconv.Itoa(port)
	}
	return port, protocol, serviceName
}

func collectionSplitServer(product, version, webServer string) (string, string) {
	product = strings.TrimSpace(product)
	version = strings.TrimSpace(version)
	webServer = strings.TrimSpace(webServer)
	if product != "" || version != "" {
		return product, version
	}
	if webServer == "" {
		return "", ""
	}
	if i := strings.Index(webServer, "/"); i > 0 {
		return strings.TrimSpace(webServer[:i]), strings.TrimSpace(webServer[i+1:])
	}
	return webServer, ""
}

func flattenScanHeaders(in map[string][]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for key, values := range in {
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" || len(values) == 0 {
			continue
		}
		value := strings.TrimSpace(strings.Join(values, ", "))
		if value == "" {
			continue
		}
		if !collectionSafeHeader(key) {
			value = "[redacted]"
		}
		out[key] = value
	}
	return out
}

func sanitizeStoredHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := sanitizeStringMap(in, 100, 4096)
	for key, value := range out {
		lower := strings.ToLower(strings.TrimSpace(key))
		if !collectionSafeHeader(lower) {
			out[key] = "[redacted]"
			continue
		}
		out[key] = SanitizeAssetText(value, 4096)
	}
	return out
}

func collectionSafeHeader(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return true
	}
	switch name {
	case "authorization", "proxy-authorization", "cookie", "set-cookie",
		"x-api-key", "x-auth-token", "x-csrf-token", "x-xsrf-token":
		return false
	}
	for _, marker := range []string{"authorization", "cookie", "api-key", "secret", "password"} {
		if strings.Contains(name, marker) {
			return false
		}
	}
	if strings.HasSuffix(name, "-token") || name == "token" {
		return false
	}
	return true
}

var collectionSecurityHeaderNames = []string{
	"content-security-policy",
	"strict-transport-security",
	"x-frame-options",
	"x-content-type-options",
	"referrer-policy",
	"permissions-policy",
	"cross-origin-opener-policy",
	"cross-origin-embedder-policy",
	"cross-origin-resource-policy",
}

func securityHeadersFromFlat(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, name := range collectionSecurityHeaderNames {
		if value := strings.TrimSpace(headers[name]); value != "" {
			out[name] = value
		}
	}
	return out
}

func collectionTLS(raws ...json.RawMessage) (map[string]any, []AssetCertificate) {
	var root map[string]any
	for _, raw := range raws {
		if len(raw) == 0 {
			continue
		}
		var parsed any
		if json.Unmarshal(raw, &parsed) != nil || parsed == nil {
			continue
		}
		switch value := parsed.(type) {
		case map[string]any:
			root = value
		case []any:
			root = map[string]any{"certificates": value}
		}
		if len(root) > 0 {
			break
		}
	}
	if len(root) == 0 {
		return map[string]any{}, nil
	}
	if nested, ok := root["tls"].(map[string]any); ok && len(nested) > 0 {
		root = nested
	}
	clean := sanitizeAnyMap(root)
	if len(clean) == 0 {
		return map[string]any{}, nil
	}
	var certNodes []map[string]any
	if items, ok := clean["certificates"].([]any); ok {
		for _, item := range items {
			if node, ok := item.(map[string]any); ok {
				certNodes = append(certNodes, node)
			}
		}
	}
	if len(certNodes) == 0 && looksLikeCertificateNode(clean) {
		certNodes = append(certNodes, clean)
	}
	certs := make([]AssetCertificate, 0, len(certNodes))
	chain := make([]any, 0, len(certNodes))
	for _, node := range certNodes {
		summary := collectionCertificateSummary(node)
		chain = append(chain, summary)
		fingerprint := collectionCertificateFingerprint(node)
		if fingerprint == "" {
			fingerprint = derivedCertificateFingerprint(summary)
		}
		if fingerprint == "" {
			continue
		}
		certs = append(certs, AssetCertificate{
			FingerprintSHA256: fingerprint,
			Subject:           collectionAnyString(node, "subject_dn", "subject", "subject_cn", "subject_dn"),
			Issuer:            collectionAnyString(node, "issuer_dn", "issuer", "issuer_cn"),
			Serial:            collectionAnyString(node, "serial", "serial_number"),
			SANs:              collectionStringSlice(node["sans"], node["san"], node["dns_names"]),
			NotBefore:         collectionAnyTime(node["not_before"], node["notBefore"], node["notbefore"]),
			NotAfter:          collectionAnyTime(node["not_after"], node["notAfter"], node["notafter"]),
			Chain:             chain,
			Source:            "tls",
		})
	}
	if len(chain) > 0 {
		clean["certificates"] = chain
	}
	return clean, certs
}

func looksLikeCertificateNode(node map[string]any) bool {
	for _, key := range []string{"subject_dn", "subject", "issuer_dn", "issuer", "fingerprint_hash", "fingerprint_sha256"} {
		if _, ok := node[key]; ok {
			return true
		}
	}
	return false
}

func collectionCertificateFingerprint(node map[string]any) string {
	for _, key := range []string{"fingerprint_sha256", "sha256", "fingerprint"} {
		if value := collectionAnyString(node, key); value != "" {
			return normalizeCertificateFingerprint(value)
		}
	}
	if values, ok := node["fingerprint_hash"].(map[string]any); ok {
		for _, key := range []string{"sha256", "sha-256", "SHA256"} {
			if value, ok := values[key].(string); ok && strings.TrimSpace(value) != "" {
				return normalizeCertificateFingerprint(value)
			}
		}
	}
	return ""
}

func normalizeCertificateFingerprint(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	raw = strings.TrimPrefix(raw, "sha256:")
	replacer := strings.NewReplacer(":", "", " ", "")
	return replacer.Replace(raw)
}

func derivedCertificateFingerprint(summary map[string]any) string {
	if len(summary) == 0 {
		return ""
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return "derived:" + hex.EncodeToString(sum[:])
}

func collectionCertificateSummary(node map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range []string{
		"subject_dn", "subject", "subject_cn", "issuer_dn", "issuer", "issuer_cn",
		"serial", "serial_number", "not_before", "not_after", "sans", "san",
		"fingerprint_sha256", "fingerprint_hash",
	} {
		if value, ok := node[key]; ok && value != nil {
			out[key] = value
		}
	}
	if len(out) == 0 {
		for key, value := range node {
			out[key] = value
		}
	}
	return sanitizeAnyMap(out)
}

func collectionAnyString(node map[string]any, keys ...string) string {
	for _, key := range keys {
		switch value := node[key].(type) {
		case string:
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		case []any:
			parts := collectionStringSlice(value)
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}
	return ""
}

func collectionStringSlice(values ...any) []string {
	out := []string{}
	for _, value := range values {
		switch typed := value.(type) {
		case string:
			for _, part := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
				if part = strings.TrimSpace(part); part != "" {
					out = append(out, part)
				}
			}
		case []any:
			for _, item := range typed {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					out = append(out, strings.TrimSpace(text))
				}
			}
		case []string:
			for _, item := range typed {
				if strings.TrimSpace(item) != "" {
					out = append(out, strings.TrimSpace(item))
				}
			}
		}
	}
	return SanitizeAssetStringList(out, 200, 255)
}

func collectionAnyTime(values ...any) time.Time {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
		"2006-01-02",
		time.RFC1123Z,
		time.RFC1123,
	}
	for _, value := range values {
		text := ""
		switch typed := value.(type) {
		case string:
			text = strings.TrimSpace(typed)
		case float64:
			if typed > 1e12 {
				return time.UnixMilli(int64(typed)).UTC()
			}
			if typed > 0 {
				return time.Unix(int64(typed), 0).UTC()
			}
		}
		if text == "" {
			continue
		}
		for _, layout := range layouts {
			if parsed, err := time.Parse(layout, text); err == nil {
				return parsed.UTC()
			}
		}
	}
	return time.Time{}
}

func collectionLooksSHA256(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) != 64 {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

func collectionIsHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func collectionURLHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func collectionSameURL(a, b string) bool {
	a = strings.TrimRight(strings.TrimSpace(a), "/")
	b = strings.TrimRight(strings.TrimSpace(b), "/")
	return strings.EqualFold(a, b)
}

func collectionFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// materializeFOFASourceCollectionTx converts data already present in an
// indexed FOFA/Hunter row into structured child tables without probing.
func materializeFOFASourceCollectionTx(as *AssetStore, assetID int64, runSource, runQuery string, item AssetSourceRunItem, rawValues map[string]string, hostDomain, ip string, port int, scheme, target string) error {
	if as == nil || assetID <= 0 {
		return nil
	}
	source := sanitizeCollectionSource(strings.ToLower(strings.TrimSpace(runSource)), AssetSourceFOFA)
	hostAssetID := assetID
	if hostDomain != "" {
		if id, err := findCollectionHostAssetID(as, hostDomain); err != nil {
			return err
		} else if id > 0 {
			hostAssetID = id
		}
	}

	if hostDomain != "" {
		if strings.TrimSpace(ip) != "" {
			recordType := ""
			if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
				if parsed.To4() != nil {
					recordType = "A"
				} else {
					recordType = "AAAA"
				}
			}
			if recordType != "" {
				if err := as.UpsertAssetDNSRecord(hostAssetID, source, AssetDNSRecord{
					Name: hostDomain, RecordType: recordType, Value: strings.TrimSpace(ip),
				}); err != nil {
					return err
				}
			}
		}
		for _, cname := range splitCollectionCNAMEs(rawValues["cname"]) {
			if err := as.UpsertAssetDNSRecord(hostAssetID, source, AssetDNSRecord{
				Name: hostDomain, RecordType: "CNAME", Value: cname,
			}); err != nil {
				return err
			}
			if err := as.UpsertAssetRelationship(AssetRelationship{
				FromAssetID: hostAssetID,
				ToKey:       cname,
				Relation:    "cname_to",
				Source:      source,
				Confidence:  "observed",
			}); err != nil {
				return err
			}
		}
	}

	certRaw := collectionFirstNonEmpty(rawValues["cert"], rawValues["certificate"])
	cert, certSummary, hasCert := parseCollectionCertificate(certRaw)
	tlsMap := map[string]any{}
	if strings.TrimSpace(rawValues["jarm"]) != "" {
		tlsMap["jarm"] = strings.TrimSpace(rawValues["jarm"])
	}
	if hasCert {
		tlsMap["certificates"] = []any{certSummary}
		cert.AssetID = assetID
		cert.Source = source
		if err := as.UpsertAssetCertificate(cert); err != nil {
			return err
		}
	} else if certRaw != "" {
		tlsMap["certificate_raw"] = SanitizeAssetText(certRaw, 4096)
	}

	headers, status, contentType, security := map[string]string{}, (*int)(nil), "", map[string]string{}
	if rawHeader := rawValues["header"]; strings.TrimSpace(rawHeader) != "" {
		status, _, headers, security = parseFOFAHTTPResponse(rawHeader)
		if len(headers) > 0 {
			contentType = headers["content-type"]
		}
	}
	if hostDomain != "" && (scheme == "http" || scheme == "https") {
		if status != nil || len(headers) > 0 || len(tlsMap) > 0 {
			server := collectionFirstNonEmpty(item.Server, headers["server"])
			if err := as.UpsertAssetHTTPDetail(AssetHTTPDetail{
				AssetID:         assetID,
				URL:             target,
				FinalURL:        target,
				StatusCode:      status,
				ContentType:     contentType,
				Server:          server,
				Headers:         sanitizeStoredHeaders(headers),
				RedirectChain:   []AssetRedirect{},
				SecurityHeaders: security,
				TLS:             tlsMap,
				Source:          source,
			}); err != nil {
				return err
			}
		}
		effectivePort := port
		if effectivePort <= 0 {
			if scheme == "https" {
				effectivePort = 443
			} else {
				effectivePort = 80
			}
		}
		product := collectionFirstNonEmpty(rawValues["product"], item.Server)
		extra := map[string]any{}
		for _, key := range []string{"product_category", "os", "jarm", "icon_hash", "link"} {
			if value := strings.TrimSpace(rawValues[key]); value != "" {
				extra["fofa_"+key] = value
			}
		}
		if len(extra) == 0 {
			extra = nil
		}
		if err := as.UpsertAssetService(AssetServiceDetail{
			AssetID:     assetID,
			IP:          ip,
			Port:        effectivePort,
			Protocol:    "tcp",
			State:       "open",
			ServiceName: scheme,
			Product:     product,
			Banner:      rawValues["banner"],
			OS:          rawValues["os"],
			Extra:       extra,
			Source:      source,
		}); err != nil {
			return err
		}
	} else if port > 0 {
		protocol := strings.ToLower(strings.TrimSpace(item.Protocol))
		if protocol == "" {
			protocol = "tcp"
		}
		if err := as.UpsertAssetService(AssetServiceDetail{
			AssetID:     assetID,
			IP:          ip,
			Port:        port,
			Protocol:    protocol,
			State:       "open",
			ServiceName: protocol,
			Product:     collectionFirstNonEmpty(rawValues["product"], item.Server),
			Banner:      rawValues["banner"],
			OS:          rawValues["os"],
			Source:      source,
		}); err != nil {
			return err
		}
	}
	_ = runQuery
	return nil
}

func findCollectionHostAssetID(as *AssetStore, host string) (int64, error) {
	var id int64
	err := as.queryRow(`
SELECT id FROM assets
WHERE lower(domain)=lower($1) AND type IN ('subdomain','root_domain')
ORDER BY CASE WHEN type='subdomain' THEN 0 ELSE 1 END, id
LIMIT 1`, strings.TrimSpace(host)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func splitCollectionCNAMEs(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || unicode.IsSpace(r)
	}) {
		part = strings.TrimSpace(strings.TrimSuffix(part, "."))
		if part == "" {
			continue
		}
		if host, _ := ingest.URL("http://" + part); host != "" {
			if u, err := url.Parse("http://" + part); err == nil && u.Hostname() != "" {
				part = strings.ToLower(u.Hostname())
			}
		}
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseCollectionCertificate(raw string) (AssetCertificate, map[string]any, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return AssetCertificate{}, nil, false
	}
	var der []byte
	if block, _ := pem.Decode([]byte(raw)); block != nil && block.Type == "CERTIFICATE" {
		der = block.Bytes
	} else {
		cleaned := strings.Join(strings.Fields(raw), "")
		if decoded, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
			der = decoded
		}
	}
	if len(der) == 0 {
		return AssetCertificate{}, nil, false
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return AssetCertificate{}, nil, false
	}
	sum := sha256.Sum256(cert.Raw)
	sans := append([]string{}, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		sans = append(sans, ip.String())
	}
	summary := map[string]any{
		"fingerprint_sha256": hex.EncodeToString(sum[:]),
		"subject":            cert.Subject.String(),
		"issuer":             cert.Issuer.String(),
		"serial":             cert.SerialNumber.String(),
		"sans":               sans,
		"not_before":         cert.NotBefore.UTC().Format(time.RFC3339),
		"not_after":          cert.NotAfter.UTC().Format(time.RFC3339),
	}
	return AssetCertificate{
		FingerprintSHA256: hex.EncodeToString(sum[:]),
		Subject:           cert.Subject.String(),
		Issuer:            cert.Issuer.String(),
		Serial:            cert.SerialNumber.String(),
		SANs:              sans,
		NotBefore:         cert.NotBefore,
		NotAfter:          cert.NotAfter,
		Chain:             []any{summary},
		Source:            "tls",
	}, summary, true
}

// parseFOFAHTTPResponse extracts status, content-length and the full header
// map from the raw HTTP response header FOFA returns in its "header" field.
func parseFOFAHTTPResponse(raw string) (*int, *int64, map[string]string, map[string]string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil, map[string]string{}, map[string]string{}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return nil, nil, map[string]string{}, map[string]string{}
	}
	statusFields := strings.Fields(strings.TrimSpace(lines[0]))
	if len(statusFields) < 2 || !strings.HasPrefix(strings.ToUpper(statusFields[0]), "HTTP/") {
		return nil, nil, map[string]string{}, map[string]string{}
	}
	status, err := strconv.Atoi(statusFields[1])
	if err != nil || status < 100 || status > 599 {
		return nil, nil, map[string]string{}, map[string]string{}
	}
	headers := map[string]string{}
	var contentLength *int64
	for _, line := range lines[1:] {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if name == "" || value == "" {
			continue
		}
		if !collectionSafeHeader(name) {
			headers[name] = "[redacted]"
			continue
		}
		if name == "content-length" {
			if length, err := strconv.ParseInt(value, 10, 64); err == nil && length >= 0 {
				contentLength = &length
			}
		}
		if previous := headers[name]; previous != "" {
			headers[name] = previous + ", " + value
		} else {
			headers[name] = value
		}
	}
	headers = sanitizeStoredHeaders(headers)
	return &status, contentLength, headers, securityHeadersFromFlat(headers)
}

// BackfillOfflineCollections converts already stored observations and source
// rows into structured child tables. It never probes a target.
func (s *AssetStore) BackfillOfflineCollections(limit int) (int, int, error) {
	if s == nil || s.db == nil {
		return 0, 0, nil
	}
	if limit <= 0 || limit > assetOfflineBackfillBatch*8 {
		limit = assetOfflineBackfillBatch
	}
	scanProcessed, err := s.backfillOfflineScanObservations(limit)
	if err != nil {
		return scanProcessed, 0, err
	}
	sourceProcessed, err := s.backfillOfflineSourceItems(limit)
	return scanProcessed, sourceProcessed, err
}

func (s *AssetStore) backfillOfflineScanObservations(limit int) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	type pendingObservation struct {
		id       int64
		kind     string
		assetKey string
		data     []byte
		engine   string
	}
	rows, err := tx.Query(`
SELECT o.id, o.kind, o.asset_key, o.data, COALESCE(r.engine,'')
FROM scan_observations o
LEFT JOIN scan_runs r ON r.id=o.run_id
WHERE o.collection_materialized_at IS NULL
ORDER BY o.id
LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	pending := make([]pendingObservation, 0, limit)
	for rows.Next() {
		var item pendingObservation
		if err := rows.Scan(&item.id, &item.kind, &item.assetKey, &item.data, &item.engine); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(pending) == 0 {
		return 0, tx.Commit()
	}
	as := &AssetStore{db: s.db, company: s.Companies(), tx: tx}
	for _, item := range pending {
		if item.kind != "candidate" {
			var payload scan.ObservationPayload
			if json.Unmarshal(item.data, &payload) == nil && payload.Asset != nil {
				assetID, findErr := findCollectionObservationAssetTx(tx, item.kind, item.assetKey, payload.Asset)
				if findErr != nil {
					return 0, findErr
				}
				if assetID > 0 {
					if err := applyObservationCollectionTx(as, assetID, &payload, item.engine, "scan"); err != nil {
						return 0, fmt.Errorf("materialize observation %d: %w", item.id, err)
					}
				}
			}
		}
		if _, err := tx.Exec(`UPDATE scan_observations SET collection_materialized_at=now() WHERE id=$1`, item.id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(pending), nil
}

func findCollectionObservationAssetTx(tx *sql.Tx, kind, assetKey string, asset *ingest.Asset) (int64, error) {
	key := strings.TrimSpace(assetKey)
	var id int64
	query := `
SELECT a.id FROM assets a
WHERE a.type=$1 AND (
    ($1='service' AND (
        COALESCE(a.url,'')=$2
        OR COALESCE(a.url,'')=$2 || '/'
        OR rtrim(COALESCE(a.url,''), '/')=rtrim($2, '/')
    ))
    OR ($1 IN ('subdomain','root_domain') AND lower(COALESCE(a.domain,''))=lower($2))
    OR ($1='ip' AND COALESCE(a.ip,'')=$2)
)
ORDER BY a.id
LIMIT 1`
	if strings.EqualFold(kind, "app") {
		query = `SELECT a.id FROM assets a WHERE a.type='app' AND ($2 = 'app:' || COALESCE(a.app_name,'') OR COALESCE(a.app_name,'')=$2) ORDER BY a.id LIMIT 1`
	}
	err := tx.QueryRow(query, kind, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if asset != nil && strings.EqualFold(kind, "service") && asset.URL != "" {
			err = tx.QueryRow(`SELECT id FROM assets WHERE type='service' AND rtrim(url,'/')=rtrim($1,'/') ORDER BY id LIMIT 1`, asset.URL).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, nil
			}
		} else {
			return 0, nil
		}
	}
	return id, err
}

func (s *AssetStore) backfillOfflineSourceItems(limit int) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	type pendingSource struct {
		id       int64
		assetID  sql.NullInt64
		item     AssetSourceRunItem
		raw      []byte
		source   string
		query    string
		port     sql.NullInt64
		observed sql.NullTime
	}
	rows, err := tx.Query(`
SELECT i.id, i.asset_id, i.host, i.domain, i.ip, i.port, i.protocol,
       i.title, i.server, i.observed_at, i.raw, r.source, r.query
FROM asset_source_run_items i
JOIN asset_source_runs r ON r.id=i.run_id
WHERE i.imported AND i.collection_materialized_at IS NULL
ORDER BY i.id
LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	pending := make([]pendingSource, 0, limit)
	for rows.Next() {
		var item pendingSource
		if err := rows.Scan(&item.id, &item.assetID, &item.item.Host, &item.item.Domain,
			&item.item.IP, &item.port, &item.item.Protocol, &item.item.Title,
			&item.item.Server, &item.observed, &item.raw, &item.source, &item.query); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(pending) == 0 {
		return 0, tx.Commit()
	}
	as := &AssetStore{db: s.db, company: s.Companies(), tx: tx}
	for _, row := range pending {
		if row.assetID.Valid && row.assetID.Int64 > 0 {
			item := row.item
			item.ID = row.id
			if row.port.Valid {
				port := int(row.port.Int64)
				item.Port = &port
			}
			if row.observed.Valid {
				ts := row.observed.Time
				item.ObservedAt = &ts
			}
			host, hostDomain, ip, port, scheme, target, normErr := normalizeFOFAHost(item)
			if normErr == nil && host != "" {
				rawValues := map[string]string{}
				_ = json.Unmarshal(row.raw, &rawValues)
				if err := materializeFOFASourceCollectionTx(as, row.assetID.Int64, row.source, row.query,
					item, rawValues, hostDomain, ip, port, scheme, target); err != nil {
					return 0, fmt.Errorf("materialize source item %d: %w", row.id, err)
				}
			}
		}
		if _, err := tx.Exec(`UPDATE asset_source_run_items SET collection_materialized_at=now() WHERE id=$1`, row.id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(pending), nil
}
