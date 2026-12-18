package traffic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
)

const (
	identityBodyLimit      = 1 << 20
	identityFieldLimit     = 20
	identityMaxDiffDepth   = 6
	identityMaxArraySample = 16
)

// IdentityDiff compares two recorded exchanges. It describes captured evidence
// only: different credentials do not establish different users, ownership or
// permissions, and the comparison never proves an authorization flaw by itself.
type IdentityDiff struct {
	BaselineID        string   `json:"baseline_id"`
	ComparisonID      string   `json:"comparison_id"`
	BaselineStatus    int      `json:"baseline_status"`
	ComparisonStatus  int      `json:"comparison_status"`
	RequestMatches    bool     `json:"request_matches"`
	Credentials       string   `json:"credentials"` // same | different | not_observed | unknown
	BodyEqual         *bool    `json:"body_equal,omitempty"`
	ChangedJSONFields []string `json:"changed_json_fields,omitempty"`
	FieldsTruncated   bool     `json:"fields_truncated,omitempty"`
	Limitations       []string `json:"limitations,omitempty"`
}

type identityCapture struct {
	id          string
	method      string
	rawURL      string
	status      int
	reqHead     string
	reqBody     []byte
	respHead    string
	respBody    []byte
	contentType string
	reqTooBig   bool
	respTooBig  bool
	limitations []string
}

// DiffIdentity compares two stored exchanges without making network requests.
// Bodies are read up to 1 MiB; structural JSON differences are reported as
// dotted paths only, never as values.
func (t *Traffic) DiffIdentity(ctx context.Context, baselineID, comparisonID string) (IdentityDiff, error) {
	baselineID, comparisonID = strings.TrimSpace(baselineID), strings.TrimSpace(comparisonID)
	if baselineID == "" || comparisonID == "" || baselineID == comparisonID {
		return IdentityDiff{}, errors.New("baseline_id and comparison_id must name two different exchanges")
	}
	if t == nil || t.db == nil {
		return IdentityDiff{}, errors.New("traffic store is not initialized")
	}
	a, err := t.readIdentityCapture(ctx, baselineID)
	if err != nil {
		return IdentityDiff{}, fmt.Errorf("baseline %s: %w", baselineID, err)
	}
	b, err := t.readIdentityCapture(ctx, comparisonID)
	if err != nil {
		return IdentityDiff{}, fmt.Errorf("comparison %s: %w", comparisonID, err)
	}
	result := IdentityDiff{
		BaselineID: baselineID, ComparisonID: comparisonID,
		BaselineStatus: a.status, ComparisonStatus: b.status,
		Credentials: "not_observed",
	}
	if !a.reqTooBig && !b.reqTooBig {
		_, ah := parseStoredHead(a.reqHead)
		_, bh := parseStoredHead(b.reqHead)
		aHeaders := identityNonCredentialHeaders(ah)
		bHeaders := identityNonCredentialHeaders(bh)
		aCreds, bCreds := identityCredentialDigest(ah), identityCredentialDigest(bh)
		result.RequestMatches = a.method == b.method && a.rawURL == b.rawURL &&
			slices.Equal(aHeaders, bHeaders) && bytes.Equal(a.reqBody, b.reqBody)
		if aCreds != "" || bCreds != "" {
			if aCreds != "" && aCreds == bCreds {
				result.Credentials = "same"
			} else {
				result.Credentials = "different"
			}
		}
	} else {
		result.Credentials = "unknown"
	}
	for _, c := range []struct {
		id string
		c  identityCapture
	}{{baselineID, a}, {comparisonID, b}} {
		for _, limitation := range c.c.limitations {
			result.Limitations = append(result.Limitations, c.id+": "+limitation)
		}
	}
	if !result.RequestMatches && !a.reqTooBig && !b.reqTooBig {
		result.Limitations = append(result.Limitations, "method, URL, non-credential headers or request body differs; these may be different operations or resources")
	}
	if a.status == 401 || b.status == 401 {
		result.Limitations = append(result.Limitations, "a 401 response may indicate an expired or missing session")
	}
	if rewritten, _, rerr := t.RewriteInfo(baselineID); rerr == nil && rewritten {
		result.Limitations = append(result.Limitations, baselineID+": proxy rewrites changed this exchange; stored originals may not reflect what the target received")
	}
	if rewritten, _, rerr := t.RewriteInfo(comparisonID); rerr == nil && rewritten {
		result.Limitations = append(result.Limitations, comparisonID+": proxy rewrites changed this exchange; stored originals may not reflect what the target received")
	}
	if a.respTooBig || b.respTooBig || slices.Contains(result.Limitations, baselineID+": response body exceeds the 1 MiB comparison limit") ||
		slices.Contains(result.Limitations, comparisonID+": response body exceeds the 1 MiB comparison limit") {
		return result, nil
	}
	if a.status == 101 || b.status == 101 ||
		strings.Contains(strings.ToLower(a.contentType), "text/event-stream") ||
		strings.Contains(strings.ToLower(b.contentType), "text/event-stream") {
		result.Limitations = append(result.Limitations, "stream responses are recorded handshakes/events, not the full response")
	}
	equal := bytes.Equal(a.respBody, b.respBody)
	left, leftOK := identityJSON(a.respBody)
	right, rightOK := identityJSON(b.respBody)
	if leftOK && rightOK {
		equal = reflect.DeepEqual(left, right)
		if !equal {
			paths, truncated := identityDiffJSONPaths(left, right)
			result.ChangedJSONFields = paths
			result.FieldsTruncated = truncated
		}
	}
	result.BodyEqual = &equal
	return result, nil
}

