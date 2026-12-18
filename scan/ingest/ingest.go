// Package ingest normalizes scanner output into assets, facts and notable
// items. It is deliberately independent from the agent package: the same
// parsers serve the legacy ingest_scan_output tool and the native scan node.
//
// Safety rules from the original agent implementation are preserved. Only
// typed fields are read, free text is kept as one Go-quoted fact detail, URL
// userinfo is stripped, and no raw scanner output is returned to a model.
package ingest

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/scan/edge"
)

// NotableMax caps the notable items returned per kind.
const NotableMax = 20

// MaxItems caps the assets and facts one file may yield.
const MaxItems = 50000

// MaxLineBytes caps one JSONL line, its newline included.
const MaxLineBytes = 64 << 10

const FactSourceToolOutput = "tool_output"

var (
	hostRe  = regexp.MustCompile(`^[a-z0-9_.-]{1,253}$`)
	tokenRe = regexp.MustCompile(`^[A-Za-z0-9_.>-]{1,128}$`)
)

// Formats lists the scanner output formats accepted by Parse.
var Formats = []string{
	"nmap-xml",
	"nuclei-jsonl",
	"httpx-jsonl",
	"ffuf-json",
	"subfinder-plain",
	"urls-plain",
	"naabu-jsonl",
	"rustscan-greppable",
	"katana-jsonl",
	"rad-text",
	"trufflehog-jsonl",
	"fingerprintx-jsonl",
}

// ValidFormat reports whether Parse can read format.
func ValidFormat(format string) bool {
	for _, candidate := range Formats {
		if format == candidate {
			return true
		}
	}
	return false
}

// PortService mirrors the insert_assets open_ports entry without importing db.
type PortService struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol,omitempty"`
	Service  string `json:"service,omitempty"`
}

// DNSRecord is one DNS observation carried by a scanner result.
type DNSRecord struct {
	Name       string `json:"name,omitempty"`
	RecordType string `json:"record_type"`
	Value      string `json:"value"`
	TTL        *int   `json:"ttl,omitempty"`
}

// Asset is one insert_assets item produced by a parser.
type Asset struct {
	Type string `json:"type,omitempty"`

	Domain      string   `json:"domain,omitempty"`
	ICP         string   `json:"icp,omitempty"`
	RecordType  string   `json:"record_type,omitempty"`
	RecordValue []string `json:"record_value,omitempty"`

	IP              string        `json:"ip,omitempty"`
	BoundDomains    []string      `json:"bound_domains,omitempty"`
	Hostnames       []string      `json:"hostnames,omitempty"`
	MACAddresses    []string      `json:"mac_addresses,omitempty"`
	OperatingSystem string        `json:"operating_system,omitempty"`
	OpenPorts       []PortService `json:"open_ports,omitempty"`
	Workgroup       string        `json:"workgroup,omitempty"`
	ADDomain        string        `json:"ad_domain,omitempty"`
	JoinState       string        `json:"join_state,omitempty"`

	AppName     string `json:"app_name,omitempty"`
	BundleID    string `json:"bundle_id,omitempty"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
	AppICP      string `json:"app_icp,omitempty"`

	URL            string           `json:"url,omitempty"`
	Technologies   []string         `json:"technologies,omitempty"`
	StatusCode     *int             `json:"status_code,omitempty"`
	ContentLength  *int64           `json:"content_length,omitempty"`
	PageTitle      string           `json:"page_title,omitempty"`
	FaviconMMH3    string           `json:"favicon_mmh3,omitempty"`
	FaviconURL     string           `json:"favicon_url,omitempty"`
	Auth           []map[string]any `json:"auth,omitempty"`
	ServiceName    string           `json:"service_name,omitempty"`
	ServiceIP      string           `json:"service_ip,omitempty"`
	ServiceProduct string           `json:"service_product,omitempty"`
	ServiceVersion string           `json:"service_version,omitempty"`
	ServiceCPE     []string         `json:"service_cpe,omitempty"`
	Port           int              `json:"port,omitempty"`
	Proto          string           `json:"proto,omitempty"`

	Method string           `json:"method,omitempty"`
	Params []map[string]any `json:"params,omitempty"`

	WebServer        string          `json:"web_server,omitempty"`
	CDNName          string          `json:"cdn_name,omitempty"`
	JARM             string          `json:"jarm,omitempty"`
	Tags             []string        `json:"tags,omitempty"`
	EdgeEvidence     *edge.Evidence  `json:"edge_evidence,omitempty"`
	TLS              json.RawMessage `json:"tls,omitempty"`
	ResponseBodyHash string          `json:"response_body_hash,omitempty"`
	ContentType      string          `json:"content_type,omitempty"`
	FinalURL         string          `json:"final_url,omitempty"`
	DNSRecords       []DNSRecord     `json:"dns_records,omitempty"`
	// ResponseHeaders and ResponseBodyPreview are matching inputs for the
	// web-fingerprint engine. They are deliberately excluded from JSON so they
	// never reach scan history or asset rows; the scan-node carries them in the
	// observation match context instead.
	ResponseHeaders     map[string][]string `json:"-"`
	ResponseBodyPreview string              `json:"-"`
	// ScreenshotArtifactID is filled by the scan node after it uploads the
	// screenshot file; parsers leave it zero.
	ScreenshotArtifactID int64 `json:"screenshot_artifact_id,omitempty"`
}

// ApplyMatchInputs copies transient HTTP response evidence onto the asset while
// enforcing the same bounds the parser uses. The control plane calls it for
// node-supplied match contexts so a modified node cannot inflate a batch.
func (a *Asset) ApplyMatchInputs(headers map[string][]string, bodyPreview string) {
	if a == nil {
		return
	}
	bounded := make(map[string]string, len(headers))
	for key, values := range headers {
		if len(values) == 0 {
			continue
		}
		bounded[key] = values[0]
	}
	a.ResponseHeaders = boundedHeaderValues(bounded)
	a.ResponseBodyPreview = boundedBodyPreview(bodyPreview)
}

// Fact is one fact produced by a parser. Detail is already a Go-quoted string.
type Fact struct {
	Summary string `json:"summary"`
	Detail  string `json:"detail"`
	Source  string `json:"source"`
}

// Candidate is a scanner hint that must still pass evidence review.
type Candidate struct {
	AssetKey   string          `json:"asset_key"`
	TemplateID string          `json:"template_id,omitempty"`
	Severity   string          `json:"severity,omitempty"`
	Title      string          `json:"title,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// Result is everything one scanner file yields.
type Result struct {
	Events    int  `json:"events"`
	Ports     int  `json:"ports"`
	Skipped   int  `json:"skipped"`
	Oversized int  `json:"oversized"`
	OverCap   int  `json:"over_cap"`
	Truncated bool `json:"truncated"`

	Assets     []Asset             `json:"assets"`
	Facts      []Fact              `json:"facts"`
	Candidates []Candidate         `json:"candidates"`
	Notable    map[string][]string `json:"notable"`

	hosts map[string]bool
	urls  map[string]bool
}

// NewResult returns an empty parser result.
func NewResult() *Result {
	return &Result{
		Assets:     []Asset{},
		Facts:      []Fact{},
		Candidates: []Candidate{},
		Notable:    map[string][]string{},
		hosts:      map[string]bool{},
		urls:       map[string]bool{},
	}
}

func (s *Result) note(kind, item string) {
	if len(s.Notable[kind]) < NotableMax {
		s.Notable[kind] = append(s.Notable[kind], item)
	}
}

// Hosts returns the distinct hosts seen by the parser.
func (s *Result) Hosts() map[string]bool { return s.hosts }

// URLs returns the distinct URLs seen by the parser.
func (s *Result) URLs() map[string]bool { return s.urls }

func (s *Result) full() bool {
	if len(s.Assets)+len(s.Facts) < MaxItems {
		return false
	}
	s.OverCap++
	s.Truncated = true
	return true
}

func (s *Result) fact(summary string, detail any) {
	b, _ := json.Marshal(detail)
	s.Facts = append(s.Facts, Fact{
		Summary: summary,
		Detail:  strconv.Quote(string(b)),
		Source:  FactSourceToolOutput,
	})
}

// Host returns h as a lower-case IP or hostname, "" when it is neither.
func Host(h string) string {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	if hostRe.MatchString(h) {
		return h
	}
	return ""
}

// URL returns raw re-serialized without userinfo, and its host, when it is an
// http(s) URL with a valid host.
func URL(raw string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ""
	}
	h := Host(u.Hostname())
	if h == "" {
		return "", ""
	}
	u.User = nil
	return u.String(), h
}

