package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
	"github.com/LCUstiEcho/suncrow/scan/ingest"
)

type intranetScanContext struct {
	ownerScopeID int64
	sourceID     int64
	jobID        int64
	runID        int64
	taskID       int64
	engine       string
}

type scannedHostRecord struct {
	refID     int64
	hostKey   string
	hostname  string
	fqdn      string
	osName    string
	joinState string
	workgroup string
	ips       []string
	macs      []string
	roles     []string
	extra     map[string]any
	firstSeen time.Time
}

type scanServiceDescriptor struct {
	port      int
	transport string
	protocol  string
	name      string
	product   string
	version   string
	banner    string
	cpe       []string
}

func applyIntranetScanObservationTx(tx *sql.Tx, ctx intranetScanContext, jobNetworkScopeID *int64, asset *ingest.Asset, obs scan.ScanObservation) ([]int64, error) {
	if asset == nil {
		return nil, nil
	}
	seenAt := obs.ObservedAt
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	p := &planeIngestTx{
		tx:          tx,
		scopeID:     ctx.ownerScopeID,
		plane:       AssetPlaneIntranet,
		sourceKind:  "internal_scan",
		sourceID:    fmt.Sprintf("source:%d", ctx.sourceID),
		seenAt:      seenAt.UTC(),
		result:      newEmptyApplyResult(),
		evidenceSet: map[int64]bool{},
	}
	parsedURL, cleanURL, hasURL := parseIntranetScanURL(asset.URL)
	ip := scanAssetIP(asset, parsedURL)
	hostname, fqdn := scanAssetHostNames(asset, parsedURL)
	macs := cleanStrings(normalizeScanMACs(asset.MACAddresses), 32, 64)
	osName := strings.TrimSpace(asset.OperatingSystem)
	networkScopeID, err := resolveScanObservationNetworkScopeTx(tx, ctx.ownerScopeID, ctx.jobID, jobNetworkScopeID, ip)
	if err != nil {
		return nil, err
	}
	evidence := map[string]any{
		"job_id": ctx.jobID,
		"run_id": ctx.runID,
		"engine": ctx.engine,
		"type":   asset.Type,
	}
	if ip != "" {
		evidence["ip"] = ip
	}
	if cleanURL != "" {
		evidence["url"] = cleanURL
	}
	if asset.StatusCode != nil {
		evidence["status_code"] = *asset.StatusCode
	}
	if len(asset.OpenPorts) > 0 {
		ports := make([]string, 0, len(asset.OpenPorts))
		for _, port := range asset.OpenPorts {
			if port.Port <= 0 {
				continue
			}
			proto := normalizeScanTransport(port.Protocol)
			ports = append(ports, fmt.Sprintf("%s/%d", proto, port.Port))
		}
		if len(ports) > 0 {
			evidence["open_ports"] = ports
		}
	}
	refs := make([]int64, 0, 8)
	hostRef := int64(0)
	hostKey := ""
	dcCandidate := false
	if ip != "" || hostname != "" || fqdn != "" {
		hostRef, hostKey, dcCandidate, err = p.upsertScannedHost(
			ctx, networkScopeID, ip, hostname, fqdn, macs, osName, asset.OpenPorts,
			asset.Workgroup, asset.ADDomain, asset.JoinState, evidence,
		)
		if err != nil {
			return nil, err
		}
		if hostRef > 0 {
			refs = append(refs, hostRef)
			if err := linkTaskAssetRefTx(tx, ctx.taskID, hostRef, "target", "scan"); err != nil {
				return nil, err
			}
			if fqdn != "" {
				if err := p.relateScannedHostToDomain(hostRef, fqdn, dcCandidate, evidence); err != nil {
					return nil, err
				}
			}
		}
	}
	serviceRefs := map[int]int64{}
	for _, descriptor := range scanAssetServiceDescriptors(asset, parsedURL) {
		if hostRef <= 0 || hostKey == "" || descriptor.port <= 0 {
			continue
		}
		serviceRef, err := p.upsertScannedService(ctx, hostRef, hostKey, descriptor, asset, evidence)
		if err != nil {
			return nil, err
		}
		if serviceRef <= 0 {
			continue
		}
		serviceRefs[descriptor.port] = serviceRef
		refs = append(refs, serviceRef)
		if err := linkTaskAssetRefTx(tx, ctx.taskID, serviceRef, "related", "scan"); err != nil {
			return nil, err
		}
	}
	if hasURL && parsedURL != nil && hostRef > 0 && hostKey != "" {
		_, port := scanURLPort(parsedURL)
		serviceRef := serviceRefs[port]
		appRef, appKey, err := p.upsertScannedApp(ctx, hostRef, hostKey, serviceRef, parsedURL, cleanURL, asset, evidence)
		if err != nil {
			return nil, err
		}
		if appRef > 0 {
			refs = append(refs, appRef)
			if err := linkTaskAssetRefTx(tx, ctx.taskID, appRef, "related", "scan"); err != nil {
				return nil, err
			}
			endpointRef, err := p.upsertScannedEndpoint(ctx, appRef, appKey, parsedURL, asset, evidence)
			if err != nil {
				return nil, err
			}
			if endpointRef > 0 {
				refs = append(refs, endpointRef)
				if err := linkTaskAssetRefTx(tx, ctx.taskID, endpointRef, "related", "scan"); err != nil {
					return nil, err
				}
			}
		}
	}
	return refs, nil
}

