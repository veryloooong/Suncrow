package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/assetplane"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/server/perm"
)

func (s *Server) assetPlaneStore() *db.AssetPlaneStore {
	if s.m.pg == nil {
		return nil
	}
	return s.m.pg.AssetPlanes()
}

// authorizeAssetPlaneScope enforces the current global-role model: viewing
// company and all scopes needs View, while the synthetic unassigned bucket
// additionally needs Operate or a policy/system administrator capability.
// Enterprise-level ACLs are not present in this architecture yet.
func authorizeAssetPlaneScope(principal *Principal, scope db.AssetOwnerScope) bool {
	if scope.Kind == "unassigned" {
		if principal == nil {
			return false
		}
		permissions := principal.Permissions()
		return permissions.Has(perm.View) &&
			(permissions.Has(perm.Operate) || permissions.Has(perm.ApprovePolicy) || permissions.Has(perm.SystemAdmin))
	}
	if principal != nil && !principal.Permissions().Has(perm.View) {
		return false
	}
	return true
}

func (s *Server) ownerScopeForRequest(w http.ResponseWriter, r *http.Request) (db.AssetOwnerScope, bool) {
	q := r.URL.Query()
	companyID, _ := strconv.ParseInt(q.Get("company_id"), 10, 64)
	unassigned := q.Get("unassigned") == "1"
	scope, err := s.assetPlaneStore().ResolveOwnerScope(q.Get("owner_scope"), companyID, unassigned)
	if err != nil {
		if errors.Is(err, db.ErrAssetOwnerScopeNotFound) {
			writeErr(w, http.StatusNotFound, "owner scope not found")
		} else {
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return db.AssetOwnerScope{}, false
	}
	if !authorizeAssetPlaneScope(s.requestPrincipal(r), scope) {
		writeErr(w, http.StatusForbidden, "Forbidden")
		return db.AssetOwnerScope{}, false
	}
	return scope, true
}

func (s *Server) assetPlaneOverview(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	plane := r.PathValue("plane")
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	out, err := store.Overview(plane, scope)
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid asset plane") {
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		} else {
			writeErr(w, http.StatusInternalServerError, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(out))
}

func parseOptionalBool(raw string) *bool {
	if raw == "" {
		return nil
	}
	if raw == "1" || strings.EqualFold(raw, "true") {
		v := true
		return &v
	}
	if raw == "0" || strings.EqualFold(raw, "false") {
		v := false
		return &v
	}
	return nil
}

func (s *Server) listAssetPlaneItems(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	plane := r.PathValue("plane")
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit := atoiDefault(q.Get("limit"), 50)
	offset := atoiDefault(q.Get("offset"), 0)
	filter := db.AssetPlaneFilter{
		Plane:     plane,
		Owner:     scope,
		Type:      q.Get("type"),
		Query:     q.Get("q"),
		JoinState: q.Get("join_state"),
		Domain:    q.Get("domain"),
		FacetA:    q.Get("facet_a"),
		FacetB:    q.Get("facet_b"),
		Source:    q.Get("source"),
		Missing:   parseOptionalBool(q.Get("missing")),
		Limit:     limit,
		Offset:    offset,
	}
	result, err := store.ListItems(filter)
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid asset plane") {
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		} else {
			writeErr(w, http.StatusInternalServerError, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return
	}
	if q.Get("facets") != "0" {
		facets, err := store.Facets(filter)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, sanitizeAssetPlaneError(err.Error(), nil))
			return
		}
		result.Facets = facets
	}
	writeJSON(w, http.StatusOK, assetplane.RedactJSONValue(result))
}

func (s *Server) getAssetPlaneItem(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	refID, err := strconv.ParseInt(r.PathValue("refId"), 10, 64)
	if err != nil || refID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid ref id")
		return
	}
	scope, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	detail, err := store.Detail(r.PathValue("plane"), scope, refID)
	if err != nil {
		if errors.Is(err, db.ErrAssetPlaneNotFound) {
			writeErr(w, http.StatusNotFound, "asset not found")
		} else if strings.HasPrefix(err.Error(), "invalid asset plane") {
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		} else {
			writeErr(w, http.StatusInternalServerError, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return
	}
	writeJSON(w, http.StatusOK, redactAssetPlaneDetail(detail))
}

func (s *Server) reassignAssetPlaneOwner(w http.ResponseWriter, r *http.Request) {
	store := s.assetPlaneStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	refID, err := strconv.ParseInt(r.PathValue("refId"), 10, 64)
	if err != nil || refID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid ref id")
		return
	}
	current, ok := s.ownerScopeForRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		OwnerScope string `json:"owner_scope"`
		CompanyID  int64  `json:"company_id"`
		Unassigned bool   `json:"unassigned"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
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
	if target.Kind == "all" {
		writeErr(w, http.StatusBadRequest, "target owner scope must be a company or unassigned")
		return
	}
	if r.PathValue("plane") == db.AssetPlaneIntranet && target.Kind != "company" {
		writeErr(w, http.StatusBadRequest, db.ErrIntranetCompanyRequired.Error())
		return
	}
	detail, err := store.ReassignOwner(r.PathValue("plane"), current, refID, target, s.approver(r))
	if err != nil {
		switch {
		case errors.Is(err, db.ErrAssetPlaneNotFound):
			writeErr(w, http.StatusNotFound, "asset not found")
		case errors.Is(err, db.ErrAssetOwnerScopeNotFound):
			writeErr(w, http.StatusNotFound, "owner scope not found")
		case errors.Is(err, db.ErrAssetPlaneOwnerConflict):
			writeErr(w, http.StatusConflict, sanitizeAssetPlaneError(err.Error(), nil))
		case strings.HasPrefix(err.Error(), "invalid asset plane"):
			writeErr(w, http.StatusBadRequest, sanitizeAssetPlaneError(err.Error(), nil))
		default:
			writeErr(w, http.StatusInternalServerError, sanitizeAssetPlaneError(err.Error(), nil))
		}
		return
	}
	writeJSON(w, http.StatusOK, redactAssetPlaneDetail(detail))
}

func redactAssetPlaneDetail(detail *db.AssetPlaneDetail) any {
	if detail != nil {
		for i := range detail.Observations {
			detail.Observations[i].Evidence = nil
		}
	}
	return assetplane.RedactJSONValue(detail)
}
