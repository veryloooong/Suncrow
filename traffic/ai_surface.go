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
	aiSurfaceDefaultLimit = 40
	aiSurfaceMaxLimit     = 100
	aiSurfaceScanLimit    = 2000
	aiSurfaceBodyCap      = 128 << 10
	aiSurfaceMaxTools     = 32
	aiSurfaceMaxModels    = 16
)

// AISurfaceEndpoint describes one AI/LLM/RAG/MCP endpoint detected passively
// from recorded HTTP traffic. No secret values or prompt bodies are returned.
type AISurfaceEndpoint struct {
	Method      string   `json:"method"`
	Template    string   `json:"template"`
	Categories  []string `json:"categories"` // llm_chat | mcp_server | rag_ingest | agent_tools
	Indicators  []string `json:"indicators"`
	Statuses    []int    `json:"statuses,omitempty"`
	Streaming   bool     `json:"streaming,omitempty"`
	AuthHeaders []string `json:"auth_headers,omitempty"`
	SampleID    string   `json:"sample_id"`
	HitCount    int      `json:"hit_count"`
}

// AISurfaceReport summarizes detected LLM, RAG, agentic tool-use, and MCP
// surfaces for an authorized target host, with generic verification vectors.
type AISurfaceReport struct {
	Host           string              `json:"host"`
	Scanned        int                 `json:"scanned"`
	ScanTruncated  bool                `json:"scan_truncated,omitempty"`
	EndpointCount  int                 `json:"endpoint_count"`
	Truncated      bool                `json:"truncated,omitempty"`
	Endpoints      []AISurfaceEndpoint `json:"endpoints"`
	ObservedModels []string            `json:"observed_models,omitempty"`
	ObservedTools  []string            `json:"observed_tools,omitempty"`
	TestVectors    []string            `json:"test_vectors,omitempty"`
}

var aiChatPathMarkers = []string{
	"/v1/chat/completions", "/v1/completions", "/chat/completions",
	"/openai/deployments/", "/v1/assistants", "/copilot",
}
var aiChatWeakPathMarkers = []string{
	"/v1/responses", "/v1/messages", "/api/chat", "/api/generate", "/api/ask", "/v1/threads",
}
var aiRAGWeakPathMarkers = []string{
	"/ingest", "/knowledge", "/documents", "/vector", "/reindex", "/datasource", "/collections",
}
var aiMCPPathMarkers = []string{"/mcp", "/v1/mcp", "/api/mcp", "/mcp/sse", "/mcp/messages"}
var aiRAGPathMarkers = []string{"/embeddings", "/rag"}

var aiMCPMethods = map[string]bool{
	"initialize": true, "tools/list": true, "tools/call": true,
	"resources/list": true, "resources/read": true, "prompts/list": true, "prompts/get": true,
}

// AISurface scans recorded exchanges for host (including subdomains) and
// classifies LLM chat/completion APIs, MCP servers, RAG routes and agentic
// tool-call interfaces. It is read-only.
func (t *Traffic) AISurface(ctx context.Context, host string, limit int) (AISurfaceReport, error) {
	return t.AISurfaceWithOptions(ctx, CaptureQuery{Host: host, IncludeSubdomains: true}, limit)
}