func parseIntranetScanURL(raw string) (*url.URL, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, "", false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return nil, "", false
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	parsed.User = nil
	parsed.Host = net.JoinHostPort(host, port)
	if (parsed.Scheme == "http" && port == "80") || (parsed.Scheme == "https" && port == "443") {
		parsed.Host = host
	}
	return parsed, parsed.Scheme + "://" + parsed.Host + normalizedScanPath(parsed), true
}

func normalizedScanPath(parsed *url.URL) string {
	if parsed == nil {
		return "/"
	}
	cleaned := path.Clean("/" + parsed.Path)
	if cleaned == "." {
		cleaned = "/"
	}
	if keys := scanQueryKeys(parsed.RawQuery); len(keys) > 0 {
		return cleaned + "?" + strings.Join(keys, "&")
	}
	return cleaned
}

func scanQueryKeys(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		if strings.TrimSpace(key) != "" {
			keys = append(keys, key+"=")
		}
	}
	sort.Strings(keys)
	return keys
}

func scanURLPort(parsed *url.URL) (string, int) {
	if parsed == nil {
		return "", 0
	}
	scheme := strings.ToLower(parsed.Scheme)
	port := 0
	if raw := parsed.Port(); raw != "" {
		fmt.Sscanf(raw, "%d", &port)
	}
	if port == 0 {
		if scheme == "https" {
			port = 443
		} else {
			port = 80
		}
	}
	return scheme, port
}

func scanAssetIP(asset *ingest.Asset, parsedURL *url.URL) string {
	if asset == nil {
		return ""
	}
	for _, raw := range []string{asset.IP, asset.ServiceIP} {
		if ip := net.ParseIP(strings.Trim(strings.TrimSpace(raw), "[]")); ip != nil {
			return ip.String()
		}
	}
	if parsedURL != nil {
		if ip := net.ParseIP(strings.Trim(parsedURL.Hostname(), "[]")); ip != nil {
			return ip.String()
		}
	}
	for _, raw := range asset.BoundDomains {
		if ip := net.ParseIP(strings.Trim(strings.TrimSpace(raw), "[]")); ip != nil {
			return ip.String()
		}
	}
	return ""
}

func scanAssetHostNames(asset *ingest.Asset, parsedURL *url.URL) (hostname, fqdn string) {
	if asset == nil {
		return "", ""
	}
	candidates := make([]string, 0, len(asset.BoundDomains)+len(asset.Hostnames)+3)
	candidates = append(candidates, asset.Hostnames...)
	candidates = append(candidates, asset.BoundDomains...)
	if asset.Domain != "" && net.ParseIP(strings.TrimSpace(asset.Domain)) == nil {
		candidates = append(candidates, asset.Domain)
	}
	if parsedURL != nil && net.ParseIP(parsedURL.Hostname()) == nil {
		candidates = append(candidates, parsedURL.Hostname())
	}
	for _, raw := range candidates {
		name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if name == "" || net.ParseIP(name) != nil || strings.ContainsAny(name, " /\\@") {
			continue
		}
		if strings.Contains(name, ".") {
			if fqdn == "" {
				fqdn = name
			}
			first := strings.SplitN(name, ".", 2)[0]
			if hostname == "" {
				hostname = first
			}
		} else if hostname == "" {
			hostname = name
		}
	}
	if fqdn != "" {
		return firstText(hostname, strings.SplitN(fqdn, ".", 2)[0]), fqdn
	}
	return hostname, ""
}

func normalizeScanMACs(values []string) []string {
	out := make([]string, 0, len(values))
	for _, raw := range values {
		hw, err := net.ParseMAC(strings.TrimSpace(raw))
		if err == nil {
			out = append(out, strings.ToLower(hw.String()))
		}
	}
	return out
}

func normalizeScanTransport(protocol string) string {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "udp":
		return "udp"
	case "tcp", "http", "https", "ssl", "tls", "":
		return "tcp"
	default:
		return "other"
	}
}

