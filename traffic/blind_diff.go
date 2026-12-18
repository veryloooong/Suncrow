package traffic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	blindMinBaselines = 2
	blindMinProbes    = 1
	blindMinTiming    = 2
	blindMaxBody      = 256 << 10
	blindTimingFloor  = 300 // ms; below this jitter dominates
)

// BlindDiffRequest names already-recorded exchanges to compare. Baseline is a
// benign/repeated control, Probe is the true-condition payload, and FalseIDs
// is an optional false-condition payload for boolean-blind comparison.
type BlindDiffRequest struct {
	BaselineIDs []string `json:"baseline_ids"`
	ProbeIDs    []string `json:"probe_ids"`
	FalseIDs    []string `json:"false_ids,omitempty"`
	Canary      string   `json:"canary,omitempty"`
}

type BlindSampleStats struct {
	ID             string `json:"id"`
	Status         int    `json:"status"`
	Length         int64  `json:"length"`
	ContentType    string `json:"content_type,omitempty"`
	StructureHash  string `json:"structure_hash"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	BodyIncomplete bool   `json:"body_incomplete,omitempty"`
}

type BlindBooleanOracle struct {
	Likely      bool     `json:"likely"`
	Reason      string   `json:"reason"`
	BaselineIDs []string `json:"baseline_ids"`
	ProbeIDs    []string `json:"probe_ids"`
	FalseIDs    []string `json:"false_ids"`
}

type BlindTimingOracle struct {
	Likely           bool    `json:"likely"`
	Reason           string  `json:"reason"`
	BaselineMedianMS float64 `json:"baseline_median_ms"`
	ProbeMedianMS    float64 `json:"probe_median_ms"`
}

type ReflectionHit struct {
	ID          string `json:"id"`
	Location    string `json:"location"` // response_body | response_header
	Context     string `json:"context"`
	Exact       bool   `json:"exact"`
	Transformed bool   `json:"transformed"`
}

// BlindDiffResult is a deterministic comparison over recorded exchanges. A
// likely oracle is only a lead; it does not prove exploitation or become a
// finding.
type BlindDiffResult struct {
	Baseline    []BlindSampleStats  `json:"baseline"`
	Probe       []BlindSampleStats  `json:"probe"`
	False       []BlindSampleStats  `json:"false,omitempty"`
	Boolean     *BlindBooleanOracle `json:"boolean_oracle,omitempty"`
	Timing      *BlindTimingOracle  `json:"timing_oracle,omitempty"`
	Reflections []ReflectionHit     `json:"reflections,omitempty"`
	Notes       []string            `json:"notes,omitempty"`
}

type blindSample struct {
	BlindSampleStats
	Body      []byte
	RespHead  string
	TokenSet  map[string]struct{}
	Duration  int64
	HasTiming bool
}

// DiffBlind evaluates status/length/JSON-or-HTML shape/token similarity,
// de-jittered timing, and optional canary reflection over recorded exchanges.
// No request is sent. Any incomplete response body disables the boolean oracle,
// because treating a truncated body as evidence would misclassify the miss.
func (t *Traffic) DiffBlind(ctx context.Context, req BlindDiffRequest) (BlindDiffResult, error) {
	if t == nil || t.db == nil {
		return BlindDiffResult{}, errors.New("traffic store is not initialized")
	}
	if len(req.BaselineIDs) == 0 || len(req.ProbeIDs) == 0 {
		return BlindDiffResult{}, errors.New("baseline_ids and probe_ids are required")
	}
	if len(req.BaselineIDs)+len(req.ProbeIDs)+len(req.FalseIDs) > 64 {
		return BlindDiffResult{}, errors.New("too many exchange ids: at most 64 per comparison")
	}
	load := func(ids []string) ([]blindSample, error) {
		out := make([]blindSample, 0, len(ids))
		seen := map[string]bool{}
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			s, err := t.readBlindSample(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("traffic %s: %w", id, err)
			}
			out = append(out, s)
		}
		return out, nil
	}
	baseline, err := load(req.BaselineIDs)
	if err != nil {
		return BlindDiffResult{}, err
	}
	probe, err := load(req.ProbeIDs)
	if err != nil {
		return BlindDiffResult{}, err
	}
	falseSamples, err := load(req.FalseIDs)
	if err != nil {
		return BlindDiffResult{}, err
	}
	if len(baseline) == 0 || len(probe) == 0 {
		return BlindDiffResult{}, errors.New("baseline_ids and probe_ids must each contain at least one recorded exchange")
	}
	res := BlindDiffResult{
		Baseline: blindStats(baseline),
		Probe:    blindStats(probe),
		False:    blindStats(falseSamples),
	}
	all := append(append(append([]blindSample{}, baseline...), probe...), falseSamples...)
	if anyIncomplete(all) {
		res.Notes = append(res.Notes, "boolean oracle skipped: at least one response body is incomplete or exceeds the comparison limit")
	} else if len(falseSamples) > 0 {
		res.Boolean = evalBlindBoolean(baseline, probe, falseSamples)
	} else {
		res.Notes = append(res.Notes, "false_ids omitted: boolean-blind oracle needs a false-condition group")
	}
	res.Timing = evalBlindTiming(baseline, probe)
	if strings.TrimSpace(req.Canary) != "" {
		hits, note := evalBlindReflections(all, strings.TrimSpace(req.Canary))
		res.Reflections = hits
		if note != "" {
			res.Notes = append(res.Notes, note)
		}
	}
	return res, nil
}

func (t *Traffic) readBlindSample(ctx context.Context, id string) (blindSample, error) {
	var s blindSample
	var rawURL, head string
	var body []byte
	var blob sql.NullString
	err := t.db.QueryRowContext(ctx, `SELECT e.id,COALESCE(e.status,0),COALESCE(e.resp_len,0),
COALESCE(e.content_type,''),COALESCE(e.duration_ms,0),COALESCE(e.url,''),COALESCE(b.resp_head,''),
COALESCE(b.resp_body,x''),b.resp_blob
FROM exchanges e LEFT JOIN exchange_bodies b ON b.id=e.id WHERE e.id=?`, id).
		Scan(&s.ID, &s.Status, &s.Length, &s.ContentType, &s.Duration, &rawURL, &head, &body, &blob)
	if err != nil {
		return blindSample{}, err
	}
	s.DurationMS = s.Duration
	s.HasTiming = s.Duration > 0
	s.RespHead = head
	if blob.Valid && blob.String != "" || int64(len(body)) < s.Length || len(body) > blindMaxBody {
		s.BodyIncomplete = true
	}
	// Prefer the decoded body when the recorder captured a compressed response;
	// it is required to compare shape and canary reflections meaningfully.
	if _, decoded, ok := t.decodedResponse(id); ok && len(decoded) <= blindMaxBody {
		body = decoded
	} else if len(body) > blindMaxBody {
		body = body[:blindMaxBody]
		s.BodyIncomplete = true
	}
	s.Body = body
	s.StructureHash = blindStructureHash(body, s.ContentType)
	s.TokenSet = blindTokens(string(body))
	return s, nil
}

func blindStats(samples []blindSample) []BlindSampleStats {
	out := make([]BlindSampleStats, 0, len(samples))
	for _, s := range samples {
		out = append(out, s.BlindSampleStats)
	}
	return out
}

func anyIncomplete(samples []blindSample) bool {
	for _, s := range samples {
		if s.BodyIncomplete {
			return true
		}
	}
	return false
}

func evalBlindBoolean(baseline, probe, falseSamples []blindSample) *BlindBooleanOracle {
	o := &BlindBooleanOracle{
		BaselineIDs: sampleIDs(baseline),
		ProbeIDs:    sampleIDs(probe),
		FalseIDs:    sampleIDs(falseSamples),
	}
	if len(baseline) < blindMinBaselines || len(probe) < blindMinProbes || len(falseSamples) == 0 {
		o.Reason = "insufficient repeated baseline/probe/false samples"
		return o
	}
	if !groupConsistent(baseline) {
		o.Reason = "baseline responses are not stable enough to compare"
		return o
	}
	if !groupConsistent(probe) || !groupConsistent(falseSamples) {
		o.Reason = "probe or false group is internally inconsistent"
		return o
	}
	if !groupAlignsWithBaseline(falseSamples, baseline) {
		o.Reason = "false-condition responses do not match baseline"
		return o
	}
	if !groupDiffersFromBaseline(probe, baseline) {
		o.Reason = "true-condition probes do not consistently differ from baseline"
		return o
	}
	o.Likely = true
	o.Reason = "true probes differ consistently while false probes align with repeated baseline"
	return o
}

func groupConsistent(group []blindSample) bool {
	for i := 1; i < len(group); i++ {
		if group[i].Status != group[0].Status {
			return false
		}
		if absInt64(group[i].Length-group[0].Length) > blindLengthTolerance(group[0].Length) {
			return false
		}
		if group[i].StructureHash != group[0].StructureHash {
			return false
		}
		if blindJaccard(group[i].TokenSet, group[0].TokenSet) < 0.75 {
			return false
		}
	}
	return true
}

func groupAlignsWithBaseline(group, baseline []blindSample) bool {
	ref := baseline[0]
	for _, s := range group {
		if s.Status != ref.Status {
			return false
		}
		if absInt64(s.Length-ref.Length) > blindLengthTolerance(ref.Length) {
			return false
		}
		if s.StructureHash == ref.StructureHash {
			continue
		}
		if blindJaccard(s.TokenSet, ref.TokenSet) < 0.85 {
			return false
		}
	}
	return true
}

func groupDiffersFromBaseline(group, baseline []blindSample) bool {
	ref := baseline[0]
	differs := 0
	for _, s := range group {
		if s.Status != ref.Status ||
			absInt64(s.Length-ref.Length) > blindLengthTolerance(ref.Length) ||
			s.StructureHash != ref.StructureHash ||
			blindJaccard(s.TokenSet, ref.TokenSet) < 0.70 {
			differs++
		}
	}
	return differs == len(group)
}

func blindLengthTolerance(length int64) int64 {
	t := length / 20 // 5%
	if t < 16 {
		t = 16
	}
	if t > 4096 {
		t = 4096
	}
	return t
}

func evalBlindTiming(baseline, probe []blindSample) *BlindTimingOracle {
	base := sampleDurations(baseline)
	prb := sampleDurations(probe)
	if len(base) < 2 || len(prb) < blindMinTiming {
		return &BlindTimingOracle{Reason: "insufficient timed baseline/probe exchanges"}
	}
	bm, pm := medianInt64(base), medianInt64(prb)
	baseMax := base[len(base)-1]
	delta := pm - bm
	ratioOK := bm > 0 && float64(pm) >= float64(bm)*1.5
	floorOK := delta >= blindTimingFloor
	consistent := true
	for _, d := range prb {
		if d <= baseMax {
			consistent = false
			break
		}
	}
	o := &BlindTimingOracle{BaselineMedianMS: bm, ProbeMedianMS: pm}
	if consistent && (ratioOK || floorOK) {
		o.Likely = true
		o.Reason = "probe median timing exceeds baseline median and every delayed probe exceeds baseline max"
	} else {
		o.Reason = "timing difference is not consistent enough to separate from jitter"
	}
	return o
}

func sampleDurations(samples []blindSample) []int64 {
	out := make([]int64, 0, len(samples))
	for _, s := range samples {
		if s.HasTiming && s.Duration > 0 {
			out = append(out, s.Duration)
		}
	}
	slices.Sort(out)
	return out
}

func medianInt64(sorted []int64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return float64(sorted[mid])
	}
	return float64(sorted[mid-1]+sorted[mid]) / 2
}

func sampleIDs(samples []blindSample) []string {
	out := make([]string, len(samples))
	for i, s := range samples {
		out[i] = s.ID
	}
	return out
}

func blindStructureHash(body []byte, contentType string) string {
	ct := analysisContentType(contentType)
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && (strings.Contains(ct, "json") || trimmed[0] == '{' || trimmed[0] == '[') {
		var v any
		if json.Unmarshal(trimmed, &v) == nil {
			paths := make([]string, 0, 32)
			collectJSONShape(v, "$", 0, &paths)
			slices.Sort(paths)
			sum := sha256.Sum256([]byte(strings.Join(paths, "\n")))
			return hex.EncodeToString(sum[:8])
		}
	}
	if strings.Contains(ct, "html") || bytes.Contains(bytes.ToLower(trimmed), []byte("<html")) {
		tags := htmlTagRe.FindAll(trimmed, 256)
		norm := make([]string, 0, len(tags))
		for _, m := range tags {
			norm = append(norm, strings.ToLower(string(m)))
		}
		sum := sha256.Sum256([]byte(strings.Join(norm, "|")))
		return hex.EncodeToString(sum[:8])
	}
	low := bytes.ToLower(trimmed)
	low = digitRunRe.ReplaceAll(low, []byte("#"))
	if len(low) > 2048 {
		low = low[:2048]
	}
	sum := sha256.Sum256(low)
	return hex.EncodeToString(sum[:8])
}

func collectJSONShape(v any, prefix string, depth int, out *[]string) {
	if depth > 12 {
		*out = append(*out, prefix+":depth")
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
			collectJSONShape(x[k], prefix+"."+k, depth+1, out)
		}
	case []any:
		*out = append(*out, prefix+"[]")
		if len(x) > 0 {
			collectJSONShape(x[0], prefix+"[]", depth+1, out)
		}
	case nil:
		*out = append(*out, prefix+":null")
	case bool:
		*out = append(*out, prefix+":bool")
	case string:
		*out = append(*out, prefix+":string")
	case float64:
		*out = append(*out, prefix+":number")
	default:
		*out = append(*out, prefix+":other")
	}
}

var blindTokenRe = regexp.MustCompile(`[A-Za-z0-9_%./:@?&=-]{3,}`)

func blindTokens(s string) map[string]struct{} {
	matches := blindTokenRe.FindAllString(s, 1024)
	out := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		out[strings.ToLower(m)] = struct{}{}
	}
	return out
}

func blindJaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 1
	}
	return float64(inter) / float64(union)
}

func evalBlindReflections(samples []blindSample, canary string) ([]ReflectionHit, string) {
	runes := []rune(canary)
	if len(runes) < 4 {
		return nil, "canary must contain at least four characters"
	}
	stemLen := 0
	for stemLen < len(runes) && (unicode.IsLetter(runes[stemLen]) || unicode.IsDigit(runes[stemLen])) {
		stemLen++
	}
	if stemLen < 4 {
		return nil, "canary must begin with at least four letters or digits"
	}
	stem := string(runes[:stemLen])
	var hits []ReflectionHit
	for _, s := range samples {
		if s.BodyIncomplete {
			continue
		}
		body := string(s.Body)
		if strings.Contains(body, canary) {
			ctx := blindReflectionContext(body, strings.Index(body, canary), analysisIsJSON(s.ContentType))
			hits = append(hits, ReflectionHit{ID: s.ID, Location: "response_body", Context: ctx, Exact: true})
		} else if strings.Contains(body, stem) {
			hits = append(hits, ReflectionHit{ID: s.ID, Location: "response_body", Context: "transformed", Transformed: true})
		}
		if strings.Contains(s.RespHead, canary) {
			hits = append(hits, ReflectionHit{ID: s.ID, Location: "response_header", Context: "response_header", Exact: true})
		} else if strings.Contains(s.RespHead, stem) {
			hits = append(hits, ReflectionHit{ID: s.ID, Location: "response_header", Context: "transformed", Transformed: true})
		}
	}
	return hits, ""
}

func blindReflectionContext(body string, pos int, isJSON bool) string {
	if pos < 0 {
		return "unknown"
	}
	prefix := strings.ToLower(body[maxInt(0, pos-64):pos])
	if isJSON {
		return "json_string"
	}
	if i := strings.LastIndex(prefix, "<script"); i >= 0 && !strings.Contains(prefix[i:], "</script") {
		return "script_block"
	}
	if i := strings.LastIndex(prefix, "="); i >= 0 && strings.Contains(prefix[i+1:], `"`) {
		return "html_attr_double"
	}
	if i := strings.LastIndex(prefix, "="); i >= 0 && strings.Contains(prefix[i+1:], `'`) {
		return "html_attr_single"
	}
	if strings.Contains(prefix, "<") {
		return "html_text"
	}
	return "text"
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var (
	htmlTagRe  = regexp.MustCompile(`(?i)</?[a-z][a-z0-9:-]*\b`)
	digitRunRe = regexp.MustCompile(`[0-9]+`)
)

var _ = math.Max
