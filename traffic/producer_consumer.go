package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	objectFlowDefaultLimit = 30
	objectFlowMaxLimit     = 100
	objectFlowScanLimit    = 2000
	objectFlowBodyCap      = 128 << 10
	objectFlowMaxIDsPerRow = 24
	objectFlowMaxTracked   = 4000
	objectFlowMaxJSONDepth = 6
)

// ObjectFlowCandidate describes an observed producer -> consumer object-ID
// flow: an identifier returned by one route was later used in a request to
// another route. It is a lead for authorization testing, never a finding.
type ObjectFlowCandidate struct {
	Kind             string   `json:"kind"` // cross_actor_2xx_overlap | cross_actor_untested | producer_consumer_same_actor
	ProducerRoute    string   `json:"producer_route"`
	ConsumerRoute    string   `json:"consumer_route"`
	IDField          string   `json:"id_field"`
	IDKind           string   `json:"id_kind"`
	ConsumerLocation string   `json:"consumer_location"`
	ProducerActor    string   `json:"producer_actor"`
	ConsumerActors   []string `json:"consumer_actors,omitempty"`
	UntestedActors   []string `json:"untested_actors,omitempty"`
	ObservedStatuses []int    `json:"observed_statuses,omitempty"`
	ProducerSampleID string   `json:"producer_sample_id"`
	ConsumerSampleID string   `json:"consumer_sample_id"`
	NextStep         string   `json:"next_step"`
}

// ObjectFlowReport is the bounded, read-only output of Traffic.ObjectFlow.
type ObjectFlowReport struct {
	Host             string                `json:"host"`
	Scanned          int                   `json:"scanned"`
	ScanTruncated    bool                  `json:"scan_truncated,omitempty"`
	ObservedActors   []string              `json:"observed_actors,omitempty"`
	TrackedObjectIDs int                   `json:"tracked_object_ids"`
	CandidateCount   int                   `json:"candidate_count"`
	Truncated        bool                  `json:"truncated,omitempty"`
	Candidates       []ObjectFlowCandidate `json:"candidates"`
	Limitations      []string              `json:"limitations,omitempty"`
}

var (
	ofUUIDRe     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	ofPrefixedRe = regexp.MustCompile(`^[a-zA-Z]{2,12}_[0-9a-zA-Z]{4,36}$`)
	ofNumericRe  = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
	ofHexIDRe    = regexp.MustCompile(`^[0-9a-fA-F]{24}$`)
)

var ofSecretKeyFragments = []string{
	"pass", "secret", "token", "jwt", "auth", "cookie", "session",
	"apikey", "api_key", "key", "csrf", "xsrf", "nonce", "signature", "hash",
}

var ofIDKeyExact = map[string]bool{
	"id": true, "uuid": true, "guid": true, "uid": true, "oid": true,
	"slug": true, "order": true, "invoice": true, "account": true, "record": true,
}

var ofNotIDWords = map[string]bool{
	"valid": true, "invalid": true, "paid": true, "unpaid": true, "prepaid": true,
	"void": true, "avoid": true, "android": true, "grid": true, "liquid": true,
	"solid": true, "rapid": true, "hybrid": true, "fluid": true, "acid": true,
	"aid": true, "bid": true, "mid": true, "said": true, "kid": true, "raid": true,
	"laid": true,
}

func ofIsSecretKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	if !strings.Contains(lk, "authoriz") {
		lk = strings.ReplaceAll(lk, "author", "")
	}
	for _, frag := range ofSecretKeyFragments {
		if strings.Contains(lk, frag) {
			return true
		}
	}
	return false
}

func ofIsIDKey(k string) bool {
	k = strings.TrimSpace(k)
	lk := strings.ToLower(k)
	if lk == "" || ofIsSecretKey(lk) {
		return false
	}
	if ofIDKeyExact[lk] {
		return true
	}
	word := ofLastWord(k)
	return !ofNotIDWords[word] && (strings.HasSuffix(word, "id") || word == "ref")
}

func ofLastWord(k string) string {
	i := len(k)
	for i > 0 {
		c := k[i-1]
		if c == '_' || c == '-' || c == '.' {
			break
		}
		i--
		if c >= 'A' && c <= 'Z' && (i == 0 || !(k[i-1] >= 'A' && k[i-1] <= 'Z')) {
			break
		}
	}
	return strings.ToLower(k[i:])
}

