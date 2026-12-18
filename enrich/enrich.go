// Package enrich is the engine-side (non-AI) asset auto-completion layer described
// in the asset model and auto-association design doc §5: an async worker pool that
// resolves domains (dnsx) and probes web assets (HTTP, through the recording proxy)
// and writes the results back into the asset graph — creating IP/port nodes,
// resolves/exposes edges, and filling attrs.dns / attrs.http. DNS is ungated; HTTP
// probing is gated by RoE (§5.2).
package enrich

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/egress"
	"github.com/LCUstiEcho/suncrow/intercept"
	"github.com/LCUstiEcho/suncrow/sandbox"
	"github.com/LCUstiEcho/suncrow/scan/takeover"

	"github.com/miekg/dns"
	"github.com/projectdiscovery/dnsx/libs/dnsx"
	"github.com/projectdiscovery/retryabledns"
)

// dnsResolversEnv selects the resolvers DNS enrichment may query. DNS leaves the
// panel directly, not through the recording/egress proxy, so it is a separate
// egress boundary: an operator who proxies target traffic still exposes target
// names to whatever resolver this setting selects.
//
//	unset     use the deployment's own resolvers (/etc/resolv.conf)
//	off       disable DNS enrichment entirely (fail closed)
//	list      comma-separated IP, IP:port or host:port entries
//
// No public resolvers are hardcoded: a host without /etc/resolv.conf and without
// this setting keeps enrichment disabled.
const dnsResolversEnv = "SUNCROW_DNS_RESOLVERS"

const resolvConfPath = "/etc/resolv.conf"

type jobKind int

const (
	jobDNS       jobKind = iota // resolve a domain
	jobHTTP                     // probe a web asset (site)
	jobIdentity                 // ASN/RDAP attribution
	jobDiscovery                // certificate transparency / passive DNS
)

type job struct {
	kind jobKind
	id   int64           // asset id (domain for DNS, site for HTTP)
	arg  string          // host (DNS) or url (HTTP)
	ctx  context.Context // HTTP: carries the target scope the probe dials under
	// force bypasses the in-memory cooldown. The durable asset_completion row
	// already decides when an automatic retry is due; manual retries must not be
	// swallowed by a cooldown left over from an earlier run.
	force bool
}

// CompletionObserver receives lane state transitions. The server implements it
// with asset_completion; tests and other callers may leave it nil.
type CompletionObserver interface {
	CompletionStarted(kind string, assetID int64)
	CompletionFinished(kind string, assetID int64, outcome string, err error)
}

// Engine owns the resolver, the proxy-routed HTTP client, and the worker pool.
type Engine struct {
	as     *db.AssetStore
	resolv *dnsx.DNSX
	client *http.Client
	// intelClient is for external attribution lookups (RDAP), not target
	// probing: it must not inherit the recording proxy or a task's target scope.
	intelClient   *http.Client
	rdapBase      string
	rdapMu        sync.Mutex
	rdapNext      time.Time
	rdapCacheMu   sync.Mutex
	rdapCache     map[string]rdapCacheEntry
	ctBase        string
	crtBase       string
	otxBase       string
	pdnsBase      string
	dohBase       string
	discoveryMu   sync.Mutex
	discoveryNext time.Time
	// dnsAddrs is the same resolver list dnsx uses, kept in host:port form for
	// the record-type collector and ASN lookups.
	dnsAddrs []string

	// sandboxPolicy returns the task's egress policy while the panel runs in
	// SUNCROW_SANDBOX=required mode, nil otherwise. It is set once, before jobs.
	sandboxPolicy func(context.Context) *sandbox.EgressPolicy

	jobs     chan job
	cool     sync.Map // dedup/cooldown: "kind:id" -> time.Time (last run)
	observer CompletionObserver
	once     sync.Once
	closed   chan struct{}
}

const (
	cooldown    = 5 * time.Minute
	httpTimeout = 12 * time.Second
	queueSize   = 1024
)

// New builds the engine. proxy() returns the recording-proxy address to route HTTP
// probes through (so they land in the traffic store), evaluated per request so the
// runtime traffic-capture toggle takes effect live; "" = direct. Returns a usable
// engine even if the resolver fails to init (DNS becomes a no-op).
func New(as *db.AssetStore, proxy func() string, workers int) *Engine {
	if workers <= 0 {
		workers = 4
	}
	resolvers, disabled, err := resolveResolverList(os.Getenv(dnsResolversEnv), os.ReadFile)
	if disabled || err != nil {
		resolvers = nil
	}
	resolv := newResolverFromAddrs(resolvers, disabled, err)
	e := &Engine{
		as:          as,
		resolv:      resolv,
		client:      buildClient(proxy),
		intelClient: &http.Client{Timeout: 20 * time.Second},
		rdapBase:    "https://rdap.org",
		ctBase:      "https://api.certspotter.com/v1/issuances",
		crtBase:     "https://crt.sh/",
		otxBase:     "https://otx.alienvault.com/api/v1/indicators/domain",
		pdnsBase:    "https://api.hackertarget.com/hostsearch/",
		dohBase:     dohBaseFromEnv(),
		dnsAddrs:    resolvers,
		jobs:        make(chan job, queueSize),
		closed:      make(chan struct{}),
	}
	for i := 0; i < workers; i++ {
		go e.worker()
	}
	return e
}

