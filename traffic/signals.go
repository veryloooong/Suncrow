package traffic

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	signalDefaultLimit    = 30
	signalMaxLimit        = 100
	signalScanLimit       = 1000
	signalMaxBodyParse    = 128 << 10
	signalMinReflectedLen = 8
	signalMaxParamValue   = 256
	signalCacheMaxEntries = 64
)

// PassiveSignal is one deterministic lead extracted from already-recorded
// traffic. It is not a finding and never carries raw credentials or cookies.
type PassiveSignal struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"`
	Severity    string `json:"severity"` // high | medium | low
	Host        string `json:"host"`
	Method      string `json:"method"`
	Template    string `json:"template"`
	Param       string `json:"param,omitempty"`
	Context     string `json:"context,omitempty"`
	Detail      string `json:"detail"`
	Count       int    `json:"count"`
	SampleID    string `json:"sample_id"`
	Limitations string `json:"limitations,omitempty"`
}

// SignalReport is a bounded, read-only summary of passive signals for a host.
type SignalReport struct {
	Host            string          `json:"host"`
	TaskID          int64           `json:"task_id,omitempty"`
	Scanned         int             `json:"scanned"`
	ScanTruncated   bool            `json:"scan_truncated,omitempty"`
	SignalCount     int             `json:"signal_count"`
	SignalTruncated bool            `json:"signal_truncated,omitempty"`
	Signals         []PassiveSignal `json:"signals"`
}

// SignalOptions scopes one passive signal scan. TaskID, when positive, limits
// the scan to exchanges attributed to that task.
type SignalOptions struct {
	TaskID            int64
	Host              string
	IncludeSubdomains bool
	SinceTS           int64
	UntilTS           int64
	Limit             int
	MaxScan           int
	BodyLimit         int
}

type signalCacheEntry struct {
	maxRowID      int64
	rowCount      int64
	scanned       int
	scanTruncated bool
	signals       []PassiveSignal
}

type signalAcc struct {
	sig PassiveSignal
}

// Signals runs the high-confidence passive detectors over recorded traffic for
// one exact host.
func (t *Traffic) Signals(ctx context.Context, host string, limit int) (SignalReport, error) {
	return t.SignalsWithOptions(ctx, SignalOptions{Host: host, Limit: limit})
}

