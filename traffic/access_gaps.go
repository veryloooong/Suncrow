package traffic

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
)

const (
	accessGapDefaultLimit = 30
	accessGapMaxPerKind   = 10
	accessGapScanLimit    = 1000
)

type accessRouteStat struct {
	host        string
	method      string
	template    string
	sampleID    string
	success     map[string]bool
	refused     map[string]bool
	anonSuccess bool
	objectRoute bool
}

// AccessGaps reconstructs opaque request identities from recorded
// Authorization/X-API-Key/session-cookie material and reports routes whose
// authorization surface was only partially exercised. It emits labels and
// counts only, never credential values, and never turns a gap into a finding.
func (t *Traffic) AccessGaps(ctx context.Context, opts SignalOptions) (SignalReport, error) {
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
	includeSub := opts.IncludeSubdomains && net.ParseIP(hostName) == nil && port == ""
	displayHost := hostName
	if port != "" {
		displayHost = net.JoinHostPort(hostName, port)
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = accessGapDefaultLimit
	}
	if limit > signalMaxLimit {
		limit = signalMaxLimit
	}
	queryHost := hostName
	if port != "" {
		queryHost = ""
	}
	routes := map[string]*accessRouteStat{}
	hostActors := map[string]bool{}
	hostAnonymous := false
	scanned, truncated, err := t.scanCaptured(ctx, CaptureQuery{
		TaskID: opts.TaskID, Host: queryHost, IncludeSubdomains: includeSub,
		SinceTS: opts.SinceTS, UntilTS: opts.UntilTS,
		Max:       minInt(nonZero(opts.MaxScan, accessGapScanLimit), analysisMaxScan),
		BodyLimit: 64 << 10,
	}, func(c capturedExchange) bool {
		if port != "" {
			if u, perr := url.Parse(c.URL); perr != nil || u.Port() != port {
				return true
			}
		}
		_, reqH := parseStoredHead(c.ReqHead)
		actor, authenticated := accessActor(reqH)
		if authenticated {
			hostActors[actor] = true
		} else {
			hostAnonymous = true
		}
		method := strings.ToUpper(strings.TrimSpace(c.Method))
		if method == "" {
			method = "GET"
		}
		tmpl := cleanAnalysisText(c.Template, 160)
		if tmpl == "" {
			tmpl = "/"
		}
		key := method + "|" + tmpl
		route := routes[key]
		if route == nil {
			route = &accessRouteStat{
				host: displayHost, method: method, template: tmpl, sampleID: c.ID,
				success: map[string]bool{}, refused: map[string]bool{},
				objectRoute: isObjectRoute(tmpl, c.URL),
			}
			routes[key] = route
		}
		switch {
		case routeSuccess(c.Status):
			if authenticated {
				route.success[actor] = true
			} else {
				route.anonSuccess = true
			}
		case registeredRouteRefusal(c.Status):
			route.refused[actor] = true
		}
		return true
	})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return SignalReport{}, err
	}
	totalActors := len(hostActors) + btoi(hostAnonymous)
	var signals []PassiveSignal
	perKind := map[string]int{}
	add := func(sig PassiveSignal) {
		if perKind[sig.Kind] >= accessGapMaxPerKind {
			return
		}
		perKind[sig.Kind]++
		if truncated {
			sig.Limitations = appendLimitation(sig.Limitations, "scan window truncated: absence of other actors is not proven")
		}
		signals = append(signals, sig)
	}
	for _, route := range routes {
		if route.anonSuccess && (len(route.refused) > 0 || len(route.success) > 0) {
			add(PassiveSignal{
				Kind: "access_anonymous_success", Severity: "medium", Host: route.host,
				Method: route.method, Template: route.template, SampleID: route.sampleID,
				Context: "anonymous_2xx_alongside_other_identities",
				Detail:  "route returned 2xx without observed credentials and was also requested with credentials or refused",
			})
		}
		if len(route.refused) > 0 && len(route.success) == 0 && !route.anonSuccess {
			add(PassiveSignal{
				Kind: "access_refused_only", Severity: "medium", Host: route.host,
				Method: route.method, Template: route.template, SampleID: route.sampleID,
				Context: "no_successful_identity_observed",
				Detail:  "route was only observed refusing credentials; no successful identity was captured",
			})
		}
		if route.objectRoute && len(route.success) > 0 && len(route.success) < 2 && totalActors >= 2 {
			add(PassiveSignal{
				Kind: "access_single_identity", Severity: "medium", Host: route.host,
				Method: route.method, Template: route.template, SampleID: route.sampleID,
				Context: "object_route_one_successful_actor",
				Detail:  "object-style route succeeded for only one observed identity even though multiple identities were observed on this host",
			})
		}
	}
	slices.SortFunc(signals, func(a, b PassiveSignal) int {
		if c := severityRank(a.Severity) - severityRank(b.Severity); c != 0 {
			return c
		}
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if a.Template != b.Template {
			return strings.Compare(a.Template, b.Template)
		}
		return strings.Compare(a.Method, b.Method)
	})
	return sliceSignalReport(displayHost, opts.TaskID, scanned, truncated, signals, limit), nil
}

func accessActor(headers map[string][]string) (string, bool) {
	if raw := headerFirst(headers, "authorization"); raw != "" {
		scheme, value, ok := strings.Cut(raw, " ")
		if ok && strings.TrimSpace(value) != "" {
			scheme = strings.ToLower(strings.TrimSpace(scheme))
			if scheme == "basic" {
				// Basic usernames identify the principal without hashing or
				// retaining the password half.
				if user, _, ok := strings.Cut(strings.TrimSpace(value), ":"); ok {
					return "basic:" + shortOpaqueHash(strings.ToLower(user)), true
				}
			}
			return scheme + ":" + shortOpaqueHash(strings.TrimSpace(value)), true
		}
		return "authorization:" + shortOpaqueHash(raw), true
	}
	for _, name := range []string{"x-api-key", "api-key", "x-auth-token"} {
		if raw := headerFirst(headers, name); raw != "" {
			return name + ":" + shortOpaqueHash(raw), true
		}
	}
	cookies := parseRequestCookies(headers)
	var sessionParts []string
	for name, value := range cookies {
		if isSessionCookieName(name) {
			sessionParts = append(sessionParts, strings.ToLower(name)+"="+value)
		}
	}
	if len(sessionParts) > 0 {
		sortStrings(sessionParts)
		return "cookie:" + shortOpaqueHash(strings.Join(sessionParts, "\x00")), true
	}
	return "anonymous", false
}

var objectQueryNames = map[string]bool{
	"id": true, "uid": true, "user": true, "user_id": true, "userid": true,
	"account": true, "account_id": true, "order": true, "order_id": true,
	"doc": true, "document": true, "file": true, "file_id": true,
	"item": true, "item_id": true, "project": true, "project_id": true,
}

func isObjectRoute(template, rawURL string) bool {
	if strings.Contains(template, "{id}") || strings.Contains(template, "{uuid}") ||
		strings.Contains(template, "{hex}") || strings.Contains(template, "{token}") {
		return true
	}
	for name := range queryValues(rawURL) {
		if objectQueryNames[strings.ToLower(strings.TrimSpace(name))] {
			return true
		}
	}
	return false
}

func nonZero(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}
