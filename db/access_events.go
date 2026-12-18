package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"
)

type AccessEvent struct {
	ID              int64           `json:"id"`
	OccurredAt      time.Time       `json:"occurred_at"`
	ActorType       string          `json:"actor_type"`
	ActorID         string          `json:"actor_id,omitempty"`
	CompanyID       *int64          `json:"company_id,omitempty"`
	AssetID         *int64          `json:"asset_id,omitempty"`
	PostexSessionID *int64          `json:"postex_session_id,omitempty"`
	PostexActionID  *int64          `json:"postex_action_id,omitempty"`
	ApprovalID      *int64          `json:"approval_id,omitempty"`
	Action          string          `json:"action"`
	Target          string          `json:"target,omitempty"`
	Before          json.RawMessage `json:"before,omitempty"`
	After           json.RawMessage `json:"after,omitempty"`
	NetworkPath     string          `json:"network_path,omitempty"`
	RiskTier        string          `json:"risk_tier,omitempty"`
}

// ListAccessEvents tails the shared audit sequence. after <= 0 starts at the
// current head so a reconnect does not replay the whole history.
func (d *DB) ListAccessEvents(ctx context.Context, after, companyID int64, limit int) ([]AccessEvent, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if after <= 0 {
		if err := d.QueryRowContext(ctx, `SELECT COALESCE(max(id),0) FROM audit_events`).Scan(&after); err != nil {
			return nil, after, err
		}
	}
	args := []any{after}
	where := `id > $1 AND (
        action LIKE 'access.%' OR action LIKE 'session.%' OR
        action LIKE 'webshell.%' OR action LIKE 'c2.%'
    )`
	if companyID > 0 {
		args = append(args, companyID)
		where += ` AND company_id=$2`
	}
	args = append(args, limit)
	rows, err := d.QueryContext(ctx, `
SELECT id, occurred_at, actor_type, actor_id, company_id, asset_id,
       postex_session_id, postex_action_id, approval_id, action, target,
       before, after, network_path, risk_tier
FROM audit_events
WHERE `+where+`
ORDER BY id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	out := []AccessEvent{}
	next := after
	for rows.Next() {
		var e AccessEvent
		var company, asset, sessionID, actionID, approvalID sql.NullInt64
		var before, afterJSON []byte
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.ActorType, &e.ActorID, &company, &asset,
			&sessionID, &actionID, &approvalID, &e.Action, &e.Target, &before, &afterJSON,
			&e.NetworkPath, &e.RiskTier); err != nil {
			return nil, after, err
		}
		setNullInt := func(v sql.NullInt64, dst **int64) {
			if v.Valid {
				n := v.Int64
				*dst = &n
			}
		}
		setNullInt(company, &e.CompanyID)
		setNullInt(asset, &e.AssetID)
		setNullInt(sessionID, &e.PostexSessionID)
		setNullInt(actionID, &e.PostexActionID)
		setNullInt(approvalID, &e.ApprovalID)
		if len(before) > 0 {
			e.Before = before
		}
		if len(afterJSON) > 0 {
			e.After = afterJSON
		}
		if e.ID > next {
			next = e.ID
		}
		out = append(out, e)
	}
	return out, next, rows.Err()
}