// StripUserinfo removes userinfo from a URL or bare authority while keeping
// every other byte. Unlike URL it never rejects a value.
func StripUserinfo(raw string) string {
	start := 0
	if i := strings.Index(raw, "//"); i == 0 || i > 0 && raw[i-1] == ':' && !strings.ContainsAny(raw[:i-1], "/?#@") {
		start = i + 2
	} else if strings.ContainsAny(raw, "/?#") {
		return raw
	}
	auth := raw[start:]
	if j := strings.IndexAny(auth, "/?#"); j >= 0 {
		auth = auth[:j]
	}
	if at := strings.LastIndex(auth, "@"); at >= 0 {
		return raw[:start] + raw[start+at+1:]
	}
	return raw
}

// HostOf reads a host from a URL, host:port or bare host.
func HostOf(s string) string {
	if _, h := URL(s); h != "" {
		return h
	}
	if h, _, err := net.SplitHostPort(strings.TrimSpace(s)); err == nil {
		return Host(h)
	}
	return Host(s)
}

func token(s string) string {
	if tokenRe.MatchString(s) {
		return s
	}
	return ""
}

// Parse dispatches by format name.
func Parse(format string, r io.Reader) (*Result, error) {
	res := NewResult()
	if err := Read(format, r, res); err != nil {
		return nil, err
	}
	return res, nil
}

// Read parses format into res, appending to any existing content.
func Read(format string, r io.Reader, res *Result) error {
	switch format {
	case "nmap-xml":
		return ReadNmapXML(r, res)
	case "nuclei-jsonl":
		oversized, err := readJSONLines(r, res.addNuclei)
		res.Oversized += oversized
		return err
	case "httpx-jsonl":
		oversized, err := readJSONLines(r, res.addHttpx)
		res.Oversized += oversized
		return err
	case "ffuf-json":
		return ReadFfufJSON(r, res)
	case "subfinder-plain":
		return ReadSubfinder(r, res)
	case "naabu-jsonl":
		oversized, err := readJSONLines(r, res.addNaabu)
		res.Oversized += oversized
		return err
	case "rustscan-greppable":
		return ReadRustscanGreppable(r, res)
	case "katana-jsonl":
		oversized, err := readJSONLines(r, res.addKatana)
		res.Oversized += oversized
		return err
	case "rad-text":
		return ReadRadText(r, res)
	case "urls-plain":
		return ReadURLsPlain(r, res)
	case "trufflehog-jsonl":
		oversized, err := readJSONLines(r, res.addTrufflehog)
		res.Oversized += oversized
		return err
	case "fingerprintx-jsonl":
		oversized, err := readJSONLines(r, res.addFingerprintx)
		res.Oversized += oversized
		return err
	}
	return fmt.Errorf("unknown scan output format %q", format)
}

// ---- nmap -oX ----

