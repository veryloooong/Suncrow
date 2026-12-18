package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrPostexNotWebShell = errors.New("operation only applies to WebShell sessions")

// CreateInterceptPendingTTL is the non-blocking approval record used by the
// Access Plane. It does not wait for a decision and does not need a
// conversation: access actions are task-scoped, so task_id is stored directly.
func (d *DB) CreateInterceptPendingTTL(ctx context.Context, convID int64, taskID, agentName, toolName string, input []byte, reason string, ttl time.Duration, audits ...*InterceptAudit) (int64, time.Time, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	raw := json.RawMessage(input)
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	var convIDPtr *int64
	if convID != 0 {
		convIDPtr = &convID
	}
	var taskIDPtr *string
	if strings.TrimSpace(taskID) != "" {
		taskIDPtr = &taskID
	}
	expiresAt := time.Now().Add(ttl)
	var id int64
	err := d.QueryRowContext(ctx, `
INSERT INTO intercept_pending(conversation_id, task_id, agent_name, tool_name,
    tool_input, reason, decision_source, audit, expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
RETURNING id`, convIDPtr, taskIDPtr, agentName, toolName, raw, reason,
		interceptSource(0, reason), firstAudit(audits), expiresAt).Scan(&id)
	return id, expiresAt, err
}

// ApprovalReconcileResult counts the actions the reconciler moved.
type ApprovalReconcileResult struct {
	Queued   int64 `json:"queued"`
	Denied   int64 `json:"denied"`
	TimedOut int64 `json:"timed_out"`
}

