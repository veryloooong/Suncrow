package server

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

// companyScopeInputs accepts both the new [{kind,value}] contract and the
// historical ["example.com","203.0.113.10"] contract.
type companyScopeInputs []db.ScopeInput

const maxCompanyMutationBodyBytes = 2 << 20

func decodeCompanyMutationRequest(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxCompanyMutationBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(value); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "Request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return false
	}
	return true
}

func (items *companyScopeInputs) UnmarshalJSON(data []byte) error {
	var rawItems []json.RawMessage
	if err := json.Unmarshal(data, &rawItems); err != nil {
		return err
	}
	out := make([]db.ScopeInput, 0, len(rawItems))
	for i, raw := range rawItems {
		var legacy string
		if err := json.Unmarshal(raw, &legacy); err == nil {
			out = append(out, db.ScopeInput{Value: legacy})
			continue
		}
		var structured db.ScopeInput
		if err := json.Unmarshal(raw, &structured); err != nil {
			return fmt.Errorf("scope[%d] must be a string or {kind,value}", i)
		}
		out = append(out, structured)
	}
	*items = out
	return nil
}

// assetStore returns the asset store.
func (s *Server) assetStore() *db.AssetStore {
	if s.m.pg == nil {
		return nil
	}
	return s.m.pg.Assets()
}

// companyStore returns the company store.
func (s *Server) companyStore() *db.CompanyStore {
	if s.m.pg == nil {
		return nil
	}
	return s.m.pg.Companies()
}

// companyHosts lists the hosts a company owns, for the views that filter on a
// host string instead of an asset id (traffic). Empty for "all companies" and
// for a company that owns no host yet.
func (s *Server) companyHosts(id int64) ([]string, error) {
	if id <= 0 || s.m.pg == nil {
		return nil, nil
	}
	rows, err := s.m.pg.Query(`
		SELECT DISTINCT COALESCE(NULLIF(domain, ''), NULLIF(ip, ''))
		FROM assets
		WHERE company_id = $1
		  AND COALESCE(NULLIF(domain, ''), NULLIF(ip, '')) IS NOT NULL`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return nil, err
		}
		out = append(out, host)
	}
	return out, rows.Err()
}

// =====================================================================
// GET /api/companies
// =====================================================================

func (s *Server) listCompanies(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	companies, err := cs.ListCompanies()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, companies)
}

// =====================================================================
// POST /api/companies
// =====================================================================

