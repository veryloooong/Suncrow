package traffic

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	analysisDefaultBodyLimit = 128 << 10
	analysisMaxBodyLimit     = 512 << 10
	analysisDefaultMaxScan   = 1000
	analysisMaxScan          = 5000
)

// CaptureQuery bounds one read-only passive analysis over recorded exchanges.
// It never triggers a network request and never walks the filesystem: every
// field comes from the live capture index.
type CaptureQuery struct {
	TaskID            int64
	Host              string
	IncludeSubdomains bool
	SinceTS           int64
	UntilTS           int64
	Max               int
	BodyLimit         int
}

type capturedExchange struct {
	ID             string
	TS             int64
	Host           string
	Method         string
	Template       string
	URL            string
	Status         int
	ContentType    string
	DurationMS     int64
	ReqLen         int64
	RespLen        int64
	ReqHead        string
	ReqBody        []byte
	RespHead       string
	RespBody       []byte
	ReqIncomplete  bool
	RespIncomplete bool
}

func (c capturedExchange) requestComplete() bool {
	return !c.ReqIncomplete && c.ReqLen >= 0 && int64(len(c.ReqBody)) >= c.ReqLen
}

func (c capturedExchange) responseComplete() bool {
	return !c.RespIncomplete && c.RespLen >= 0 && int64(len(c.RespBody)) >= c.RespLen
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// scanCaptured streams bounded exchange metadata and body prefixes for one
// passive analyzer. Callers must not persist the callback records as evidence;
// analyzers only emit leads with sample exchange IDs.
func (t *Traffic) scanCaptured(ctx context.Context, q CaptureQuery, fn func(capturedExchange) bool) (scanned int, truncated bool, err error) {
	if t == nil || t.db == nil {
		return 0, false, errors.New("traffic recording store unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	maxRows := q.Max
	if maxRows <= 0 {
		maxRows = analysisDefaultMaxScan
	}
	if maxRows > analysisMaxScan {
		maxRows = analysisMaxScan
	}
	bodyLimit := q.BodyLimit
	if bodyLimit <= 0 {
		bodyLimit = analysisDefaultBodyLimit
	}
	if bodyLimit > analysisMaxBodyLimit {
		bodyLimit = analysisMaxBodyLimit
	}

	where := []string{"1=1"}
	args := make([]any, 0, 10)
	addArg := func(v any) string {
		args = append(args, v)
		return "?" + strconv.Itoa(len(args))
	}
	if q.TaskID > 0 {
		where = append(where, "e.task_id="+addArg(strconv.FormatInt(q.TaskID, 10)))
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(q.Host), "."))
	if host != "" {
		if q.IncludeSubdomains {
			where = append(where, "(lower(e.host)=? OR lower(e.host) LIKE ? ESCAPE '\\')")
			args = append(args, host, "%."+escapeLike(host))
		} else {
			where = append(where, "lower(e.host)=?")
			args = append(args, host)
		}
	}
	if q.SinceTS > 0 {
		where = append(where, "e.ts>=?")
		args = append(args, q.SinceTS)
	}
	if q.UntilTS > 0 {
		where = append(where, "e.ts<=?")
		args = append(args, q.UntilTS)
	}

	// The two substr prefixes are the only body bytes an analyzer ever sees;
	// spilled or truncated bodies are marked incomplete rather than parsed as
	// if they were whole responses.
	query := `SELECT e.id,e.ts,lower(e.host),upper(COALESCE(e.method,'')),COALESCE(e.url_template,''),COALESCE(e.url,''),
COALESCE(e.status,0),COALESCE(e.content_type,''),COALESCE(e.duration_ms,0),
COALESCE(e.req_len,0),COALESCE(e.resp_len,0),
COALESCE(b.req_head,''),substr(COALESCE(b.req_body,x''),1,?),COALESCE(b.req_blob,''),
COALESCE(b.resp_head,''),substr(COALESCE(b.resp_body,x''),1,?),COALESCE(b.resp_blob,'')
FROM exchanges e LEFT JOIN exchange_bodies b ON b.id=e.id
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY e.ts DESC, e.rowid DESC LIMIT ?`
	params := make([]any, 0, len(args)+3)
	params = append(params, bodyLimit, bodyLimit)
	params = append(params, args...)
	params = append(params, maxRows+1)
	rows, err := t.db.QueryContext(ctx, query, params...)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return scanned, true, err
		}
		if scanned >= maxRows {
			truncated = true
			break
		}
		var c capturedExchange
		var reqBlob, respBlob string
		if err := rows.Scan(&c.ID, &c.TS, &c.Host, &c.Method, &c.Template, &c.URL,
			&c.Status, &c.ContentType, &c.DurationMS, &c.ReqLen, &c.RespLen,
			&c.ReqHead, &c.ReqBody, &reqBlob, &c.RespHead, &c.RespBody, &respBlob); err != nil {
			return scanned, false, err
		}
		if strings.TrimSpace(c.Host) == "" {
			if u, uerr := url.Parse(c.URL); uerr == nil {
				c.Host = strings.ToLower(u.Hostname())
			}
		}
		if strings.TrimSpace(c.Template) == "" {
			if u, uerr := url.Parse(c.URL); uerr == nil {
				c.Template = u.EscapedPath()
			}
		}
		if strings.TrimSpace(c.Template) == "" {
			c.Template = "/"
		}
		c.ReqIncomplete = reqBlob != "" || c.ReqLen > int64(len(c.ReqBody))
		c.RespIncomplete = respBlob != "" || c.RespLen > int64(len(c.RespBody))
		scanned++
		if !fn(c) {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return scanned, truncated, err
	}
	return scanned, truncated, nil
}

func parseStoredHead(head string) (start string, headers map[string][]string) {
	headers = map[string][]string{}
	lines := strings.Split(strings.ReplaceAll(head, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return "", headers
	}
	start = strings.TrimSpace(lines[0])
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		headers[name] = append(headers[name], strings.TrimSpace(value))
	}
	return start, headers
}

func headerFirst(headers map[string][]string, name string) string {
	values := headers[strings.ToLower(name)]
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

func hasHeader(headers map[string][]string, name string) bool {
	return len(headers[strings.ToLower(name)]) > 0
}

func shortOpaqueHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func cleanAnalysisText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		default:
			return r
		}
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = redactAnalysisSecrets(s)
	if max > 0 && utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max]) + "…"
	}
	return s
}

