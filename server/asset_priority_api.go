package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/agent"
)

func parsePriorityCompanyQuery(r *http.Request) (*int64, bool, error) {
	unassignedRaw := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("unassigned")))
	unassigned := unassignedRaw == "1" || unassignedRaw == "true"
	if unassigned {
		return nil, true, nil
	}
	companyRaw := strings.TrimSpace(r.URL.Query().Get("company_id"))
	if companyRaw == "" {
		return nil, false, nil
	}
	companyID, err := strconv.ParseInt(companyRaw, 10, 64)
	if err != nil || companyID <= 0 {
		return nil, false, fmt.Errorf("invalid company id")
	}
	return &companyID, false, nil
}

func parsePriorityAssetQuery(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asset_id"))
	if raw == "" {
		return 0, nil
	}
	assetID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || assetID <= 0 {
		return 0, fmt.Errorf("invalid asset id")
	}
	return assetID, nil
}

// globalAssetPriorities returns the persisted task-independent priority field
// for external assets in the selected company inventory.
func (s *Server) globalAssetPriorities(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	companyID, unassigned, err := parsePriorityCompanyQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	assetID, err := parsePriorityAssetQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if assetID > 0 {
		entries, err := as.ListGlobalAssetPriorityExplanationsForAsset(assetID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"entries": entries,
			"count":   len(entries),
			"total":   len(entries),
		})
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	offset, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("offset")))
	entries, total, err := as.ListGlobalAssetPriorityExplanations(companyID, unassigned, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"count":   len(entries),
		"total":   total,
	})
}

// refreshGlobalAssetPriorities recalculates the asset-centric priority field
// from stored evidence only; no task or network activity is involved.
func (s *Server) refreshGlobalAssetPriorities(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	companyID, unassigned, err := parsePriorityCompanyQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if assetID, err := parsePriorityAssetQuery(r); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	} else if assetID > 0 {
		result, err := agent.RecomputeGlobalAssetPriorityByID(r.Context(), as, assetID)
		if err != nil {
			if errors.Is(err, agent.ErrAssetPriorityNotFound) {
				writeErr(w, http.StatusNotFound, "external asset not found")
				return
			}
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"result": result, "refreshed_at": result.UpdatedAt})
		return
	}
	result, err := agent.RecomputeGlobalAssetPriorities(r.Context(), as, companyID, unassigned)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result, "refreshed_at": result.UpdatedAt})
}

func (s *Server) globalAssetPriorityHistory(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	entries, err := as.ListGlobalAssetPriorityHistory(scoreID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}

func (s *Server) globalAssetPriorityBusinessImpact(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	impact, err := as.GetGlobalAssetPriorityBusinessImpact(scoreID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_impact": impact})
}

func (s *Server) globalAssetPriorityBusinessImpactHistory(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	entries, err := as.ListGlobalAssetPriorityBusinessImpactHistory(scoreID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}

func (s *Server) setGlobalAssetPriorityBusinessImpact(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	var body struct {
		Rating    int    `json:"rating"`
		Rationale string `json:"rationale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Rating < 1 || body.Rating > 5 || strings.TrimSpace(body.Rationale) == "" || len(body.Rationale) > 2000 {
		writeErr(w, http.StatusBadRequest, "rating must be 1–5 and rationale must contain 1–2000 characters")
		return
	}
	userID, actorName := s.accessActor(r)
	var actorID *int64
	if userID > 0 {
		actorID = &userID
	}
	impact, err := as.SetGlobalAssetPriorityBusinessImpact(scoreID, body.Rating, body.Rationale, actorID, actorName)
	if err != nil {
		if strings.Contains(err.Error(), "priority entry not found") {
			writeErr(w, http.StatusNotFound, "priority entry not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_impact": impact})
}

// taskPriorityEntries returns persisted priority snapshots still visible in
// the requested task's approved asset scope.
func (s *Server) taskPriorityEntries(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	offset, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("offset")))
	entries, total, err := as.ListAssetPriorityExplanations(taskID, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"count":   len(entries),
		"total":   total,
	})
}

func (s *Server) taskPriorityDecisions(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	entries, err := as.ListAssetPriorityDecisions(taskID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}

// refreshTaskPriorityEntries recalculates task-scoped snapshots from stored
// evidence only. It never starts a network probe or scan.
func (s *Server) refreshTaskPriorityEntries(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	result, err := agent.RecomputePriorityEntries(r.Context(), as, taskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result, "refreshed_at": time.Now().UTC()})
}

// taskPriorityHistory returns append-only recalculation snapshots visible in
// the task's current approved asset scope.
func (s *Server) taskPriorityHistory(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	entries, err := as.ListAssetPriorityHistory(taskID, scoreID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}

func (s *Server) taskPriorityBusinessImpact(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	entry, err := as.GetAssetPriorityExplanation(taskID, scoreID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if entry == nil {
		writeErr(w, http.StatusNotFound, "priority entry not found in the current task scope")
		return
	}
	impact, err := as.GetAssetPriorityBusinessImpact(taskID, scoreID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_impact": impact})
}

func (s *Server) taskPriorityBusinessImpactHistory(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	entries, err := as.ListAssetPriorityBusinessImpactHistory(taskID, scoreID, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}

func (s *Server) setTaskPriorityBusinessImpact(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	taskID, err := taskIDFromPath(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	scoreID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("scoreID")), 10, 64)
	if err != nil || scoreID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid score id")
		return
	}
	var body struct {
		Rating    int    `json:"rating"`
		Rationale string `json:"rationale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Rating < 1 || body.Rating > 5 || strings.TrimSpace(body.Rationale) == "" || len(body.Rationale) > 2000 {
		writeErr(w, http.StatusBadRequest, "rating must be 1–5 and rationale must contain 1–2000 characters")
		return
	}
	userID, actorName := s.accessActor(r)
	var actorID *int64
	if userID > 0 {
		actorID = &userID
	}
	impact, err := as.SetAssetPriorityBusinessImpact(taskID, scoreID, body.Rating, body.Rationale, actorID, actorName)
	if err != nil {
		if strings.Contains(err.Error(), "not in the current task scope") {
			writeErr(w, http.StatusNotFound, "priority entry not found in the current task scope")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"business_impact": impact})
}