// CreatePostexApproval creates one intercept_pending row with an expiry and
// binds it to an action that is already in awaiting_approval. The approval and
// the action link commit together so an action never waits on a missing card.
func (d *DB) CreatePostexApproval(ctx context.Context, actionID, taskID int64, toolName string, input []byte, reason string, ttl time.Duration) (int64, time.Time, error) {
	if actionID <= 0 || taskID <= 0 {
		return 0, time.Time{}, fmt.Errorf("%w: action_id and task_id are required", ErrPostexActionInvalid)
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	raw := json.RawMessage(input)
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	expiresAt := time.Now().Add(ttl)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, time.Time{}, err
	}
	defer tx.Rollback()
	var pendingID int64
	if err := tx.QueryRowContext(ctx, `
INSERT INTO intercept_pending(conversation_id, task_id, agent_name, tool_name,
    tool_input, reason, decision_source, audit, expires_at)
VALUES (NULL, $1, 'suncrow-access', $2, $3, $4, $5, '{}'::jsonb, $6)
RETURNING id`,
		fmt.Sprintf("%d", taskID), toolName, raw, reason, interceptSource(0, reason), expiresAt).Scan(&pendingID); err != nil {
		return 0, time.Time{}, err
	}
	tag, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='awaiting_approval', approval_id=$2, approval_expires_at=$3
WHERE id=$1 AND status IN ('awaiting_approval','queued')`, actionID, pendingID, expiresAt)
	if err != nil {
		return 0, time.Time{}, err
	}
	if n, _ := tag.RowsAffected(); n != 1 {
		return 0, time.Time{}, fmt.Errorf("%w: action %d is not waiting for approval", ErrPostexActionConflict, actionID)
	}
	if err := tx.Commit(); err != nil {
		return 0, time.Time{}, err
	}
	return pendingID, expiresAt, nil
}

// BindPostexApproval links an already-created pending card to its action.
func (d *DB) BindPostexApproval(ctx context.Context, actionID, pendingID int64, expiresAt time.Time) error {
	if actionID <= 0 || pendingID <= 0 {
		return fmt.Errorf("%w: action_id and pending_id are required", ErrPostexActionInvalid)
	}
	tag, err := d.ExecContext(ctx, `
UPDATE postex_actions
SET status='awaiting_approval', approval_id=$2, approval_expires_at=$3
WHERE id=$1 AND status='awaiting_approval'`, actionID, pendingID, expiresAt)
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: action %d is not waiting for approval", ErrPostexActionConflict, actionID)
	}
	return nil
}

// ReconcilePostexApprovals is the DB-authoritative bridge from a human (or
// timeout) decision to the action row. It also sweeps expired pending cards.
// Callers run it on a timer and after every decide request.
func (d *DB) ReconcilePostexApprovals(ctx context.Context) (ApprovalReconcileResult, error) {
	var out ApprovalReconcileResult
	if _, err := d.ExecContext(ctx, `
UPDATE intercept_pending
SET status='timeout', decided_at=now(), decided_by='system',
    audit=COALESCE(audit,'{}'::jsonb) || jsonb_build_object(
        'effective_action','deny',
        'decision_reason','approval expired',
        'execution_status','not_executed')
WHERE status='pending' AND expires_at IS NOT NULL AND expires_at <= now()`); err != nil {
		return out, err
	}
	rows, err := d.QueryContext(ctx, `
SELECT a.id, a.session_id, COALESCE(a.task_id,0), a.company_id, a.asset_id, a.authorization_id,
       a.target_host, a.risk_tier, a.network_path, a.policy_epoch,
       p.status, COALESCE(NULLIF(p.audit->>'approver',''), p.decided_by),
       COALESCE(p.decided_at, now())
FROM postex_actions a
JOIN intercept_pending p ON p.id=a.approval_id
WHERE a.status='awaiting_approval'
  AND p.status IN ('allowed','denied','timeout')`)
	if err != nil {
		return out, err
	}
	type pendingAction struct {
		id, sessionID, taskID, companyID, assetID, authorizationID int64
		targetHost, riskTier, networkPath                          string
		policyEpoch                                                int64
		status, approver                                           string
		decidedAt                                                  time.Time
	}
	var items []pendingAction
	for rows.Next() {
		var a pendingAction
		if err := rows.Scan(&a.id, &a.sessionID, &a.taskID, &a.companyID, &a.assetID, &a.authorizationID,
			&a.targetHost, &a.riskTier, &a.networkPath, &a.policyEpoch,
			&a.status, &a.approver, &a.decidedAt); err != nil {
			rows.Close()
			return out, err
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if len(items) == 0 {
		return out, nil
	}
	cfg, cfgErr := d.AccessPlaneConfig()
	for _, a := range items {
		if a.status != "allowed" {
			reason := "approval denied"
			if a.status == "timeout" {
				reason = "approval timed out"
			}
			if err := d.denyApprovedAction(ctx, a.id, a.companyID, a.assetID, a.sessionID, a.targetHost, a.riskTier, a.networkPath, reason); err != nil {
				return out, err
			}
			if a.status == "timeout" {
				out.TimedOut++
			} else {
				out.Denied++
			}
			continue
		}
		reason := ""
		switch {
		case cfgErr != nil:
			reason = "access policy could not be read"
		case !cfg.Enabled:
			reason = "access plane is disabled"
		case a.policyEpoch != cfg.PolicyEpoch:
			reason = "access policy epoch changed"
		}
		if reason == "" {
			session, err := d.GetPostexSession(ctx, a.sessionID)
			switch {
			case err != nil:
				reason = "session is unavailable"
			case session.Status == "closed" || session.Status == "killed" || session.Status == "offline":
				reason = "session is " + session.Status
			case session.Kind == "c2" && !cfg.C2Enabled:
				reason = "C2 is disabled"
			}
		}
		if reason == "" {
			if _, err := d.ActionAuthorization(ctx, a.authorizationID, a.companyID, a.targetHost); err != nil {
				reason = "authorization is no longer active"
			}
		}
		if reason == "" {
			covered, err := d.TaskCoversAsset(ctx, a.taskID, a.companyID, a.assetID)
			if err != nil || !covered {
				reason = "task scope changed"
			}
		}
		if reason != "" {
			if err := d.denyApprovedAction(ctx, a.id, a.companyID, a.assetID, a.sessionID, a.targetHost, a.riskTier, a.networkPath, reason); err != nil {
				return out, err
			}
			out.Denied++
			continue
		}
		if err := d.queueApprovedAction(ctx, a.id, a.companyID, a.assetID, a.sessionID, a.targetHost, a.riskTier, a.networkPath, a.approver, a.decidedAt); err != nil {
			return out, err
		}
		out.Queued++
	}
	if _, err := d.ExecContext(ctx, `
UPDATE postex_actions
SET status='timeout', finished_at=now(), error='approval record removed before decision'
WHERE status='awaiting_approval' AND approval_id IS NULL`); err != nil {
		return out, err
	}
	return out, nil
}

func (d *DB) queueApprovedAction(ctx context.Context, id, companyID, assetID, sessionID int64, targetHost, riskTier, networkPath, approver string, decidedAt time.Time) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tag, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='queued', approved_by_snapshot=$2, approved_at_snapshot=$3,
    approval_expires_at=NULL, error=''
WHERE id=$1 AND status='awaiting_approval'`, id, approver, decidedAt)
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return nil
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       "system",
		ActorID:         "approval-reconciler",
		CompanyID:       &companyID,
		AssetID:         &assetID,
		PostexSessionID: &sessionID,
		PostexActionID:  &id,
		Action:          "access.action.approved",
		Target:          targetHost,
		After:           map[string]any{"status": "queued", "approver": approver},
		NetworkPath:     networkPath,
		RiskTier:        riskTier,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) denyApprovedAction(ctx context.Context, id, companyID, assetID, sessionID int64, targetHost, riskTier, networkPath, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "approval is no longer valid"
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var approvalID sql.NullInt64
	tag, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='denied', finished_at=now(), error=$2, approval_expires_at=NULL
WHERE id=$1 AND status='awaiting_approval'`, id, reason)
	if err != nil {
		return err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return nil
	}
	_ = tx.QueryRowContext(ctx, `SELECT approval_id FROM postex_actions WHERE id=$1`, id).Scan(&approvalID)
	if approvalID.Valid {
		if _, err := tx.ExecContext(ctx, `
UPDATE intercept_pending
SET status='denied', decided_at=now(), decided_by='system',
    audit=COALESCE(audit,'{}'::jsonb) || jsonb_build_object(
        'effective_action','deny',
        'decision_reason',$2::text,
        'execution_status','not_executed')
WHERE id=$1 AND status IN ('pending','allowed')`, approvalID.Int64, reason); err != nil {
			return err
		}
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       "system",
		ActorID:         "approval-reconciler",
		CompanyID:       &companyID,
		AssetID:         &assetID,
		PostexSessionID: &sessionID,
		PostexActionID:  &id,
		Action:          "access.action.denied",
		Target:          targetHost,
		After:           map[string]any{"status": "denied", "reason": reason},
		NetworkPath:     networkPath,
		RiskTier:        riskTier,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// OnApprovalResolved is the low-latency hook called after a human decide. It
// is best-effort; the timer reconciler remains authoritative.
func (d *DB) OnApprovalResolved(ctx context.Context, pendingID int64) error {
	if pendingID <= 0 {
		return nil
	}
	_, err := d.ReconcilePostexApprovals(ctx)
	return err
}

// CancelPostexAction handles awaiting/queued actions immediately. Running
// actions only get a cancellation request; the dispatcher reports the real
// result afterwards.
func (d *DB) CancelPostexAction(ctx context.Context, id int64, actor string) (*PostexAction, error) {
	action, err := d.GetPostexAction(ctx, id)
	if err != nil {
		return nil, err
	}
	switch action.Status {
	case "awaiting_approval", "queued":
		if _, err := d.ExecContext(ctx, `
UPDATE postex_actions
SET status='cancelled', finished_at=now(), error='cancelled before dispatch',
    cancel_requested_at=now(), cancel_requested_by=$2, approval_expires_at=NULL
WHERE id=$1 AND status IN ('awaiting_approval','queued')`, id, actor); err != nil {
			return nil, err
		}
		if action.ApprovalID != nil {
			_, _ = d.ExecContext(ctx, `
UPDATE intercept_pending
SET status='denied', decided_at=now(), decided_by='system',
    audit=COALESCE(audit,'{}'::jsonb) || jsonb_build_object(
        'effective_action','deny',
        'decision_reason','cancelled by operator',
        'execution_status','not_executed')
WHERE id=$1 AND status='pending'`, *action.ApprovalID)
		}
	case "dispatching", "running":
		if _, err := d.ExecContext(ctx, `
UPDATE postex_actions
SET status='cancelling', cancel_requested_at=now(), cancel_requested_by=$2
WHERE id=$1 AND status IN ('dispatching','running')`, id, actor); err != nil {
			return nil, err
		}
	case "cancelling":
		// idempotent
	default:
		return nil, fmt.Errorf("%w: action is %s", ErrPostexActionInvalid, action.Status)
	}
	return d.GetPostexAction(ctx, id)
}

// ResolvePostexActionUnknown records the human decision for an unknown result.
// It never rewrites the command or output.
func (d *DB) ResolvePostexActionUnknown(ctx context.Context, id int64, resolution, actor, note string) (*PostexAction, error) {
	resolution = strings.ToLower(strings.TrimSpace(resolution))
	if resolution != "success" && resolution != "failed" {
		return nil, fmt.Errorf("%w: resolution must be success or failed", ErrPostexActionInvalid)
	}
	if strings.TrimSpace(note) == "" {
		return nil, fmt.Errorf("%w: resolution note is required", ErrPostexActionInvalid)
	}
	action, err := d.GetPostexAction(ctx, id)
	if err != nil {
		return nil, err
	}
	if action.Status != "unknown" {
		return nil, fmt.Errorf("%w: action is %s, not unknown", ErrPostexActionInvalid, action.Status)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	tag, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status=$2, resolved_at=now(), resolved_by=$3, resolution_note=$4,
    finished_at=COALESCE(finished_at, now()), error=CASE WHEN $2='success' THEN '' ELSE error END
WHERE id=$1 AND status='unknown'`, id, resolution, actor, note)
	if err != nil {
		return nil, err
	}
	if n, _ := tag.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("%w: action is no longer unknown", ErrPostexActionInvalid)
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       "user",
		ActorID:         actor,
		CompanyID:       &action.CompanyID,
		AssetID:         &action.AssetID,
		PostexSessionID: &action.SessionID,
		PostexActionID:  &id,
		Action:          "access.action.resolved_unknown",
		Target:          action.TargetHost,
		After:           map[string]any{"resolution": resolution, "note": note},
		NetworkPath:     action.NetworkPath,
		RiskTier:        action.RiskTier,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetPostexAction(ctx, id)
}