func ofClassifyID(raw string, fromIDKey bool) (string, string, bool) {
	val := strings.TrimSpace(raw)
	if val == "" || len(val) > 64 || strings.ContainsAny(val, " \t\r\n.") {
		return "", "", false
	}
	switch {
	case ofUUIDRe.MatchString(val):
		return strings.ToLower(val), "uuid", true
	case ofHexIDRe.MatchString(val):
		return strings.ToLower(val), "hex", true
	case ofPrefixedRe.MatchString(val):
		if !strings.ContainsAny(val, "0123456789") {
			return "", "", false
		}
		if !fromIDKey && strings.Count(val, "_") > 1 {
			return "", "", false
		}
		return val, "prefixed", true
	case fromIDKey && ofNumericRe.MatchString(val):
		if val == "1" {
			return "", "", false
		}
		return val, "numeric", true
	default:
		return "", "", false
	}
}

func objectFlowActor(reqHeaders map[string][]string) string {
	digest := identityCredentialDigest(reqHeaders)
	if digest == "" {
		return "anon"
	}
	return "actor:" + digest[:8]
}

type objectFlowSnapshot struct {
	id       string
	method   string
	template string
	rawURL   string
	status   int
	reqHead  string
	respHead string
	reqBody  []byte
	respBody []byte
	respBad  bool
}

type objectFlowProduced struct {
	idValue  string
	idKind   string
	idField  string
	route    string
	actor    string
	sampleID string
}

type objectFlowConsumed struct {
	idValue  string
	route    string
	location string
	actor    string
	status   int
	sampleID string
}

// ObjectFlow correlates object identifiers produced in 2xx responses with
// identifiers consumed in requests across observed actors on a host. It is
// read-only: it sends no network requests and emits no credential values.
func (t *Traffic) ObjectFlow(ctx context.Context, host string, limit int) (ObjectFlowReport, error) {
	return t.ObjectFlowWithOptions(ctx, CaptureQuery{Host: host, IncludeSubdomains: true}, limit)
}