type nmapHost struct {
	Status struct {
		State string `xml:"state,attr"`
	} `xml:"status"`
	Addrs []struct {
		Addr   string `xml:"addr,attr"`
		Type   string `xml:"addrtype,attr"`
		Vendor string `xml:"vendor,attr"`
	} `xml:"address"`
	Names []struct {
		Name string `xml:"name,attr"`
		Type string `xml:"type,attr"`
	} `xml:"hostnames>hostname"`
	Ports []struct {
		Proto string `xml:"protocol,attr"`
		ID    string `xml:"portid,attr"`
		State struct {
			State string `xml:"state,attr"`
		} `xml:"state"`
		Svc struct {
			Name    string   `xml:"name,attr"`
			Product string   `xml:"product,attr"`
			Version string   `xml:"version,attr"`
			Tunnel  string   `xml:"tunnel,attr"`
			CPE     []string `xml:"cpe"`
		} `xml:"service"`
		Scripts []nmapScript `xml:"script"`
	} `xml:"ports>port"`
	OS []struct {
		Name     string `xml:"name,attr"`
		Accuracy string `xml:"accuracy,attr"`
	} `xml:"os>osmatch"`
	HostScripts []nmapScript `xml:"hostscript>script"`
}

type nmapScript struct {
	ID     string `xml:"id,attr"`
	Output string `xml:"output,attr"`
	Tables []struct {
		Key   string `xml:"key,attr"`
		Elems []struct {
			Key   string `xml:"key,attr"`
			Value string `xml:",chardata"`
		} `xml:"elem"`
	} `xml:"table"`
}

// ReadNmapXML streams one <host> element at a time.
func ReadNmapXML(r io.Reader, s *Result) error {
	dec := xml.NewDecoder(r)
	root := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if !root {
				return errors.New("no nmaprun element")
			}
			return nil
		}
		if err == nil {
			se, ok := tok.(xml.StartElement)
			root = root || (ok && se.Name.Local == "nmaprun")
			if !ok || se.Name.Local != "host" {
				continue
			}
			var h nmapHost
			if err = dec.DecodeElement(&h, &se); err == nil {
				s.Events++
				s.addNmapHost(h)
				continue
			}
		}
		if s.Events == 0 {
			return err
		}
		s.Truncated = true
		return nil
	}
}

func nmapWebScheme(name, tunnel string) string {
	switch name {
	case "http", "http-alt", "http-proxy":
		if tunnel == "ssl" {
			return "https"
		}
		return "http"
	case "https", "https-alt":
		return "https"
	}
	return ""
}

func (s *Result) addNmapHost(h nmapHost) {
	if h.Status.State != "up" || s.full() {
		return
	}
	ip := ""
	for _, a := range h.Addrs {
		if ip == "" && (a.Type == "ipv4" || a.Type == "ipv6") && net.ParseIP(a.Addr) != nil {
			ip = Host(a.Addr)
		}
	}
	if ip == "" {
		s.Skipped++
		return
	}
	s.hosts[ip] = true
	detail := map[string]any{"ip": ip, "hostnames": h.Names, "os": h.OS}
	var bound []string
	var hostnames []string
	for _, n := range h.Names {
		if hn := Host(n.Name); n.Type == "user" && hn != "" && net.ParseIP(hn) == nil {
			bound = append(bound, hn)
			hostnames = append(hostnames, hn)
		}
	}
	var macs []string
	for _, addr := range h.Addrs {
		if addr.Type == "mac" && strings.TrimSpace(addr.Addr) != "" {
			macs = append(macs, strings.TrimSpace(addr.Addr))
		}
	}
	osName := ""
	if len(h.OS) > 0 {
		osName = strings.TrimSpace(h.OS[0].Name)
	}
	smbInfo := extractSMBOsDiscovery(h.HostScripts)
	if smbInfo.empty() {
		for _, p := range h.Ports {
			if info := extractSMBOsDiscovery(p.Scripts); !info.empty() {
				smbInfo = info
				break
			}
		}
	}
	if smbInfo.OS != "" {
		osName = firstNonEmptyString(osName, smbInfo.OS)
	}
	for _, name := range []string{smbInfo.FQDN, smbInfo.ComputerName} {
		hn := Host(name)
		if hn == "" || net.ParseIP(hn) != nil {
			continue
		}
		hostnames = appendUniqueString(hostnames, hn)
		bound = appendUniqueString(bound, hn)
	}
	var open []PortService
	var list []string
	var ports []map[string]any
	for _, p := range h.Ports {
		port, err := strconv.Atoi(p.ID)
		if err != nil || port <= 0 || port > 65535 || p.State.State != "open" ||
			(p.Proto != "tcp" && p.Proto != "udp" && p.Proto != "sctp") {
			continue
		}
		name := token(p.Svc.Name)
		s.Ports++
		pp := fmt.Sprintf("%d/%s", port, p.Proto)
		list = append(list, pp)
		open = append(open, PortService{Port: port, Protocol: strings.ToLower(p.Proto), Service: name})
		ports = append(ports, map[string]any{"port": pp, "service": p.Svc.Name, "product": p.Svc.Product,
			"version": p.Svc.Version, "tunnel": p.Svc.Tunnel, "cpe": p.Svc.CPE})
		s.note("ports", ip+" "+pp+" "+name)
		product := fingerprintText(p.Svc.Product)
		version := fingerprintText(p.Svc.Version)
		cpe := fingerprintList(p.Svc.CPE)
		if scheme := nmapWebScheme(name, p.Svc.Tunnel); scheme != "" && p.Proto == "tcp" {
			u := scheme + "://" + net.JoinHostPort(ip, strconv.Itoa(port))
			s.urls[u] = true
			s.note("urls", u)
			s.Assets = append(s.Assets, Asset{
				Type: "service", URL: u, IP: ip,
				Port: port, Proto: strings.ToLower(p.Proto),
				ServiceName: name, ServiceProduct: product, ServiceVersion: version, ServiceCPE: cpe,
			})
		} else if name != "" {
			// Only identified services become service assets. Unidentified
			// ports stay on the host asset's open_ports list.
			s.Assets = append(s.Assets, Asset{
				Type: "service", IP: ip, Port: port, ServiceName: name,
				Proto:          strings.ToLower(p.Proto),
				ServiceProduct: product, ServiceVersion: version, ServiceCPE: cpe,
			})
		}
	}
	s.Assets = append(s.Assets, Asset{
		Type: "ip", IP: ip, BoundDomains: bound, Hostnames: hostnames,
		MACAddresses: macs, OperatingSystem: osName, OpenPorts: open,
		Workgroup: smbInfo.Workgroup, ADDomain: smbInfo.ADDomain, JoinState: smbInfo.JoinState,
	})
	s.note("hosts", fmt.Sprintf("%s (%d open ports)", ip, len(list)))
	shown := list
	if len(shown) > 50 {
		shown = shown[:50]
	}
	summary := fmt.Sprintf("nmap: host %s has %d open ports: %s", ip, len(list), strings.Join(shown, ", "))
	if len(list) > len(shown) {
		summary += fmt.Sprintf(" and %d more", len(list)-len(shown))
	}
	detail["ports"] = ports
	if !smbInfo.empty() {
		detail["smb"] = smbInfo.evidence()
	}
	s.fact(summary, detail)
}