func resolveScanObservationNetworkScopeTx(tx *sql.Tx, ownerScopeID, jobID int64, jobScopeID *int64, ip string) (int64, error) {
	if jobScopeID != nil && *jobScopeID > 0 {
		var status, cidrsRaw string
		err := tx.QueryRow(`
SELECT status, COALESCE(array_to_json(cidrs)::text, '[]')
FROM network_scopes WHERE id=$1 AND owner_scope_id=$2`, *jobScopeID, ownerScopeID).Scan(&status, &cidrsRaw)
		if err == nil && status != "archived" {
			cidrs := decodeJSONStringArray(cidrsRaw)
			if len(cidrs) > 0 && (ip == "" || scanIPInCIDRs(ip, cidrs)) {
				_, _ = tx.Exec(`UPDATE network_scopes SET last_seen=GREATEST(last_seen,$2), updated_at=now() WHERE id=$1`, *jobScopeID, time.Now().UTC())
				return *jobScopeID, nil
			}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if ip == "" {
		return 0, nil
	}
	return resolveNetworkScopeTx(tx, ownerScopeID, ip, "internal_scan", fmt.Sprintf("scan_job:%d", jobID), "")
}

func scanIPInCIDRs(ip string, cidrs []string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	for _, raw := range cidrs {
		_, network, err := net.ParseCIDR(strings.TrimSpace(raw))
		if err == nil && network.Contains(parsed) {
			return true
		}
	}
	return false
}

func normalizeScanJoinState(raw, adDomain, workgroup string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ad_domain":
		return "ad_domain"
	case "workgroup":
		return "workgroup"
	case "standalone":
		return "standalone"
	case "entra_hybrid", "entra_joined", "entra_registered":
		return strings.ToLower(strings.TrimSpace(raw))
	}
	if strings.TrimSpace(adDomain) != "" {
		return "ad_domain"
	}
	if strings.TrimSpace(workgroup) != "" {
		return "workgroup"
	}
	return "unknown"
}

func isStrongDirectoryJoin(state string) bool {
	switch state {
	case "ad_domain", "entra_hybrid", "entra_joined", "entra_registered":
		return true
	}
	return false
}

func (p *planeIngestTx) upsertScannedHost(ctx intranetScanContext, networkScopeID int64, ip, hostname, fqdn string, macs []string, osName string, openPorts []ingest.PortService, workgroup, adDomain, joinState string, evidence map[string]any) (refID int64, hostKey string, dcCandidate bool, err error) {
	refID, err = p.findScannedHostRef(networkScopeID, ip, hostname, fqdn, macs)
	if err != nil {
		return 0, "", false, err
	}
	var record *scannedHostRecord
	if refID > 0 {
		record, err = p.loadScannedHostRecord(refID)
		if err != nil {
			return 0, "", false, err
		}
		hostKey = record.hostKey
	} else {
		identityKind := "ip"
		identityValue := ip
		if fqdn != "" {
			identityKind, identityValue = "fqdn", strings.ToLower(fqdn)
		} else if hostname != "" {
			identityKind, identityValue = "name", strings.ToLower(hostname)
		}
		if identityValue == "" {
			return 0, "", false, nil
		}
		hostKey = fmt.Sprintf("scan:%d:%s:%s", networkScopeID, identityKind, identityValue)
		display := firstText(fqdn, hostname, ip, hostKey)
		refID, err = p.upsertRef("host", "intranet:host:"+hostKey, display, p.seenAt)
		if err != nil {
			return 0, "", false, err
		}
		record, err = p.loadScannedHostRecord(refID)
		if errors.Is(err, sql.ErrNoRows) {
			record = &scannedHostRecord{
				refID: refID, hostKey: hostKey, joinState: "unknown",
				extra: map[string]any{}, firstSeen: p.seenAt,
			}
		} else if err != nil {
			return 0, "", false, err
		}
	}
	hostname = firstText(record.hostname, hostname)
	if hostname == "" && fqdn != "" {
		hostname = strings.SplitN(fqdn, ".", 2)[0]
	}
	fqdn = firstText(record.fqdn, fqdn)
	osName = firstText(record.osName, osName)
	workgroup = strings.TrimSpace(workgroup)
	adDomain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(adDomain), "."))
	incomingJoin := normalizeScanJoinState(joinState, adDomain, workgroup)
	if record.joinState == "" {
		record.joinState = "unknown"
	}
	// A scan can confirm a workgroup or discover AD membership, but it must
	// never downgrade a stronger directory binding written by the AD connector.
	if !isStrongDirectoryJoin(record.joinState) {
		switch incomingJoin {
		case "ad_domain":
			record.joinState = "ad_domain"
		case "workgroup":
			if record.joinState != "workgroup" {
				record.joinState = "workgroup"
			}
		case "standalone":
			if record.joinState == "unknown" {
				record.joinState = "standalone"
			}
		}
	}
	if record.joinState == "workgroup" && workgroup != "" {
		record.workgroup = workgroup
	} else if record.joinState == "ad_domain" {
		record.workgroup = ""
	}
	ips := mergeUniqueStrings(record.ips, ip)
	mergedMACs := mergeUniqueStrings(record.macs, macs...)
	dcCandidate = looksLikeDomainController(openPorts)
	roles := mergeUniqueStrings(record.roles)
	if dcCandidate {
		roles = mergeUniqueStrings(roles, "domain_controller")
	}
	extra := record.extra
	if extra == nil {
		extra = map[string]any{}
	}
	extra["last_scan_job_id"] = ctx.jobID
	extra["last_scan_engine"] = ctx.engine
	if dcCandidate {
		extra["domain_controller_candidate"] = true
	}
	if adDomain != "" {
		extra["scan_ad_domain"] = adDomain
	}
	if workgroup != "" {
		extra["scan_workgroup"] = workgroup
	}
	extraRaw := mergeEvidenceJSON(extra, nil)
	missing := hostMissingFields(hostname, fqdn, osName, ips, mergedMACs)
	var networkScopeArg any
	if networkScopeID > 0 {
		networkScopeArg = networkScopeID
	}
	firstSeen := record.firstSeen
	if firstSeen.IsZero() {
		firstSeen = p.seenAt
	}
	if _, err := p.tx.Exec(`
INSERT INTO intranet_hosts(ref_id, owner_scope_id, network_scope_id, host_key, hostname, fqdn,
                          ip_addresses, mac_addresses, operating_system, join_state, workgroup_name,
                          critical_roles, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7::text[],$8::text[],$9,$10,$11,$12::text[],'active',$13::text[],$14::jsonb,$15,$16)
ON CONFLICT (ref_id) DO UPDATE SET
    network_scope_id = COALESCE(EXCLUDED.network_scope_id, intranet_hosts.network_scope_id),
    hostname = CASE WHEN EXCLUDED.hostname <> '' THEN EXCLUDED.hostname ELSE intranet_hosts.hostname END,
    fqdn = CASE WHEN EXCLUDED.fqdn <> '' THEN EXCLUDED.fqdn ELSE intranet_hosts.fqdn END,
    ip_addresses = EXCLUDED.ip_addresses,
    mac_addresses = EXCLUDED.mac_addresses,
    operating_system = CASE WHEN EXCLUDED.operating_system <> '' THEN EXCLUDED.operating_system ELSE intranet_hosts.operating_system END,
    join_state = CASE
        WHEN intranet_hosts.join_state IN ('ad_domain','entra_hybrid','entra_joined','entra_registered')
         AND EXCLUDED.join_state NOT IN ('ad_domain','entra_hybrid','entra_joined','entra_registered')
        THEN intranet_hosts.join_state
        ELSE EXCLUDED.join_state
    END,
    workgroup_name = CASE WHEN EXCLUDED.workgroup_name <> '' THEN EXCLUDED.workgroup_name ELSE intranet_hosts.workgroup_name END,
    critical_roles = EXCLUDED.critical_roles,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_hosts.extra || EXCLUDED.extra,
    first_seen = LEAST(intranet_hosts.first_seen, EXCLUDED.first_seen),
    last_seen = GREATEST(intranet_hosts.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
		refID, p.scopeID, networkScopeArg, record.hostKey, hostname, fqdn,
		marshalStringArray(ips), marshalStringArray(mergedMACs), osName, record.joinState, record.workgroup,
		marshalStringArray(roles), marshalStringArray(missing), extraRaw, firstSeen, p.seenAt); err != nil {
		return 0, "", false, err
	}
	if ip != "" {
		var ns *int64
		if networkScopeID > 0 {
			ns = &networkScopeID
		}
		if err := p.upsertHostAddress(refID, ns, ip, firstString(mergedMACs), fmt.Sprintf("scan_job:%d/run:%d", ctx.jobID, ctx.runID)); err != nil {
			return 0, "", false, err
		}
	}
	if record.joinState == "workgroup" && record.workgroup != "" {
		if _, err := p.tx.Exec(`
INSERT INTO host_directory_bindings(owner_scope_id, host_ref_id, binding_kind, target_key,
                                    confidence, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,'workgroup',$3,0.9,'internal_scan',$4,$5,$5)
ON CONFLICT (host_ref_id, binding_kind, target_key) DO UPDATE SET
    confidence = GREATEST(host_directory_bindings.confidence, EXCLUDED.confidence),
    last_seen = GREATEST(host_directory_bindings.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			p.scopeID, refID, strings.ToLower(record.workgroup), fmt.Sprintf("scan_job:%d", ctx.jobID), p.seenAt); err != nil {
			return 0, "", false, err
		}
	} else if record.joinState == "standalone" {
		if _, err := p.tx.Exec(`
INSERT INTO host_directory_bindings(owner_scope_id, host_ref_id, binding_kind, target_key,
                                    confidence, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,'standalone',$3,0.75,'internal_scan',$4,$5,$5)
ON CONFLICT (host_ref_id, binding_kind, target_key) DO UPDATE SET
    confidence = GREATEST(host_directory_bindings.confidence, EXCLUDED.confidence),
    last_seen = GREATEST(host_directory_bindings.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
			p.scopeID, refID, record.hostKey, fmt.Sprintf("scan_job:%d", ctx.jobID), p.seenAt); err != nil {
			return 0, "", false, err
		}
	}
	hostEvidence := make(map[string]any, len(evidence)+2)
	for key, value := range evidence {
		hostEvidence[key] = value
	}
	hostEvidence["hostname"] = hostname
	hostEvidence["fqdn"] = fqdn
	if err := p.observe(refID, "scan:"+ctx.engine, 0.95, hostEvidence); err != nil {
		return 0, "", false, err
	}
	p.result.Counts["host"]++
	return refID, record.hostKey, dcCandidate, nil
}

func (p *planeIngestTx) findScannedHostRef(networkScopeID int64, ip, hostname, fqdn string, macs []string) (int64, error) {
	if fqdn != "" || hostname != "" {
		var refID int64
		name := firstText(fqdn, hostname)
		err := p.tx.QueryRow(`
SELECT r.id
FROM intranet_hosts h JOIN asset_refs r ON r.id=h.ref_id
WHERE h.owner_scope_id=$1 AND h.status <> 'deleted'
  AND h.network_scope_id IS NOT DISTINCT FROM NULLIF($2,0)
  AND (lower(h.fqdn)=lower($3) OR lower(h.hostname)=lower($4))
ORDER BY h.status='active' DESC, h.last_seen DESC
LIMIT 1`, p.scopeID, networkScopeID, fqdn, firstText(hostname, name)).Scan(&refID)
		if err == nil {
			return refID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if ip == "" {
		return 0, nil
	}
	var refID, addressID int64
	err := p.tx.QueryRow(`
SELECT r.id, a.id
FROM intranet_host_addresses a
JOIN intranet_hosts h ON h.ref_id=a.host_ref_id AND h.status <> 'deleted'
JOIN asset_refs r ON r.id=h.ref_id
WHERE a.owner_scope_id=$1 AND a.ip_address=$2::inet AND a.valid_to IS NULL
  AND a.network_scope_id IS NOT DISTINCT FROM NULLIF($3,0)
ORDER BY a.last_seen DESC, a.id DESC
LIMIT 1`, p.scopeID, ip, networkScopeID).Scan(&refID, &addressID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	record, err := p.loadScannedHostRecord(refID)
	if err != nil {
		return 0, err
	}
	incomingName := firstText(fqdn, hostname)
	existingName := firstText(record.fqdn, record.hostname)
	if incomingName == "" || existingName == "" || scanHostNamesCompatible(fqdn, hostname, record.fqdn, record.hostname) || scanStringsIntersect(macs, record.macs) {
		return refID, nil
	}
	if _, err := p.tx.Exec(`UPDATE intranet_host_addresses SET valid_to=$2, updated_at=now() WHERE id=$1`, addressID, p.seenAt); err != nil {
		return 0, err
	}
	return 0, nil
}

func scanHostNamesCompatible(fqdn, hostname, existingFQDN, existingHostname string) bool {
	fqdn = strings.ToLower(strings.TrimSpace(fqdn))
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	existingFQDN = strings.ToLower(strings.TrimSpace(existingFQDN))
	existingHostname = strings.ToLower(strings.TrimSpace(existingHostname))
	if fqdn != "" && existingFQDN != "" && fqdn == existingFQDN {
		return true
	}
	if hostname != "" && existingHostname != "" && hostname == existingHostname {
		return true
	}
	if fqdn != "" && existingHostname != "" && strings.SplitN(fqdn, ".", 2)[0] == existingHostname {
		return true
	}
	if hostname != "" && existingFQDN != "" && hostname == strings.SplitN(existingFQDN, ".", 2)[0] {
		return true
	}
	return false
}

func (p *planeIngestTx) loadScannedHostRecord(refID int64) (*scannedHostRecord, error) {
	var record scannedHostRecord
	var ipsRaw, macsRaw, rolesRaw string
	var extraRaw []byte
	err := p.tx.QueryRow(`
SELECT ref_id, host_key, hostname, fqdn, operating_system, join_state, workgroup_name,
       COALESCE(array_to_json(ip_addresses)::text, '[]'),
       COALESCE(array_to_json(mac_addresses)::text, '[]'),
       COALESCE(array_to_json(critical_roles)::text, '[]'),
       extra, first_seen
FROM intranet_hosts WHERE ref_id=$1`, refID).Scan(
		&record.refID, &record.hostKey, &record.hostname, &record.fqdn, &record.osName,
		&record.joinState, &record.workgroup, &ipsRaw, &macsRaw, &rolesRaw, &extraRaw, &record.firstSeen,
	)
	if err != nil {
		return nil, err
	}
	record.ips = decodeJSONStringArray(ipsRaw)
	record.macs = decodeJSONStringArray(macsRaw)
	record.roles = decodeJSONStringArray(rolesRaw)
	record.extra = map[string]any{}
	if len(extraRaw) > 0 {
		_ = json.Unmarshal(extraRaw, &record.extra)
	}
	return &record, nil
}

func looksLikeDomainController(ports []ingest.PortService) bool {
	seen := map[int]bool{}
	for _, port := range ports {
		if port.Port > 0 && normalizeScanTransport(port.Protocol) == "tcp" {
			seen[port.Port] = true
		}
	}
	return seen[88] && seen[445] && (seen[389] || seen[636] || seen[3268])
}

func (p *planeIngestTx) relateScannedHostToDomain(hostRef int64, fqdn string, dcCandidate bool, evidence map[string]any) error {
	fqdn = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fqdn), "."))
	if fqdn == "" {
		return nil
	}
	var currentJoin string
	if err := p.tx.QueryRow(`SELECT join_state FROM intranet_hosts WHERE ref_id=$1`, hostRef).Scan(&currentJoin); err == nil {
		if currentJoin == "workgroup" || currentJoin == "standalone" {
			return nil
		}
	}
	var domainRef int64
	var domainFQDN string
	err := p.tx.QueryRow(`
SELECT d.ref_id, d.fqdn
FROM ad_domains d
WHERE d.owner_scope_id=$1 AND d.status <> 'deleted'
  AND COALESCE(d.extra->>'is_trust','false') <> 'true'
  AND (lower(d.fqdn)=$2 OR $2 LIKE '%.' || lower(d.fqdn))
ORDER BY length(d.fqdn) DESC, d.ref_id
LIMIT 1`, p.scopeID, fqdn).Scan(&domainRef, &domainFQDN)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ev := map[string]any{"host_fqdn": fqdn, "domain_fqdn": domainFQDN, "source": "internal_scan"}
	for key, value := range evidence {
		ev[key] = value
	}
	if err := p.relate(domainRef, hostRef, "contains_host", "directed", 0.65, "inferred", ev); err != nil {
		return err
	}
	if _, err := p.tx.Exec(`
INSERT INTO host_directory_bindings(owner_scope_id, host_ref_id, binding_kind, target_key, ad_domain_ref_id,
                                    confidence, source_kind, source_ref, first_seen, last_seen)
VALUES ($1,$2,'ad_domain',$3,$4,0.75,'internal_scan',$5,$6,$6)
ON CONFLICT (host_ref_id, binding_kind, target_key) DO UPDATE SET
    ad_domain_ref_id = COALESCE(EXCLUDED.ad_domain_ref_id, host_directory_bindings.ad_domain_ref_id),
    confidence = GREATEST(host_directory_bindings.confidence, EXCLUDED.confidence),
    last_seen = GREATEST(host_directory_bindings.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
		p.scopeID, hostRef, domainFQDN, domainRef, p.sourceID, p.seenAt); err != nil {
		return err
	}
	if _, err := p.tx.Exec(`
DELETE FROM host_directory_bindings
WHERE host_ref_id=$1 AND source_kind='internal_scan'
  AND binding_kind IN ('workgroup','standalone','unknown')`, hostRef); err != nil {
		return err
	}
	if _, err := p.tx.Exec(`
UPDATE intranet_hosts
SET join_state = CASE WHEN join_state IN ('entra_hybrid','entra_joined','entra_registered') THEN join_state ELSE 'ad_domain' END,
    workgroup_name = '', updated_at = now()
WHERE ref_id=$1 AND join_state IN ('unknown','','ad_domain','entra_hybrid','entra_joined','entra_registered')`, hostRef); err != nil {
		return err
	}
	if dcCandidate {
		if err := p.relate(domainRef, hostRef, "has_domain_controller", "directed", 0.55, "candidate", ev); err != nil {
			return err
		}
	}
	return nil
}

func scanAssetServiceDescriptors(asset *ingest.Asset, parsedURL *url.URL) []scanServiceDescriptor {
	if asset == nil {
		return nil
	}
	descriptors := make([]scanServiceDescriptor, 0, len(asset.OpenPorts)+2)
	seen := map[string]bool{}
	add := func(item scanServiceDescriptor) {
		if item.port <= 0 || item.port > 65535 {
			return
		}
		item.transport = normalizeScanTransport(item.transport)
		if item.protocol == "" {
			item.protocol = item.transport
		}
		key := fmt.Sprintf("%s:%d", item.transport, item.port)
		if seen[key] {
			return
		}
		seen[key] = true
		descriptors = append(descriptors, item)
	}
	for _, port := range asset.OpenPorts {
		add(scanServiceDescriptor{
			port: port.Port, transport: port.Protocol, protocol: port.Protocol,
			name: port.Service,
		})
	}
	if asset.Port > 0 {
		add(scanServiceDescriptor{
			port: asset.Port, transport: firstText(asset.Proto, "tcp"), protocol: asset.Proto,
			name: firstText(asset.ServiceName, asset.Proto), product: asset.ServiceProduct,
			version: asset.ServiceVersion, cpe: asset.ServiceCPE,
		})
	}
	if parsedURL != nil {
		scheme, port := scanURLPort(parsedURL)
		add(scanServiceDescriptor{
			port: port, transport: "tcp", protocol: scheme,
			name: firstText(asset.ServiceName, scheme), product: firstText(asset.ServiceProduct, asset.WebServer),
			version: asset.ServiceVersion, banner: firstText(asset.PageTitle, asset.WebServer),
		})
	}
	return descriptors
}

func classifyScanService(name, product string, port int) string {
	key := strings.ToLower(strings.TrimSpace(name + " " + product))
	switch {
	case port == 445 || port == 139 || port == 2049 || strings.Contains(key, "smb") || strings.Contains(key, "nfs"):
		return "file_share"
	case port == 1433 || port == 1521 || port == 3306 || port == 5432 || port == 6379 ||
		port == 27017 || port == 9200 || strings.Contains(key, "mysql") || strings.Contains(key, "postgres") ||
		strings.Contains(key, "mssql") || strings.Contains(key, "redis") || strings.Contains(key, "mongo") ||
		strings.Contains(key, "oracle"):
		return "database"
	case port == 1194 || port == 500 || port == 4500 || strings.Contains(key, "openvpn") || strings.Contains(key, "vpn"):
		return "vpn"
	case port == 25 || port == 110 || port == 143 || port == 465 || port == 587 || port == 993 || port == 995 ||
		strings.Contains(key, "smtp") || strings.Contains(key, "imap") || strings.Contains(key, "pop3"):
		return "mail"
	case port == 2375 || port == 2376 || strings.Contains(key, "docker") || strings.Contains(key, "kubernetes"):
		return "container"
	default:
		return "network_service"
	}
}

func (p *planeIngestTx) upsertScannedService(ctx intranetScanContext, hostRef int64, hostKey string, descriptor scanServiceDescriptor, asset *ingest.Asset, evidence map[string]any) (int64, error) {
	serviceKey := fmt.Sprintf("%s:%d", descriptor.transport, descriptor.port)
	serviceName := strings.TrimSpace(descriptor.name)
	display := serviceName
	if display == "" {
		display = fmt.Sprintf("%s/%d", descriptor.transport, descriptor.port)
	}
	refID, err := p.upsertRef("service", "intranet:service:"+hostKey+":"+serviceKey, display, p.seenAt)
	if err != nil {
		return 0, err
	}
	subType := classifyScanService(serviceName, descriptor.product, descriptor.port)
	missing := make([]string, 0, 1)
	if serviceName == "" {
		missing = append(missing, "service_name")
	}
	extra := map[string]any{
		"job_id": ctx.jobID, "run_id": ctx.runID, "engine": ctx.engine,
	}
	if len(descriptor.cpe) > 0 {
		extra["cpe"] = descriptor.cpe
	}
	if asset != nil && asset.StatusCode != nil {
		extra["status_code"] = *asset.StatusCode
	}
	extraRaw := mergeEvidenceJSON(nil, extra)
	if _, err := p.tx.Exec(`
INSERT INTO intranet_services(ref_id, owner_scope_id, host_ref_id, service_key, sub_type,
                              transport, port, protocol, service_name, product, version, banner,
                              auth_method, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'','active',$13::text[],$14::jsonb,$15,$15)
ON CONFLICT (ref_id) DO UPDATE SET
    transport = EXCLUDED.transport,
    port = EXCLUDED.port,
    protocol = CASE WHEN EXCLUDED.protocol <> '' THEN EXCLUDED.protocol ELSE intranet_services.protocol END,
    service_name = CASE WHEN EXCLUDED.service_name <> '' THEN EXCLUDED.service_name ELSE intranet_services.service_name END,
    product = CASE WHEN EXCLUDED.product <> '' THEN EXCLUDED.product ELSE intranet_services.product END,
    version = CASE WHEN EXCLUDED.version <> '' THEN EXCLUDED.version ELSE intranet_services.version END,
    banner = CASE WHEN EXCLUDED.banner <> '' THEN EXCLUDED.banner ELSE intranet_services.banner END,
    sub_type = EXCLUDED.sub_type,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_services.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_services.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
		refID, p.scopeID, hostRef, serviceKey, subType, descriptor.transport, descriptor.port,
		descriptor.protocol, serviceName, descriptor.product, descriptor.version, descriptor.banner,
		marshalStringArray(missing), extraRaw, p.seenAt); err != nil {
		return 0, err
	}
	if err := p.observe(refID, "scan:"+ctx.engine, 0.92, evidence); err != nil {
		return 0, err
	}
	if err := p.relate(hostRef, refID, "exposes_service", "directed", 0.95, "observed", map[string]any{
		"port": descriptor.port, "transport": descriptor.transport,
	}); err != nil {
		return 0, err
	}
	p.result.Counts["service"]++
	return refID, nil
}

func scanAppOrigin(parsed *url.URL) string {
	scheme, port := scanURLPort(parsed)
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, fmt.Sprint(port))
}

func extractScanAuthMethod(values []map[string]any) string {
	for _, value := range values {
		for _, key := range []string{"method", "type", "scheme", "auth_method"} {
			if raw, ok := value[key]; ok {
				if text := strings.TrimSpace(fmt.Sprint(raw)); text != "" && text != "<nil>" {
					return text
				}
			}
		}
	}
	return ""
}

func (p *planeIngestTx) upsertScannedApp(ctx intranetScanContext, hostRef int64, hostKey string, serviceRef int64, parsedURL *url.URL, cleanURL string, asset *ingest.Asset, evidence map[string]any) (int64, string, error) {
	origin := scanAppOrigin(parsedURL)
	appKey := "intranet:app:" + strings.ToLower(origin)
	name := firstText(asset.PageTitle, asset.AppName, origin)
	refID, err := p.upsertRef("app", appKey, name, p.seenAt)
	if err != nil {
		return 0, "", err
	}
	tech := append([]string(nil), asset.Technologies...)
	if asset.WebServer != "" {
		tech = append(tech, asset.WebServer)
	}
	tech = cleanStrings(tech, 64, 128)
	auth := extractScanAuthMethod(asset.Auth)
	var existingTechRaw string
	var existingAuth string
	err = p.tx.QueryRow(`
SELECT COALESCE(array_to_json(tech_stack)::text, '[]'), auth_method
FROM intranet_apps WHERE ref_id=$1`, refID).Scan(&existingTechRaw, &existingAuth)
	if err == nil {
		tech = mergeUniqueStrings(decodeJSONStringArray(existingTechRaw), tech...)
		auth = firstText(auth, existingAuth)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	missing := make([]string, 0, 2)
	if len(tech) == 0 {
		missing = append(missing, "tech_stack")
	}
	if auth == "" {
		missing = append(missing, "auth_method")
	}
	extra := map[string]any{
		"job_id": ctx.jobID, "run_id": ctx.runID, "engine": ctx.engine,
	}
	if asset.PageTitle != "" {
		extra["page_title"] = asset.PageTitle
	}
	if asset.StatusCode != nil {
		extra["status_code"] = *asset.StatusCode
	}
	if asset.ContentLength != nil {
		extra["content_length"] = *asset.ContentLength
	}
	if asset.WebServer != "" {
		extra["web_server"] = asset.WebServer
	}
	if asset.FaviconURL != "" {
		extra["favicon_url"] = asset.FaviconURL
	}
	if asset.JARM != "" {
		extra["jarm"] = asset.JARM
	}
	if asset.CDNName != "" {
		extra["cdn_name"] = asset.CDNName
	}
	extraRaw := mergeEvidenceJSON(nil, extra)
	var serviceArg any
	if serviceRef > 0 {
		serviceArg = serviceRef
	}
	appURL := origin + "/"
	if cleanURL != "" {
		// Keep the app entry point as the origin; endpoints retain per-path
		// evidence with query values removed.
		appURL = origin
	}
	if _, err := p.tx.Exec(`
INSERT INTO intranet_apps(ref_id, owner_scope_id, app_key, name, url, host_ref_id, service_ref_id,
                          sub_type, tech_stack, auth_method, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,'internal_web',$8::text[],$9,'active',$10::text[],$11::jsonb,$12,$12)
ON CONFLICT (ref_id) DO UPDATE SET
    name = CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE intranet_apps.name END,
    url = EXCLUDED.url,
    host_ref_id = COALESCE(EXCLUDED.host_ref_id, intranet_apps.host_ref_id),
    service_ref_id = COALESCE(EXCLUDED.service_ref_id, intranet_apps.service_ref_id),
    tech_stack = EXCLUDED.tech_stack,
    auth_method = CASE WHEN EXCLUDED.auth_method <> '' THEN EXCLUDED.auth_method ELSE intranet_apps.auth_method END,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_apps.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_apps.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
		refID, p.scopeID, appKey, name, appURL, hostRef, serviceArg,
		marshalStringArray(tech), auth, marshalStringArray(missing), extraRaw, p.seenAt); err != nil {
		return 0, "", err
	}
	if err := p.observe(refID, "scan:"+ctx.engine, 0.92, evidence); err != nil {
		return 0, "", err
	}
	if err := p.relate(hostRef, refID, "hosts_app", "directed", 0.95, "observed", map[string]any{"url": origin}); err != nil {
		return 0, "", err
	}
	if serviceRef > 0 {
		if err := p.relate(serviceRef, refID, "serves_app", "directed", 0.95, "observed", map[string]any{"url": origin}); err != nil {
			return 0, "", err
		}
	}
	p.result.Counts["app"]++
	return refID, appKey, nil
}

func (p *planeIngestTx) upsertScannedEndpoint(ctx intranetScanContext, appRef int64, appKey string, parsedURL *url.URL, asset *ingest.Asset, evidence map[string]any) (int64, error) {
	cleanPath := normalizedScanPath(parsedURL)
	pathOnly := strings.SplitN(cleanPath, "?", 2)[0]
	method := strings.ToUpper(strings.TrimSpace(asset.Method))
	queryKeys := scanQueryKeys(parsedURL.RawQuery)
	if method == "" && pathOnly == "/" && len(queryKeys) == 0 && asset.Type != "endpoint" {
		return 0, nil
	}
	displayURL := scanAppOrigin(parsedURL) + cleanPath
	endpointKey := ""
	if method != "" {
		endpointKey = method + ":" + strings.ToLower(displayURL)
	} else {
		endpointKey = "path:" + strings.ToLower(displayURL)
	}
	display := strings.TrimSpace(method + " " + pathOnly)
	if display == "" {
		display = displayURL
	}
	refID, err := p.upsertRef("endpoint", "intranet:endpoint:"+appKey+":"+endpointKey, display, p.seenAt)
	if err != nil {
		return 0, err
	}
	missing := make([]string, 0, 2)
	if method == "" {
		missing = append(missing, "method")
	}
	auth := extractScanAuthMethod(asset.Auth)
	if auth == "" {
		missing = append(missing, "auth_method")
	}
	extra := map[string]any{
		"job_id": ctx.jobID, "run_id": ctx.runID, "engine": ctx.engine,
	}
	if asset.StatusCode != nil {
		extra["status_code"] = *asset.StatusCode
	}
	extraRaw := mergeEvidenceJSON(nil, extra)
	if _, err := p.tx.Exec(`
INSERT INTO intranet_endpoints(ref_id, owner_scope_id, app_ref_id, endpoint_key, url, path, method,
                               auth_method, status, missing_fields, extra, first_seen, last_seen)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'active',$9::text[],$10::jsonb,$11,$11)
ON CONFLICT (ref_id) DO UPDATE SET
    url = EXCLUDED.url,
    path = EXCLUDED.path,
    method = CASE WHEN EXCLUDED.method <> '' THEN EXCLUDED.method ELSE intranet_endpoints.method END,
    auth_method = CASE WHEN EXCLUDED.auth_method <> '' THEN EXCLUDED.auth_method ELSE intranet_endpoints.auth_method END,
    status = 'active',
    missing_fields = EXCLUDED.missing_fields,
    extra = intranet_endpoints.extra || EXCLUDED.extra,
    last_seen = GREATEST(intranet_endpoints.last_seen, EXCLUDED.last_seen),
    updated_at = now()`,
		refID, p.scopeID, appRef, endpointKey, displayURL, pathOnly, method, auth,
		marshalStringArray(missing), extraRaw, p.seenAt); err != nil {
		return 0, err
	}
	if err := p.observe(refID, "scan:"+ctx.engine, 0.9, evidence); err != nil {
		return 0, err
	}
	if err := p.relate(appRef, refID, "contains_endpoint", "directed", 0.95, "observed", map[string]any{"method": method}); err != nil {
		return 0, err
	}
	p.result.Counts["endpoint"]++
	return refID, nil
}

func linkTaskAssetRefTx(tx *sql.Tx, taskID, refID int64, role, sourceKind string) error {
	if taskID <= 0 || refID <= 0 {
		return nil
	}
	_, err := tx.Exec(`
INSERT INTO task_asset_refs(task_id, asset_ref_id, role, source_kind)
VALUES ($1,$2,$3,$4)
ON CONFLICT (task_id, asset_ref_id, role) DO UPDATE SET source_kind=EXCLUDED.source_kind`,
		taskID, refID, role, sourceKind)
	return err
}

func mergeUniqueStrings(base []string, extra ...string) []string {
	out := make([]string, 0, len(base)+len(extra))
	seen := map[string]bool{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, value)
	}
	for _, value := range base {
		add(value)
	}
	for _, value := range extra {
		add(value)
	}
	return out
}