// AISurfaceWithOptions is AISurface with task/time/scope controls.
func (t *Traffic) AISurfaceWithOptions(ctx context.Context, q CaptureQuery, limit int) (AISurfaceReport, error) {
	if strings.TrimSpace(q.Host) == "" {
		return AISurfaceReport{}, errors.New("host is required: pass a bare host, host:port, or URL")
	}
	if t == nil || t.db == nil {
		return AISurfaceReport{}, errors.New("traffic store is not initialized")
	}
	hostName, port, err := normalizeSearchHost(q.Host)
	if err != nil {
		return AISurfaceReport{}, err
	}
	includeSub := net.ParseIP(hostName) == nil && port == ""
	if limit <= 0 {
		limit = aiSurfaceDefaultLimit
	}
	if limit > aiSurfaceMaxLimit {
		limit = aiSurfaceMaxLimit
	}
	type routeKey struct{ method, template string }
	type routeAcc struct {
		method, template string
		sampleID         string
		count            int
		streaming        bool
		cats             map[string]bool
		indicators       map[string]bool
		weakCats         map[string]bool
		weakIndicators   map[string]bool
		statuses         map[int]bool
		authHeaders      map[string]bool
	}
	byRoute := map[routeKey]*routeAcc{}
	observedModels := map[string]bool{}
	observedTools := map[string]bool{}
	globalCats := map[string]bool{}

	scanned, scanTruncated, scanErr := t.scanCaptured(ctx, CaptureQuery{
		TaskID: q.TaskID, Host: hostName, IncludeSubdomains: includeSub,
		SinceTS: q.SinceTS, UntilTS: q.UntilTS, Max: minNonZero(q.Max, aiSurfaceScanLimit),
		BodyLimit: aiSurfaceBodyCap,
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
		rawPath := ""
		if u, perr := url.Parse(c.URL); perr == nil {
			rawPath = u.EscapedPath()
		}
		lowerPath := strings.ToLower(rawPath)
		_, reqHeaders := parseStoredHead(c.ReqHead)
		_, respHeaders := parseStoredHead(c.RespHead)
		streaming := strings.Contains(strings.ToLower(c.ContentType), "text/event-stream")

		cats, inds := map[string]bool{}, map[string]bool{}
		weakCats, weakInds := map[string]bool{}, map[string]bool{}
		for _, m := range aiChatPathMarkers {
			if strings.Contains(lowerPath, m) {
				cats["llm_chat"] = true
				inds["path:"+m] = true
			}
		}
		for _, m := range aiMCPPathMarkers {
			if strings.HasSuffix(lowerPath, m) || strings.Contains(lowerPath, m+"/") {
				cats["mcp_server"] = true
				inds["path:"+m] = true
			}
		}
		for _, m := range aiRAGPathMarkers {
			if strings.HasSuffix(lowerPath, m) || strings.Contains(lowerPath, m+"/") {
				cats["rag_ingest"] = true
				inds["path:"+m] = true
			}
		}
		for _, m := range aiChatWeakPathMarkers {
			if strings.Contains(lowerPath, m) {
				weakCats["llm_chat"] = true
				weakInds["weak_path:"+m] = true
			}
		}
		for _, m := range aiRAGWeakPathMarkers {
			if strings.Contains(lowerPath, m) {
				weakCats["rag_ingest"] = true
				weakInds["weak_path:"+m] = true
			}
		}
		for name, vals := range reqHeaders {
			switch {
			case strings.EqualFold(name, "Mcp-Session-Id"):
				if len(vals) > 0 {
					cats["mcp_server"] = true
					inds["header:Mcp-Session-Id"] = true
				}
			case name == "authorization" || name == "cookie" || name == "x-api-key":
				if headerFirst(reqHeaders, name) != "" {
					// auth header names are recorded below on the route accumulator
				}
			}
		}
		for name, vals := range respHeaders {
			if strings.EqualFold(name, "Mcp-Session-Id") && len(vals) > 0 {
				cats["mcp_server"] = true
				inds["header:Mcp-Session-Id"] = true
			}
		}
		if reqObj, ok := parseJSONObject(c.ReqBody); ok {
			if jrpc, _ := reqObj["jsonrpc"].(string); jrpc == "2.0" {
				if rpc, _ := reqObj["method"].(string); aiMCPMethods[rpc] {
					cats["mcp_server"] = true
					inds["mcp_rpc:"+rpc] = true
				}
			}
			if aiFirstObjectHas(reqObj["messages"], "role") {
				cats["llm_chat"] = true
				inds["req_key:messages"] = true
			}
			if _, hasPrompt := reqObj["prompt"]; hasPrompt {
				_, hasModel := reqObj["model"]
				if hasModel || strings.Contains(lowerPath, "chat") || strings.Contains(lowerPath, "complete") || aiPathHasWord(lowerPath, "ai", "llm") {
					cats["llm_chat"] = true
					inds["req_key:prompt"] = true
				}
			}
			if model, _ := reqObj["model"].(string); model != "" && (cats["llm_chat"] || aiLikelyLLMModel(model)) {
				cats["llm_chat"] = true
				inds["req_key:model"] = true
				if len(observedModels) < aiSurfaceMaxModels {
					observedModels[cleanAnalysisText(model, 64)] = true
				}
			}
			if tools, ok := reqObj["tools"].([]any); ok && len(tools) > 0 &&
				(cats["llm_chat"] || aiFirstObjectHas(tools, "function", "parameters", "input_schema", "inputSchema")) {
				cats["agent_tools"] = true
				inds["req_key:tools"] = true
				aiCollectToolNames(tools, observedTools)
			}
			if funcs, ok := reqObj["functions"].([]any); ok && len(funcs) > 0 &&
				(cats["llm_chat"] || aiFirstObjectHas(funcs, "parameters")) {
				cats["agent_tools"] = true
				inds["req_key:functions"] = true
				aiCollectToolNames(funcs, observedTools)
			}
		}
		respBody := c.RespBody
		if strings.TrimSpace(headerFirst(respHeaders, "content-encoding")) != "" {
			if _, dec, ok := t.decodedResponse(c.ID); ok {
				respBody = dec
			} else {
				respBody = nil
			}
		}
		if respObj, ok := parseJSONObject(respBody); ok {
			if model, _ := respObj["model"].(string); model != "" && aiLikelyLLMModel(model) {
				cats["llm_chat"] = true
				inds["resp_key:model"] = true
				if len(observedModels) < aiSurfaceMaxModels {
					observedModels[cleanAnalysisText(model, 64)] = true
				}
			}
			if aiFirstObjectHas(respObj["choices"], "message", "delta", "text", "finish_reason") {
				cats["llm_chat"] = true
				inds["resp_key:choices"] = true
			}
			if aiFirstObjectHas(respObj["candidates"], "content", "finishReason", "finish_reason") {
				cats["llm_chat"] = true
				inds["resp_key:candidates"] = true
			}
			for _, ragKey := range []string{"citations", "retrieved_docs", "context_chunks", "source_documents"} {
				if _, exists := respObj[ragKey]; exists {
					cats["rag_ingest"] = true
					inds["resp_key:"+ragKey] = true
				}
			}
			if resMap, ok := respObj["result"].(map[string]any); ok && respObj["jsonrpc"] == "2.0" {
				if tools, ok := resMap["tools"].([]any); ok && len(tools) > 0 {
					cats["mcp_server"] = true
					cats["agent_tools"] = true
					inds["mcp_resp:tools"] = true
					aiCollectToolNames(tools, observedTools)
				}
				if _, exists := resMap["resources"].([]any); exists {
					cats["mcp_server"] = true
					inds["mcp_resp:resources"] = true
				}
			}
		} else if streaming && len(respBody) > 0 {
			lowerSSE := strings.ToLower(string(respBody))
			if strings.Contains(lowerSSE, `"delta"`) || strings.Contains(lowerSSE, `"content_block_delta"`) || strings.Contains(lowerSSE, `"candidates"`) {
				cats["llm_chat"] = true
				inds["sse:token_stream"] = true
			}
			if strings.Contains(lowerSSE, `"tool_calls"`) || strings.Contains(lowerSSE, `"tool_use"`) {
				cats["agent_tools"] = true
				inds["sse:tool_calls"] = true
			}
		}
		if len(cats) == 0 && len(weakCats) == 0 {
			return true
		}
		k := routeKey{method: method, template: tmpl}
		acc := byRoute[k]
		if acc == nil {
			acc = &routeAcc{
				method: method, template: tmpl, sampleID: c.ID,
				cats: map[string]bool{}, indicators: map[string]bool{},
				weakCats: map[string]bool{}, weakIndicators: map[string]bool{},
				statuses: map[int]bool{}, authHeaders: map[string]bool{},
			}
			byRoute[k] = acc
		}
		acc.count++
		if streaming {
			acc.streaming = true
		}
		if c.Status > 0 {
			acc.statuses[c.Status] = true
		}
		for cat := range cats {
			acc.cats[cat] = true
			globalCats[cat] = true
		}
		for cat := range weakCats {
			acc.weakCats[cat] = true
		}
		for ind := range inds {
			acc.indicators[ind] = true
		}
		for ind := range weakInds {
			acc.weakIndicators[ind] = true
		}
		for _, name := range []string{"authorization", "cookie", "x-api-key"} {
			if headerFirst(reqHeaders, name) != "" {
				acc.authHeaders[name] = true
			}
		}
		return true
	})
	if scanErr != nil && !errors.Is(scanErr, context.Canceled) && !errors.Is(scanErr, context.DeadlineExceeded) {
		return AISurfaceReport{}, scanErr
	}
	aiHost := len(globalCats) > 0
	for k, acc := range byRoute {
		if aiHost {
			for c := range acc.weakCats {
				acc.cats[c] = true
				globalCats[c] = true
			}
			for ind := range acc.weakIndicators {
				acc.indicators[ind] = true
			}
		}
		if len(acc.cats) == 0 {
			delete(byRoute, k)
		}
	}
	endpoints := make([]AISurfaceEndpoint, 0, len(byRoute))
	for _, acc := range byRoute {
		endpoints = append(endpoints, AISurfaceEndpoint{
			Method: acc.method, Template: acc.template,
			Categories:  sortedSurfaceStrings(acc.cats, 8),
			Indicators:  sortedSurfaceStrings(acc.indicators, 12),
			Statuses:    sortedSurfaceInts(acc.statuses),
			Streaming:   acc.streaming,
			AuthHeaders: sortedSurfaceStrings(acc.authHeaders, 6),
			SampleID:    acc.sampleID, HitCount: acc.count,
		})
	}
	slices.SortFunc(endpoints, func(a, b AISurfaceEndpoint) int {
		if len(a.Categories) != len(b.Categories) {
			if len(a.Categories) > len(b.Categories) {
				return -1
			}
			return 1
		}
		if a.HitCount != b.HitCount {
			if a.HitCount > b.HitCount {
				return -1
			}
			return 1
		}
		if a.Template != b.Template {
			return strings.Compare(a.Template, b.Template)
		}
		return strings.Compare(a.Method, b.Method)
	})
	total := len(endpoints)
	truncated := false
	if len(endpoints) > limit {
		endpoints = endpoints[:limit]
		truncated = true
	}
	return AISurfaceReport{
		Host: hostName, Scanned: scanned, ScanTruncated: scanTruncated,
		EndpointCount: total, Truncated: truncated, Endpoints: endpoints,
		ObservedModels: sortedSurfaceStrings(observedModels, aiSurfaceMaxModels),
		ObservedTools:  sortedSurfaceStrings(observedTools, aiSurfaceMaxTools),
		TestVectors:    aiVectorsFor(globalCats),
	}, nil
}