// SignalsWithOptions runs the deterministic signal detectors over at most
// SignalOptions.MaxScan (capped) recorded exchanges for one host. It never
// sends a network request. Results are cached per scope until the matching
// exchange count/max-rowid changes.
func (t *Traffic) SignalsWithOptions(ctx context.Context, opts SignalOptions) (SignalReport, error) {
	if strings.TrimSpace(opts.Host) == "" {
		return SignalReport{}, errors.New("host is required: pass a bare host, host:port, or URL")
	}
	if t == nil || t.db == nil {
		return SignalReport{}, errors.New("traffic store is not initialized")
	}
	hostName, port, err := normalizeSearchHost(opts.Host)
	if err != nil {
		return SignalReport{}, err
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = signalDefaultLimit
	}
	if limit > signalMaxLimit {
		limit = signalMaxLimit
	}
	includeSub := opts.IncludeSubdomains && net.ParseIP(hostName) == nil && port == ""
	displayHost := hostName
	if port != "" {
		displayHost = net.JoinHostPort(hostName, port)
	}
	cacheKey := fmt.Sprintf("%d|%s|%t|%d|%d|%d", opts.TaskID, displayHost, includeSub, opts.SinceTS, opts.UntilTS, opts.MaxScan)

	var maxRowID, rowCount int64
	if err := t.signalCacheState(ctx, opts, hostName, port, includeSub, &maxRowID, &rowCount); err == nil {
		t.sigCacheMu.Lock()
		cached, ok := t.sigCache[cacheKey]
		t.sigCacheMu.Unlock()
		if ok && cached.maxRowID == maxRowID && cached.rowCount == rowCount {
			return sliceSignalReport(displayHost, opts.TaskID, cached.scanned, cached.scanTruncated, cached.signals, limit), nil
		}
	}

	scanLimit := opts.MaxScan
	if scanLimit <= 0 {
		scanLimit = signalScanLimit
	}
	if scanLimit > analysisMaxScan {
		scanLimit = analysisMaxScan
	}
	bodyLimit := opts.BodyLimit
	if bodyLimit <= 0 {
		bodyLimit = signalMaxBodyParse
	}
	if bodyLimit > analysisMaxBodyLimit {
		bodyLimit = analysisMaxBodyLimit
	}

	queryHost := hostName
	if port != "" {
		// The exchange host column stores URL.Hostname() without a port. When a
		// port was requested, leave host empty and filter by the URL authority
		// in the callback so a busy host cannot dominate the scan budget.
		queryHost = ""
	}
	byKey := map[string]*signalAcc{}
	record := func(sig PassiveSignal) {
		sig.Host = displayHost
		sig.Template = cleanAnalysisText(sig.Template, 160)
		sig.Detail = cleanAnalysisText(sig.Detail, 240)
		sig.Limitations = cleanAnalysisText(sig.Limitations, 180)
		sig.Key = sig.Kind + "|" + sig.Host + "|" + sig.Method + "|" + sig.Template + "|" + sig.Param + "|" + sig.Context
		if acc := byKey[sig.Key]; acc != nil {
			acc.sig.Count++
			if severityRank(sig.Severity) < severityRank(acc.sig.Severity) {
				acc.sig.Severity = sig.Severity
				acc.sig.Detail = sig.Detail
				acc.sig.SampleID = sig.SampleID
			}
			return
		}
		sig.Count = 1
		byKey[sig.Key] = &signalAcc{sig: sig}
	}

	refusals := map[string]bool{}
	successes := map[string]bool{}
	type weakJWTCandidate struct {
		sig   PassiveSignal
		route string
	}
	var jwtCandidates []weakJWTCandidate

	scanned, scanTruncated, err := t.scanCaptured(ctx, CaptureQuery{
		TaskID:            opts.TaskID,
		Host:              queryHost,
		IncludeSubdomains: includeSub,
		SinceTS:           opts.SinceTS,
		UntilTS:           opts.UntilTS,
		Max:               scanLimit,
		BodyLimit:         bodyLimit,
	}, func(c capturedExchange) bool {
		if strings.TrimSpace(c.URL) != "" {
			if u, perr := url.Parse(c.URL); perr == nil {
				if port != "" && u.Port() != port {
					return true
				}
				if !includeSub && port == "" && strings.ToLower(u.Hostname()) != hostName {
					return true
				}
			}
		}
		if c.Host == "" {
			c.Host = hostName
		}
		method := strings.ToUpper(strings.TrimSpace(c.Method))
		if method == "" {
			method = "GET"
		}
		tmpl := cleanAnalysisText(c.Template, 160)
		if tmpl == "" {
			tmpl = "/"
		}
		route := routeTemplate(method, tmpl)
		if registeredRouteRefusal(c.Status) {
			refusals[route] = true
		}
		if routeSuccess(c.Status) {
			successes[route] = true
		}
		_, reqH := parseStoredHead(c.ReqHead)
		_, respH := parseStoredHead(c.RespHead)
		respText := string(c.RespBody)

		// CORS: a foreign Origin is reflected verbatim, or credentials are
		// combined with a wildcard/null allowance.
		origin := headerFirst(reqH, "origin")
		acao := headerFirst(respH, "access-control-allow-origin")
		acac := strings.EqualFold(headerFirst(respH, "access-control-allow-credentials"), "true")
		if origin != "" && acao != "" {
			switch {
			case acao == "*" && acac:
				record(PassiveSignal{Kind: "cors_misconfig", Severity: "medium", Method: method, Template: tmpl, Param: "Access-Control-Allow-Origin", Context: "wildcard_with_credentials", Detail: "wildcard Access-Control-Allow-Origin combined with credentials", SampleID: c.ID})
			case acao == "null":
				sev := "medium"
				if acac {
					sev = "high"
				}
				record(PassiveSignal{Kind: "cors_misconfig", Severity: sev, Method: method, Template: tmpl, Param: "Access-Control-Allow-Origin", Context: "null_origin", Detail: "Access-Control-Allow-Origin: null observed", SampleID: c.ID})
			case strings.EqualFold(acao, origin) && !originMatchesTarget(origin, c.URL):
				sev := "medium"
				if acac {
					sev = "high"
				}
				record(PassiveSignal{Kind: "cors_misconfig", Severity: sev, Method: method, Template: tmpl, Param: "Access-Control-Allow-Origin", Context: "reflected_cross_origin", Detail: "foreign Origin reflected in Access-Control-Allow-Origin", SampleID: c.ID})
			}
		}

		// JWT alg=none / remote-key headers in response tokens are unambiguous
		// misconfiguration. Request tokens are only raised when the same route
		// also demonstrates that it refuses credentials.
		for _, rawCookie := range parseSetCookies(respH) {
			first, _, _ := strings.Cut(rawCookie, ";")
			name, token, ok := strings.Cut(strings.TrimSpace(first), "=")
			if !ok {
				continue
			}
			if hdr, _, ok := parseJWT(token); ok {
				emitJWTHeaders(hdr, "Set-Cookie", strings.TrimSpace(name), func(context string, detail string) {
					record(PassiveSignal{Kind: "weak_jwt", Severity: "high", Method: method, Template: tmpl, Param: "Set-Cookie:" + strings.TrimSpace(name), Context: context, Detail: detail, SampleID: c.ID})
				})
			}
		}
		if routeSuccess(c.Status) {
			for _, raw := range reqH["authorization"] {
				raw = strings.TrimSpace(raw)
				if len(raw) <= 7 || !strings.EqualFold(raw[:7], "bearer ") {
					continue
				}
				if hdr, _, ok := parseJWT(raw[7:]); ok {
					emitJWTHeaders(hdr, "Authorization", "Authorization", func(context, detail string) {
						jwtCandidates = append(jwtCandidates, weakJWTCandidate{sig: PassiveSignal{
							Kind: "weak_jwt", Severity: "low", Method: method, Template: tmpl,
							Param: "Authorization", Context: context, Detail: detail + "; route acceptance not yet demonstrated",
							SampleID: c.ID, Limitations: "accepted-looking 2xx alone does not prove the token was validated",
						}, route: route})
					})
				}
			}
		}

		// Session cookie hygiene.
		for _, raw := range parseSetCookies(respH) {
			first, _, _ := strings.Cut(raw, ";")
			name, _, ok := strings.Cut(strings.TrimSpace(first), "=")
			if !ok || !isSessionCookieName(name) {
				continue
			}
			lower := strings.ToLower(raw)
			missing := make([]string, 0, 3)
			if !strings.Contains(lower, "httponly") {
				missing = append(missing, "HttpOnly")
			}
			if strings.Contains(strings.ToLower(c.URL), "https://") && !strings.Contains(lower, "secure") {
				missing = append(missing, "Secure")
			}
			if !strings.Contains(lower, "samesite") {
				missing = append(missing, "SameSite")
			}
			if len(missing) == 0 {
				continue
			}
			sev := "low"
			if slices.Contains(missing, "HttpOnly") || slices.Contains(missing, "Secure") {
				sev = "medium"
			}
			record(PassiveSignal{Kind: "cookie_flags", Severity: sev, Method: method, Template: tmpl, Param: cleanAnalysisText(name, 64), Context: "missing_" + strings.ToLower(strings.Join(missing, "_")), Detail: "session cookie missing " + strings.Join(missing, ", "), SampleID: c.ID})
		}

		if analysisIsTextual(c.ContentType) && routeSuccess(c.Status) && len(respText) > 0 {
			ct := analysisContentType(c.ContentType)
			targetPath := ""
			if u, uerr := url.Parse(c.URL); uerr == nil {
				targetPath = strings.ToLower(u.Path)
			}
			if (strings.Contains(ct, "javascript") || strings.HasSuffix(targetPath, ".js")) && strings.Contains(respText, "sourceMappingURL=") {
				record(PassiveSignal{Kind: "sourcemap_exposed", Severity: "medium", Method: method, Template: tmpl, Context: "js_source_mapping_url", Detail: "JavaScript response references sourceMappingURL", SampleID: c.ID})
			}
			if (strings.Contains(ct, "json") || strings.HasPrefix(strings.TrimSpace(respText), "{")) &&
				strings.Contains(respText, `"mappings"`) && strings.Contains(respText, `"sources"`) {
				record(PassiveSignal{Kind: "sourcemap_exposed", Severity: "medium", Method: method, Template: tmpl, Context: "sourcemap_json", Detail: "response looks like a source map with mappings and sources", SampleID: c.ID})
			}

			// High-confidence provider secret shapes only; a token reflected
			// from the request side is not a leak.
			reqText := c.ReqHead + string(c.ReqBody)
			for _, pat := range responseSecretPatterns {
				m := pat.re.FindString(respText)
				if m == "" || strings.Contains(reqText, m) {
					continue
				}
				record(PassiveSignal{Kind: "secret_leak", Severity: "high", Method: method, Template: tmpl, Context: pat.name, Detail: "target response exposed a credential-shaped value (" + pat.name + ")", SampleID: c.ID})
			}

			if c.Status >= 400 && exposesStackTrace(respText) {
				record(PassiveSignal{Kind: "error_disclosure", Severity: "medium", Method: method, Template: tmpl, Context: "stack_or_backend_error", Detail: "error response contains framework/database stack or exception detail", SampleID: c.ID})
			}
		}

		if routeSuccess(c.Status) && analysisIsTextual(c.ContentType) && len(c.RespBody) > 0 {
			ct := analysisContentType(c.ContentType)
			if strings.Contains(ct, "html") || strings.Contains(ct, "javascript") || strings.Contains(ct, "json") {
				for name, vals := range queryValues(c.URL) {
					if isSecretParamName(name) {
						continue
					}
					for _, value := range vals {
						v := strings.TrimSpace(value)
						if len(v) < signalMinReflectedLen || len(v) > signalMaxParamValue || !strings.Contains(respText, v) {
							continue
						}
						sev := "low"
						ctx := "response_reflection"
						if strings.ContainsAny(v, `<>"'`) {
							sev = "high"
							ctx = "unescaped_markup_reflection"
						} else if strings.Contains(ct, "html") {
							sev = "medium"
							ctx = "html_param_reflection"
						}
						record(PassiveSignal{Kind: "reflected_param", Severity: sev, Method: method, Template: tmpl, Param: cleanAnalysisText(name, 64), Context: ctx, Detail: "query parameter value reflected verbatim in response", SampleID: c.ID})
					}
				}
			}
		}
		return true
	})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return SignalReport{}, err
	}
	for _, cand := range jwtCandidates {
		if refusals[cand.route] && successes[cand.route] {
			cand.sig.Severity = "medium"
			cand.sig.Detail = strings.TrimSuffix(cand.sig.Detail, "; route acceptance not yet demonstrated") + "; route also refuses other credentials"
			record(cand.sig)
		}
	}

	signals := make([]PassiveSignal, 0, len(byKey))
	for _, acc := range byKey {
		if scanTruncated {
			acc.sig.Limitations = appendLimitation(acc.sig.Limitations, "scan window truncated")
		}
		signals = append(signals, acc.sig)
	}
	slices.SortFunc(signals, func(a, b PassiveSignal) int {
		if c := severityRank(a.Severity) - severityRank(b.Severity); c != 0 {
			return c
		}
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		if a.Host != b.Host {
			return strings.Compare(a.Host, b.Host)
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		return strings.Compare(a.Key, b.Key)
	})

	if !scanTruncated {
		t.sigCacheMu.Lock()
		if t.sigCache == nil {
			t.sigCache = map[string]signalCacheEntry{}
		}
		if len(t.sigCache) >= signalCacheMaxEntries {
			t.sigCacheGen++
			clear(t.sigCache)
		}
		t.sigCache[cacheKey] = signalCacheEntry{
			maxRowID: maxRowID, rowCount: rowCount, scanned: scanned,
			scanTruncated: scanTruncated, signals: append([]PassiveSignal(nil), signals...),
		}
		t.sigCacheMu.Unlock()
	}
	return sliceSignalReport(displayHost, opts.TaskID, scanned, scanTruncated, signals, limit), nil
}

