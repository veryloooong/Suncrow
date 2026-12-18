package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
)

const (
	surfaceDefaultLimit = 50
	surfaceMaxLimit     = 200
	surfaceMaxParams    = 32
	surfaceMaxParamLen  = 128
	surfaceMaxBodyParse = 64 << 10
)

// SurfaceOptions bounds a read-only route inventory over recorded traffic.
type SurfaceOptions struct {
	TaskID            int64
	Host              string
	IncludeSubdomains bool
	Limit             int
	MaxScan           int
}

// SurfaceRoute summarizes already-recorded exchanges grouped by (method,
// url_template). Only structural metadata (parameter names, header names,
// status codes, MIME types and response structure hashes) is returned; no
// parameter, cookie, header value or credential is ever included.
type SurfaceRoute struct {
	Method       string   `json:"method"`
	Template     string   `json:"template"`
	Count        int      `json:"count"`
	Statuses     []int    `json:"statuses,omitempty"`
	ContentTypes []string `json:"content_types,omitempty"`
	QueryParams  []string `json:"query_params,omitempty"`
	BodyParams   []string `json:"body_params,omitempty"`
	AuthHeaders  []string `json:"auth_headers,omitempty"`
	ResponseHash []string `json:"response_shape_hashes,omitempty"`
	SampleID     string   `json:"sample_id"`
}

// SurfaceSummary is the bounded read-only route inventory returned by Surface.
type SurfaceSummary struct {
	Host           string         `json:"host"`
	TaskID         int64          `json:"task_id,omitempty"`
	Scanned        int            `json:"scanned"`
	ScanTruncated  bool           `json:"scan_truncated,omitempty"`
	RouteCount     int            `json:"route_count"`
	RouteTruncated bool           `json:"route_truncated,omitempty"`
	Routes         []SurfaceRoute `json:"routes"`
	Limitations    []string       `json:"limitations,omitempty"`
}

type surfaceAccumulator struct {
	method       string
	template     string
	count        int
	sampleID     string
	statuses     map[int]bool
	contentTypes map[string]bool
	queryParams  map[string]bool
	bodyParams   map[string]bool
	authHeaders  map[string]bool
	shapes       map[string]bool
}

// Surface aggregates the most recent recorded exchanges for host into
// deduplicated route summaries. It never sends a network request.
func (t *Traffic) Surface(ctx context.Context, host string, limit int) (SurfaceSummary, error) {
	return t.SurfaceWithOptions(ctx, SurfaceOptions{Host: host, Limit: limit})
}