type smbOsDiscovery struct {
	OS            string
	ComputerName  string
	FQDN          string
	DomainName    string
	ForestName    string
	NetBIOSDomain string
	Workgroup     string
	ADDomain      string
	JoinState     string
}

func (s smbOsDiscovery) empty() bool {
	return s.OS == "" && s.ComputerName == "" && s.FQDN == "" && s.DomainName == "" &&
		s.ForestName == "" && s.Workgroup == "" && s.ADDomain == ""
}

func (s smbOsDiscovery) evidence() map[string]any {
	out := map[string]any{}
	if s.OS != "" {
		out["os"] = s.OS
	}
	if s.ComputerName != "" {
		out["computer_name"] = s.ComputerName
	}
	if s.FQDN != "" {
		out["fqdn"] = s.FQDN
	}
	if s.DomainName != "" {
		out["domain_name"] = s.DomainName
	}
	if s.ForestName != "" {
		out["forest_name"] = s.ForestName
	}
	if s.NetBIOSDomain != "" {
		out["netbios_domain"] = s.NetBIOSDomain
	}
	if s.Workgroup != "" {
		out["workgroup"] = s.Workgroup
	}
	if s.ADDomain != "" {
		out["ad_domain"] = s.ADDomain
	}
	if s.JoinState != "" {
		out["join_state"] = s.JoinState
	}
	return out
}

func extractSMBOsDiscovery(scripts []nmapScript) smbOsDiscovery {
	for _, script := range scripts {
		if !strings.EqualFold(strings.TrimSpace(script.ID), "smb-os-discovery") {
			continue
		}
		fields := map[string]string{}
		for _, line := range strings.Split(script.Output, "\n") {
			line = strings.TrimSpace(line)
			idx := strings.IndexByte(line, ':')
			if idx <= 0 {
				continue
			}
			fields[strings.ToLower(strings.TrimSpace(line[:idx]))] = cleanSMBOsValue(line[idx+1:])
		}
		for _, table := range script.Tables {
			for _, elem := range table.Elems {
				key := strings.ToLower(strings.TrimSpace(elem.Key))
				if key == "" {
					key = strings.ToLower(strings.TrimSpace(table.Key))
				}
				if value := cleanSMBOsValue(elem.Value); value != "" {
					// Eclipse/table scripts can nest attributes; keep the
					// script output values authoritative when both exist.
					if fields[key] == "" {
						fields[key] = value
					}
				}
			}
		}
		lookup := func(keys ...string) string {
			for _, key := range keys {
				if value := strings.TrimSpace(fields[key]); value != "" {
					return value
				}
			}
			return ""
		}
		info := smbOsDiscovery{
			OS:            fingerprintText(lookup("os")),
			ComputerName:  lookup("computer name", "netbios computer name", "computer_name", "workstation"),
			FQDN:          strings.ToLower(strings.TrimSuffix(lookup("fqdn", "dns name"), ".")),
			DomainName:    strings.TrimSuffix(lookup("domain name", "domain"), "."),
			ForestName:    strings.TrimSuffix(lookup("forest name", "forest"), "."),
			NetBIOSDomain: lookup("netbios domain name", "netbios domain"),
			Workgroup:     lookup("workgroup"),
		}
		if info.FQDN != "" && Host(info.FQDN) == "" {
			info.FQDN = ""
		}
		if info.ComputerName != "" && Host(info.ComputerName) == "" {
			info.ComputerName = ""
		}
		domain := strings.TrimSpace(info.DomainName)
		if domain != "" && !strings.EqualFold(domain, "WORKGROUP") && Host(domain) != "" {
			info.ADDomain = strings.ToLower(domain)
			info.JoinState = "ad_domain"
		} else if domain != "" && strings.EqualFold(domain, "WORKGROUP") {
			if info.Workgroup == "" {
				info.Workgroup = domain
			}
			info.JoinState = "workgroup"
		} else if info.Workgroup != "" {
			info.JoinState = "workgroup"
		} else if info.ComputerName != "" || info.FQDN != "" || info.OS != "" {
			info.JoinState = "standalone"
		}
		if info.Workgroup == "" && strings.EqualFold(info.DomainName, "WORKGROUP") {
			info.Workgroup = "WORKGROUP"
		}
		return info
	}
	return smbOsDiscovery{}
}