func dohBaseFromEnv() string {
	if value := strings.TrimSpace(os.Getenv(resolverPlaceholderEnv)); value != "" {
		return value
	}
	return defaultDoHResolver
}

// newResolver builds the DNS client from an explicit resolver setting. An empty
// setting falls back to the deployment's /etc/resolv.conf; anything else that
// does not yield a usable resolver leaves DNS disabled and logs why, so
// enrichment never silently sends target names to a public resolver.
func newResolver(setting string, readFile func(string) ([]byte, error)) *dnsx.DNSX {
	resolvers, disabled, err := resolveResolverList(setting, readFile)
	return newResolverFromAddrs(resolvers, disabled, err)
}

func newResolverFromAddrs(resolvers []string, disabled bool, err error) *dnsx.DNSX {
	switch {
	case disabled:
		slog.Info("[enrich] DNS enrichment disabled by " + dnsResolversEnv)
		return nil
	case err != nil:
		slog.Warn("[enrich] DNS enrichment disabled: invalid "+dnsResolversEnv, "err", err)
		return nil
	case len(resolvers) == 0:
		slog.Warn("[enrich] DNS enrichment disabled: no resolver configured; set " + dnsResolversEnv + " or provide /etc/resolv.conf")
		return nil
	}
	resolv, err := dnsx.New(dnsx.Options{
		BaseResolvers: resolvers,
		MaxRetries:    3,
		QuestionTypes: []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeCNAME},
		Timeout:       4 * time.Second,
	})
	if err != nil {
		slog.Warn("[enrich] dnsx init failed, DNS resolution disabled", "err", err)
		return nil
	}
	slog.Info("[enrich] DNS enrichment resolvers", "resolvers", strings.Join(resolvers, ","))
	return resolv
}

// resolveResolverList parses the setting. disabled reports the explicit off
// switch; otherwise the returned list is what enrichment may query.
func resolveResolverList(setting string, readFile func(string) ([]byte, error)) (resolvers []string, disabled bool, err error) {
	raw := strings.TrimSpace(setting)
	switch strings.ToLower(raw) {
	case "off", "none", "disabled":
		return nil, true, nil
	case "":
		return systemResolvers(readFile), false, nil
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		r, err := normalizeResolver(part)
		if err != nil {
			return nil, false, err
		}
		if !containsString(resolvers, r) {
			resolvers = append(resolvers, r)
		}
	}
	return resolvers, false, nil
}

