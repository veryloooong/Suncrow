package traffic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

func trafficJSONTool(name, description string, schema map[string]any, run func(context.Context, json.RawMessage) (any, error)) actool.CoreTool {
	return actool.Build(actool.Spec{
		Name:        name,
		Description: description,
		Schema:      schema,
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.Allowed()
		},
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			out, err := run(ctx, in)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			raw, _ := json.Marshal(out)
			return actool.Text(string(raw)), nil
		},
	})
}

func (t *Traffic) analysisTools() []actool.CoreTool {
	surface := trafficJSONTool("traffic_surface",
		"Summarize already-recorded HTTP traffic for a host grouped by (method, url_template). Returns route hit counts, status codes, content types, query/body parameter names, observed auth header names, response structure hashes and one sample exchange ID per route. Read-only: sends no network requests and never returns parameter, cookie or credential values.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":  map[string]any{"type": "string", "description": "host to summarize (required; bare host, host:port, or URL)"},
				"limit": map[string]any{"type": "integer", "description": "maximum routes to return (default 50, max 200)"},
			},
			"required": []any{"host"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				Host  string `json:"host"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			return t.Surface(ctx, a.Host, a.Limit)
		})

	signals := trafficJSONTool("traffic_signals",
		"Scan already-recorded traffic for one host with deterministic passive detectors: CORS misconfiguration, weak JWT headers, session cookie flag gaps, exposed source maps, high-confidence secret shapes, error/stack disclosure, and reflected query parameters. Returns bounded leads with sample exchange IDs and limitations; it sends no network requests and is never a finding or proof. Treat every lead as unverified until a worker confirms it via normal traffic/evidence review.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":               map[string]any{"type": "string", "description": "host to scan (required; bare host, host:port, or URL)"},
				"limit":              map[string]any{"type": "integer", "description": "maximum leads (default 30, max 100)"},
				"include_subdomains": map[string]any{"type": "boolean", "description": "also scan recorded subdomains of a bare domain host"},
			},
			"required": []any{"host"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				Host              string `json:"host"`
				Limit             int    `json:"limit"`
				IncludeSubdomains bool   `json:"include_subdomains"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			return t.SignalsWithOptions(ctx, SignalOptions{Host: a.Host, Limit: a.Limit, IncludeSubdomains: a.IncludeSubdomains})
		})

	accessGaps := trafficJSONTool("traffic_access_gaps",
		"Reconstruct opaque request identities from already-recorded Authorization, X-API-Key and session cookies and report routes whose authorization surface was only partially exercised (anonymous success alongside other identities, refused-only routes, object-like routes successful for only one identity). Emits opaque labels and counts only, never credential values, and never declares a route clean or vulnerable.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":               map[string]any{"type": "string", "description": "host to analyze (required; bare host, host:port, or URL)"},
				"limit":              map[string]any{"type": "integer", "description": "maximum leads (default 30, max 100)"},
				"include_subdomains": map[string]any{"type": "boolean", "description": "also scan recorded subdomains of a bare domain host"},
			},
			"required": []any{"host"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				Host              string `json:"host"`
				Limit             int    `json:"limit"`
				IncludeSubdomains bool   `json:"include_subdomains"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			return t.AccessGaps(ctx, SignalOptions{Host: a.Host, Limit: a.Limit, IncludeSubdomains: a.IncludeSubdomains})
		})

	objectFlow := trafficJSONTool("traffic_object_flow",
		"Correlate object identifiers returned by 2xx responses with identifiers later consumed in request paths, query parameters or bodies on recorded traffic for a host (including subdomains). Ranks cross-actor overlap and untested-actor leads for BOLA/IDOR follow-up with sample exchange IDs and opaque actor labels only. Read-only; never proves ownership or authorization, and never returns credentials.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":  map[string]any{"type": "string", "description": "host to analyze (required; bare host, host:port, or URL)"},
				"limit": map[string]any{"type": "integer", "description": "maximum candidates (default 30, max 100)"},
			},
			"required": []any{"host"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				Host  string `json:"host"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			return t.ObjectFlow(ctx, a.Host, a.Limit)
		})

	aiSurface := trafficJSONTool("traffic_ai_surface",
		"Passively detect AI/LLM chat, RAG, agentic tool-call and MCP endpoints in already-recorded traffic for a host (including subdomains). Returns route categories, observed model/tool names, streaming flags, auth header names, sample exchange IDs and generic verification vectors. Read-only; emits no prompt bodies, credentials or secret values.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":  map[string]any{"type": "string", "description": "host to analyze (required; bare host, host:port, or URL)"},
				"limit": map[string]any{"type": "integer", "description": "maximum endpoints (default 40, max 100)"},
			},
			"required": []any{"host"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				Host  string `json:"host"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			return t.AISurface(ctx, a.Host, a.Limit)
		})

	blindDiff := trafficJSONTool("traffic_blind_diff",
		"Compare already-recorded baseline, probe and optional false-condition exchanges for a boolean/timing blind oracle (status, length, JSON/HTML structure hash, token similarity, de-jittered timing, optional canary reflection). Returns a lead with limitations; incomplete responses disable the boolean oracle. Read-only: sends no requests and never turns the result into a finding.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"baseline_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "control exchange IDs (repeated benign response)"},
				"probe_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "true-condition exchange IDs"},
				"false_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "optional false-condition exchange IDs for a boolean oracle"},
				"canary":       map[string]any{"type": "string", "description": "optional unique canary string to look for in responses"},
			},
			"required": []any{"baseline_ids", "probe_ids"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var req BlindDiffRequest
			if err := json.Unmarshal(in, &req); err != nil {
				return nil, err
			}
			return t.DiffBlind(ctx, req)
		})

	identityDiff := trafficJSONTool("traffic_identity_diff",
		"Compare two recorded exchanges that differ by identity/credential or object ID: reports whether request method/URL/headers/body match, whether credentials are the same, whether response bodies are equal, and structural JSON field paths that differ (paths only, never values). Read-only evidence comparison; different responses do not prove unauthorized access.",
		map[string]any{
			"type": "object",
			"properties": map[string]any{
				"baseline_id":   map[string]any{"type": "string", "description": "baseline exchange ID"},
				"comparison_id": map[string]any{"type": "string", "description": "exchange ID to compare against the baseline"},
			},
			"required": []any{"baseline_id", "comparison_id"},
		}, func(ctx context.Context, in json.RawMessage) (any, error) {
			var a struct {
				BaselineID   string `json:"baseline_id"`
				ComparisonID string `json:"comparison_id"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return nil, err
			}
			if strings.TrimSpace(a.BaselineID) == "" || strings.TrimSpace(a.ComparisonID) == "" {
				return nil, fmt.Errorf("baseline_id and comparison_id are required")
			}
			return t.DiffIdentity(ctx, a.BaselineID, a.ComparisonID)
		})

	return []actool.CoreTool{surface, signals, accessGaps, objectFlow, aiSurface, blindDiff, identityDiff}
}

// AnalysisToolNames returns the read-only traffic analysis tools that should be
// available to planning/verification agents as well as workers.
func AnalysisToolNames() []string {
	return []string{
		"traffic_surface", "traffic_signals", "traffic_access_gaps",
		"traffic_object_flow", "traffic_ai_surface", "traffic_blind_diff", "traffic_identity_diff",
	}
}
