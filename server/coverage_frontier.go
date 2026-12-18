package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
)

func (s *Server) taskCoverageFrontier(w http.ResponseWriter, r *http.Request) {
	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, 400, "invalid task id")
		return
	}
	as := s.m.Assets()
	if as == nil {
		writeErr(w, 503, "asset store not enabled")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, perr := strconv.Atoi(raw); perr == nil && n > 0 {
			limit = n
		}
	}
	frontier, err := as.CoverageFrontierState(taskID, limit)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, 404, "task not found")
			return
		}
		writeErr(w, 500, "coverage frontier query failed: "+err.Error())
		return
	}
	writeJSON(w, 200, frontier)
}

func (s *Server) taskCoverageWaive(w http.ResponseWriter, r *http.Request) {
	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, 400, "invalid task id")
		return
	}
	as := s.m.Assets()
	if as == nil {
		writeErr(w, 503, "asset store not enabled")
		return
	}
	var body struct {
		Surface  string `json:"surface"`
		RiskArea string `json:"risk_area"`
		Actor    string `json:"actor"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid JSON")
		return
	}
	if strings.TrimSpace(body.Reason) == "" {
		writeErr(w, 400, "reason is required for a coverage waiver")
		return
	}
	by := s.approver(r)
	changed, err := as.WaiveCoverageCell(taskID, body.Surface, body.RiskArea, body.Actor, body.Reason, by)
	if err != nil {
		if strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "no matching") {
			writeErr(w, 404, err.Error())
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	riskArea := db.NormalizeRiskArea(body.RiskArea)
	after := map[string]any{
		"task_id": taskID, "waived": changed, "risk_area": riskArea,
		"surface": strings.TrimSpace(body.Surface), "actor": body.Actor, "reason": strings.TrimSpace(body.Reason),
	}
	if s.m != nil && s.m.pg != nil {
		_ = s.m.pg.RecordUserAudit(nil, by, "coverage.waiver", "task:"+strconv.FormatInt(taskID, 10), nil, after, clientIP(r, s.trustedProxies))
	}
	writeJSON(w, 200, after)
}