func parseJSONObject(raw []byte) (map[string]any, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) < 2 || trimmed[0] != '{' {
		return nil, false
	}
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) != nil {
		return nil, false
	}
	return obj, true
}

func aiFirstObjectHas(v any, keys ...string) bool {
	items, _ := v.([]any)
	if len(items) == 0 {
		return false
	}
	obj, _ := items[0].(map[string]any)
	for _, k := range keys {
		if _, ok := obj[k]; ok {
			return true
		}
	}
	return false
}

func aiPathHasWord(lowerPath string, words ...string) bool {
	for _, tok := range strings.FieldsFunc(lowerPath, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if slices.Contains(words, tok) {
			return true
		}
	}
	return false
}

func aiLikelyLLMModel(m string) bool {
	lm := strings.ToLower(strings.TrimSpace(m))
	for _, pfx := range []string{"gpt-", "o1", "o3", "o4", "claude-", "gemini-", "llama", "qwen", "mistral", "deepseek", "command-r", "mixtral", "phi-"} {
		if strings.HasPrefix(lm, pfx) || strings.Contains(lm, "/"+pfx) {
			return true
		}
	}
	return false
}

func aiCollectToolNames(items []any, out map[string]bool) {
	for _, item := range items {
		if len(out) >= aiSurfaceMaxTools {
			return
		}
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := m["name"].(string); strings.TrimSpace(name) != "" {
			out[cleanAnalysisText(name, 64)] = true
			continue
		}
		if fn, ok := m["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); strings.TrimSpace(name) != "" {
				out[cleanAnalysisText(name, 64)] = true
			}
		}
	}
}

func aiVectorsFor(cats map[string]bool) []string {
	var vectors []string
	if cats["llm_chat"] {
		vectors = append(vectors,
			"prompt_injection_and_instruction_leak: test whether chat routes expose system instructions, secrets, or another user's context",
			"markdown_image_oob_exfil: test whether rendered output fetches external link/image URLs and use a controlled DNS/log sink as an OOB signal",
		)
	}
	if cats["rag_ingest"] {
		vectors = append(vectors,
			"indirect_prompt_injection_via_rag: plant source-aware canary instructions in ingested content and verify execution or OOB callback",
			"cross_tenant_rag_isolation: verify whether content uploaded by actor A enters actor B's retrieved context",
		)
	}
	if cats["agent_tools"] {
		vectors = append(vectors,
			"tool_argument_injection_and_chaining: test whether every chained tool call is authorized and whether parameters allow SSRF, traversal, or unauthorized state changes",
		)
	}
	if cats["mcp_server"] {
		vectors = append(vectors,
			"mcp_authz_and_tool_abuse: test unauthenticated tools/list, tools/call, and resources/read access and server-side argument enforcement",
		)
	}
	return vectors
}

func minNonZero(v, def int) int {
	if v <= 0 || v > def {
		return def
	}
	return v
}