// CloseWebshellSession denies unstarted actions, marks the session closed (or
// closing while a request is still in flight) and never touches C2 sessions.
func (d *DB) CloseWebshellSession(ctx context.Context, sessionID int64, force bool) (*PostexSession, error) {
	session, err := d.GetPostexSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if session.Kind != "webshell" {
		return nil, ErrPostexNotWebShell
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var approvalIDs []int64
	rows, err := tx.QueryContext(ctx, `
UPDATE postex_actions
SET status='denied', finished_at=now(), error='session closed', approval_expires_at=NULL
WHERE session_id=$1 AND status IN ('awaiting_approval','queued')
RETURNING approval_id`, sessionID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id sql.NullInt64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		if id.Valid {
			approvalIDs = append(approvalIDs, id.Int64)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(approvalIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `
UPDATE intercept_pending
SET status='denied', decided_at=now(), decided_by='system',
    audit=COALESCE(audit,'{}'::jsonb) || jsonb_build_object(
        'effective_action','deny',
        'decision_reason','session closed',
        'execution_status','not_executed')
WHERE id = ANY($1::bigint[]) AND status='pending'`, int64Array(approvalIDs)); err != nil {
			return nil, err
		}
	}
	if force {
		if _, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='unknown', unknown_at=now(), finished_at=now(),
    error=CASE WHEN error='' THEN 'force-closed before result was confirmed' ELSE error END
WHERE session_id=$1 AND status IN ('running','cancelling')`, sessionID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='denied', finished_at=now(), error='session force-closed before dispatch',
    approval_expires_at=NULL
WHERE session_id=$1 AND status='dispatching'`, sessionID); err != nil {
			return nil, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
UPDATE postex_actions
SET status='denied', finished_at=now(), error='session closed before dispatch',
    approval_expires_at=NULL
WHERE session_id=$1 AND status='dispatching'`, sessionID); err != nil {
			return nil, err
		}
	}
	var live int64
	if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM postex_actions
WHERE session_id=$1 AND status IN ('dispatching','running','cancelling')`, sessionID).Scan(&live); err != nil {
		return nil, err
	}
	next := "closed"
	if live > 0 {
		next = "closing"
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE postex_sessions
SET status=$2, closed_at=CASE WHEN $2='closed' THEN now() ELSE closed_at END, updated_at=now()
WHERE id=$1`, sessionID, next); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetPostexSession(ctx, sessionID)
}

// FinishClosingSession is called by the dispatcher after the last in-flight
// action of a closing WebShell session reaches a terminal state.
func (d *DB) FinishClosingSession(ctx context.Context, sessionID int64) error {
	_, err := d.ExecContext(ctx, `
UPDATE postex_sessions s
SET status='closed', closed_at=now(), updated_at=now()
WHERE s.id=$1 AND s.status='closing'
  AND NOT EXISTS (
    SELECT 1 FROM postex_actions a
    WHERE a.session_id=s.id AND a.status IN ('dispatching','running','cancelling')
  )`, sessionID)
	return err
}