func cleanSMBOsValue(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, `\x00`)
	raw = strings.TrimSuffix(raw, "\x00")
	raw = strings.TrimSpace(raw)
	if len(raw) > 256 {
		raw = raw[:256]
	}
	return raw
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func appendUniqueString(list []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return list
	}
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// ---- JSONL ----

func readJSONLines(r io.Reader, fn func(line []byte)) (int, error) {
	oversized := 0
	br := bufio.NewReaderSize(r, MaxLineBytes)
	for {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			oversized++
			line = nil
		}
		if len(bytes.TrimSpace(line)) > 0 {
			fn(line)
		}
		if errors.Is(err, io.EOF) {
			return oversized, nil
		}
		if err != nil {
			return oversized, err
		}
	}
}

type nucleiResult struct {
	TemplateID string `json:"template-id"`
	Info       struct {
		Name     string `json:"name"`
		Severity string `json:"severity"`
	} `json:"info"`
	Host        string   `json:"host"`
	MatchedAt   string   `json:"matched-at"`
	MatcherName string   `json:"matcher-name"`
	Extracted   []string `json:"extracted-results"`
}

func (s *Result) addNuclei(line []byte) {
	var r nucleiResult
	if s.full() {
		return
	}
	if json.Unmarshal(line, &r) != nil {
		s.Skipped++
		return
	}
	host := HostOf(r.Host)
	if host == "" {
		host = HostOf(r.MatchedAt)
	}
	tid := token(r.TemplateID)
	if tid == "" || host == "" {
		s.Skipped++
		return
	}
	sev := strings.ToLower(r.Info.Severity)
	switch sev {
	case "info", "low", "medium", "high", "critical":
	default:
		sev = "unknown"
	}
	s.Events++
	s.hosts[host] = true
	if u, _ := URL(r.MatchedAt); u != "" {
		s.urls[u] = true
	}
	candidateData, _ := json.Marshal(map[string]any{
		"name": r.Info.Name, "host": StripUserinfo(r.Host), "matched_at": StripUserinfo(r.MatchedAt),
		"matcher_name": r.MatcherName, "extracted_results": r.Extracted,
	})
	s.Candidates = append(s.Candidates, Candidate{
		AssetKey: host, TemplateID: tid, Severity: sev, Title: r.Info.Name, Data: candidateData,
	})
	switch u, _ := URL(r.Host); {
	case u != "":
		s.Assets = append(s.Assets, Asset{Type: "service", URL: u})
	case net.ParseIP(host) != nil:
		s.Assets = append(s.Assets, Asset{Type: "ip", IP: host})
	default:
		s.Assets = append(s.Assets, Asset{Type: "subdomain", Domain: host})
	}
	s.note("results", tid+" ("+sev+") on "+host)
	s.fact(fmt.Sprintf("nuclei: template %s (severity %s) matched on %s; unverified scanner result", tid, sev, host),
		map[string]any{"name": r.Info.Name, "host": StripUserinfo(r.Host), "matched_at": StripUserinfo(r.MatchedAt),
			"matcher_name": r.MatcherName, "extracted_results": r.Extracted})
}

type httpxResult struct {
	URL         string   `json:"url"`
	FinalURL    string   `json:"final_url"`
	StatusCode  int      `json:"status_code"`
	Title       string   `json:"title"`
	Tech        []string `json:"tech"`
	Webserver   string   `json:"webserver"`
	CDNName     string   `json:"cdn_name"`
	JARMHash    string   `json:"jarm_hash"`
	ContentType string   `json:"content_type"`
	Hash        struct {
		BodyMMH3 string `json:"body_mmh3"`
	} `json:"hash"`
	Favicon       string            `json:"favicon"`
	FaviconURL    string            `json:"favicon_url"`
	FaviconPath   string            `json:"favicon_path"`
	ContentLength int64             `json:"content_length"`
	BodyPreview   string            `json:"body_preview"`
	Host          string            `json:"host"`
	IP            string            `json:"ip"`
	Header        map[string]string `json:"header"`
	TLS           json.RawMessage   `json:"tls"`
	CNAME         json.RawMessage   `json:"cname"`
	A             json.RawMessage   `json:"a"`
	AAAA          json.RawMessage   `json:"aaaa"`
}

// faviconURL keeps the absolute favicon location httpx reports. Older httpx
// builds only emit the path, so resolve that against the page origin. Anything
// that is not http(s) is dropped: the asset page renders this value as an
// image source.
func faviconURL(page, absolute, path string) string {
	clean := strings.TrimSpace(absolute)
	if clean != "" {
		if u, err := url.Parse(clean); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return clean
		}
	}
	rel := strings.TrimSpace(path)
	if !strings.HasPrefix(rel, "/") {
		return ""
	}
	base, err := url.Parse(page)
	if err != nil || base.Host == "" {
		return ""
	}
	return base.Scheme + "://" + base.Host + rel
}