func (t *Traffic) signalCacheState(ctx context.Context, opts SignalOptions, hostName, port string, includeSub bool, maxRowID, rowCount *int64) error {
	where := []string{"1=1"}
	args := []any{}
	if opts.TaskID > 0 {
		where = append(where, "task_id=?")
		args = append(args, strconv.FormatInt(opts.TaskID, 10))
	}
	if port == "" {
		if includeSub {
			where = append(where, "(lower(host)=? OR lower(host) LIKE ? ESCAPE '\\')")
			args = append(args, hostName, "%."+escapeLike(hostName))
		} else {
			where = append(where, "lower(host)=?")
			args = append(args, hostName)
		}
	}
	if opts.SinceTS > 0 {
		where = append(where, "ts>=?")
		args = append(args, opts.SinceTS)
	}
	if opts.UntilTS > 0 {
		where = append(where, "ts<=?")
		args = append(args, opts.UntilTS)
	}
	return t.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(rowid),0),COUNT(*) FROM exchanges WHERE `+strings.Join(where, " AND "), args...).
		Scan(maxRowID, rowCount)
}

func sliceSignalReport(host string, taskID int64, scanned int, scanTruncated bool, all []PassiveSignal, limit int) SignalReport {
	rep := SignalReport{
		Host: host, TaskID: taskID, Scanned: scanned, ScanTruncated: scanTruncated,
		SignalCount: len(all), Signals: append([]PassiveSignal(nil), all...),
	}
	if len(rep.Signals) > limit {
		rep.Signals = rep.Signals[:limit]
		rep.SignalTruncated = true
	}
	if rep.Signals == nil {
		rep.Signals = []PassiveSignal{}
	}
	return rep
}

func appendLimitation(existing, add string) string {
	existing = strings.TrimSpace(existing)
	add = strings.TrimSpace(add)
	if existing == "" {
		return add
	}
	if add == "" || strings.Contains(strings.ToLower(existing), strings.ToLower(add)) {
		return existing
	}
	return existing + "; " + add
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "high":
		return 0
	case "medium":
		return 1
	case "low":
		return 2
	default:
		return 3
	}
}

func originMatchesTarget(origin, target string) bool {
	ou, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || ou.Host == "" {
		return false
	}
	tu, err := url.Parse(strings.TrimSpace(target))
	if err != nil || tu.Host == "" {
		return false
	}
	return strings.EqualFold(ou.Hostname(), tu.Hostname()) && ou.Port() == tu.Port() && strings.EqualFold(ou.Scheme, tu.Scheme)
}

func emitJWTHeaders(hdr map[string]any, source, name string, emit func(context, detail string)) {
	alg, _ := hdr["alg"].(string)
	alg = strings.TrimSpace(alg)
	if strings.EqualFold(alg, "none") {
		emit("alg_none", source+" "+name+" JWT uses alg=none")
	}
	for _, key := range []string{"jku", "x5u"} {
		if v, ok := hdr[key].(string); ok && strings.TrimSpace(v) != "" {
			emit("header_"+key, source+" "+name+" JWT header contains "+key)
		}
	}
	if kid, ok := hdr["kid"].(string); ok && (strings.Contains(kid, "..") || strings.ContainsAny(kid, `\'"`+"`$;|")) {
		emit("suspicious_kid", source+" "+name+" JWT kid contains traversal or injection metacharacters")
	}
}

