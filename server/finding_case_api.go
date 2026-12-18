package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
)

const (
	maxFindingCaseRequestBytes = 2 << 20
	maxFindingCaseSmallBytes   = 256 << 10
)

// findingDTOStandaloneID returns the standalone findings-table id carried by a
// FindingDTO. Task-node rows use ID as the exploration node id, so ID must never
// be used as a fallback: it could collide with an unrelated standalone finding.
func findingDTOStandaloneID(d FindingDTO) int64 {
	raw := strings.TrimSpace(d.FindingID)
	if raw == "" {
		return 0
	}
	id, _ := strconv.ParseInt(raw, 10, 64)
	return id
}

func (s *Server) findingCaseIDsByIds(ids []int64) map[int64]int64 {
	if s == nil || s.m == nil || s.m.pg == nil || len(ids) == 0 {
		return nil
	}
	cases, err := s.m.pg.FindingCaseIDsByFindingIDs(ids)
	if err != nil {
		log.Printf("[finding-case] batch lookup: %v", err)
		return nil
	}
	return cases
}

// attachFindingCaseIDs fills FindingCaseID for a DTO batch with one DB query.
func (s *Server) attachFindingCaseIDs(dtos []FindingDTO) {
	if len(dtos) == 0 {
		return
	}
	ids := make([]int64, 0, len(dtos))
	for _, d := range dtos {
		if id := findingDTOStandaloneID(d); id > 0 {
			ids = append(ids, id)
		}
	}
	cases := s.findingCaseIDsByIds(ids)
	if len(cases) == 0 {
		return
	}
	for i := range dtos {
		if id := findingDTOStandaloneID(dtos[i]); id > 0 {
			if caseID := cases[id]; caseID > 0 {
				dtos[i].FindingCaseID = i64s(caseID)
			}
		}
	}
}

func (s *Server) attachFindingCaseID(dto *FindingDTO) {
	if dto == nil {
		return
	}
	id := findingDTOStandaloneID(*dto)
	if id <= 0 {
		return
	}
	if cases := s.findingCaseIDsByIds([]int64{id}); cases[id] > 0 {
		dto.FindingCaseID = i64s(cases[id])
	}
}

func parseFindingCaseID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue(name)), 10, 64)
	return id, err == nil && id > 0
}

func decodeFindingCaseBody(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := decode(w, r, dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		}
		return false
	}
	return true
}

func (s *Server) findingCaseActor(r *http.Request) string {
	if p := s.requestPrincipal(r); p != nil && p.User != nil && strings.TrimSpace(p.User.Username) != "" {
		return p.User.Username
	}
	if actor := strings.TrimSpace(s.approver(r)); actor != "" {
		return actor
	}
	return "operator"
}

func (s *Server) auditFindingCase(r *http.Request, action string, taskID, caseID int64, after map[string]any) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	actor := s.findingCaseActor(r)
	var userID *int64
	if p := s.requestPrincipal(r); p != nil && p.User != nil && p.User.ID > 0 {
		id := p.User.ID
		userID = &id
	}
	if after == nil {
		after = map[string]any{}
	}
	after["task_id"] = taskID
	after["case_id"] = caseID
	_ = s.m.pg.RecordUserAudit(userID, actor, action, fmt.Sprintf("finding_case:%d", caseID), nil, after, clientIP(r, s.trustedProxies))
}

func writeFindingCaseError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrFindingCaseVersionConflict), errors.Is(err, db.ErrFindingCaseConflict):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrFindingCaseNotFound), errors.Is(err, db.ErrFindingNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, db.ErrFindingCaseInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) findingCasesReady(w http.ResponseWriter) bool {
	if s.m == nil || s.m.pg == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return false
	}
	return true
}

func (s *Server) listFindingCases(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok || t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	limit := findingPaginationParam(r.URL.Query().Get("limit"), 50, 200)
	cases, err := s.m.pg.ListFindingCases(taskID, limit)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": i64s(taskID),
		"items":   cases,
	})
}