// ObjectFlowWithOptions is ObjectFlow with task/time/scope controls.
func (t *Traffic) ObjectFlowWithOptions(ctx context.Context, q CaptureQuery, limit int) (ObjectFlowReport, error) {
	if strings.TrimSpace(q.Host) == "" {
		return ObjectFlowReport{}, errors.New("host is required: pass a bare host, host:port, or URL")
	}
	if t == nil || t.db == nil {
		return ObjectFlowReport{}, errors.New("traffic store is not initialized")
	}
	hostName, port, err := normalizeSearchHost(q.Host)
	if err != nil {
		return ObjectFlowReport{}, err
	}
	includeSub := net.ParseIP(hostName) == nil && port == ""
	if limit <= 0 {
		limit = objectFlowDefaultLimit
	}
	if limit > objectFlowMaxLimit {
		limit = objectFlowMaxLimit
	}
	maxScan := q.Max
	if maxScan <= 0 || maxScan > objectFlowScanLimit {
		maxScan = objectFlowScanLimit
	}
	var snapshots []objectFlowSnapshot
	scanned, scanTruncated, scanErr := t.scanCaptured(ctx, CaptureQuery{
		TaskID: q.TaskID, Host: hostName, IncludeSubdomains: includeSub,
		SinceTS: q.SinceTS, UntilTS: q.UntilTS, Max: maxScan, BodyLimit: objectFlowBodyCap,
	}, func(c capturedExchange) bool {
		if port != "" {
			if u, perr := url.Parse(c.URL); perr != nil || u.Port() != port {
				return true
			}
		}
		snapshots = append(snapshots, objectFlowSnapshot{
			id: c.ID, method: c.Method, template: c.Template, rawURL: c.URL,
			status: c.Status, reqHead: c.ReqHead, respHead: c.RespHead,
			reqBody: c.ReqBody, respBody: c.RespBody, respBad: c.RespIncomplete,
		})
		return true
	})
	if scanErr != nil && !errors.Is(scanErr, context.Canceled) && !errors.Is(scanErr, context.DeadlineExceeded) {
		return ObjectFlowReport{}, scanErr
	}
	truncated := scanTruncated
	// scanCaptured is newest-first; producer-before-consumer correlation reads
	// more naturally in timestamp order (already stable for equal ts).
	slices.Reverse(snapshots)

	actors := map[string]bool{}
	for i := range snapshots {
		s := &snapshots[i]
		s.method = strings.ToUpper(strings.TrimSpace(s.method))
		if s.method == "" {
			s.method = "GET"
		}
		s.template = cleanAnalysisText(s.template, 160)
		if s.template == "" {
			s.template = "/"
		}
		_, headers := parseStoredHead(s.reqHead)
		actors[objectFlowActor(headers)] = true
	}
	allActors := make([]string, 0, len(actors))
	for a := range actors {
		allActors = append(allActors, a)
	}
	slices.Sort(allActors)

	produced := map[string][]objectFlowProduced{}
	for i := range snapshots {
		s := &snapshots[i]
		if s.status < 200 || s.status >= 300 || s.respBad {
			continue
		}
		if len(produced) >= objectFlowMaxTracked {
			truncated = true
			break
		}
		route := s.method + " " + s.template
		_, reqHeaders := parseStoredHead(s.reqHead)
		actor := objectFlowActor(reqHeaders)
		seenInRow := 0
		record := func(val, kind, field string) {
			if seenInRow >= objectFlowMaxIDsPerRow || len(produced) >= objectFlowMaxTracked {
				return
			}
			for _, existing := range produced[val] {
				if existing.route == route && existing.actor == actor {
					return
				}
			}
			produced[val] = append(produced[val], objectFlowProduced{
				idValue: val, idKind: kind, idField: field, route: route, actor: actor, sampleID: s.id,
			})
			seenInRow++
		}
		_, respHeaders := parseStoredHead(s.respHead)
		if loc := headerFirst(respHeaders, "location"); loc != "" {
			if u, perr := url.Parse(loc); perr == nil {
				for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
					if val, kind, ok := ofClassifyID(seg, true); ok {
						record(val, kind, "header.Location")
					}
				}
			}
		}
		body := s.respBody
		if enc := strings.TrimSpace(headerFirst(respHeaders, "content-encoding")); enc != "" && !strings.EqualFold(enc, "identity") {
			if _, dec, ok := t.decodedResponse(s.id); ok && len(dec) <= objectFlowBodyCap {
				body = dec
			} else {
				continue
			}
		}
		if parsed, ok := identityJSON(body); ok {
			ofWalkJSONIDs(parsed, "", 0, record)
		}
	}

	var consumed []objectFlowConsumed
	for i := range snapshots {
		s := &snapshots[i]
		route := s.method + " " + s.template
		_, reqHeaders := parseStoredHead(s.reqHead)
		actor := objectFlowActor(reqHeaders)
		if u, perr := url.Parse(s.rawURL); perr == nil {
			for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
				if val, _, ok := ofClassifyID(seg, true); ok {
					if _, tracked := produced[val]; tracked {
						consumed = append(consumed, objectFlowConsumed{idValue: val, route: route, location: "path", actor: actor, status: s.status, sampleID: s.id})
					}
				}
			}
			qvals := u.Query()
			qkeys := make([]string, 0, len(qvals))
			for k := range qvals {
				qkeys = append(qkeys, k)
			}
			slices.Sort(qkeys)
			for _, k := range qkeys {
				if ofIsSecretKey(k) {
					continue
				}
				for _, v := range qvals[k] {
					if val, _, ok := ofClassifyID(v, ofIsIDKey(k)); ok {
						if _, tracked := produced[val]; tracked {
							consumed = append(consumed, objectFlowConsumed{idValue: val, route: route, location: "query:" + cleanAnalysisText(k, 48), actor: actor, status: s.status, sampleID: s.id})
						}
					}
				}
			}
		}
		if len(s.reqBody) > 0 {
			if parsed, ok := identityJSON(s.reqBody); ok {
				ofWalkJSONIDs(parsed, "", 0, func(val, _, field string) {
					if _, tracked := produced[val]; tracked {
						consumed = append(consumed, objectFlowConsumed{idValue: val, route: route, location: "body:" + field, actor: actor, status: s.status, sampleID: s.id})
					}
				})
			} else if form, ferr := url.ParseQuery(string(s.reqBody)); ferr == nil && len(form) > 0 {
				for k, vals := range form {
					if ofIsSecretKey(k) {
						continue
					}
					for _, v := range vals {
						if val, _, ok := ofClassifyID(v, ofIsIDKey(k)); ok {
							if _, tracked := produced[val]; tracked {
								consumed = append(consumed, objectFlowConsumed{idValue: val, route: route, location: "body:" + cleanAnalysisText(k, 48), actor: actor, status: s.status, sampleID: s.id})
							}
						}
					}
				}
			}
		}
		if len(consumed) >= 20000 {
			truncated = true
			break
		}
	}

	type key struct {
		producerRoute, consumerRoute, idField, location, producerActor string
	}
	type acc struct {
		key            key
		idKind         string
		producerSample string
		consumerSample string
		cross2xxSample string
		consumerActors map[string]bool
		statuses       map[int]bool
		crossActor2xx  bool
		sameActor2xx   bool
	}
	byKey := map[key]*acc{}
	for _, c := range consumed {
		for _, p := range produced[c.idValue] {
			if p.sampleID == c.sampleID {
				continue
			}
			k := key{producerRoute: p.route, consumerRoute: c.route, idField: p.idField, location: c.location, producerActor: p.actor}
			a := byKey[k]
			if a == nil {
				a = &acc{key: k, idKind: p.idKind, producerSample: p.sampleID, consumerSample: c.sampleID,
					consumerActors: map[string]bool{}, statuses: map[int]bool{}}
				byKey[k] = a
			}
			a.consumerActors[c.actor] = true
			a.statuses[c.status] = true
			if c.status >= 200 && c.status < 300 {
				if c.actor != p.actor {
					a.crossActor2xx = true
					if a.cross2xxSample == "" {
						a.cross2xxSample = c.sampleID
					}
				} else {
					a.sameActor2xx = true
				}
			}
		}
	}

	candidates := make([]ObjectFlowCandidate, 0, len(byKey))
	for _, a := range byKey {
		consActors := sortedBoolKeys(a.consumerActors)
		var untested []string
		for _, act := range allActors {
			if act != a.key.producerActor && !a.consumerActors[act] {
				untested = append(untested, act)
			}
		}
		kind, next, consSample := "", "", a.consumerSample
		switch {
		case a.crossActor2xx:
			kind = "cross_actor_2xx_overlap"
			if a.cross2xxSample != "" {
				consSample = a.cross2xxSample
			}
			next = "verify resource ownership and compare the producer-actor and cross-actor consumer exchanges with traffic_identity_diff"
		case len(untested) > 0 && a.sameActor2xx:
			kind = "cross_actor_untested"
			next = "replay the consumer route with this object ID using an untested actor, then compare responses with traffic_identity_diff"
		default:
			kind = "producer_consumer_same_actor"
			next = "obtain a second actor and test the consumer route with the producer's object ID"
		}
		if kind != "cross_actor_2xx_overlap" && objectFlowMutatesRoute(a.key.consumerRoute) {
			next += "; this route changes state: exercise it only on an object created for this test"
		}
		candidates = append(candidates, ObjectFlowCandidate{
			Kind: kind, ProducerRoute: a.key.producerRoute, ConsumerRoute: a.key.consumerRoute,
			IDField: a.key.idField, IDKind: a.idKind, ConsumerLocation: a.key.location,
			ProducerActor: a.key.producerActor, ConsumerActors: consActors, UntestedActors: untested,
			ObservedStatuses: sortedSurfaceInts(a.statuses), ProducerSampleID: a.producerSample,
			ConsumerSampleID: consSample, NextStep: next,
		})
	}
	rank := func(k string) int {
		switch k {
		case "cross_actor_2xx_overlap":
			return 0
		case "cross_actor_untested":
			return 1
		default:
			return 2
		}
	}
	slices.SortFunc(candidates, func(a, b ObjectFlowCandidate) int {
		if c := rank(a.Kind) - rank(b.Kind); c != 0 {
			return c
		}
		for _, pair := range [][2]string{{a.ConsumerRoute, b.ConsumerRoute}, {a.ProducerRoute, b.ProducerRoute}, {a.IDField, b.IDField}, {a.ProducerActor, b.ProducerActor}} {
			if c := strings.Compare(pair[0], pair[1]); c != 0 {
				return c
			}
		}
		return 0
	})
	total := len(candidates)
	if len(candidates) > limit {
		candidates = candidates[:limit]
		truncated = true
	}
	displayHost := hostName
	if port != "" {
		displayHost = net.JoinHostPort(hostName, port)
	}
	report := ObjectFlowReport{
		Host: displayHost, Scanned: scanned, ScanTruncated: truncated,
		ObservedActors: allActors, TrackedObjectIDs: len(produced),
		CandidateCount: total, Candidates: candidates,
	}
	if truncated {
		report.Limitations = append(report.Limitations, "scan candidate set truncated: object flows may be omitted")
	}
	return report, nil
}

func ofWalkJSONIDs(v any, prefix string, depth int, emit func(val, kind, field string)) {
	if depth > objectFlowMaxJSONDepth {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			field := k
			if prefix != "" {
				field = prefix + "." + k
			}
			switch y := x[k].(type) {
			case string:
				if ofIsIDKey(k) {
					if val, kind, ok := ofClassifyID(y, true); ok {
						emit(val, kind, field)
					}
				} else if val, kind, ok := ofClassifyID(y, false); ok && kind != "numeric" {
					emit(val, kind, field)
				}
			case json.Number:
				if ofIsIDKey(k) {
					if val, kind, ok := ofClassifyID(y.String(), true); ok {
						emit(val, kind, field)
					}
				}
			default:
				ofWalkJSONIDs(y, field, depth+1, emit)
			}
		}
	case []any:
		for _, item := range x {
			ofWalkJSONIDs(item, prefix, depth+1, emit)
		}
	}
}

func objectFlowMutatesRoute(route string) bool {
	method, _, _ := strings.Cut(strings.TrimSpace(route), " ")
	switch strings.ToUpper(method) {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	}
	return false
}

func sortedBoolKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