func (s *Server) createCompany(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var req struct {
		Name  string             `json:"name"`
		Logo  string             `json:"logo"`
		Scope companyScopeInputs `json:"scope"`
	}
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeErr(w, 400, "name required")
		return
	}
	if err := db.ValidateCompanyScopeInputBounds(req.Scope); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Operator API: the rules are an operator decision and may grant egress.
	id, added, skipped, invalid, scopeErrs, err := cs.CreateCompanyWithScope(req.Name, req.Logo, req.Scope, "api", true)
	if err != nil {
		if errors.Is(err, db.ErrCompanyNameConflict) {
			writeErr(w, http.StatusConflict, "Company name already exists")
			return
		}
		var validationErr *db.CompanyScopeValidationError
		if errors.As(err, &validationErr) {
			writeErr(w, http.StatusBadRequest, validationErr.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{
		"id":            id,
		"created":       true,
		"scope_added":   added,
		"scope_skipped": skipped,
		"scope_invalid": invalid,
	}
	if len(scopeErrs) > 0 {
		out["scope_errors"] = scopeErrs
	}
	writeJSON(w, 201, out)
}

// =====================================================================
// GET /api/companies/{id}
// =====================================================================

func (s *Server) getCompany(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	c, err := cs.GetCompany(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if c == nil {
		writeErr(w, 404, "company not found")
		return
	}
	if err := cs.EnrichCompanyLogo(c); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	scope, err := cs.GetScope(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"company": c, "scope": scope})
}

// =====================================================================
// POST /api/companies/{id}/scope
// =====================================================================

func (s *Server) addCompanyScope(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid company id")
		return
	}
	var req struct {
		Scope  companyScopeInputs `json:"scope"`
		Reason string             `json:"reason"`
		Reset  bool               `json:"reset"` // if true, replace existing scope
	}
	if !decodeCompanyMutationRequest(w, r, &req) {
		return
	}
	if err := db.ValidateCompanyScopeInputBounds(req.Scope); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var added, skipped, invalid int
	var errs []string
	var mutationErr error
	// Operator API: the rules are an operator decision and may grant egress.
	if req.Reset {
		added, invalid, errs, mutationErr = cs.UpdateScopeInputsChecked(id, req.Scope, req.Reason, true)
	} else {
		added, skipped, invalid, errs, mutationErr = cs.AddScopeInputsChecked(id, req.Scope, req.Reason, true)
	}
	if mutationErr != nil {
		if errors.Is(mutationErr, db.ErrCompanyNotFound) {
			writeErr(w, http.StatusNotFound, "company not found")
			return
		}
		var validationErr *db.CompanyScopeValidationError
		if errors.As(mutationErr, &validationErr) {
			writeErr(w, http.StatusBadRequest, validationErr.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, mutationErr.Error())
		return
	}
	out := map[string]any{
		"added":   added,
		"skipped": skipped,
		"invalid": invalid,
	}
	if len(errs) > 0 {
		out["errors"] = errs
	}
	// Reported separately from errors: this is pre-existing bad data, not a fault
	// in the submitted rules, but the operator still has to see it or those assets
	// look like the IP/CIDR rules simply never match. A failure to build the
	// warning must not fail the scope write that already committed.
	if warning, err := cs.MalformedIPAssetWarning(); err == nil && warning != "" {
		out["warnings"] = []string{warning}
	}
	writeJSON(w, 200, out)
}

// =====================================================================
// DELETE /api/companies/{id}
// =====================================================================

func (s *Server) deleteCompany(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid id")
		return
	}
	var req struct {
		DeleteAssets bool `json:"delete_assets"`
	}
	// The body is optional. Only an actual empty body is ignored; malformed or
	// trailing JSON is a client error.
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		if !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
	} else {
		var trailing any
		if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
			if err == nil {
				writeErr(w, http.StatusBadRequest, "invalid JSON: multiple values")
			} else {
				writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			}
			return
		}
	}

	assetsDeleted, err := s.m.DeleteCompanyWithAssets(id, req.DeleteAssets)
	if err != nil {
		if errors.Is(err, db.ErrCompanyNotFound) {
			writeErr(w, http.StatusNotFound, "company not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": 1, "assets_deleted": assetsDeleted})
}

// =====================================================================
// POST /api/companies/reattribute
// =====================================================================