func (t *Traffic) readIdentityCapture(ctx context.Context, id string) (identityCapture, error) {
	c := identityCapture{id: id}
	var reqLen, respLen int64
	var reqBody, respBody []byte
	var reqBlob, respBlob sql.NullString
	err := t.db.QueryRowContext(ctx, `SELECT e.id,COALESCE(e.method,''),COALESCE(e.url,''),COALESCE(e.status,0),
COALESCE(e.content_type,''),COALESCE(e.req_len,0),COALESCE(e.resp_len,0),
COALESCE(b.req_head,''),b.req_body,b.req_blob,COALESCE(b.resp_head,''),b.resp_body,b.resp_blob
FROM exchanges e LEFT JOIN exchange_bodies b ON b.id=e.id WHERE e.id=?`, id).
		Scan(&c.id, &c.method, &c.rawURL, &c.status, &c.contentType, &reqLen, &respLen,
			&c.reqHead, &reqBody, &reqBlob, &c.respHead, &respBody, &respBlob)
	if errors.Is(err, sql.ErrNoRows) {
		return identityCapture{}, errors.New("exchange not found")
	}
	if err != nil {
		return identityCapture{}, err
	}
	c.method = strings.ToUpper(strings.TrimSpace(c.method))
	if c.method == "" {
		c.method = "GET"
	}
	if reqLen > identityBodyLimit {
		c.reqTooBig = true
		c.limitations = append(c.limitations, "request body exceeds the 1 MiB comparison limit")
	} else {
		c.reqBody, err = t.identityBody(reqBody, reqBlob, reqLen)
		if err != nil {
			c.reqTooBig = true
			c.limitations = append(c.limitations, err.Error())
		}
	}
	if respLen > identityBodyLimit {
		c.respTooBig = true
		c.limitations = append(c.limitations, "response body exceeds the 1 MiB comparison limit")
	} else {
		c.respBody, err = t.identityBody(respBody, respBlob, respLen)
		if err != nil {
			c.respTooBig = true
			c.limitations = append(c.limitations, err.Error())
		} else if len(c.respBody) > 0 {
			_, respHeaders := parseStoredHead(c.respHead)
			if enc := headerFirst(respHeaders, "content-encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
				h := http.Header{}
				h.Set("Content-Encoding", enc)
				h.Set("Content-Type", headerFirst(respHeaders, "content-type"))
				if dec, ok := decodeBody(h, c.respBody, identityBodyLimit); ok {
					c.respBody = dec
				} else {
					c.limitations = append(c.limitations, "unknown Content-Encoding; compared encoded response bytes")
				}
			}
		}
	}
	return c, nil
}