func (s *Result) addHttpx(line []byte) {
	var r httpxResult
	if s.full() {
		return
	}
	if json.Unmarshal(line, &r) != nil {
		s.Skipped++
		return
	}
	u, host := URL(r.URL)
	if u == "" {
		s.Skipped++
		return
	}
	s.Events++
	s.hosts[host] = true
	s.urls[u] = true
	finalURL := u
	if f, _ := URL(r.FinalURL); f != "" {
		finalURL = f
	}
	dnsRecords := make([]DNSRecord, 0, 8)
	for _, value := range rawStringList(r.A) {
		if ip := Host(value); ip != "" {
			dnsRecords = append(dnsRecords, DNSRecord{Name: host, RecordType: "A", Value: ip})
		}
	}
	for _, value := range rawStringList(r.AAAA) {
		if ip := Host(value); ip != "" {
			dnsRecords = append(dnsRecords, DNSRecord{Name: host, RecordType: "AAAA", Value: ip})
		}
	}
	for _, value := range rawStringList(r.CNAME) {
		if cname := Host(value); cname != "" {
			dnsRecords = append(dnsRecords, DNSRecord{Name: host, RecordType: "CNAME", Value: cname})
		}
	}
	item := Asset{Type: "service", URL: u, PageTitle: r.Title, Technologies: r.Tech,
		WebServer: r.Webserver, CDNName: r.CDNName, JARM: r.JARMHash, FaviconMMH3: r.Favicon,
		FaviconURL: faviconURL(u, r.FaviconURL, r.FaviconPath), TLS: r.TLS, ResponseBodyHash: r.Hash.BodyMMH3,
		ContentType: strings.TrimSpace(r.ContentType), FinalURL: finalURL, DNSRecords: dnsRecords,
		ResponseHeaders: boundedHeaderValues(r.Header), ResponseBodyPreview: boundedBodyPreview(r.BodyPreview)}
	edgeEvidence := edge.Inspect(item.ResponseHeaders, r.Tech, r.Title, r.StatusCode)
	applyEdgeEvidence(&item, edgeEvidence)
	for _, c := range []string{r.IP, r.Host} {
		if ip := net.ParseIP(strings.TrimSpace(c)); ip != nil {
			item.IP = ip.String()
			break
		}
	}
	if r.StatusCode > 0 {
		item.StatusCode = &r.StatusCode
	}
	if r.ContentLength > 0 {
		item.ContentLength = &r.ContentLength
	}
	s.Assets = append(s.Assets, item)
	s.note("urls", fmt.Sprintf("%s %d", u, r.StatusCode))
	s.fact(fmt.Sprintf("httpx: %s responded with status %d", u, r.StatusCode),
		map[string]any{"title": r.Title, "tech": r.Tech, "webserver": r.Webserver, "content_length": r.ContentLength,
			"host": StripUserinfo(r.Host), "ip": r.IP, "tls": r.TLS, "edge": edgeEvidence})
}