func (s *Server) reattribute(w http.ResponseWriter, r *http.Request) {
	cs := s.companyStore()
	if cs == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	if err := cs.RecomputeAttribution(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// =====================================================================
// GET /api/assets
// =====================================================================

const (
	defaultAssetPageSize = 50
	maxAssetPageSize     = 200
)

type assetListQuery struct {
	typ        string
	quality    string
	dsl        string
	taskID     int64
	companyID  int64
	unassigned bool
}

func parseAssetListQuery(q url.Values) (assetListQuery, error) {
	aq := assetListQuery{
		typ:        q.Get("type"),
		quality:    q.Get("quality"),
		dsl:        q.Get("dsl"),
		unassigned: q.Get("unassigned") == "1",
	}
	aq.taskID, _ = strconv.ParseInt(q.Get("task_id"), 10, 64)
	aq.companyID, _ = strconv.ParseInt(q.Get("company_id"), 10, 64)
	if aq.unassigned && aq.companyID > 0 {
		return aq, errors.New("unassigned and company_id are mutually exclusive")
	}
	if aq.quality != "" && aq.quality != db.AssetQualityOK && aq.quality != db.AssetQualitySuspicious {
		return aq, errors.New("quality must be ok or suspicious")
	}
	if aq.dsl != "" {
		if err := db.ValidateDSL(aq.dsl); err != nil {
			return aq, err
		}
	}
	return aq, nil
}

func queryAssetList(as *db.AssetStore, aq assetListQuery, limit, offset int) ([]*db.Asset, int, error) {
	assets := []*db.Asset{}
	total := 0
	var err error
	switch {
	case aq.quality != "":
		total, err = as.CountByQuality(aq.quality, aq.typ, aq.companyID, aq.taskID)
		if err == nil && offset < total {
			assets, err = as.QueryByQuality(aq.quality, aq.typ, limit, offset, aq.companyID, aq.taskID)
		}
	case aq.dsl != "":
		if aq.unassigned {
			total, err = as.CountDSLUnassigned(aq.dsl, aq.typ)
			if err == nil && offset < total {
				assets, err = as.QueryDSLUnassigned(aq.dsl, aq.typ, limit, offset)
			}
		} else {
			total, err = as.CountDSLForCompany(aq.dsl, aq.typ, aq.taskID, aq.companyID)
			if err == nil && offset < total {
				assets, err = as.QueryDSLForCompany(aq.dsl, aq.typ, aq.taskID, aq.companyID, limit, offset)
			}
		}
	case aq.unassigned:
		total, err = as.CountUnassigned(aq.typ)
		if err == nil && offset < total {
			assets, err = as.QueryUnassigned(aq.typ, limit, offset)
		}
	case aq.companyID > 0:
		total, err = as.CountByCompany(aq.companyID, aq.typ)
		if err == nil && offset < total {
			assets, err = as.QueryByCompany(aq.companyID, aq.typ, limit, offset)
		}
	case aq.taskID > 0:
		total, err = as.CountByTask(aq.taskID, aq.typ)
		if err == nil && offset < total {
			assets, err = as.QueryByTask(aq.taskID, aq.typ, limit, offset)
		}
	default:
		if aq.typ == "" {
			aq.typ = "root_domain"
		}
		total, err = as.CountByType(aq.typ)
		if err == nil && offset < total {
			assets, err = as.QueryByType(aq.typ, limit, offset)
		}
	}
	if err == nil && len(assets) > 0 {
		err = as.AttachAssetPriorities(assets)
	}
	return assets, total, err
}

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	aq, err := parseAssetListQuery(r.URL.Query())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = defaultAssetPageSize
	} else if limit > maxAssetPageSize {
		limit = maxAssetPageSize
	}
	if offset < 0 {
		offset = 0
	}
	assets, total, err := queryAssetList(as, aq, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"count":  len(assets),
		"total":  total,
		"assets": assets,
	})
}

const (
	assetExportPageSize = 500
	assetExportMaxRows  = 200000
)

var assetExportColumns = []string{
	"id", "type", "company_id", "domain", "root_domain", "ip", "port", "url",
	"service_type", "service_name", "status_code", "page_title", "technologies",
	"web_server", "cdn_name", "jarm", "country_code", "source_kind", "source_ref",
	"screenshot_artifact_id", "last_seen", "first_seen",
}

