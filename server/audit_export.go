package server

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

const auditExportPageSize = 500

// auditExportMaxRows caps a single download so an unfiltered audit export
// cannot consume unbounded memory. The response advertises truncation.
var auditExportMaxRows = 10000

func parseUserAuditFilter(r *http.Request, defaultLimit int) (db.UserAuditFilter, int, error) {
	q := r.URL.Query()
	limit := atoiDefault(q.Get("limit"), defaultLimit)
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 200 {
		limit = 200
	}
	filter := db.UserAuditFilter{
		Action: strings.TrimSpace(q.Get("action")),
		Actor:  strings.TrimSpace(q.Get("actor")),
		Target: strings.TrimSpace(q.Get("target")),
		Query:  strings.TrimSpace(q.Get("query")),
		Limit:  limit,
	}
	switch q.Get("scope") {
	case "", "all":
	case "user":
		filter.UserOnly = true
	case "auth":
		filter.AuthOnly = true
	default:
		return filter, limit, errors.New("bad audit scope")
	}
	if raw := q.Get("before"); raw != "" {
		t, err := parseAuditTime(raw)
		if err != nil {
			return filter, limit, errors.New("bad before timestamp")
		}
		filter.Before = t
	}
	filter.BeforeID, _ = strconv.ParseInt(q.Get("cursor"), 10, 64)
	return filter, limit, nil
}

func parseAuthAuditFilter(r *http.Request, defaultLimit int) (db.UserAuditFilter, int, error) {
	q := r.URL.Query()
	limit := atoiDefault(q.Get("limit"), defaultLimit)
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 200 {
		limit = 200
	}
	filter := db.UserAuditFilter{
		Query:      strings.TrimSpace(q.Get("query")),
		RemoteAddr: strings.TrimSpace(q.Get("ip")),
		AuthOnly:   true,
		Limit:      limit,
	}
	switch q.Get("result") {
	case "", "all":
	case "success":
		filter.Action = "auth.login"
	case "failure":
		filter.Action = "auth.login_failed"
	case "logout":
		filter.Action = "auth.logout"
	case "password":
		filter.Action = "auth.password_change"
	default:
		return filter, limit, errors.New("bad result filter")
	}
	if raw := q.Get("since"); raw != "" {
		t, err := parseAuditTime(raw)
		if err != nil {
			return filter, limit, errors.New("bad since timestamp")
		}
		filter.Since = t
	}
	if raw := q.Get("before"); raw != "" {
		t, err := parseAuditTime(raw)
		if err != nil {
			return filter, limit, errors.New("bad before timestamp")
		}
		filter.Before = t
	}
	filter.BeforeID, _ = strconv.ParseInt(q.Get("cursor"), 10, 64)
	return filter, limit, nil
}

func collectAuditEvents(pg *db.DB, filter db.UserAuditFilter, maxRows int) ([]db.UserAuditEvent, bool, error) {
	if maxRows <= 0 {
		maxRows = auditExportMaxRows
	}
	out := make([]db.UserAuditEvent, 0, 64)
	pageFilter := filter
	for len(out) <= maxRows {
		remaining := maxRows + 1 - len(out)
		if remaining > auditExportPageSize {
			remaining = auditExportPageSize
		}
		pageFilter.Limit = remaining
		page, err := pg.ListUserAudit(pageFilter)
		if err != nil {
			return nil, false, err
		}
		if len(page) == 0 {
			break
		}
		out = append(out, page...)
		if len(out) > maxRows {
			return out[:maxRows], true, nil
		}
		if len(page) < remaining {
			break
		}
		last := page[len(page)-1]
		pageFilter.Before = last.OccurredAt
		pageFilter.BeforeID = last.ID
	}
	return out, false, nil
}

func safeAuditCSVCell(value string) string {
	if value == "" {
		return value
	}
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	return value
}

func formatAuditJSON(raw []byte) string {
	value := strings.TrimSpace(string(raw))
	if value == "null" {
		return ""
	}
	return value
}

func exportUserAuditCSV(w http.ResponseWriter, pg *db.DB, filter db.UserAuditFilter, baseName string) {
	events, truncated, err := collectAuditEvents(pg, filter, auditExportMaxRows)
	if err != nil {
		writeErr(w, 503, errDataSourceUnavailable)
		return
	}
	filename := fmt.Sprintf("%s-%s.csv", baseName, time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-SUNCROW-Audit-Exported", strconv.Itoa(len(events)))
	if truncated {
		w.Header().Set("X-SUNCROW-Audit-Truncated", "true")
	}
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"occurred_at", "actor_user_id", "actor_id", "action", "target", "remote_addr", "before", "after",
	}); err != nil {
		log.Printf("[audit-export] write header: %v", err)
		return
	}
	for _, event := range events {
		actorUserID := ""
		if event.ActorUserID != nil {
			actorUserID = strconv.FormatInt(*event.ActorUserID, 10)
		}
		row := []string{
			event.OccurredAt.UTC().Format(time.RFC3339Nano),
			actorUserID,
			event.ActorID,
			event.Action,
			event.Target,
			event.RemoteAddr,
			formatAuditJSON(event.Before),
			formatAuditJSON(event.After),
		}
		for i := range row {
			row[i] = safeAuditCSVCell(row[i])
		}
		if err := cw.Write(row); err != nil {
			log.Printf("[audit-export] write row: %v", err)
			return
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		log.Printf("[audit-export] flush: %v", err)
	}
}

// GET /api/admin/audit/export — CSV export using the same filters as the list.
func (s *Server) adminUserAuditExport(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	filter, _, err := parseUserAuditFilter(r, 50)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	exportUserAuditCSV(w, pg, filter, "suncrow-account-audit")
}

// GET /api/admin/auth-audit/export — CSV export using the login audit filters.
func (s *Server) adminAuthAuditExport(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	filter, _, err := parseAuthAuditFilter(r, 50)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	exportUserAuditCSV(w, pg, filter, "suncrow-login-audit")
}