func rawStringList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		if one = strings.TrimSpace(one); one != "" {
			return []string{one}
		}
		return nil
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}
	out := make([]string, 0, len(many))
	for _, item := range many {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

const (
	maxResponseHeaderCount = 64
	maxResponseHeaderBytes = 16 << 10
	maxResponseHeaderValue = 1024
	maxBodyPreviewBytes    = 8 << 10
)

// boundedHeaderValues keeps fingerprint matching inputs small enough to travel
// with a result batch. The limits also stop a hostile server from inflating a
// scan result with unbounded header values.
func boundedHeaderValues(headers map[string]string) map[string][]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string][]string, min(len(headers), maxResponseHeaderCount))
	total := 0
	for key, value := range headers {
		if len(out) >= maxResponseHeaderCount || total >= maxResponseHeaderBytes {
			break
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		if len(key) > 256 {
			key = key[:256]
		}
		if len(value) > maxResponseHeaderValue {
			value = value[:maxResponseHeaderValue]
		}
		total += len(key) + len(value)
		out[key] = []string{value}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func boundedBodyPreview(body string) string {
	if len(body) <= maxBodyPreviewBytes {
		return body
	}
	cut := maxBodyPreviewBytes
	for cut > 0 && cut < len(body) && body[cut]&0xc0 == 0x80 {
		cut--
	}
	return body[:cut]
}

func applyEdgeEvidence(asset *Asset, evidence edge.Evidence) {
	if asset == nil || evidence.Empty() {
		return
	}
	if strings.TrimSpace(asset.CDNName) == "" {
		asset.CDNName = evidence.DisplayProvider()
	}
	asset.Tags = mergeTags(asset.Tags, evidence.Tags())
	asset.EdgeEvidence = &evidence
}

func mergeTags(existing, extra []string) []string {
	seen := make(map[string]bool, len(existing)+len(extra))
	out := make([]string, 0, len(existing)+len(extra))
	for _, values := range [][]string{existing, extra} {
		for _, value := range values {
			if value = strings.TrimSpace(value); value != "" && !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	return out
}

type ffufResult struct {
	Input    json.RawMessage `json:"input"`
	Status   int             `json:"status"`
	Length   int64           `json:"length"`
	Words    int             `json:"words"`
	Lines    int             `json:"lines"`
	URL      string          `json:"url"`
	Redirect string          `json:"redirectlocation"`
}

// ReadFfufJSON decodes results[] one element at a time.
func ReadFfufJSON(r io.Reader, s *Result) error {
	dec := json.NewDecoder(r)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("not a JSON object")
	}
	err := func() error {
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			if key != "results" {
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return err
				}
				continue
			}
			if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
				return errors.New("results is not an array")
			}
			for dec.More() {
				var raw json.RawMessage
				if err := dec.Decode(&raw); err != nil {
					return err
				}
				s.addFfuf(raw)
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	}()
	if err != nil {
		s.Truncated = true
	}
	return nil
}

func (s *Result) addFfuf(raw json.RawMessage) {
	var r ffufResult
	if s.full() {
		return
	}
	if json.Unmarshal(raw, &r) != nil {
		s.Skipped++
		return
	}
	u, host := URL(r.URL)
	if u == "" {
		s.Skipped++
		return
	}
	s.Events++
	s.hosts[host] = true
	s.urls[u] = true
	item := Asset{Type: "service", URL: u}
	if r.Status > 0 {
		item.StatusCode = &r.Status
	}
	if r.Length > 0 {
		item.ContentLength = &r.Length
	}
	s.Assets = append(s.Assets, item)
	s.note("urls", fmt.Sprintf("%s %d", u, r.Status))
	s.fact(fmt.Sprintf("ffuf: %s returned status %d, %d bytes, %d words, %d lines", u, r.Status, r.Length, r.Words, r.Lines),
		map[string]any{"input": r.Input, "redirectlocation": StripUserinfo(r.Redirect)})
}

// ---- native engine outputs ----

// ReadSubfinder parses subfinder's plain one-host-per-line output.
func ReadSubfinder(r io.Reader, s *Result) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxLineBytes)
	for sc.Scan() {
		if s.full() {
			continue
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		host := Host(line)
		if host == "" {
			s.Skipped++
			continue
		}
		s.Events++
		s.hosts[host] = true
		s.Assets = append(s.Assets, Asset{Type: "subdomain", Domain: host})
		s.note("hosts", host)
		s.fact("subfinder: discovered subdomain "+host, map[string]any{"host": host})
	}
	return sc.Err()
}

type naabuResult struct {
	Host string `json:"host"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

func (s *Result) addNaabu(line []byte) {
	var r naabuResult
	if s.full() {
		return
	}
	if json.Unmarshal(line, &r) != nil {
		s.Skipped++
		return
	}
	ip := Host(r.IP)
	if ip == "" {
		ip = Host(r.Host)
	}
	if ip == "" || r.Port <= 0 || r.Port > 65535 {
		s.Skipped++
		return
	}
	s.Events++
	s.Ports++
	s.hosts[ip] = true
	// naabu only proves that a port is reachable; it never identifies the
	// service. Record the port on the host asset instead of inventing a
	// placeholder service name, which would be filtered as low-quality data.
	s.Assets = append(s.Assets, Asset{Type: "ip", IP: ip, OpenPorts: []PortService{{Port: r.Port}}})
	s.note("ports", fmt.Sprintf("%s %d", ip, r.Port))
	s.fact(fmt.Sprintf("naabu: %s has open port %d", ip, r.Port), map[string]any{"host": r.Host, "ip": ip, "port": r.Port})
}

// ReadRustscanGreppable parses rustscan's `-g` output. Each line is
// `host -> [port,port]`; the parser keeps one asset per host with all ports
// merged so a multi-port scan does not create duplicate asset rows.
func ReadRustscanGreppable(r io.Reader, s *Result) error {
	type hostPorts struct {
		host  string
		ports []PortService
		seen  map[int]bool
	}
	order := make([]*hostPorts, 0)
	byHost := map[string]*hostPorts{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxLineBytes)
	for sc.Scan() {
		if s.full() {
			continue
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		arrow := strings.Index(line, "->")
		if arrow < 0 {
			s.Skipped++
			continue
		}
		host := Host(strings.TrimSpace(line[:arrow]))
		rest := strings.TrimSpace(line[arrow+2:])
		if host == "" || !strings.HasPrefix(rest, "[") || !strings.HasSuffix(rest, "]") {
			s.Skipped++
			continue
		}
		portsText := strings.TrimSpace(rest[1 : len(rest)-1])
		if portsText == "" {
			s.Skipped++
			continue
		}
		entry := byHost[host]
		if entry == nil {
			entry = &hostPorts{host: host, seen: map[int]bool{}}
			byHost[host] = entry
			order = append(order, entry)
		}
		added := false
		for _, part := range strings.Split(portsText, ",") {
			port, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || port < 1 || port > 65535 {
				continue
			}
			added = true
			if entry.seen[port] {
				continue
			}
			entry.seen[port] = true
			entry.ports = append(entry.ports, PortService{Port: port})
			s.Events++
			s.Ports++
			s.note("ports", fmt.Sprintf("%s %d", host, port))
			s.fact(fmt.Sprintf("rustscan: %s has open port %d", host, port),
				map[string]any{"host": host, "port": port})
		}
		if !added {
			s.Skipped++
		}
	}
	for _, entry := range order {
		if s.full() {
			break
		}
		s.hosts[entry.host] = true
		s.Assets = append(s.Assets, Asset{Type: "ip", IP: entry.host, OpenPorts: entry.ports})
	}
	return sc.Err()
}

type katanaResult struct {
	URL   string `json:"url"`
	Error string `json:"error"`
}

func (s *Result) addKatana(line []byte) {
	var r katanaResult
	if s.full() {
		return
	}
	if json.Unmarshal(line, &r) != nil {
		s.Skipped++
		return
	}
	u, host := URL(r.URL)
	if u == "" {
		s.Skipped++
		return
	}
	s.Events++
	s.hosts[host] = true
	s.urls[u] = true
	s.Assets = append(s.Assets, Asset{Type: "service", URL: u})
	s.note("urls", u)
	s.fact("katana: crawled "+u, map[string]any{"url": u})
}

// ReadRadText reads rad's --text-output format. Each line is normally
// "<METHOD> <URL>", but older builds emit a bare URL for some sub-requests, so
// both forms are accepted. Only the method and URL are kept: rad can also dump
// full requests, and that output must never reach the control plane.
func ReadRadText(r io.Reader, s *Result) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxLineBytes)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if s.full() {
			break
		}
		method := ""
		raw := line
		if i := strings.IndexAny(line, " \t"); i > 0 {
			if head := strings.ToUpper(strings.TrimSpace(line[:i])); httpMethod(head) {
				method = head
				raw = strings.TrimSpace(line[i:])
			}
		}
		u, host := URL(raw)
		if u == "" {
			s.Skipped++
			continue
		}
		if s.urls[u] {
			s.Skipped++
			continue
		}
		s.Events++
		s.hosts[host] = true
		s.urls[u] = true
		s.Assets = append(s.Assets, Asset{Type: "service", URL: u})
		s.note("urls", u)
		detail := map[string]any{"url": u}
		if method != "" {
			detail["method"] = method
		}
		s.fact("rad: crawled "+u, detail)
	}
	return sc.Err()
}

func httpMethod(raw string) bool {
	switch raw {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE", "CONNECT":
		return true
	}
	return false
}

// ---- passive URLs (gau) ----

// DefaultMaxURLAssets bounds one passive-URL work item. A root domain with a
// long history can return tens of thousands of URLs; the cap keeps a single
// work item from crowding the asset table.
const DefaultMaxURLAssets = 2000

// staticExtensions are fetched resources that rarely carry findings and
// dominate passive history. JavaScript is intentionally absent: it is a
// secret-scanning target.
var staticExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true,
	".svg": true, ".ico": true, ".webp": true, ".avif": true, ".css": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".mp3": true, ".mp4": true, ".webm": true, ".wav": true, ".map": true,
}

// ReadURLsPlain reads one URL per line, which is gau's plain output.
func ReadURLsPlain(r io.Reader, s *Result) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxLineBytes)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, host := URL(line)
		if u == "" {
			s.Skipped++
			continue
		}
		if s.urls[u] {
			s.Skipped++
			continue
		}
		if len(s.Assets)+len(s.Facts) >= MaxItems {
			s.OverCap++
			s.Truncated = true
			break
		}
		s.Events++
		s.urls[u] = true
		s.hosts[host] = true
		s.Assets = append(s.Assets, Asset{Type: "service", URL: u})
		s.note("urls", u)
	}
	return sc.Err()
}

// FilterURLAssets drops out-of-scope hosts, static resources and duplicates,
// then truncates to max. Passive sources return third-party analytics and CDN
// hosts, so scope is enforced before anything reaches the asset table.
func (s *Result) FilterURLAssets(domains []string, excludeStatic bool, max int) {
	allowed := make([]string, 0, len(domains))
	for _, d := range domains {
		h := Host(d)
		if h == "" {
			// Active crawlers receive full http(s) URLs, while passive URL
			// stages receive bare domains. Accept both so an http_url work item
			// is not filtered down to zero assets.
			_, h = URL(d)
		}
		if h != "" {
			allowed = append(allowed, h)
		}
	}
	if max <= 0 {
		max = DefaultMaxURLAssets
	}
	kept := make([]Asset, 0, min(len(s.Assets), max))
	seen := make(map[string]bool, len(s.Assets))
	dropped := 0
	for _, a := range s.Assets {
		if strings.TrimSpace(a.URL) == "" {
			kept = append(kept, a)
			continue
		}
		u, host := URL(a.URL)
		switch {
		case u == "":
			dropped++
		case !hostInDomains(host, allowed):
			dropped++
		case excludeStatic && staticURLPath(u):
			dropped++
		case seen[u]:
			dropped++
		case len(kept) >= max:
			dropped++
			s.Truncated = true
		default:
			seen[u] = true
			a.URL = u
			kept = append(kept, a)
		}
	}
	s.Assets = kept
	s.Skipped += dropped
}

func hostInDomains(host string, domains []string) bool {
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func staticURLPath(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	path := strings.ToLower(u.Path)
	dot := strings.LastIndex(path, ".")
	if dot < 0 {
		return false
	}
	return staticExtensions[path[dot:]]
}

func fingerprintText(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 128 {
		v = v[:128]
	}
	return v
}

func fingerprintList(v []string) []string {
	out := make([]string, 0, len(v))
	for _, item := range v {
		if s := fingerprintText(item); s != "" {
			out = append(out, s)
		}
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// RedactCandidateSecrets masks extracted values and query parameters before a
// secret candidate leaves the node. A short hash stays in the payload so
// repeated hits can be correlated without storing plaintext.
func (s *Result) RedactCandidateSecrets() {
	for i := range s.Candidates {
		var data map[string]any
		if json.Unmarshal(s.Candidates[i].Data, &data) != nil {
			continue
		}
		redacted := false
		if raw, ok := data["extracted_results"]; ok {
			if values, hashes, ok := redactValues(raw); ok {
				data["extracted_results"] = values
				data["extracted_hashes"] = hashes
				redacted = true
			}
		}
		if raw, ok := data["matched_at"].(string); ok {
			if masked := redactURLQuery(raw); masked != raw {
				data["matched_at"] = masked
				redacted = true
			}
		}
		if !redacted {
			continue
		}
		data["redacted"] = true
		if b, err := json.Marshal(data); err == nil {
			s.Candidates[i].Data = b
		}
	}
}

func redactValues(raw any) ([]string, []string, bool) {
	var values []string
	switch list := raw.(type) {
	case []string:
		values = list
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				values = append(values, s)
			}
		}
	default:
		return nil, nil, false
	}
	masked := make([]string, 0, len(values))
	hashes := make([]string, 0, len(values))
	for _, v := range values {
		masked = append(masked, maskSecret(v))
		sum := sha256.Sum256([]byte(v))
		hashes = append(hashes, hex.EncodeToString(sum[:])[:16])
	}
	return masked, hashes, true
}

func maskSecret(v string) string {
	runes := []rune(strings.TrimSpace(v))
	if len(runes) <= 12 {
		return "***"
	}
	return string(runes[:4]) + "***" + string(runes[len(runes)-4:])
}

// redactURLQuery keeps the path (which locates the leak) and replaces every
// query value, because those often carry the token itself.
func redactURLQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	parts := strings.Split(u.RawQuery, "&")
	for i, part := range parts {
		switch {
		case part == "":
		case strings.Contains(part, "="):
			parts[i] = part[:strings.Index(part, "=")] + "=***"
		default:
			parts[i] = part + "=***"
		}
	}
	u.RawQuery = strings.Join(parts, "&")
	return u.String()
}