var (
	analysisSecretValueRes = []*regexp.Regexp{
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs)_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
		regexp.MustCompile(`\b(?:sk|pk|rk)_(?:live|test)_[0-9A-Za-z_-]{12,}\b`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{12,}\b`),
		regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*\b`),
	}
	analysisSecretKVRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|api_?key|access_?key|auth_?token|refresh_?token|access_?token|session_?id|token|credential)=([^\s&;|,"')]+)`)
)

func redactAnalysisSecrets(s string) string {
	for _, re := range analysisSecretValueRes {
		s = re.ReplaceAllString(s, "[REDACTED]")
	}
	s = analysisSecretKVRe.ReplaceAllString(s, "$1=[REDACTED]")
	return s
}

func analysisContentType(raw string) string {
	ct, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), ";")
	return strings.TrimSpace(ct)
}

func analysisIsJSON(raw string) bool {
	ct := analysisContentType(raw)
	return strings.Contains(ct, "json")
}

func analysisIsTextual(raw string) bool {
	ct := analysisContentType(raw)
	return strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "json") ||
		strings.Contains(ct, "xml") ||
		strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "x-www-form-urlencoded") ||
		strings.Contains(ct, "graphql")
}

func parseJWT(token string) (header, claims map[string]any, ok bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || len(parts[0]) < 4 || len(parts[1]) < 4 {
		return nil, nil, false
	}
	hraw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[0], "="))
	if err != nil {
		return nil, nil, false
	}
	praw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, nil, false
	}
	if err := json.Unmarshal(hraw, &header); err != nil {
		return nil, nil, false
	}
	_ = json.Unmarshal(praw, &claims)
	return header, claims, true
}

func parseRequestCookies(headers map[string][]string) map[string]string {
	out := map[string]string{}
	for _, raw := range headers["cookie"] {
		for pair := range strings.SplitSeq(raw, ";") {
			name, value, ok := strings.Cut(strings.TrimSpace(pair), "=")
			if !ok || strings.TrimSpace(name) == "" {
				continue
			}
			out[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return out
}

func parseSetCookies(headers map[string][]string) []string {
	return append([]string(nil), headers["set-cookie"]...)
}

func queryValues(rawURL string) map[string][]string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	return u.Query()
}

func routeTemplate(method, tmpl string) string {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "GET"
	}
	tmpl = strings.TrimSpace(tmpl)
	if tmpl == "" {
		tmpl = "/"
	}
	return method + " " + tmpl
}

func registeredRouteRefusal(status int) bool {
	return status == 401 || status == 403
}

func routeSuccess(status int) bool {
	return status >= 200 && status < 300
}

func sortedUniqueStrings(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func unixSecondsNow() int64 { return time.Now().Unix() }