// systemResolvers reads the deployment's configured nameservers. A missing or
// unreadable file yields no resolvers, which disables enrichment.
func systemResolvers(readFile func(string) ([]byte, error)) []string {
	raw, err := readFile(resolvConfPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		r, err := normalizeResolver(fields[1])
		if err != nil || containsString(out, r) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// normalizeResolver accepts an IP, IP:port, host:port, or a dnsx-style
// udp:host:port entry and returns the udp:[[host]]:port form dnsx expects.
func normalizeResolver(entry string) (string, error) {
	s := strings.TrimSpace(entry)
	for _, prefix := range []string{"udp:", "tcp:"} {
		if strings.HasPrefix(s, prefix) {
			if prefix == "tcp:" {
				return "", fmt.Errorf("%q: only UDP resolvers are supported", entry)
			}
			s = strings.TrimPrefix(s, prefix)
		}
	}
	if s == "" {
		return "", fmt.Errorf("empty resolver")
	}
	if strings.Contains(s, "://") {
		return "", fmt.Errorf("%q: want host:port, not a URL", entry)
	}
	if ip, err := netip.ParseAddr(s); err == nil {
		return "udp:" + net.JoinHostPort(ip.String(), "53"), nil
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" || port == "" {
		return "", fmt.Errorf("%q: want an IP, IP:port or host:port", entry)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("%q: invalid port %q", entry, port)
	}
	return "udp:" + net.JoinHostPort(host, port), nil
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// buildClient returns an HTTP client that dials via the recording proxy (resolved
// per-request via proxy(), so the traffic-capture toggle applies live) and skips
// TLS verification (the proxy re-signs with its MITM CA; targets are often
// self-signed — this is a pentest probe). Every connection goes through
// intercept.PinnedDialer, under the target scope of the request's context: a
// probe without a scope is refused. When the scope's gate is on, the probe
// connects to the target itself, without the proxy, so that the dialer decides
// on the target and connects only to the addresses a pin covers. Every request
// goes through the egress governor current at that request (the noise profile;
// off by default), so a changed profile applies without rebuilding the client.
func buildClient(proxy func() string) *http.Client {
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: httpTimeout,
		DialContext:         intercept.PinnedDialer("enrich", true),
	}
	if proxy != nil {
		tr.Proxy = func(req *http.Request) (*url.URL, error) {
			if intercept.GateOn(req.Context()) {
				return nil, nil // direct: the dialer decides on the target
			}
			p := proxy()
			if p == "" {
				return nil, nil // direct
			}
			return url.Parse(p)
		}
	}
	return &http.Client{
		Transport: egress.Dynamic("enrich", tr),
		Timeout:   httpTimeout,
		// cap redirects; keep them within scope by re-checking at probe time
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// SetSandboxPolicy installs the source of the task egress policy applied to
// panel-side HTTP probes while SUNCROW_SANDBOX=required. It must return nil when
// the sandbox is off; the probe then keeps the recording-proxy path. Set it once
// at construction, before any job is enqueued.
func (e *Engine) SetSandboxPolicy(policy func(context.Context) *sandbox.EgressPolicy) {
	e.sandboxPolicy = policy
}

// sandboxClient probes through the task's sandbox egress policy: every connection
// is resolved, checked and pinned by the policy, with no proxy and no environment
// proxy, so a proxy cannot route around it. The pinned address then goes through
// the target gate's pinned dialer, as on the recording-proxy client: a probe
// without a target scope is refused, and a gated scope still needs a pin. This
// is the order the WebFetch and http tool sandbox dialers use. Redirects stay
// off, as on the recording-proxy client.
func sandboxClient(policy *sandbox.EgressPolicy) *http.Client {
	gate := intercept.PinnedDialer("enrich", true)
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: httpTimeout,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("sandbox enrich blocked invalid target %q: %w", addr, err)
			}
			port, err := strconv.Atoi(portStr)
			if err != nil || port <= 0 || port > 65535 {
				return nil, fmt.Errorf("sandbox enrich blocked invalid port %q", portStr)
			}
			ip, err := policy.ResolveAndCheck(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("sandbox enrich blocked: %w", err)
			}
			ctx = intercept.WithPreResolvedTarget(ctx, host, ip.String())
			return gate(ctx, network, net.JoinHostPort(ip.String(), portStr))
		},
	}
	return &http.Client{
		Transport:     egress.Dynamic("enrich", tr),
		Timeout:       httpTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// ResolveDomain enqueues a DNS resolution for a domain asset (ungated). host is the
// FQDN. It reports whether the job was accepted; a full queue or a job for the same
// asset inside the cooldown window is rejected.
func (e *Engine) ResolveDomain(id int64, host string) bool {
	return e.enqueue(job{kind: jobDNS, id: id, arg: host})
}

// ResolveDomainForce is ResolveDomain without the in-memory cooldown, for the
// automatic collector and the manual retry button. The DB completion state is
// the dedupe source for those callers.
func (e *Engine) ResolveDomainForce(id int64, host string) bool {
	return e.enqueue(job{kind: jobDNS, id: id, arg: host, force: true})
}

// ProbeSite enqueues an HTTP probe for a web-asset (site). rawURL is the site URL.
// ctx carries the target scope of the call that asks for the probe: the probe
// connects under that scope (see buildClient). It reports whether the job was
// accepted; a full queue or a repeat inside the cooldown window is rejected.
func (e *Engine) ProbeSite(ctx context.Context, id int64, rawURL string) bool {
	return e.enqueue(job{kind: jobHTTP, id: id, arg: rawURL, ctx: ctx})
}

// ProbeSiteForce is ProbeSite without the in-memory cooldown.
func (e *Engine) ProbeSiteForce(ctx context.Context, id int64, rawURL string) bool {
	return e.enqueue(job{kind: jobHTTP, id: id, arg: rawURL, ctx: ctx, force: true})
}

// ResolveIdentityForce enqueues ASN/RDAP attribution for an IP or domain. The
// DB completion row is the dedupe source for automatic collection.
func (e *Engine) ResolveIdentityForce(id int64, value string) bool {
	return e.enqueue(job{kind: jobIdentity, id: id, arg: value, force: true})
}

// DiscoverRootForce enqueues external asset discovery for a root domain.
// Certificate transparency and passive DNS only query third-party indexes.
func (e *Engine) DiscoverRootForce(id int64, root string) bool {
	return e.enqueue(job{kind: jobDiscovery, id: id, arg: root, force: true})
}

// SetObserver wires completion-state updates. Call before enqueuing jobs.
func (e *Engine) SetObserver(o CompletionObserver) {
	if e != nil {
		e.observer = o
	}
}

func (e *Engine) enqueue(j job) bool {
	if e == nil || id0(j.id) || j.arg == "" {
		return false
	}
	if !j.force && e.coolingDown(j) {
		slog.Info("[enrich] job is cooling down, dropping", "kind", j.kind, "id", j.id)
		return false
	}
	select {
	case e.jobs <- j:
		return true
	default: // queue full → drop (best-effort enrichment)
		slog.Warn("[enrich] enrich queue full, dropping job", "kind", j.kind, "id", j.id)
		return false
	}
}

func id0(id int64) bool { return id <= 0 }

// coolingDown reports whether this (kind,id) ran inside the cooldown window. The
// worker still records the timestamp on execution; this read-only check keeps the
// API response honest about whether a repeat click actually queued anything.
func (e *Engine) coolingDown(j job) bool {
	if e == nil {
		return false
	}
	key := string(rune(j.kind)) + ":" + itoa(j.id)
	v, ok := e.cool.Load(key)
	if !ok {
		return false
	}
	t, ok := v.(time.Time)
	return ok && time.Since(t) < cooldown
}

// Close stops the workers (idempotent).
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.once.Do(func() { close(e.closed) })
}

func (e *Engine) worker() {
	for {
		select {
		case <-e.closed:
			return
		case j := <-e.jobs:
			if j.force {
				e.cool.Store(string(rune(j.kind))+":"+itoa(j.id), time.Now())
			} else if e.onCooldown(j) {
				continue
			}
			kind := jobKindName(j.kind)
			if e.observer != nil {
				e.observer.CompletionStarted(kind, j.id)
			}
			var outcome string
			var err error
			switch j.kind {
			case jobDNS:
				outcome, err = e.doDNS(j.id, j.arg)
			case jobHTTP:
				outcome, err = e.doHTTP(j.ctx, j.id, j.arg)
			case jobIdentity:
				outcome, err = e.doIdentity(j.id, j.arg)
			case jobDiscovery:
				outcome, err = e.doDiscovery(j.id, j.arg)
			}
			if e.observer != nil {
				e.observer.CompletionFinished(kind, j.id, outcome, err)
			}
		}
	}
}

func jobKindName(k jobKind) string {
	switch k {
	case jobDNS:
		return db.CompletionKindDNS
	case jobIdentity:
		return db.CompletionKindIdentity
	case jobDiscovery:
		return db.CompletionKindDiscovery
	default:
		return db.CompletionKindHTTP
	}
}

// onCooldown returns true (skip) if this (kind,id) ran within the cooldown window.
func (e *Engine) onCooldown(j job) bool {
	key := string(rune(j.kind)) + ":" + itoa(j.id)
	if v, ok := e.cool.Load(key); ok {
		if t, ok := v.(time.Time); ok && time.Since(t) < cooldown {
			return true
		}
	}
	e.cool.Store(key, time.Now())
	return false
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// ---- DNS ----

func (e *Engine) doDNS(id int64, host string) (string, error) {
	if e.resolv == nil {
		return "disabled", nil
	}
	data, err := e.resolv.QueryMultiple(host)
	if err != nil {
		slog.Warn("[enrich] DNS resolve failed", "host", host, "err", err)
	}
	var ips []string
	var recordType string
	var recordValues []string
	if data != nil {
		ips = uniq(append(append([]string{}, data.A...), data.AAAA...))
		recordType, recordValues = primaryDNSRecord(data)
	}

	records, cnameTargets := e.collectDNSRecords(host)
	records, fakeRecords := filterFakeDNSRecords(records)
	ips, fakeIPs := filterFakeIPs(ips)
	if recordType == "A" || recordType == "AAAA" {
		recordValues, _ = filterFakeIPs(recordValues)
	}
	if len(ips) == 0 {
		for _, r := range records {
			if r.RecordType == "A" || r.RecordType == "AAAA" {
				ips = append(ips, r.Value)
			}
		}
	}
	if recordType == "" || (len(recordValues) == 0 && (recordType == "A" || recordType == "AAAA")) {
		recordType, recordValues = primaryRecordFromDetails(records)
	}
	if fakeRecords > 0 || fakeIPs > 0 {
		slog.Warn("[enrich] relay placeholder addresses filtered",
			"host", host, "records", fakeRecords, "addresses", fakeIPs)
		if dohIPs := e.resolveDoH(host); len(dohIPs) > 0 {
			ips = uniq(append(ips, dohIPs...))
			if recordType == "" || recordType == "A" || recordType == "AAAA" {
				recordType = "A"
				recordValues = dohIPs
			}
			for _, ip := range dohIPs {
				records = append(records, db.AssetDNSRecord{
					Name: host, RecordType: "A", Value: ip, Source: "doh",
				})
			}
			slog.Info("[enrich] recovered real addresses over DoH", "host", host, "count", len(dohIPs))
		}
	}
	if len(ips) == 0 && len(records) == 0 {
		slog.Info("[enrich] DNS resolve returned no records", "host", host)
		return "empty", nil
	}

	var sourceType string
	var taskID int64
	if e.as != nil {
		assets, err := e.as.GetByIDs([]int64{id})
		if err != nil {
			return "", err
		}
		if len(assets) > 0 {
			sourceType = assets[0].Type
			if len(assets[0].TaskIDs) > 0 {
				taskID = assets[0].TaskIDs[0]
			}
		}
	}
	var firstIP string
	if len(ips) > 0 {
		firstIP = ips[0]
	}

	// Upsert resolved IPs into the asset store.
	if e.as != nil {
		evidence := e.assessTakeover(host, records)
		var takeoverSnapshot any
		if !evidence.Empty() {
			takeoverSnapshot = evidence
		}
		if err := e.as.SetAssetTakeoverEvidence(id, takeoverSnapshot, evidence.Tags()); err != nil {
			slog.Warn("[enrich] storing takeover evidence failed", "host", host, "err", err)
		}
		if err := e.as.ReplaceAssetDNSRecords(id, "enrich", records); err != nil {
			slog.Warn("[enrich] storing DNS records failed", "host", host, "err", err)
		}
		for _, target := range cnameTargets {
			if err := e.as.UpsertAssetRelationship(db.AssetRelationship{
				FromAssetID: id,
				ToKey:       target,
				Relation:    "cname_to",
				Source:      "dns",
				Confidence:  "observed",
			}); err != nil {
				slog.Warn("[enrich] storing CNAME relationship failed", "host", host, "target", target, "err", err)
			}
		}
		for _, ip := range ips {
			if _, err := e.as.UpsertIP(db.UpsertIPReq{
				IP:           ip,
				BoundDomains: []string{host},
				TaskID:       taskID,
			}); err != nil {
				slog.Warn("[enrich] storing resolved IP failed", "host", host, "ip", ip, "err", err)
			}
		}
		switch sourceType {
		case "root_domain":
			// Write the records onto the root asset itself instead of creating a
			// same-name subdomain just to hold them.
			if err := e.as.SetAssetDNS(id, recordType, recordValues, firstIP); err != nil {
				return "", err
			}
		case "service", "endpoint":
			root, _ := db.RootDomain(host)
			if net.ParseIP(host) == nil && root != host {
				if _, err := e.as.UpsertSubdomain(db.UpsertSubdomainReq{
					Domain:      host,
					RecordType:  recordType,
					RecordValue: recordValues,
					TaskID:      taskID,
				}); err != nil {
					slog.Warn("[enrich] storing host records failed", "host", host, "err", err)
				}
			}
			if firstIP != "" {
				if err := e.as.SetAssetIP(id, firstIP); err != nil {
					slog.Warn("[enrich] storing service IP failed", "asset", id, "ip", firstIP, "err", err)
				}
			}
		default:
			if _, err := e.as.UpsertSubdomain(db.UpsertSubdomainReq{
				Domain:      host,
				RecordType:  recordType,
				RecordValue: recordValues,
				TaskID:      taskID,
			}); err != nil {
				return "", err
			}
		}
	}
	return "done", nil
}

func (e *Engine) assessTakeover(host string, records []db.AssetDNSRecord) takeover.Evidence {
	links := make([]takeover.Link, 0, len(records))
	for _, record := range records {
		if record.RecordType == "CNAME" {
			links = append(links, takeover.Link{From: record.Name, To: record.Value})
		}
	}
	chain := takeover.BuildChain(host, links)
	if len(chain) == 0 {
		return takeover.Evidence{}
	}
	status := ""
	target := chain[len(chain)-1]
	if takeover.ProviderForHost(target) != "" {
		status = e.cnameTargetStatus(target)
	}
	return takeover.Assess(chain, status)
}

// cnameTargetStatus checks only address records. A known provider target with
// NXDOMAIN or NODATA is a takeover candidate, not a confirmed claim.
func (e *Engine) cnameTargetStatus(target string) string {
	checked := false
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		msg, err := e.queryDNS(target, qtype)
		if err != nil || msg == nil {
			continue
		}
		checked = true
		if msg.Rcode == dns.RcodeNameError {
			return "nxdomain"
		}
		for _, answer := range msg.Answer {
			switch answer.(type) {
			case *dns.A, *dns.AAAA, *dns.CNAME:
				return "resolved"
			}
		}
	}
	if checked {
		return "nodata"
	}
	return ""
}

// primaryDNSRecord picks the record type the asset row can display. A host with
// both A and AAAA keeps A; the full address set still lands in the IP assets.
func primaryDNSRecord(data *retryabledns.DNSData) (string, []string) {
	switch {
	case len(data.A) > 0:
		return "A", data.A
	case len(data.AAAA) > 0:
		return "AAAA", data.AAAA
	case len(data.CNAME) > 0:
		return "CNAME", data.CNAME
	default:
		return "", nil
	}
}

// primaryRecordFromDetails mirrors primaryDNSRecord for the structured
// collector, which may have records even when dnsx returned nothing usable.
func primaryRecordFromDetails(records []db.AssetDNSRecord) (string, []string) {
	for _, want := range []string{"A", "AAAA", "CNAME"} {
		var values []string
		for _, r := range records {
			if r.RecordType == want {
				values = append(values, r.Value)
			}
		}
		if len(values) > 0 {
			return want, values
		}
	}
	return "", nil
}

var dnsCollectionTypes = []uint16{
	dns.TypeA, dns.TypeAAAA, dns.TypeCNAME, dns.TypeNS, dns.TypeMX,
	dns.TypeTXT, dns.TypeSOA, dns.TypeSRV, dns.TypeCAA,
}

// collectDNSRecords queries the complete record set used by the asset model.
// dnsx's QueryMultiple only asks for A/AAAA/CNAME; the additional types are what
// make the Agent's picture of a domain complete.
func (e *Engine) collectDNSRecords(host string) ([]db.AssetDNSRecord, []string) {
	if e == nil || len(e.dnsAddrs) == 0 {
		return nil, nil
	}
	seen := map[string]struct{}{}
	out := make([]db.AssetDNSRecord, 0, 16)
	cnames := make([]string, 0, 2)
	for _, qtype := range dnsCollectionTypes {
		msg, err := e.queryDNS(host, qtype)
		if err != nil || msg == nil {
			continue
		}
		for _, rr := range msg.Answer {
			recordType, value := dnsRecordValue(rr)
			if recordType == "" || value == "" {
				continue
			}
			name := strings.TrimSuffix(strings.ToLower(rr.Header().Name), ".")
			key := recordType + "\x00" + name + "\x00" + value
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			ttl := int(rr.Header().Ttl)
			out = append(out, db.AssetDNSRecord{
				Name:       name,
				RecordType: recordType,
				Value:      value,
				TTL:        &ttl,
				Source:     "enrich",
			})
			if recordType == "CNAME" {
				cnames = append(cnames, value)
			}
		}
	}
	return out, uniq(cnames)
}

func (e *Engine) queryDNS(name string, qtype uint16) (*dns.Msg, error) {
	if e == nil || len(e.dnsAddrs) == 0 {
		return nil, nil
	}
	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(name), qtype)
	msg.RecursionDesired = true
	var lastErr error
	for _, addr := range e.dnsAddrs {
		server := strings.TrimPrefix(addr, "udp:")
		client := &dns.Client{Net: "udp", Timeout: 4 * time.Second}
		resp, _, err := client.Exchange(msg, server)
		if err == nil && resp != nil {
			if resp.Truncated {
				tcp := &dns.Client{Net: "tcp", Timeout: 4 * time.Second}
				if full, _, tcpErr := tcp.Exchange(msg, server); tcpErr == nil && full != nil {
					return full, nil
				}
			}
			return resp, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func dnsRecordValue(rr dns.RR) (string, string) {
	recordType := dns.TypeToString[rr.Header().Rrtype]
	switch v := rr.(type) {
	case *dns.A:
		return recordType, v.A.String()
	case *dns.AAAA:
		return recordType, v.AAAA.String()
	case *dns.CNAME:
		return recordType, strings.TrimSuffix(v.Target, ".")
	case *dns.NS:
		return recordType, strings.TrimSuffix(v.Ns, ".")
	case *dns.MX:
		return recordType, fmt.Sprintf("%d %s", v.Preference, strings.TrimSuffix(v.Mx, "."))
	case *dns.TXT:
		return recordType, strings.Join(v.Txt, "")
	case *dns.SOA:
		return recordType, fmt.Sprintf("%s %s %d %d %d %d %d",
			strings.TrimSuffix(v.Ns, "."), strings.TrimSuffix(v.Mbox, "."),
			v.Serial, v.Refresh, v.Retry, v.Expire, v.Minttl)
	case *dns.SRV:
		return recordType, fmt.Sprintf("%d %d %d %s",
			v.Priority, v.Weight, v.Port, strings.TrimSuffix(v.Target, "."))
	case *dns.CAA:
		return recordType, fmt.Sprintf("%d %s %s", v.Flag, v.Tag, v.Value)
	default:
		return "", ""
	}
}

// ---- HTTP probe ----

var reTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func (e *Engine) doHTTP(ctx context.Context, id int64, rawURL string) (string, error) {
	host := hostOf(rawURL)
	if host == "" {
		return "", fmt.Errorf("invalid URL %q", rawURL)
	}
	client := e.client
	if e.sandboxPolicy != nil {
		if policy := e.sandboxPolicy(ctx); policy != nil {
			if err := policy.CheckURL(ctx, rawURL); err != nil {
				slog.Warn("[enrich] HTTP probe blocked by sandbox egress policy", "url", rawURL, "err", err)
				return "", err
			}
			client = sandboxClient(policy)
		}
	}
	result, err := e.probeHTTPChain(ctx, client, rawURL)
	if err != nil {
		slog.Warn("[enrich] HTTP probe failed", "url", rawURL, "err", err)
		return "", err
	}
	resp := result.resp
	body := result.body
	statusCode := resp.StatusCode
	bodyLen := int64(len(body))
	title := extractTitle(body)
	faviconHash, faviconURL := e.fetchFavicon(ctx, client, result.finalURL, body)
	if e.as != nil {
		assetID := id
		if id > 0 {
			if err := e.as.SetAssetHTTP(id, &statusCode, &bodyLen, title); err != nil {
				slog.Warn("[enrich] storing HTTP probe result failed", "asset", id, "url", rawURL, "err", err)
				return "", err
			}
			if err := e.as.SetAssetFavicon(id, faviconHash, faviconURL); err != nil {
				slog.Warn("[enrich] storing favicon failed", "asset", id, "url", rawURL, "err", err)
			}
		} else {
			createdID, err := e.as.UpsertHTTPService(db.UpsertHTTPServiceReq{
				URL:           result.finalURL,
				StatusCode:    &statusCode,
				ContentLength: &bodyLen,
				PageTitle:     title,
				FaviconMMH3:   faviconHash,
				FaviconURL:    faviconURL,
			})
			if err != nil {
				slog.Warn("[enrich] storing HTTP probe result failed", "url", rawURL, "err", err)
				return "", err
			}
			assetID = createdID
		}
		if assetID > 0 {
			e.storeHTTPDetails(assetID, result, body, title)
		}
	}
	return "done", nil
}

type httpProbeResult struct {
	resp         *http.Response
	body         []byte
	requestedURL string
	finalURL     string
	redirects    []db.AssetRedirect
	remoteIP     string
	direct       bool
}

func (e *Engine) probeHTTPChain(ctx context.Context, client *http.Client, rawURL string) (*httpProbeResult, error) {
	current := rawURL
	requestedURL := rawURL
	redirects := make([]db.AssetRedirect, 0, 2)
	remoteIP := ""
	direct := false
	for hop := 0; hop < 6; hop++ {
		req, err := http.NewRequestWithContext(ctx, "GET", current, nil)
		if err != nil {
			return nil, err
		}
		if ctx != nil {
			direct = intercept.GateOn(ctx)
		}
		intercept.ApplyAssessmentUserAgent(req)
		trace := &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) {
				if info.Conn == nil || !direct {
					return
				}
				if host, _, splitErr := net.SplitHostPort(info.Conn.RemoteAddr().String()); splitErr == nil {
					remoteIP = host
				}
			},
		}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		location := resp.Header.Get("Location")
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && location != "" && hop < 5 {
			next := resolveRedirect(current, location)
			redirects = append(redirects, db.AssetRedirect{
				From:       current,
				To:         next,
				StatusCode: resp.StatusCode,
				Location:   location,
			})
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if next == "" {
				return nil, fmt.Errorf("invalid redirect target %q", location)
			}
			current = next
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			slog.Warn("[enrich] reading HTTP probe body failed", "url", current, "err", readErr)
		}
		return &httpProbeResult{
			resp: resp, body: body, requestedURL: requestedURL, finalURL: current,
			redirects: redirects, remoteIP: remoteIP, direct: direct,
		}, nil
	}
	return nil, fmt.Errorf("redirect chain exceeded 5 hops")
}

func resolveRedirect(baseURL, location string) string {
	base, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(location)
	if err != nil {
		return ""
	}
	return base.ResolveReference(ref).String()
}

func (e *Engine) storeHTTPDetails(assetID int64, result *httpProbeResult, body []byte, title string) {
	if e.as == nil || assetID <= 0 || result == nil || result.resp == nil {
		return
	}
	status := result.resp.StatusCode
	detail := db.AssetHTTPDetail{
		AssetID:         assetID,
		URL:             result.requestedURL,
		FinalURL:        result.finalURL,
		StatusCode:      &status,
		ContentType:     result.resp.Header.Get("Content-Type"),
		Server:          result.resp.Header.Get("Server"),
		Headers:         flattenHeaders(result.resp.Header),
		RedirectChain:   result.redirects,
		SecurityHeaders: securityHeaders(result.resp.Header),
		TLS:             map[string]any{},
		BodySHA256:      fmt.Sprintf("%x", sha256.Sum256(body)),
		Source:          "enrich",
	}
	if result.direct {
		detail.TLS = tlsDetails(result.resp.TLS)
	}
	if err := e.as.UpsertAssetHTTPDetail(detail); err != nil {
		slog.Warn("[enrich] storing HTTP detail failed", "asset", assetID, "err", err)
	}
	if result.direct {
		for _, cert := range certificatesFromTLS(result.resp.TLS) {
			cert.AssetID = assetID
			if err := e.as.UpsertAssetCertificate(cert); err != nil {
				slog.Warn("[enrich] storing certificate failed", "asset", assetID, "err", err)
			}
		}
	}
	for _, redirect := range result.redirects {
		if redirect.To == "" {
			continue
		}
		if err := e.as.UpsertAssetRelationship(db.AssetRelationship{
			FromAssetID: assetID,
			ToKey:       redirect.To,
			Relation:    "redirects_to",
			Source:      "http",
			Confidence:  "observed",
		}); err != nil {
			slog.Warn("[enrich] storing redirect relationship failed", "asset", assetID, "err", err)
		}
	}
	if result.remoteIP != "" {
		if ip := net.ParseIP(result.remoteIP); ip != nil {
			identities := e.collectASN(ip)
			if len(identities) > 0 {
				if err := e.as.ReplaceAssetIdentitySet(assetID, identities); err != nil {
					slog.Warn("[enrich] storing ASN failed", "asset", assetID, "err", err)
				}
			}
		}
	}
}

func flattenHeaders(headers http.Header) map[string]string {
	out := make(map[string]string, len(headers))
	for key, values := range headers {
		if len(values) == 0 {
			continue
		}
		out[strings.ToLower(key)] = strings.Join(values, ", ")
	}
	return out
}

func securityHeaders(headers http.Header) map[string]string {
	names := []string{
		"content-security-policy", "strict-transport-security", "x-frame-options",
		"x-content-type-options", "referrer-policy", "permissions-policy",
		"cross-origin-opener-policy", "cross-origin-embedder-policy",
		"cross-origin-resource-policy",
	}
	out := make(map[string]string)
	for _, name := range names {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			out[name] = value
		}
	}
	return out
}

func tlsDetails(state *tls.ConnectionState) map[string]any {
	if state == nil {
		return map[string]any{}
	}
	certs := make([]map[string]any, 0, len(state.PeerCertificates))
	for _, cert := range state.PeerCertificates {
		certs = append(certs, certificateSummary(cert))
	}
	return map[string]any{
		"version":             tlsVersionName(state.Version),
		"cipher_suite":        tls.CipherSuiteName(state.CipherSuite),
		"server_name":         state.ServerName,
		"negotiated_protocol": state.NegotiatedProtocol,
		"certificates":        certs,
	}
}

func certificatesFromTLS(state *tls.ConnectionState) []db.AssetCertificate {
	if state == nil || len(state.PeerCertificates) == 0 {
		return nil
	}
	chain := make([]any, 0, len(state.PeerCertificates))
	for _, cert := range state.PeerCertificates {
		chain = append(chain, certificateSummary(cert))
	}
	out := make([]db.AssetCertificate, 0, len(state.PeerCertificates))
	for _, cert := range state.PeerCertificates {
		out = append(out, db.AssetCertificate{
			FingerprintSHA256: fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
			Subject:           cert.Subject.String(),
			Issuer:            cert.Issuer.String(),
			Serial:            cert.SerialNumber.String(),
			SANs:              certificateSANs(cert),
			NotBefore:         cert.NotBefore,
			NotAfter:          cert.NotAfter,
			Chain:             chain,
			Source:            "enrich",
		})
	}
	return out
}

func certificateSummary(cert *x509.Certificate) map[string]any {
	if cert == nil {
		return map[string]any{}
	}
	return map[string]any{
		"fingerprint_sha256": fmt.Sprintf("%x", sha256.Sum256(cert.Raw)),
		"subject":            cert.Subject.String(),
		"issuer":             cert.Issuer.String(),
		"serial":             cert.SerialNumber.String(),
		"sans":               certificateSANs(cert),
		"not_before":         cert.NotBefore.UTC().Format(time.RFC3339),
		"not_after":          cert.NotAfter.UTC().Format(time.RFC3339),
	}
}

func certificateSANs(cert *x509.Certificate) []string {
	if cert == nil {
		return nil
	}
	out := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))
	out = append(out, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		out = append(out, ip.String())
	}
	return uniq(out)
}