func isSessionCookieName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || strings.HasPrefix(n, "__host-") && !strings.Contains(n, "sess") {
		return false
	}
	for _, token := range []string{"session", "sess", "sid", "token", "auth", "jwt", "phpsessid", "jsessionid"} {
		if strings.Contains(n, token) {
			return true
		}
	}
	return false
}

func isSecretParamName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, token := range []string{"pass", "secret", "token", "key", "auth", "cookie", "session", "csrf", "jwt", "sign"} {
		if strings.Contains(n, token) {
			return true
		}
	}
	return false
}

type namedSecretPattern struct {
	name string
	re   *regexp.Regexp
}

var responseSecretPatterns = []namedSecretPattern{
	{"aws_access_key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"github_token", regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs)_[A-Za-z0-9]{20,}\b|\bgithub_pat_[A-Za-z0-9_]{20,}\b`)},
	{"stripe_live_key", regexp.MustCompile(`\bsk_live_[0-9A-Za-z]{16,}\b`)},
	{"slack_token", regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`)},
	{"google_api_key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`)},
	{"gitlab_token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{12,}\b`)},
}

var stackTraceMarkers = []string{
	"traceback (most recent call last)",
	"sqlstate[",
	"stack trace:",
	"org.springframework",
	"system.nullreferenceexception",
	"exception in thread",
	"fatal error: uncaught",
	"panic: runtime error",
	"syntax error at or near",
	"warning: mysql",
	"on line ",
}

func exposesStackTrace(body string) bool {
	lower := strings.ToLower(body)
	for _, marker := range stackTraceMarkers {
		if strings.Contains(lower, marker) {
			if marker == "on line " && !strings.Contains(lower, ".php on line ") && !strings.Contains(lower, ".inc on line ") {
				continue
			}
			return true
		}
	}
	return false
}
