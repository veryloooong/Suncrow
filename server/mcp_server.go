package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/assetplane"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/scan"
)

const (
	mcpServerPath      = "/api/mcp/server"
	mcpDefaultProtocol = "2025-06-18"
	mcpMaxRequestBytes = 2 << 20
	mcpMaxResponseSize = 4 << 20
	mcpMaxArrayItems   = 200
	mcpMaxStringRunes  = 4096
)

var mcpSupportedProtocols = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// mcpServer serves a stateless, read-only MCP Streamable HTTP endpoint. It
// reuses the console's bearer-token auth: every request is a normal /api/
// request, so a disabled user, revoked session or password change invalidates
// MCP access immediately. Tools never mutate data.
func (s *Server) mcpServer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.denyMCPBySource(w, r) {
		return
	}
	switch r.Method {
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		// Streamable HTTP clients may probe GET for an SSE stream. This server is
		// stateless and returns one JSON response per POST, so GET is not offered.
		w.Header().Set("Allow", "POST, DELETE")
		writeErr(w, http.StatusMethodNotAllowed, "MCP server is stateless; use POST")
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "POST, DELETE")
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, mcpMaxRequestBytes))
	dec.UseNumber()
	var req mcpRPCRequest
	if err := dec.Decode(&req); err != nil {
		mcpWriteError(w, nil, -32700, "parse error", err.Error())
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			mcpWriteError(w, nil, -32700, "parse error", "multiple JSON values in request body")
		} else {
			mcpWriteError(w, nil, -32700, "parse error", err.Error())
		}
		return
	}
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		mcpWriteError(w, req.ID, -32600, "invalid request", "jsonrpc must be 2.0")
		return
	}
	if strings.TrimSpace(req.Method) == "" {
		mcpWriteError(w, req.ID, -32600, "invalid request", "method is required")
		return
	}

	// JSON-RPC notifications carry no id and must not produce a response body.
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = mcpDecodeArgs(req.Params, &params)
		w.Header().Set("Mcp-Session-Id", mcpSessionID())
		mcpWriteResult(w, req.ID, map[string]any{
			"protocolVersion": mcpNegotiateProtocol(params.ProtocolVersion),
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "suncrow",
				"version": BuildVersion,
			},
			"instructions": "Suncrow read-only MCP server. Query companies, assets, asset families, scan jobs and findings. " +
				"All tools are read-only; sensitive values are redacted and large fields are truncated. " +
				"Use suncrow_list_companies to discover company_id values before filtering assets.",
		})
	case "ping":
		mcpWriteResult(w, req.ID, map[string]any{})
	case "tools/list":
		mcpWriteResult(w, req.ID, map[string]any{"tools": mcpToolDefs()})
	case "tools/call":
		s.mcpToolsCall(w, r, req)
	default:
		mcpWriteError(w, req.ID, -32601, "method not found", req.Method)
	}
}

func (s *Server) mcpToolsCall(w http.ResponseWriter, r *http.Request, req mcpRPCRequest) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := mcpDecodeArgs(req.Params, &params); err != nil {
		mcpWriteError(w, req.ID, -32602, "invalid params", err.Error())
		return
	}
	params.Name = strings.TrimSpace(params.Name)
	if params.Name == "" {
		mcpWriteError(w, req.ID, -32602, "invalid params", "tool name is required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	principal := s.requestPrincipal(r)
	result, err := s.mcpCallTool(ctx, principal, params.Name, params.Arguments)
	if err != nil {
		s.recordMCPAudit(r, principal, params.Name, err)
		mcpWriteResult(w, req.ID, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "error: " + err.Error()}},
			"isError": true,
		})
		return
	}

	text, normalized, err := mcpEncodeResult(result)
	if err != nil {
		s.recordMCPAudit(r, principal, params.Name, err)
		mcpWriteResult(w, req.ID, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "error: " + err.Error()}},
			"isError": true,
		})
		return
	}
	s.recordMCPAudit(r, principal, params.Name, nil)
	mcpWriteResult(w, req.ID, map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": text}},
		"structuredContent": normalized,
		"isError":           false,
	})
}