// SurfaceWithOptions is Surface with task/time/scope controls.
func (t *Traffic) SurfaceWithOptions(ctx context.Context, opts SurfaceOptions) (SurfaceSummary, error) {
	if strings.TrimSpace(opts.Host) == "" {
		return SurfaceSummary{}, errors.New("host is required: pass a bare host, host:port, or URL")
	}
	if t == nil || t.db == nil {
		return SurfaceSummary{}, errors.New("traffic store is not initialized")
	}
	hostName, port, err := normalizeSearchHost(opts.Host)
	if err != nil {
		return SurfaceSummary{}, err
	}
	includeSub := opts.IncludeSubdomains && net.ParseIP(hostName) == nil && port == ""
	limit := opts.Limit
	if limit <= 0 {
		limit = surfaceDefaultLimit
	}
	if limit > surfaceMaxLimit {
		limit = surfaceMaxLimit
	}
	byRoute := map[string]*surfaceAccumulator{}
	scanned, truncated, scanErr := t.scanCaptured(ctx, CaptureQuery{
		TaskID:            opts.TaskID,
		Host:              hostName,
		IncludeSubdomains: includeSub,
		Max:               opts.MaxScan,
		BodyLimit:         surfaceMaxBodyParse,
	}, func(c capturedExchange) bool {
		if port != "" {
			if u, perr := url.Parse(c.URL); perr != nil || u.Port() != port {
				return true
			}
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
		acc := byRoute[key]
		if acc == nil {
			acc = &surfaceAccumulator{
				method: method, template: tmpl, sampleID: c.ID,
				statuses: map[int]bool{}, contentTypes: map[string]bool{},
				queryParams: map[string]bool{}, bodyParams: map[string]bool{},
				authHeaders: map[string]bool{}, shapes: map[string]bool{},
			}
			byRoute[key] = acc
		}
		acc.count++
		if c.Status > 0 {
			acc.statuses[c.Status] = true
		}
		if ct := analysisContentType(c.ContentType); ct != "" {
			addSurfaceParam(acc.contentTypes, ct)
		}
		for name := range queryValues(c.URL) {
			addSurfaceParam(acc.queryParams, name)
		}
		_, reqHeaders := parseStoredHead(c.ReqHead)
		for _, name := range []string{"authorization", "cookie", "x-api-key"} {
			if headerFirst(reqHeaders, name) != "" {
				addSurfaceParam(acc.authHeaders, name)
			}
		}
		if len(c.ReqBody) > 0 && !c.ReqIncomplete && int64(len(c.ReqBody)) <= surfaceMaxBodyParse {
			ct := strings.ToLower(headerFirst(reqHeaders, "content-type"))
			extractSurfaceBodyParamNames(ct, c.ReqBody, acc.bodyParams)
		}
		if !c.RespIncomplete && len(c.RespBody) > 0 && analysisIsTextual(c.ContentType) {
			addSurfaceParam(acc.shapes, blindStructureHash(c.RespBody, c.ContentType))
		}
		return true
	})
	if scanErr != nil && !errors.Is(scanErr, context.Canceled) && !errors.Is(scanErr, context.DeadlineExceeded) {
		return SurfaceSummary{}, scanErr
	}
	routes := make([]SurfaceRoute, 0, len(byRoute))
	for _, acc := range byRoute {
		routes = append(routes, SurfaceRoute{
			Method: acc.method, Template: acc.template, Count: acc.count,
			Statuses:     sortedSurfaceInts(acc.statuses),
			ContentTypes: sortedSurfaceStrings(acc.contentTypes, 8),
			QueryParams:  sortedSurfaceStrings(acc.queryParams, surfaceMaxParams),
			BodyParams:   sortedSurfaceStrings(acc.bodyParams, surfaceMaxParams),
			AuthHeaders:  sortedSurfaceStrings(acc.authHeaders, 8),
			ResponseHash: sortedSurfaceStrings(acc.shapes, 4),
			SampleID:     acc.sampleID,
		})
	}
	slices.SortFunc(routes, func(a, b SurfaceRoute) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		if a.Template != b.Template {
			return strings.Compare(a.Template, b.Template)
		}
		return strings.Compare(a.Method, b.Method)
	})
	routeCount := len(routes)
	routeTruncated := false
	if len(routes) > limit {
		routes = routes[:limit]
		routeTruncated = true
	}
	displayHost := hostName
	if port != "" {
		displayHost = net.JoinHostPort(hostName, port)
	}
	result := SurfaceSummary{
		Host: displayHost, TaskID: opts.TaskID, Scanned: scanned,
		ScanTruncated: truncated, RouteCount: routeCount,
		RouteTruncated: routeTruncated, Routes: routes,
	}
	if truncated {
		result.Limitations = append(result.Limitations, "scan window truncated: route list may omit earlier traffic")
	}
	return result, nil
}

func addSurfaceParam(dst map[string]bool, raw string) {
	if len(dst) >= surfaceMaxParams {
		return
	}
	name := cleanAnalysisText(raw, surfaceMaxParamLen)
	if name != "" {
		dst[name] = true
	}
}

func extractSurfaceBodyParamNames(contentType string, body []byte, dst map[string]bool) {
	switch {
	case strings.Contains(contentType, "json"):
		var obj map[string]json.RawMessage
		if json.Unmarshal(body, &obj) == nil {
			for k := range obj {
				addSurfaceParam(dst, k)
			}
		}
	case strings.Contains(contentType, "application/x-www-form-urlencoded"):
		if vals, err := url.ParseQuery(string(body)); err == nil {
			for k := range vals {
				addSurfaceParam(dst, k)
			}
		}
	}
}

func sortedSurfaceInts(m map[int]bool) []int {
	if len(m) == 0 {
		return nil
	}
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sortedSurfaceStrings(m map[string]bool, max int) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}