func scanStringsIntersect(left, right []string) bool {
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	seen := make(map[string]bool, len(left))
	for _, value := range left {
		seen[strings.ToLower(strings.TrimSpace(value))] = true
	}
	for _, value := range right {
		if seen[strings.ToLower(strings.TrimSpace(value))] {
			return true
		}
	}
	return false
}

func firstString(values []string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func touchInternalScanSourceTx(tx *sql.Tx, sourceID int64, at time.Time) error {
	if sourceID <= 0 {
		return nil
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if _, err := tx.Exec(`
UPDATE asset_plane_sources
SET status='ready', last_attempt_at=$2, last_success_at=$2, stale_after=$3, last_error='', updated_at=now()
WHERE id=$1`, sourceID, at, at.Add(24*time.Hour)); err != nil {
		return err
	}
	_, err := tx.Exec(`
INSERT INTO asset_plane_capabilities(source_id, capability_key, state, last_success_at, last_error, updated_at)
VALUES ($1,'internal_scan','ready',$2,'',now())
ON CONFLICT (source_id, capability_key) DO UPDATE SET
    state='ready', last_success_at=GREATEST(COALESCE(asset_plane_capabilities.last_success_at, EXCLUDED.last_success_at), EXCLUDED.last_success_at),
    last_error='', updated_at=now()`, sourceID, at)
	return err
}