func (t *Traffic) identityBody(inline []byte, blob sql.NullString, total int64) ([]byte, error) {
	if blob.Valid && blob.String != "" {
		if total > identityBodyLimit {
			return nil, nil
		}
		p, err := t.blobPath(blob.String)
		if err != nil {
			return nil, errors.New("blob body unavailable")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, errors.New("blob body unavailable")
		}
		if len(data) > identityBodyLimit {
			return nil, errors.New("body exceeds the 1 MiB comparison limit")
		}
		return data, nil
	}
	if len(inline) > identityBodyLimit {
		return nil, errors.New("body exceeds the 1 MiB comparison limit")
	}
	return inline, nil
}

func identityNonCredentialHeaders(h map[string][]string) []string {
	var out []string
	for name, values := range h {
		ln := strings.ToLower(strings.TrimSpace(name))
		if ln == "" || ln == "authorization" || ln == "cookie" || ln == "x-api-key" || ln == "proxy-authorization" {
			continue
		}
		vs := append([]string(nil), values...)
		slices.Sort(vs)
		out = append(out, ln+"="+strings.Join(vs, ","))
	}
	slices.Sort(out)
	return out
}

func identityCredentialDigest(h map[string][]string) string {
	var parts []string
	for _, name := range []string{"authorization", "cookie", "x-api-key", "proxy-authorization"} {
		for _, v := range h[name] {
			if v = strings.TrimSpace(v); v != "" {
				parts = append(parts, name+"="+v)
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	slices.Sort(parts)
	return shortOpaqueHash(parts...)
}

func identityJSON(raw []byte) (any, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, false
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if dec.Decode(&v) != nil {
		return nil, false
	}
	return v, true
}

func identityDiffJSONPaths(left, right any) ([]string, bool) {
	var paths []string
	truncated := false
	var walk func(prefix string, l, r any, depth int)
	walk = func(prefix string, l, r any, depth int) {
		if reflect.DeepEqual(l, r) {
			return
		}
		if depth >= identityMaxDiffDepth {
			if prefix != "" {
				paths = append(paths, prefix)
			}
			truncated = true
			return
		}
		lm, lok := l.(map[string]any)
		rm, rok := r.(map[string]any)
		if lok && rok {
			keys := make([]string, 0, len(lm)+len(rm))
			seen := map[string]bool{}
			for k := range lm {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
			for k := range rm {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
			slices.Sort(keys)
			for _, k := range keys {
				lv, lp := lm[k]
				rv, rp := rm[k]
				next := k
				if prefix != "" {
					next = prefix + "." + k
				}
				if lp != rp {
					paths = append(paths, next)
					continue
				}
				if !reflect.DeepEqual(lv, rv) {
					walk(next, lv, rv, depth+1)
				}
			}
			return
		}
		la, laok := l.([]any)
		ra, raok := r.([]any)
		if laok && raok {
			if len(la) != len(ra) {
				paths = append(paths, strings.TrimSuffix(prefix+".length", "."))
			}
			common := min(len(la), len(ra))
			limit := common
			if limit > identityMaxArraySample {
				limit = identityMaxArraySample
				truncated = true
			}
			for i := range limit {
				if !reflect.DeepEqual(la[i], ra[i]) {
					walk(fmt.Sprintf("%s[%d]", prefix, i), la[i], ra[i], depth+1)
				}
			}
			return
		}
		if prefix != "" {
			paths = append(paths, prefix)
		}
	}
	walk("", left, right, 0)
	slices.Sort(paths)
	if len(paths) > identityFieldLimit {
		paths = paths[:identityFieldLimit]
		truncated = true
	}
	for i, p := range paths {
		if len(p) > 128 {
			paths[i] = p[:128]
			truncated = true
		}
	}
	return paths, truncated
}