func tlsVersionName(version uint16) string {
	switch version {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return fmt.Sprintf("0x%04x", version)
	}
}

// ---- ASN identity ----

func (e *Engine) doIdentity(id int64, value string) (string, error) {
	if e == nil || e.as == nil || id <= 0 {
		return "disabled", nil
	}
	value = strings.TrimSpace(value)
	if ip := net.ParseIP(value); ip != nil {
		identities := e.collectASN(ip)
		if len(identities) == 0 {
			return "empty", nil
		}
		if err := e.as.ReplaceAssetIdentitySet(id, identities); err != nil {
			return "", err
		}
		return "done", nil
	}
	domain := strings.ToLower(strings.TrimSuffix(value, "."))
	if domain == "" {
		return "skipped", nil
	}
	// Registration facts belong to the registrable domain. A subdomain lookup
	// would 404 on every registry, so normalise here as well as in the caller.
	if root, _ := db.RootDomain(domain); root != "" {
		domain = root
	}
	identities, err := e.collectRDAP(domain)
	if err != nil {
		return "", err
	}
	if len(identities) == 0 {
		return "empty", nil
	}
	if err := e.as.ReplaceAssetIdentitySet(id, identities); err != nil {
		return "", err
	}
	return "done", nil
}

// collectASN uses Team Cymru's DNS interface: no API key, no HTTP call and no
// target traffic. origin.asn.cymru.com answers ASN/prefix/country/registry;
// AS<asn>.asn.cymru.com answers the organization name.
func (e *Engine) collectASN(ip net.IP) []db.AssetIdentity {
	if e == nil || len(e.dnsAddrs) == 0 || ip == nil {
		return nil
	}
	origin := asnOriginName(ip)
	if origin == "" {
		return nil
	}
	msg, err := e.queryDNS(origin, dns.TypeTXT)
	if err != nil || msg == nil {
		return nil
	}
	fields := firstCymruFields(txtValues(msg))
	if len(fields) < 2 {
		return nil
	}
	asn := strings.Fields(fields[0])
	if len(asn) == 0 {
		return nil
	}
	asnValue := asn[0]
	data := map[string]any{
		"asn":       asnValue,
		"prefix":    fields[1],
		"country":   fieldAt(fields, 2),
		"registry":  fieldAt(fields, 3),
		"allocated": fieldAt(fields, 4),
		"source":    "team-cymru",
	}
	if orgMsg, orgErr := e.queryDNS("AS"+asnValue+".asn.cymru.com", dns.TypeTXT); orgErr == nil && orgMsg != nil {
		if orgFields := firstCymruFields(txtValues(orgMsg)); len(orgFields) >= 5 {
			data["org"] = strings.Join(orgFields[4:], " | ")
		}
	}
	out := []db.AssetIdentity{{
		Kind:   "asn",
		Key:    "origin",
		Value:  asnValue,
		Data:   data,
		Source: "team-cymru",
	}}
	if org, ok := data["org"].(string); ok && strings.TrimSpace(org) != "" {
		out = append(out, db.AssetIdentity{
			Kind:   "organization",
			Key:    "asn:" + asnValue,
			Value:  org,
			Data:   map[string]any{"asn": asnValue, "source": "team-cymru"},
			Source: "team-cymru",
		})
	}
	return out
}