// GET /api/assets/export?format=csv|json
func (s *Server) exportAssets(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	q := r.URL.Query()
	aq, err := parseAssetListQuery(q)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" && format != "xlsx" {
		writeErr(w, http.StatusBadRequest, "format must be csv, json or xlsx")
		return
	}
	if format == "xlsx" {
		s.exportAssetsXLSX(w, r, as, aq)
		return
	}
	firstPage, total, err := queryAssetList(as, aq, assetExportPageSize, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := "suncrow-assets"
	if aq.companyID > 0 {
		name += "-company-" + strconv.FormatInt(aq.companyID, 10)
	} else if aq.unassigned {
		name += "-unassigned"
	}
	name += "-" + time.Now().UTC().Format("20060102-150405") + "." + format
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	}
	if total > assetExportMaxRows {
		w.Header().Set("X-Suncrow-Truncated", "1")
	}

	var csvw *csv.Writer
	if format == "csv" {
		w.Write([]byte{0xEF, 0xBB, 0xBF})
		csvw = csv.NewWriter(w)
		_ = csvw.Write(assetExportColumns)
	} else {
		_, _ = w.Write([]byte("["))
	}

	written := 0
	firstJSON := true
	page := firstPage
	for offset := 0; offset < assetExportMaxRows; offset += assetExportPageSize {
		for _, a := range page {
			if written >= assetExportMaxRows {
				break
			}
			if format == "csv" {
				_ = csvw.Write(assetCSVRow(a))
			} else {
				raw, err := json.Marshal(a)
				if err != nil {
					continue
				}
				if !firstJSON {
					_, _ = w.Write([]byte(","))
				}
				firstJSON = false
				_, _ = w.Write(raw)
			}
			written++
		}
		if len(page) < assetExportPageSize || offset+assetExportPageSize >= total {
			break
		}
		page, _, err = queryAssetList(as, aq, assetExportPageSize, offset+assetExportPageSize)
		if err != nil {
			break
		}
	}
	if format == "csv" {
		csvw.Flush()
	} else {
		_, _ = w.Write([]byte("]"))
	}
}

func assetCSVRow(a *db.Asset) []string {
	val := func(s string) string { return strings.TrimSpace(s) }
	optInt := func(v *int) string {
		if v == nil {
			return ""
		}
		return strconv.Itoa(*v)
	}
	optInt64 := func(v *int64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatInt(*v, 10)
	}
	companyID := ""
	if a.CompanyID != nil {
		companyID = strconv.FormatInt(*a.CompanyID, 10)
	}
	return []string{
		strconv.FormatInt(a.ID, 10), val(a.Type), companyID, val(a.Domain), val(a.RootDomain),
		val(a.IP), optInt(a.Port), val(a.URL), val(a.ServiceType), val(a.ServiceName),
		optInt(a.StatusCode), val(a.PageTitle), strings.Join(a.Technologies, ";"),
		val(a.WebServer), val(a.CDNName), val(a.JARM), val(a.CountryCode),
		val(a.SourceKind), val(a.SourceRef), optInt64(a.ScreenshotArtifactID),
		val(a.LastSeen), val(a.FirstSeen),
	}
}

// GET /api/assets/{id}
func (s *Server) getAsset(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "invalid asset id")
		return
	}
	assets, err := as.GetByIDs([]int64{id})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if len(assets) == 0 {
		writeErr(w, http.StatusNotFound, "asset not found")
		return
	}
	if err := as.AttachAssetPriorities(assets); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"asset": assets[0]})
}