func (s *Server) createFindingCase(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok || t == nil {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || taskID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid task id")
		return
	}
	var body struct {
		FindingIDs []int64 `json:"finding_ids"`
		Title      string  `json:"title"`
		Summary    string  `json:"summary"`
		Severity   string  `json:"severity"`
	}
	if !decodeFindingCaseBody(w, r, &body, maxFindingCaseSmallBytes) {
		return
	}
	c, err := s.m.pg.CreateFindingCase(taskID, body.Title, body.Summary, body.Severity, s.findingCaseActor(r), body.FindingIDs)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	s.auditFindingCase(r, "finding_case.create", taskID, c.ID, map[string]any{
		"finding_ids": body.FindingIDs,
		"title":       c.Title,
	})
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) getFindingCase(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	caseID, ok := parseFindingCaseID(r, "case_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid finding case id")
		return
	}
	taskID, err := s.m.pg.FindingCaseTaskID(caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	c, err := s.m.pg.GetFindingCase(taskID, caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) mergeIntoFindingCase(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	caseID, ok := parseFindingCaseID(r, "case_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid finding case id")
		return
	}
	taskID, err := s.m.pg.FindingCaseTaskID(caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	var body struct {
		FindingIDs []int64 `json:"finding_ids"`
	}
	if !decodeFindingCaseBody(w, r, &body, maxFindingCaseSmallBytes) {
		return
	}
	c, err := s.m.pg.MergeIntoFindingCase(taskID, caseID, body.FindingIDs, s.findingCaseActor(r))
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	s.auditFindingCase(r, "finding_case.merge", taskID, caseID, map[string]any{
		"finding_ids": body.FindingIDs,
	})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) detachFindingCaseMember(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	caseID, ok := parseFindingCaseID(r, "case_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid finding case id")
		return
	}
	taskID, err := s.m.pg.FindingCaseTaskID(caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	var body struct {
		FindingID int64  `json:"finding_id"`
		Reason    string `json:"reason"`
	}
	if !decodeFindingCaseBody(w, r, &body, maxFindingCaseSmallBytes) {
		return
	}
	if body.FindingID <= 0 {
		writeErr(w, http.StatusBadRequest, "finding_id is required")
		return
	}
	if strings.TrimSpace(body.Reason) == "" {
		writeErr(w, http.StatusBadRequest, "reason is required to detach a finding")
		return
	}
	c, err := s.m.pg.DetachFindingFromCase(taskID, caseID, body.FindingID, body.Reason, s.findingCaseActor(r))
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	s.auditFindingCase(r, "finding_case.detach", taskID, caseID, map[string]any{
		"finding_id": body.FindingID,
		"reason":     strings.TrimSpace(body.Reason),
		"state":      c.State,
	})
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) reviewFindingCase(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	caseID, ok := parseFindingCaseID(r, "case_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid finding case id")
		return
	}
	taskID, err := s.m.pg.FindingCaseTaskID(caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	var body struct {
		FindingID         int64  `json:"finding_id"`
		Decision          string `json:"decision"`
		Reason            string `json:"reason"`
		RootCauseEvidence string `json:"root_cause_evidence"`
	}
	if !decodeFindingCaseBody(w, r, &body, maxFindingCaseSmallBytes) {
		return
	}
	if body.FindingID <= 0 {
		writeErr(w, http.StatusBadRequest, "finding_id is required")
		return
	}
	decision := strings.ToLower(strings.TrimSpace(body.Decision))
	if decision != db.FindingCaseDecisionMerged && decision != db.FindingCaseDecisionIndependent {
		writeErr(w, http.StatusBadRequest, "decision must be merged or independent")
		return
	}
	review, err := s.m.pg.RecordFindingCaseReview(taskID, caseID, body.FindingID, decision, body.Reason, body.RootCauseEvidence, s.findingCaseActor(r))
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	s.auditFindingCase(r, "finding_case.review", taskID, caseID, map[string]any{
		"finding_id":          body.FindingID,
		"decision":            review.Decision,
		"requested":           decision,
		"downgraded":          decision != review.Decision,
		"reason":              review.Reason,
		"root_cause_provided": strings.TrimSpace(body.RootCauseEvidence) != "",
	})
	writeJSON(w, http.StatusOK, review)
}

func (s *Server) updateFindingCaseReport(w http.ResponseWriter, r *http.Request) {
	if !s.findingCasesReady(w) {
		return
	}
	caseID, ok := parseFindingCaseID(r, "case_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid finding case id")
		return
	}
	taskID, err := s.m.pg.FindingCaseTaskID(caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	var body struct {
		ExpectedVersion *int64  `json:"expected_version"`
		Title           *string `json:"title"`
		Summary         *string `json:"summary"`
		Severity        *string `json:"severity"`
		Report          *string `json:"report"`
	}
	if !decodeFindingCaseBody(w, r, &body, maxFindingCaseRequestBytes) {
		return
	}
	if body.ExpectedVersion == nil || *body.ExpectedVersion <= 0 {
		writeErr(w, http.StatusBadRequest, "expected_version is required and must be positive")
		return
	}
	if body.Title == nil && body.Summary == nil && body.Severity == nil && body.Report == nil {
		writeErr(w, http.StatusBadRequest, "at least one of title, summary, severity or report must be provided")
		return
	}
	current, err := s.m.pg.GetFindingCase(taskID, caseID)
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	title, summary, severity, report := current.Title, current.Summary, current.Severity, current.Report
	if body.Title != nil {
		title = *body.Title
	}
	if body.Summary != nil {
		summary = *body.Summary
	}
	if body.Severity != nil {
		severity = *body.Severity
	}
	if body.Report != nil {
		report = *body.Report
	}
	c, err := s.m.pg.UpdateFindingCaseReport(taskID, caseID, *body.ExpectedVersion, title, summary, severity, report, s.findingCaseActor(r))
	if err != nil {
		writeFindingCaseError(w, err)
		return
	}
	s.auditFindingCase(r, "finding_case.report_update", taskID, caseID, map[string]any{
		"expected_version": *body.ExpectedVersion,
		"new_version":      c.ReportVersion,
		"title":            c.Title,
		"severity":         c.Severity,
	})
	writeJSON(w, http.StatusOK, c)
}
