package db

import (
	"encoding/json"
	"time"
)

// UserAuditEvent is one authentication or user-lifecycle row from
// audit_events.
type UserAuditEvent struct {
	ID          int64           `json:"id"`
	OccurredAt  time.Time       `json:"occurred_at"`
	ActorUserID *int64          `json:"actor_user_id,omitempty"`
	ActorID     string          `json:"actor_id"`
	Action      string          `json:"action"`
	Target      string          `json:"target"`
	Before      json.RawMessage `json:"before,omitempty"`
	After       json.RawMessage `json:"after,omitempty"`
	RemoteAddr  string          `json:"remote_addr,omitempty"`
}

// RecordUserAudit appends one authentication/user lifecycle event. A nil
// before or after is stored as SQL NULL. It never replaces an error from the
// caller's main operation.
func (d *DB) RecordUserAudit(actorUserID *int64, actorID, action, target string, before, after any, remoteAddr string) error {
	if actorID == "" {
		actorID = "system"
	}
	toJSON := func(v any) (any, error) {
		if v == nil {
			return nil, nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return string(b), nil
	}
	b, err := toJSON(before)
	if err != nil {
		return err
	}
	a, err := toJSON(after)
	if err != nil {
		return err
	}
	_, err = d.Exec(`INSERT INTO audit_events
(actor_type, actor_id, actor_user_id, action, target, before, after, remote_addr)
VALUES ('user', $1, $2, $3, $4, $5::jsonb, $6::jsonb, $7)`,
		actorID, actorUserID, action, target, b, a, remoteAddr)
	return err
}

// UserAuditFilter selects authentication/user lifecycle audit rows.
type UserAuditFilter struct {
	Action     string
	Actor      string
	Target     string
	Query      string
	RemoteAddr string
	Before     time.Time
	Since      time.Time
	BeforeID   int64
	AuthOnly   bool
	UserOnly   bool
	Limit      int
}

// ListUserAudit returns auth.* and user.* audit events, newest first.
func (d *DB) ListUserAudit(f UserAuditFilter) ([]UserAuditEvent, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var before any
	if !f.Before.IsZero() {
		before = f.Before
	}
	var since any
	if !f.Since.IsZero() {
		since = f.Since
	}
	rows, err := d.Query(`SELECT id, occurred_at, actor_user_id, actor_id, action, target, before, after, remote_addr
FROM audit_events
WHERE (action LIKE 'user.%' OR action LIKE 'auth.%')
  AND ($1 = '' OR action = $1)
  AND ($2 = '' OR actor_id = $2)
  AND ($3 = '' OR target = $3)
  AND ($4::timestamptz IS NULL
       OR ($8::bigint <> 0 AND occurred_at <= $4 AND id < $8)
       OR ($8::bigint = 0 AND occurred_at < $4))
  AND ($5 = '' OR remote_addr ILIKE '%' || $5 || '%')
  AND ($6 = '' OR actor_id ILIKE '%' || $6 || '%' OR target ILIKE '%' || $6 || '%')
  AND ($7::timestamptz IS NULL OR occurred_at >= $7)
  AND ($8::bigint = 0 OR $4::timestamptz IS NOT NULL OR id < $8)
  AND ($9::boolean = FALSE OR action LIKE 'auth.%')
  AND ($11::boolean = FALSE OR action LIKE 'user.%')
ORDER BY occurred_at DESC, id DESC
LIMIT $10`, f.Action, f.Actor, f.Target, before, f.RemoteAddr, f.Query, since, f.BeforeID, f.AuthOnly,
		limit, f.UserOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserAuditEvent
	for rows.Next() {
		var e UserAuditEvent
		var before, after []byte
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.ActorUserID, &e.ActorID, &e.Action,
			&e.Target, &before, &after, &e.RemoteAddr); err != nil {
			return nil, err
		}
		e.Before = json.RawMessage(before)
		e.After = json.RawMessage(after)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AuthAuditSummary is the authentication activity for the current account, IP,
// and time filters. It intentionally ignores the event-type filter so the
// header counts stay stable while an operator narrows the list.
type AuthAuditSummary struct {
	SignIns   int64 `json:"sign_ins"`
	Failures  int64 `json:"failures"`
	UniqueIPs int64 `json:"unique_ips"`
}

func (d *DB) SummarizeAuthAudit(f UserAuditFilter) (AuthAuditSummary, error) {
	var since any
	if !f.Since.IsZero() {
		since = f.Since
	}
	var out AuthAuditSummary
	err := d.QueryRow(`SELECT
  count(*) FILTER (WHERE action = 'auth.login'),
  count(*) FILTER (WHERE action = 'auth.login_failed'),
  count(DISTINCT remote_addr) FILTER (
    WHERE remote_addr <> '' AND action IN ('auth.login', 'auth.login_failed')
  )
FROM audit_events
WHERE action LIKE 'auth.%'
  AND ($1 = '' OR actor_id ILIKE '%' || $1 || '%' OR target ILIKE '%' || $1 || '%')
  AND ($2 = '' OR remote_addr ILIKE '%' || $2 || '%')
  AND ($3::timestamptz IS NULL OR occurred_at >= $3)`,
		f.Query, f.RemoteAddr, since).Scan(&out.SignIns, &out.Failures, &out.UniqueIPs)
	if err != nil {
		return AuthAuditSummary{}, err
	}
	return out, nil
}

// PruneUserAudit removes authentication and account-lifecycle audit rows older
// than before. Non-user audit families (tasks, companies, runners, access,
// proxy, ...) share audit_events and are deliberately untouched.
func (d *DB) PruneUserAudit(before time.Time) (int64, error) {
	res, err := d.Exec(`DELETE FROM audit_events
WHERE occurred_at < $1
  AND (action LIKE 'auth.%' OR action LIKE 'user.%')`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