func asnOriginName(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.origin.asn.cymru.com", v4[3], v4[2], v4[1], v4[0])
	}
	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return ""
	}
	rev = strings.TrimSuffix(rev, ".")
	rev = strings.TrimSuffix(rev, ".ip6.arpa")
	return rev + ".origin6.asn.cymru.com"
}

func txtValues(msg *dns.Msg) []string {
	if msg == nil {
		return nil
	}
	out := make([]string, 0, len(msg.Answer))
	for _, rr := range msg.Answer {
		if txt, ok := rr.(*dns.TXT); ok {
			out = append(out, strings.Join(txt.Txt, ""))
		}
	}
	return out
}

func firstCymruFields(values []string) []string {
	for _, value := range values {
		fields := strings.Split(value, "|")
		for i := range fields {
			fields[i] = strings.Trim(strings.TrimSpace(fields[i]), `"`)
		}
		if len(fields) >= 2 && fields[0] != "" {
			return fields
		}
	}
	return nil
}

func fieldAt(fields []string, index int) string {
	if index < 0 || index >= len(fields) {
		return ""
	}
	return fields[index]
}

func extractTitle(body []byte) string {
	m := reTitle.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(string(m[1])))
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func uniq(in []string) []string {
	seen := map[string]struct{}{}
	out := in[:0]
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