func (s *Server) mcpCallTool(ctx context.Context, principal *Principal, name string, args json.RawMessage) (any, error) {
	switch name {
	case "suncrow_list_companies":
		return s.mcpListCompanies(args)
	case "suncrow_asset_overview":
		return s.mcpAssetOverview(args)
	case "suncrow_search_assets":
		return s.mcpSearchAssets(args)
	case "suncrow_get_asset_context":
		return s.mcpGetAssetContext(args)
	case "suncrow_list_asset_families":
		return s.mcpListAssetFamilies(ctx, args)
	case "suncrow_get_asset_family":
		return s.mcpGetAssetFamily(ctx, args)
	case "suncrow_asset_plane_overview":
		return s.mcpAssetPlaneOverview(args, principal)
	case "suncrow_search_asset_plane":
		return s.mcpSearchAssetPlane(args, principal)
	case "suncrow_get_asset_plane_item":
		return s.mcpGetAssetPlaneItem(args, principal)
	case "suncrow_list_scan_jobs":
		return s.mcpListScanJobs(args)
	case "suncrow_get_scan_job":
		return s.mcpGetScanJob(args)
	case "suncrow_get_scan_diff":
		return s.mcpGetScanDiff(args)
	case "suncrow_list_findings":
		return s.mcpListFindings(args)
	case "suncrow_get_finding":
		return s.mcpGetFinding(args)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func (s *Server) mcpListCompanies(args json.RawMessage) (any, error) {
	var in struct {
		Search string `json:"search"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	cs := s.companyStore()
	if cs == nil {
		return nil, errors.New("database unavailable")
	}
	companies, err := cs.ListCompanies()
	if err != nil {
		return nil, err
	}
	search := strings.ToLower(strings.TrimSpace(in.Search))
	type companyOut struct {
		ID         int64    `json:"id"`
		Name       string   `json:"name"`
		AssetCount int      `json:"asset_count"`
		Scope      []string `json:"scope"`
	}
	out := make([]companyOut, 0, len(companies))
	for _, c := range companies {
		if search != "" && !strings.Contains(strings.ToLower(c.Name), search) {
			continue
		}
		scope := make([]string, 0, len(c.Scope))
		for _, rule := range c.Scope {
			scope = append(scope, rule.Raw)
		}
		out = append(out, companyOut{ID: c.ID, Name: c.Name, AssetCount: c.AssetCount, Scope: scope})
	}
	return map[string]any{"count": len(out), "companies": out}, nil
}

func (s *Server) mcpAssetOverview(args json.RawMessage) (any, error) {
	var in struct {
		CompanyID  int64 `json:"company_id"`
		Unassigned bool  `json:"unassigned"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.Unassigned && in.CompanyID > 0 {
		return nil, errors.New("unassigned and company_id are mutually exclusive")
	}
	as := s.assetStore()
	if as == nil {
		return nil, errors.New("database unavailable")
	}
	overview, err := as.Overview(in.CompanyID, in.Unassigned)
	if err != nil {
		return nil, err
	}
	return overview, nil
}

func (s *Server) mcpSearchAssets(args json.RawMessage) (any, error) {
	var in struct {
		DSL        string `json:"dsl"`
		Type       string `json:"type"`
		CompanyID  int64  `json:"company_id"`
		TaskID     int64  `json:"task_id"`
		Unassigned bool   `json:"unassigned"`
		Quality    string `json:"quality"`
		Limit      int    `json:"limit"`
		Offset     int    `json:"offset"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.DSL = strings.TrimSpace(in.DSL)
	in.Type = strings.TrimSpace(in.Type)
	if in.DSL == "" && in.CompanyID == 0 && in.TaskID == 0 && in.Type == "" {
		return nil, errors.New("provide dsl, company_id, task_id or type; unconditional full-table queries are not allowed")
	}
	if in.Unassigned && in.CompanyID > 0 {
		return nil, errors.New("unassigned and company_id are mutually exclusive")
	}
	if in.Type == "" && in.DSL == "" {
		in.Type = "root_domain"
	}
	limit := mcpClampInt(in.Limit, 20, 1, 100)
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}

	q := url.Values{}
	if in.DSL != "" {
		q.Set("dsl", in.DSL)
	}
	if in.Type != "" {
		q.Set("type", in.Type)
	}
	if in.CompanyID > 0 {
		q.Set("company_id", strconv.FormatInt(in.CompanyID, 10))
	}
	if in.TaskID > 0 {
		q.Set("task_id", strconv.FormatInt(in.TaskID, 10))
	}
	if in.Unassigned {
		q.Set("unassigned", "1")
	}
	if in.Quality != "" {
		q.Set("quality", in.Quality)
	}
	aq, err := parseAssetListQuery(q)
	if err != nil {
		return nil, err
	}
	as := s.assetStore()
	if as == nil {
		return nil, errors.New("database unavailable")
	}
	assets, total, err := queryAssetList(as, aq, limit, offset)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"count":  len(assets),
		"total":  total,
		"offset": offset,
		"assets": assets,
	}, nil
}

func (s *Server) mcpGetAssetContext(args json.RawMessage) (any, error) {
	var in struct {
		ID    int64   `json:"id"`
		IDs   []int64 `json:"ids"`
		DSL   string  `json:"dsl"`
		Limit int     `json:"limit"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	limit := mcpClampInt(in.Limit, 5, 1, 20)
	as := s.assetStore()
	if as == nil {
		return nil, errors.New("database unavailable")
	}

	var assets []*db.Asset
	var err error
	switch {
	case in.ID > 0:
		assets, err = as.GetByIDs([]int64{in.ID})
	case len(in.IDs) > 0:
		ids := mcpUniquePositiveIDs(in.IDs, limit)
		if len(ids) == 0 {
			return nil, errors.New("ids must contain positive asset ids")
		}
		assets, err = as.GetByIDs(ids)
	case strings.TrimSpace(in.DSL) != "":
		assets, err = as.QueryDSL(strings.TrimSpace(in.DSL), "", 0, limit, 0)
	default:
		return nil, errors.New("id, ids or dsl is required")
	}
	if err != nil {
		return nil, err
	}
	if len(assets) > limit {
		assets = assets[:limit]
	}

	type contextItem struct {
		Asset            *db.Asset                 `json:"asset"`
		Collection       *db.AssetCollection       `json:"collection"`
		Provenance       []db.AssetProvenance      `json:"provenance"`
		ScanHistory      []db.AssetScanHistoryItem `json:"scan_history,omitempty"`
		ScanHistoryTotal int                       `json:"scan_history_total,omitempty"`
		Gaps             []string                  `json:"gaps"`
	}
	items := make([]contextItem, 0, len(assets))
	for _, asset := range assets {
		collection, err := as.GetAssetCollection(asset.ID)
		if err != nil {
			return nil, fmt.Errorf("asset %d collection: %w", asset.ID, err)
		}
		provenance, err := as.ListAssetProvenance(asset.ID)
		if err != nil {
			return nil, fmt.Errorf("asset %d provenance: %w", asset.ID, err)
		}
		history, historyTotal, err := as.ListAssetScanHistory(asset.ID, 10, 0)
		if err != nil {
			return nil, fmt.Errorf("asset %d scan history: %w", asset.ID, err)
		}
		items = append(items, contextItem{
			Asset:            asset,
			Collection:       collection,
			Provenance:       provenance,
			ScanHistory:      history,
			ScanHistoryTotal: historyTotal,
			Gaps:             mcpAssetCollectionGaps(asset, collection),
		})
	}
	return map[string]any{"count": len(items), "assets": items}, nil
}

func (s *Server) mcpListAssetFamilies(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
		Query      string `json:"q"`
		Limit      int    `json:"limit"`
		Offset     int    `json:"offset"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.Unassigned && in.CompanyID > 0 {
		return nil, errors.New("unassigned and company_id are mutually exclusive")
	}
	limit := mcpClampInt(in.Limit, 50, 1, 200)
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}
	as := s.assetStore()
	if as == nil {
		return nil, errors.New("database unavailable")
	}
	families, total, err := as.ListAssetFamilies(ctx, in.CompanyID, in.Unassigned, in.Query, limit, offset)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"count":    len(families),
		"total":    total,
		"offset":   offset,
		"families": families,
	}, nil
}

func (s *Server) mcpGetAssetFamily(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		RootDomain string `json:"root_domain"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
		PerType    int    `json:"per_type"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.Unassigned && in.CompanyID > 0 {
		return nil, errors.New("unassigned and company_id are mutually exclusive")
	}
	root := strings.TrimSpace(in.RootDomain)
	if root == "" {
		return nil, errors.New("root_domain is required")
	}
	normalized, err := db.NormalizeAssetDomain(root)
	if err != nil {
		return nil, fmt.Errorf("invalid root_domain: %w", err)
	}
	perType := mcpClampInt(in.PerType, 50, 1, 200)
	as := s.assetStore()
	if as == nil {
		return nil, errors.New("database unavailable")
	}
	family, err := as.GetAssetFamily(ctx, in.CompanyID, in.Unassigned, normalized, perType)
	if err != nil {
		return nil, err
	}
	return map[string]any{"family": family}, nil
}

func (s *Server) mcpListScanJobs(args json.RawMessage) (any, error) {
	var in struct {
		Status        string `json:"status"`
		Origin        string `json:"origin"`
		TargetSource  string `json:"target_source"`
		NodePlacement string `json:"node_placement"`
		NodeID        int64  `json:"node_id"`
		ScheduleID    int64  `json:"schedule_id"`
		CompanyID     int64  `json:"company_id"`
		TaskID        int64  `json:"task_id"`
		Limit         int    `json:"limit"`
		Offset        int    `json:"offset"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	limit := mcpClampInt(in.Limit, 20, 1, 100)
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}
	store := s.scanStore()
	if store == nil {
		return nil, errors.New("database unavailable")
	}
	jobs, total, err := store.ListScanJobs(scan.JobFilter{
		Status:        strings.TrimSpace(in.Status),
		Origin:        strings.TrimSpace(in.Origin),
		TargetSource:  strings.TrimSpace(in.TargetSource),
		NodePlacement: strings.TrimSpace(in.NodePlacement),
		NodeID:        in.NodeID,
		ScheduleID:    in.ScheduleID,
		CompanyID:     in.CompanyID,
		TaskID:        in.TaskID,
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(jobs))
	for _, job := range jobs {
		ids = append(ids, job.ID)
	}
	progress, err := store.ScanJobProgress(ids)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"count":    len(jobs),
		"total":    total,
		"offset":   offset,
		"jobs":     jobs,
		"progress": progress,
	}, nil
}

func (s *Server) mcpGetScanJob(args json.RawMessage) (any, error) {
	var in struct {
		ID                  int64 `json:"id"`
		IncludeSteps        *bool `json:"include_steps"`
		IncludeWorkItems    bool  `json:"include_work_items"`
		IncludeObservations bool  `json:"include_observations"`
		IncludeCandidates   bool  `json:"include_candidates"`
		IncludeArtifacts    bool  `json:"include_artifacts"`
		Limit               int   `json:"limit"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.ID <= 0 {
		return nil, errors.New("id must be a positive scan job id")
	}
	limit := mcpClampInt(in.Limit, 50, 1, 200)
	store := s.scanStore()
	if store == nil {
		return nil, errors.New("database unavailable")
	}
	job, err := store.GetScanJob(in.ID)
	if errors.Is(err, db.ErrScanJobNotFound) {
		return nil, errors.New("scan job not found")
	}
	if err != nil {
		return nil, err
	}
	progress, err := store.ScanJobProgress([]int64{in.ID})
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"job":      job,
		"progress": progress[in.ID],
	}
	includeSteps := in.IncludeSteps == nil || *in.IncludeSteps
	if includeSteps {
		steps, err := store.ListScanJobSteps(in.ID)
		if err != nil {
			return nil, err
		}
		if len(steps) > mcpMaxArrayItems {
			steps = steps[:mcpMaxArrayItems]
		}
		out["steps"] = steps
	}
	if in.IncludeWorkItems {
		items, err := store.ListScanJobWorkItems(in.ID)
		if err != nil {
			return nil, err
		}
		if len(items) > mcpMaxArrayItems {
			items = items[:mcpMaxArrayItems]
		}
		out["work_items"] = items
	}
	if in.IncludeObservations {
		items, total, err := store.ListScanJobObservations(in.ID, limit, 0)
		if err != nil {
			return nil, err
		}
		out["observations"] = items
		out["observation_count"] = len(items)
		out["observation_total"] = total
	}
	if in.IncludeCandidates {
		items, err := store.ListScanJobCandidatesFiltered(in.ID, limit, "", false)
		if err != nil {
			return nil, err
		}
		out["candidates"] = items
		out["candidate_count"] = len(items)
	}
	if in.IncludeArtifacts {
		items, err := store.ListScanArtifacts(in.ID)
		if err != nil {
			return nil, err
		}
		if len(items) > mcpMaxArrayItems {
			items = items[:mcpMaxArrayItems]
		}
		out["artifacts"] = items
	}
	return out, nil
}

func (s *Server) mcpGetScanDiff(args json.RawMessage) (any, error) {
	var in struct {
		JobID     int64  `json:"job_id"`
		BaseJobID int64  `json:"base_job_id"`
		Limit     int    `json:"limit"`
		Change    string `json:"change"`
		Field     string `json:"field"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.JobID <= 0 || in.BaseJobID <= 0 {
		return nil, errors.New("job_id and base_job_id must be positive scan job ids")
	}
	if in.JobID == in.BaseJobID {
		return nil, errors.New("base_job_id must differ from job_id")
	}
	limit := mcpClampInt(in.Limit, 100, 1, 500)
	store := s.scanStore()
	if store == nil {
		return nil, errors.New("database unavailable")
	}
	ok, err := store.ScanJobExists(in.JobID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("scan job not found")
	}
	ok, err = store.ScanJobExists(in.BaseJobID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("base scan job not found")
	}
	change := strings.ToLower(strings.TrimSpace(in.Change))
	if change == "all" {
		change = ""
	}
	if change != "" && change != "added" && change != "changed" && change != "removed" {
		return nil, errors.New("change must be added, changed or removed")
	}
	field := strings.TrimSpace(in.Field)
	if len(field) > 128 {
		return nil, errors.New("field is too long")
	}
	diff, err := store.DiffScanJobAssetsFiltered(in.JobID, in.BaseJobID, limit, change, field)
	if err != nil {
		return nil, err
	}
	return map[string]any{"diff": diff}, nil
}

func (s *Server) mcpListFindings(args json.RawMessage) (any, error) {
	var in struct {
		Severity           string `json:"severity"`
		Status             string `json:"status"`
		ReportState        string `json:"report_state"`
		VerificationStatus string `json:"verification_status"`
		VulnClass          string `json:"vulnclass"`
		TaskID             string `json:"task_id"`
		Query              string `json:"q"`
		Sort               string `json:"sort"`
		AssetScope         string `json:"asset_scope"`
		Company            string `json:"company"`
		CompanyID          int64  `json:"company_id"`
		IncludeDuplicates  bool   `json:"include_duplicates"`
		Page               int    `json:"page"`
		Limit              int    `json:"limit"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	pg := s.mcpPG()
	if pg == nil {
		return nil, errors.New("database unavailable")
	}
	page := in.Page
	if page <= 0 {
		page = 1
	}
	limit := mcpClampInt(in.Limit, 20, 1, 100)
	q := url.Values{}
	for key, value := range map[string]string{
		"severity":            in.Severity,
		"status":              in.Status,
		"report_state":        in.ReportState,
		"verification_status": in.VerificationStatus,
		"vulnclass":           in.VulnClass,
		"task_id":             in.TaskID,
		"q":                   in.Query,
		"sort":                in.Sort,
		"asset_scope":         in.AssetScope,
		"company":             in.Company,
	} {
		if strings.TrimSpace(value) != "" {
			q.Set(key, value)
		}
	}
	if in.CompanyID > 0 && q.Get("company") == "" {
		q.Set("company", strconv.FormatInt(in.CompanyID, 10))
	}
	if in.IncludeDuplicates {
		q.Set("include_duplicates", "1")
	}
	fs, total, err := pg.ListFindingsPage(findingFilterFromQuery(q), page, limit)
	if err != nil {
		return nil, err
	}
	assets := s.resolveFindingAssets(fs)
	items := make([]FindingDTO, 0, len(fs))
	for _, f := range fs {
		items = append(items, mcpRedactFinding(findingFromDB(f, assets)))
	}
	s.attachFindingCaseIDs(items)
	return map[string]any{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": limit,
	}, nil
}

func (s *Server) mcpGetFinding(args json.RawMessage) (any, error) {
	var in struct {
		ID int64 `json:"id"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.ID <= 0 {
		return nil, errors.New("id must be a positive finding id")
	}
	pg := s.mcpPG()
	if pg == nil {
		return nil, errors.New("database unavailable")
	}
	f, err := pg.GetFinding(in.ID)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, errors.New("finding not found")
	}
	assets := s.resolveAssetIDs(f.AssetIDs)
	dto := mcpRedactFinding(findingFromDB(f, assets))
	s.attachFindingCaseID(&dto)
	return dto, nil
}

func (s *Server) mcpAssetPlaneStore() (*db.AssetPlaneStore, error) {
	pg := s.mcpPG()
	if pg == nil {
		return nil, errors.New("database unavailable")
	}
	return pg.AssetPlanes(), nil
}

func (s *Server) mcpAssetPlaneOverview(args json.RawMessage, principal *Principal) (any, error) {
	var in struct {
		Plane      string `json:"plane"`
		OwnerScope string `json:"owner_scope"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	store, err := s.mcpAssetPlaneStore()
	if err != nil {
		return nil, err
	}
	scope, err := store.ResolveOwnerScope(in.OwnerScope, in.CompanyID, in.Unassigned)
	if err != nil {
		return nil, err
	}
	if !authorizeAssetPlaneScope(principal, scope) {
		return nil, errors.New("forbidden")
	}
	return store.Overview(strings.TrimSpace(in.Plane), scope)
}

func (s *Server) mcpSearchAssetPlane(args json.RawMessage, principal *Principal) (any, error) {
	var in struct {
		Plane      string `json:"plane"`
		OwnerScope string `json:"owner_scope"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
		Type       string `json:"type"`
		Query      string `json:"q"`
		JoinState  string `json:"join_state"`
		Domain     string `json:"domain"`
		FacetA     string `json:"facet_a"`
		FacetB     string `json:"facet_b"`
		Source     string `json:"source"`
		Missing    *bool  `json:"missing"`
		Limit      int    `json:"limit"`
		Offset     int    `json:"offset"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	store, err := s.mcpAssetPlaneStore()
	if err != nil {
		return nil, err
	}
	scope, err := store.ResolveOwnerScope(in.OwnerScope, in.CompanyID, in.Unassigned)
	if err != nil {
		return nil, err
	}
	if !authorizeAssetPlaneScope(principal, scope) {
		return nil, errors.New("forbidden")
	}
	limit := mcpClampInt(in.Limit, 20, 1, 100)
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}
	return store.ListItems(db.AssetPlaneFilter{
		Plane:     strings.TrimSpace(in.Plane),
		Owner:     scope,
		Type:      strings.TrimSpace(in.Type),
		Query:     strings.TrimSpace(in.Query),
		JoinState: strings.TrimSpace(in.JoinState),
		Domain:    strings.TrimSpace(in.Domain),
		FacetA:    strings.TrimSpace(in.FacetA),
		FacetB:    strings.TrimSpace(in.FacetB),
		Source:    strings.TrimSpace(in.Source),
		Missing:   in.Missing,
		Limit:     limit,
		Offset:    offset,
	})
}

func (s *Server) mcpGetAssetPlaneItem(args json.RawMessage, principal *Principal) (any, error) {
	var in struct {
		Plane      string `json:"plane"`
		RefID      int64  `json:"ref_id"`
		OwnerScope string `json:"owner_scope"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
	}
	if err := mcpDecodeArgs(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.RefID <= 0 {
		return nil, errors.New("ref_id must be positive")
	}
	store, err := s.mcpAssetPlaneStore()
	if err != nil {
		return nil, err
	}
	scope, err := store.ResolveOwnerScope(in.OwnerScope, in.CompanyID, in.Unassigned)
	if err != nil {
		return nil, err
	}
	if !authorizeAssetPlaneScope(principal, scope) {
		return nil, errors.New("forbidden")
	}
	detail, err := store.Detail(strings.TrimSpace(in.Plane), scope, in.RefID)
	if err != nil {
		return nil, err
	}
	for i := range detail.Observations {
		detail.Observations[i].Evidence = nil
	}
	return detail, nil
}

func (s *Server) mcpPG() *db.DB {
	if s == nil || s.m == nil {
		return nil
	}
	return s.m.pg
}

func (s *Server) recordMCPAudit(r *http.Request, p *Principal, tool string, callErr error) {
	pg := s.mcpPG()
	if pg == nil {
		return
	}
	var userID *int64
	actor := "mcp"
	if p != nil && p.User != nil {
		if p.User.ID > 0 {
			id := p.User.ID
			userID = &id
		}
		actor = p.User.Username
	}
	after := map[string]any{"tool": tool, "ok": callErr == nil}
	if callErr != nil {
		after["error"] = callErr.Error()
	}
	if err := pg.RecordUserAudit(userID, actor, "mcp.tool.call", tool, nil, after, clientIP(r, s.trustedProxies)); err != nil {
		log.Printf("[mcp] audit tool=%s: %v", tool, err)
	}
}

func mcpWriteResult(w http.ResponseWriter, id json.RawMessage, result any) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	writeJSON(w, http.StatusOK, mcpRPCResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func mcpWriteError(w http.ResponseWriter, id json.RawMessage, code int, message string, data any) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	writeJSON(w, http.StatusOK, mcpRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &mcpRPCError{Code: code, Message: message, Data: data},
	})
}

func mcpNegotiateProtocol(requested string) string {
	requested = strings.TrimSpace(requested)
	for _, supported := range mcpSupportedProtocols {
		if requested == supported {
			return requested
		}
	}
	return mcpDefaultProtocol
}

func mcpSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

func mcpDecodeArgs(raw json.RawMessage, dst any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func mcpClampInt(value, fallback, min, max int) int {
	if value <= 0 {
		value = fallback
	}
	if value < min {
		value = min
	}
	if value > max {
		value = max
	}
	return value
}

func mcpUniquePositiveIDs(ids []int64, limit int) []int64 {
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func mcpEncodeResult(value any) (string, any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", nil, err
	}
	var decoded any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil {
		return "", nil, err
	}
	normalized := mcpSanitize(decoded, 0)
	raw, err = json.Marshal(normalized)
	if err != nil {
		return "", nil, err
	}
	if len(raw) > mcpMaxResponseSize {
		return "", nil, fmt.Errorf("result is too large (%d bytes); narrow the query with filters or a smaller limit", len(raw))
	}
	return string(raw), normalized, nil
}

func mcpSanitize(value any, depth int) any {
	if depth > 16 {
		return "...[depth truncated]"
	}
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if len(keys) > mcpMaxArrayItems {
			keys = keys[:mcpMaxArrayItems]
		}
		out := make(map[string]any, len(keys))
		for _, key := range keys {
			if mcpSensitiveKey(key) {
				out[key] = "***"
				continue
			}
			out[key] = mcpSanitize(v[key], depth+1)
		}
		return out
	case []any:
		n := len(v)
		if n > mcpMaxArrayItems {
			n = mcpMaxArrayItems
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, mcpSanitize(v[i], depth+1))
		}
		return out
	case string:
		v = assetplane.RedactSecretPatterns(v, nil)
		runes := []rune(v)
		if len(runes) > mcpMaxStringRunes {
			return string(runes[:mcpMaxStringRunes]) + "...[truncated]"
		}
		return v
	default:
		return value
	}
}

func mcpSensitiveKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.ReplaceAll(key, "-", "_")
	switch key {
	case "password", "passwd", "pass", "secret", "secrets",
		"token", "tokens", "access_token", "refresh_token", "id_token",
		"api_key", "apikey", "api_secret", "client_secret",
		"credential", "credentials",
		"authorization", "cookie", "set_cookie",
		"private_key", "session_key", "session_id", "sessionid":
		return true
	}
	return strings.HasSuffix(key, "_password") || strings.HasSuffix(key, "_secret") ||
		strings.HasSuffix(key, "_token") || strings.HasSuffix(key, "_credential") ||
		strings.HasSuffix(key, "_credentials") || strings.Contains(key, "private_key")
}

func mcpRedactFinding(dto FindingDTO) FindingDTO {
	for i := range dto.TrafficBindings {
		dto.TrafficBindings[i].Snapshot.ReqHead = ""
		dto.TrafficBindings[i].Snapshot.RespHead = ""
	}
	return dto
}

func mcpAssetCollectionGaps(asset *db.Asset, collection *db.AssetCollection) []string {
	gaps := make([]string, 0, 4)
	if collection == nil {
		return []string{"collection"}
	}
	if len(collection.DNS) == 0 {
		gaps = append(gaps, "dns")
	}
	if collection.HTTP == nil && strings.TrimSpace(asset.URL) != "" {
		gaps = append(gaps, "http")
	}
	if len(collection.Certificates) == 0 && strings.HasPrefix(strings.ToLower(asset.URL), "https://") {
		gaps = append(gaps, "certificate")
	}
	hasIdentity := func(kind string) bool {
		for _, identity := range collection.Identities {
			if identity.Kind == kind {
				return true
			}
		}
		return false
	}
	if strings.TrimSpace(asset.IP) != "" && !hasIdentity("asn") {
		gaps = append(gaps, "asn")
	}
	if (asset.Type == "root_domain" || asset.Type == "subdomain") &&
		strings.TrimSpace(asset.Domain) != "" && !hasIdentity("rdap") {
		gaps = append(gaps, "rdap")
	}
	if asset.Port != nil && len(collection.Services) == 0 {
		gaps = append(gaps, "services")
	}
	return gaps
}

func mcpToolDefs() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "suncrow_list_companies",
			Description: "List companies in the asset library with scope rules and attributed asset counts. Use this to discover company_id values for the other tools.",
			InputSchema: mcpObject(map[string]any{
				"search": mcpString("Optional case-insensitive fuzzy filter on company name."),
			}),
		},
		{
			Name:        "suncrow_asset_overview",
			Description: "Return the asset overview for one company (or unassigned assets): type counts, quality and recent activity. Read-only.",
			InputSchema: mcpObject(map[string]any{
				"company_id": mcpInteger("Company id from suncrow_list_companies."),
				"unassigned": mcpBool("Set true to query assets not attributed to any company. Mutually exclusive with company_id."),
			}),
		},
		{
			Name: "suncrow_search_assets",
			Description: "Search the asset library with the same DSL as the Assets page. Returns paginated assets. " +
				"DSL examples: domain~\"example.com\", status_code>=400 AND technology=nginx, port==443. " +
				"A type filter is separate from DSL. At least dsl/company_id/task_id/type is required; unconditional full-table queries are refused.",
			InputSchema: mcpObject(map[string]any{
				"dsl":        mcpString("Asset DSL expression. Fields include domain, root_domain, ip, url, page_title, service_name, app_name, method, technology, port, status_code, country, tag, first_seen, last_seen, scan_job_id."),
				"type":       mcpString("Asset type: root_domain|subdomain|ip|app|service|endpoint."),
				"company_id": mcpInteger("Company id filter."),
				"task_id":    mcpInteger("Task id filter."),
				"unassigned": mcpBool("Only assets not attributed to a company. Mutually exclusive with company_id."),
				"quality":    mcpString("Quality filter: ok|suspicious."),
				"limit":      mcpInteger("Page size, default 20, max 100."),
				"offset":     mcpInteger("Pagination offset, default 0."),
			}),
		},
		{
			Name: "suncrow_get_asset_context",
			Description: "Read deep collection context for up to 20 assets: the asset row, DNS records, certificates, latest HTTP detail, port services, ASN/RDAP identities, relationships, provenance, scan history and a gaps list. " +
				"Select by id, ids or DSL.",
			InputSchema: mcpObject(map[string]any{
				"id":    mcpInteger("Single asset id."),
				"ids":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Asset ids (capped by limit)."},
				"dsl":   mcpString("Asset DSL used when id/ids are absent."),
				"limit": mcpInteger("Maximum assets, default 5, max 20."),
			}),
		},
		{
			Name:        "suncrow_list_asset_families",
			Description: "List root-domain asset families with exact per-type counts and source matrix. Use this to see the shape of a company's external footprint.",
			InputSchema: mcpObject(map[string]any{
				"company_id": mcpInteger("Company id filter."),
				"unassigned": mcpBool("Only unassigned assets. Mutually exclusive with company_id."),
				"q":          mcpString("Optional root-domain search text."),
				"limit":      mcpInteger("Page size, default 50, max 200."),
				"offset":     mcpInteger("Pagination offset, default 0."),
			}),
		},
		{
			Name:        "suncrow_get_asset_family",
			Description: "Read one asset family by root domain: root domain, subdomains, services, endpoints, related IPs and per-source contribution.",
			InputSchema: mcpObject(map[string]any{
				"root_domain": mcpString("Root domain, e.g. example.com."),
				"company_id":  mcpInteger("Company id filter."),
				"unassigned":  mcpBool("Only unassigned assets. Mutually exclusive with company_id."),
				"per_type":    mcpInteger("Maximum rows per asset type, default 50, max 200."),
			}, "root_domain"),
		},
		{
			Name:        "suncrow_asset_plane_overview",
			Description: "Read the intranet or cloud resource-plane overview for a company, unassigned scope, or all companies: type counts, join states, missing-field count, network scopes, source health and capability states. Read-only; never returns credentials.",
			InputSchema: mcpObject(map[string]any{
				"plane":       mcpString("Resource plane: intranet|cloud."),
				"owner_scope": mcpString("Optional owner scope: all|unassigned|company:<id>. Overrides company_id/unassigned."),
				"company_id":  mcpInteger("Company id filter."),
				"unassigned":  mcpBool("Query unassigned resources. Mutually exclusive with company_id."),
			}, "plane"),
		},
		{
			Name:        "suncrow_search_asset_plane",
			Description: "Search intranet hosts/services/domains/identities or cloud tenants/identities/apps/devices in one resource plane. Returns stable ref_id values that can be passed to suncrow_get_asset_plane_item and report_finding.asset_ref_ids. Read-only.",
			InputSchema: mcpObject(map[string]any{
				"plane":       mcpString("Resource plane: intranet|cloud."),
				"owner_scope": mcpString("Optional owner scope: all|unassigned|company:<id>."),
				"company_id":  mcpInteger("Company id filter."),
				"unassigned":  mcpBool("Query unassigned resources. Mutually exclusive with company_id."),
				"type":        mcpString("Optional item kind filter, e.g. host|service|ad_domain|ad_identity|aad_tenant|aad_identity|aad_app|aad_device."),
				"q":           mcpString("Fuzzy search text."),
				"join_state":  mcpString("Optional AD join state filter."),
				"domain":      mcpString("Optional AD domain / workgroup filter."),
				"facet_a":     mcpString("Optional primary facet value."),
				"facet_b":     mcpString("Optional secondary facet value."),
				"source":      mcpString("Optional observation source filter."),
				"missing":     mcpBool("Filter to items with/without missing fields."),
				"limit":       mcpInteger("Page size, default 20, max 100."),
				"offset":      mcpInteger("Pagination offset, default 0."),
			}, "plane"),
		},
		{
			Name:        "suncrow_get_asset_plane_item",
			Description: "Read one intranet or cloud resource item by ref_id: normalized summary, structured fields, source observations and cross-plane relations. Observation evidence is omitted. Never returns credentials. Read-only.",
			InputSchema: mcpObject(map[string]any{
				"plane":       mcpString("Resource plane: intranet|cloud."),
				"ref_id":      mcpInteger("Stable asset ref_id from suncrow_search_asset_plane."),
				"owner_scope": mcpString("Optional owner scope: all|unassigned|company:<id>."),
				"company_id":  mcpInteger("Company id filter."),
				"unassigned":  mcpBool("Query unassigned resources. Mutually exclusive with company_id."),
			}, "plane", "ref_id"),
		},
		{
			Name:        "suncrow_list_scan_jobs",
			Description: "List scan jobs with status, origin, target source, placement and progress counters. Read-only.",
			InputSchema: mcpObject(map[string]any{
				"status":         mcpString("Job status filter, e.g. running|succeeded|failed|cancelled|paused."),
				"origin":         mcpString("Origin filter, e.g. manual|schedule|ai."),
				"target_source":  mcpString("Target source filter, e.g. manual|assets|fofa|scopesentry."),
				"node_placement": mcpString("Node placement filter, e.g. local_only|local_first|remote_only."),
				"node_id":        mcpInteger("Node id filter."),
				"schedule_id":    mcpInteger("Schedule id filter."),
				"company_id":     mcpInteger("Company id filter."),
				"task_id":        mcpInteger("Task id filter."),
				"limit":          mcpInteger("Page size, default 20, max 100."),
				"offset":         mcpInteger("Pagination offset, default 0."),
			}),
		},
		{
			Name:        "suncrow_get_scan_job",
			Description: "Read one scan job with progress and optional steps, work items, observations, candidates and artifacts. Use include_* flags for the large sections.",
			InputSchema: mcpObject(map[string]any{
				"id":                   mcpInteger("Scan job id."),
				"include_steps":        mcpBool("Include pipeline steps (default true)."),
				"include_work_items":   mcpBool("Include lease queue rows (up to 200)."),
				"include_observations": mcpBool("Include normalized observations."),
				"include_candidates":   mcpBool("Include deduplicated candidates."),
				"include_artifacts":    mcpBool("Include artifact metadata (no binary content)."),
				"limit":                mcpInteger("Limit for observations/candidates, default 50, max 200."),
			}, "id"),
		},
		{
			Name:        "suncrow_get_scan_diff",
			Description: "Compare two scan jobs and return added, changed and removed assets with bounded field-level changes and snapshots.",
			InputSchema: mcpObject(map[string]any{
				"job_id":      mcpInteger("Current scan job id."),
				"base_job_id": mcpInteger("Previous scan job id."),
				"limit":       mcpInteger("Maximum diff items, default 100, max 500."),
				"change":      mcpString("Optional filter: added, changed or removed."),
				"field":       mcpString("Optional top-level observation field filter; only changed assets match."),
			}, "job_id", "base_job_id"),
		},
		{
			Name:        "suncrow_list_findings",
			Description: "List findings/vulnerabilities with the same filters as the Findings page. Returns paginated DTOs with anchored external assets (assets) and cross-plane references (asset_refs). Read-only.",
			InputSchema: mcpObject(map[string]any{
				"severity":            mcpString("critical|high|medium|low."),
				"status":              mcpString("Finding status, e.g. pending|confirmed|resolved|false_positive|ignored."),
				"report_state":        mcpString("Report workflow state."),
				"verification_status": mcpString("Verification status."),
				"vulnclass":           mcpString("Vulnerability class filter."),
				"task_id":             mcpString("Task id filter; use __unassigned__ for findings without a task."),
				"q":                   mcpString("Fuzzy text search over name/class/summary/evidence/report."),
				"sort":                mcpString("severity|time."),
				"asset_scope":         mcpString("Asset-tree scope key, e.g. a:<id>, c:<id>, r:<domain> or __none__."),
				"company":             mcpString("Company id filter (string form)."),
				"company_id":          mcpInteger("Company id filter (preferred)."),
				"include_duplicates":  mcpBool("Include duplicate observations (default false)."),
				"page":                mcpInteger("Page number, default 1."),
				"limit":               mcpInteger("Page size, default 20, max 100."),
			}),
		},
		{
			Name:        "suncrow_get_finding",
			Description: "Read one finding by standalone finding id, including report, evidence, anchored external assets and cross-plane asset_refs. Traffic header snapshots are redacted.",
			InputSchema: mcpObject(map[string]any{
				"id": mcpInteger("Standalone finding id."),
			}, "id"),
		},
	}
}

func mcpObject(props map[string]any, required ...string) map[string]any {
	out := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func mcpString(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func mcpInteger(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func mcpBool(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}
