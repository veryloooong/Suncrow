package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/assetplane"
	"github.com/LCUstiEcho/suncrow/db"
)

func assetPlaneID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return id, true
}

func writeAssetPlaneSourceErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrAssetPlaneSourceNotFound):
		writeErr(w, http.StatusNotFound, "source not found")
	case errors.Is(err, db.ErrAssetPlaneSourceBusy):
		writeErr(w, http.StatusConflict, sanitizeAssetPlaneError(err.Error(), nil))
	case errors.Is(err, db.ErrNetworkScopeNotFound):
		writeErr(w, http.StatusNotFound, "network scope not found")
	case errors.Is(err, db.ErrAssetOwnerScopeNotFound):
		writeErr(w, http.StatusNotFound, "owner scope not found")
	case errors.Is(err, db.ErrIntranetCompanyRequired):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrAssetPlaneOwnerConflict):
		writeErr(w, http.StatusConflict, sanitizeAssetPlaneError(err.Error(), nil))
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		writeErr(w, http.StatusGatewayTimeout, "operation timed out")
	default:
		writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
	}
}

func (s *Server) assetPlaneSourceList(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	items, err := store.ListSourceDetails(scope, r.PathValue("plane"))
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(map[string]any{"items": items}))
}

func (s *Server) assetPlaneSourceGet(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	item, err := store.GetSourceDetail(scope, r.PathValue("plane"), id)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneSourceCreate(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	var in db.AssetPlaneSourceInput
	if err := decode(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	item, err := store.SaveSource(scope, r.PathValue("plane"), 0, in)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneSourceUpdate(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var in db.AssetPlaneSourceInput
	if err := decode(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	item, err := store.SaveSource(scope, r.PathValue("plane"), id, in)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneSourceSetEnabled(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item, err := store.SetSourceEnabled(scope, r.PathValue("plane"), id, enabled)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneSourceTest(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	runtime, err := store.LoadSourceRuntime(scope, r.PathValue("plane"), id)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var details map[string]any
	switch runtime.SourceKind {
	case "ad_directory":
		details, err = assetplane.TestAD(ctx, *runtime)
	case "entra_directory":
		details, err = assetplane.TestEntra(ctx, *runtime)
	case "internal_scan":
		details = map[string]any{"ready": true, "scope": "intranet scan ingestion"}
	default:
		err = errors.New("unsupported source kind")
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, sanitizeAssetPlaneError(err.Error(), runtime.Credentials))
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(map[string]any{
		"ok": true, "source_id": id, "source_kind": runtime.SourceKind, "details": details,
	}))
}

func (s *Server) assetPlaneSourceSync(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "select a company or unassigned scope before syncing")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
			return
		}
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "manual"
	}
	session, err := store.BeginSourceSync(scope, r.PathValue("plane"), id, mode)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	result, err := s.executeAssetPlaneSync(r.Context(), store, session, mode)
	if err != nil {
		writeErr(w, http.StatusBadGateway, sanitizeAssetPlaneError(err.Error(), session.Runtime.Credentials))
		return
	}
	detail, err := store.GetSourceDetail(scope, r.PathValue("plane"), id)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	runs, _ := store.ListSourceRuns(scope, r.PathValue("plane"), id, 1)
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(map[string]any{
		"source": detail, "result": result, "runs": runs,
	}))
}

func (s *Server) assetPlaneSourceRuns(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 50)
	runs, err := store.ListSourceRuns(scope, r.PathValue("plane"), id, limit)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(map[string]any{"items": runs}))
}

func (s *Server) assetPlaneNetworkScopeList(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if r.PathValue("plane") != db.AssetPlaneIntranet {
		writeErr(w, http.StatusBadRequest, "network scopes are available only in the intranet plane")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	items, err := store.ListNetworkScopes(scope, r.URL.Query().Get("include_archived") == "1")
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(map[string]any{"items": items}))
}

func (s *Server) assetPlaneNetworkScopeCreate(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if r.PathValue("plane") != db.AssetPlaneIntranet {
		writeErr(w, http.StatusBadRequest, "network scopes are available only in the intranet plane")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	var in db.NetworkScopeInput
	if err := decode(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	item, err := store.SaveNetworkScope(scope, 0, in)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneNetworkScopeUpdate(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if r.PathValue("plane") != db.AssetPlaneIntranet {
		writeErr(w, http.StatusBadRequest, "network scopes are available only in the intranet plane")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var in db.NetworkScopeInput
	if err := decode(w, r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	existing, err := store.GetNetworkScope(scope, id)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = existing.Name
	}
	if len(in.CIDRs) == 0 {
		in.CIDRs = existing.CIDRs
	}
	if strings.TrimSpace(in.ScopeKind) == "" {
		in.ScopeKind = existing.ScopeKind
	}
	if in.Labels == nil {
		in.Labels = existing.Labels
	}
	if strings.TrimSpace(in.Status) == "" {
		in.Status = existing.Status
	}
	item, err := store.SaveNetworkScope(scope, id, in)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneNetworkScopeConfirm(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if r.PathValue("plane") != db.AssetPlaneIntranet {
		writeErr(w, http.StatusBadRequest, "network scopes are available only in the intranet plane")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if scope.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var in db.NetworkScopeInput
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
			return
		}
	}
	item, err := store.ConfirmNetworkScope(scope, id, in)
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func (s *Server) assetPlaneNetworkScopeReassignOwner(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if r.PathValue("plane") != db.AssetPlaneIntranet {
		writeErr(w, http.StatusBadRequest, "network scopes are available only in the intranet plane")
		return
	}
	current, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	if current.Kind != "company" && current.Kind != "unassigned" {
		writeErr(w, http.StatusBadRequest, "a concrete owner_scope is required")
		return
	}
	id, ok := assetPlaneID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		OwnerScope string `json:"owner_scope"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+sanitizeAssetPlaneError(err.Error(), nil))
		return
	}
	target, err := store.ResolveOwnerScope(req.OwnerScope, req.CompanyID, req.Unassigned)
	if err != nil {
		if errors.Is(err, db.ErrAssetOwnerScopeNotFound) {
			writeErr(w, http.StatusNotFound, "owner scope not found")
		} else {
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return
	}
	if target.Kind != "company" && target.Kind != "unassigned" {
		writeErr(w, http.StatusBadRequest, "target owner scope must be a company or unassigned")
		return
	}
	item, err := store.ReassignNetworkScopeOwner(current, id, target, s.approver(r))
	if err != nil {
		writeAssetPlaneSourceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(item))
}

func sanitizeAssetPlaneError(message string, credentials map[string]string) string {
	return assetplane.RedactSecrets(message, credentials)
}