// PATCH /api/assets/{id}/tags
func (s *Server) updateAssetTags(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "invalid asset id")
		return
	}
	var req struct {
		Tags []string `json:"tags"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if len(req.Tags) > 50 {
		writeErr(w, http.StatusBadRequest, "at most 50 tags are allowed")
		return
	}
	seen := make(map[string]bool, len(req.Tags))
	tags := make([]string, 0, len(req.Tags))
	for _, tag := range req.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 64 {
			writeErr(w, http.StatusBadRequest, "each tag must be at most 64 bytes")
			return
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tags = append(tags, tag)
	}
	asset, err := as.UpdateAssetTags(id, tags)
	if errors.Is(err, db.ErrAssetNotFound) {
		writeErr(w, http.StatusNotFound, "asset not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asset": asset})
}

// GET /api/assets/quality
func (s *Server) assetQualityReport(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	companyID, _ := strconv.ParseInt(r.URL.Query().Get("company_id"), 10, 64)
	report, err := as.QualityReport(companyID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, report)
}

// POST /api/assets/quality/review
func (s *Server) assetQualityReview(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var body struct {
		IDs     []int64 `json:"ids"`
		Quality string  `json:"quality"`
	}
	if !decodeCompanyMutationRequest(w, r, &body) {
		return
	}
	updated, err := as.ReviewQuality(body.IDs, strings.TrimSpace(body.Quality))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"updated": updated})
}

// GET /api/assets/{id}/provenance
func (s *Server) assetProvenance(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "invalid asset id")
		return
	}
	items, err := as.ListAssetProvenance(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"asset_id": id, "provenance": items})
}

// GET /api/assets/{id}/scan-history
func (s *Server) assetScanHistory(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "invalid asset id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, total, err := as.ListAssetScanHistory(id, limit, offset)
	if errors.Is(err, db.ErrAssetNotFound) {
		writeErr(w, http.StatusNotFound, "asset not found")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"asset_id": id, "observations": items, "count": len(items), "total": total,
	})
}

// =====================================================================
// GET /api/assets/counts
// =====================================================================

// GET /api/assets/overview
func (s *Server) assetOverview(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	q := r.URL.Query()
	companyID, _ := strconv.ParseInt(q.Get("company_id"), 10, 64)
	unassigned := q.Get("unassigned") == "1"
	if unassigned && companyID > 0 {
		writeErr(w, http.StatusBadRequest, "unassigned and company_id are mutually exclusive")
		return
	}
	overview, err := as.Overview(companyID, unassigned)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

// GET /api/assets/health
func (s *Server) assetHealth(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	q := r.URL.Query()
	companyID, _ := strconv.ParseInt(q.Get("company_id"), 10, 64)
	unassigned := q.Get("unassigned") == "1"
	if unassigned && companyID > 0 {
		writeErr(w, http.StatusBadRequest, "unassigned and company_id are mutually exclusive")
		return
	}
	health, err := as.Health(r.Context(), companyID, unassigned)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, health)
}

func (s *Server) assetCounts(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var counts map[string]int
	var err error
	q := r.URL.Query()
	if taskID, _ := strconv.ParseInt(q.Get("task_id"), 10, 64); taskID > 0 {
		counts, err = as.CountsByTypeForTask(taskID)
	} else if q.Get("unassigned") == "1" {
		counts, err = as.CountsByTypeUnassigned()
	} else if companyID, _ := strconv.ParseInt(q.Get("company_id"), 10, 64); companyID > 0 {
		counts, err = as.CountsByTypeForCompany(companyID)
	} else {
		counts, err = as.CountsByType()
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, counts)
}

// =====================================================================
// GET /api/assets/facets
// =====================================================================

// assetFacets returns the selectable values behind the assets page quick
// filters. Values are aggregated inside the same type/company/quality scope as
// the list, so clicking a value can only narrow what the operator can already see.
func (s *Server) assetFacets(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	q := r.URL.Query()
	companyID, _ := strconv.ParseInt(q.Get("company_id"), 10, 64)
	unassigned := q.Get("unassigned") == "1"
	limit, _ := strconv.Atoi(q.Get("limit"))
	if unassigned && companyID > 0 {
		writeErr(w, http.StatusBadRequest, "unassigned and company_id are mutually exclusive")
		return
	}
	facets, err := as.FacetCountsScoped(q.Get("type"), companyID, unassigned, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, facets)
}

// =====================================================================
// DELETE /api/assets
// =====================================================================

func (s *Server) deleteAssets(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	if len(req.IDs) == 0 {
		writeErr(w, 400, "ids required")
		return
	}
	deleted, err := as.DeleteByIDs(req.IDs)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": deleted})
}

// =====================================================================
// POST /api/assets
// =====================================================================

func (s *Server) insertAssets(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskID int64 `json:"task_id"`
		Assets []struct {
			Type string `json:"type"`
			// root_domain / subdomain
			Domain      string   `json:"domain"`
			ICP         string   `json:"icp"`
			RecordType  string   `json:"record_type"`
			RecordValue []string `json:"record_value"`
			// ip
			IP           string           `json:"ip"`
			BoundDomains []string         `json:"bound_domains"`
			OpenPorts    []db.PortService `json:"open_ports"`
			// app
			AppName     string `json:"app_name"`
			BundleID    string `json:"bundle_id"`
			Category    string `json:"category"`
			Description string `json:"description"`
			AppICP      string `json:"app_icp"`
			// service http
			URL           string           `json:"url"`
			Technologies  []string         `json:"technologies"`
			StatusCode    *int             `json:"status_code"`
			ContentLength *int64           `json:"content_length"`
			PageTitle     string           `json:"page_title"`
			FaviconMMH3   string           `json:"favicon_mmh3"`
			FaviconURL    string           `json:"favicon_url"`
			Auth          []map[string]any `json:"auth"`
			ServiceIP     string           `json:"service_ip"`
			// service other
			Port        int    `json:"port"`
			ServiceName string `json:"service_name"`
			// endpoint
			Method string           `json:"method"`
			Params []map[string]any `json:"params"`
		} `json:"assets"`
	}
	if err := decode(w, r, &req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "Request body too large")
			return
		}
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	as := s.assetStore()
	if as == nil {
		writeErr(w, 503, "database unavailable")
		return
	}
	as = as.WithSource(db.AssetProvenanceInput{
		SourceKind: db.AssetSourceManual,
		SourceRef:  "api",
		Engine:     "asset_api",
	})

	type result struct {
		Index int    `json:"index"`
		ID    int64  `json:"id"`
		Type  string `json:"type"`
	}
	type errEntry struct {
		Index int    `json:"index"`
		Error string `json:"error"`
	}
	var results []result
	var errs []errEntry

	for i, a := range req.Assets {
		var id int64
		var err error
		switch a.Type {
		case "root_domain":
			id, err = as.UpsertRootDomain(db.UpsertRootDomainReq{Domain: a.Domain, ICP: a.ICP, TaskID: req.TaskID})
		case "ip":
			id, err = as.UpsertIP(db.UpsertIPReq{IP: a.IP, BoundDomains: a.BoundDomains, OpenPorts: a.OpenPorts, TaskID: req.TaskID})
		case "subdomain":
			id, err = as.UpsertSubdomain(db.UpsertSubdomainReq{Domain: a.Domain, RecordType: a.RecordType, RecordValue: a.RecordValue, ICP: a.ICP, TaskID: req.TaskID})
		case "app":
			id, err = as.UpsertApp(db.UpsertAppReq{Name: a.AppName, BundleID: a.BundleID, Category: a.Category, Description: a.Description, ICP: a.AppICP, TaskID: req.TaskID})
		case "service":
			if a.URL != "" {
				svcIP := a.ServiceIP
				if svcIP == "" {
					svcIP = a.IP
				}
				id, err = as.UpsertHTTPService(db.UpsertHTTPServiceReq{URL: a.URL, Technologies: a.Technologies, StatusCode: a.StatusCode, ContentLength: a.ContentLength, PageTitle: a.PageTitle, FaviconMMH3: a.FaviconMMH3, FaviconURL: a.FaviconURL, Auth: a.Auth, IP: svcIP, TaskID: req.TaskID})
			} else {
				id, err = as.UpsertOtherService(db.UpsertOtherServiceReq{Domain: a.Domain, IP: a.IP, Port: a.Port, ServiceName: a.ServiceName, Auth: a.Auth, TaskID: req.TaskID})
			}
		case "endpoint":
			svcIP := a.ServiceIP
			if svcIP == "" {
				svcIP = a.IP
			}
			id, err = as.UpsertEndpoint(db.UpsertEndpointReq{URL: a.URL, Method: a.Method, Params: a.Params, IP: svcIP, TaskID: req.TaskID})
		default:
			errs = append(errs, errEntry{Index: i, Error: "unknown type: " + a.Type})
			continue
		}
		if err != nil {
			errs = append(errs, errEntry{Index: i, Error: err.Error()})
			continue
		}
		if req.TaskID > 0 {
			_ = as.SetTaskAssetSource(req.TaskID, id, "api", "registered via the asset API", nil)
		}
		results = append(results, result{Index: i, ID: id, Type: a.Type})
	}
	writeJSON(w, 200, map[string]any{"results": results, "errors": errs})
}
