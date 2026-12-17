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

var (
	ErrPostexActionInvalid  = errors.New("invalid Access action")
	ErrPostexActionConflict = errors.New("Access action conflicts with an existing idempotency key")
	ErrAccessAuthorization  = errors.New("no active company authorization covers the target")
)

// PostexActionInput carries the values the service resolved before insert.
// Every snapshot must already be validated; the DB layer only checks shape.
type PostexActionInput struct {
	SessionID           int64
	CompanyID           int64
	AssetID             int64
	AuthorizationID     int64
	AuthorizationRef    string
	AuthorizationEndsAt *time.Time
	CompanyName         string
	AssetLabel          string
	AttributionMethod   string
	AttributionNote     string
	AttributedBy        string
	AttributedByUserID  *int64
	AttributionRevision int64
	TargetHostSource    string
	TaskID              int64
	TaskName            string
	TargetHost          string
	TargetPort          int
	NetworkPath         string
	Action              string
	ProviderTaskType    string
	RiskTier            string
	RiskReason          string
	ClassifierVersion   string
	Source              string
	ActorID             string
	ActorUserID         *int64
	AgentKey            string
	Status              string
	Command             string
	CWDSnapshot         string
	Request             map[string]any
	IdempotencyKey      string
	RequestSHA256       string
	PolicyEpoch         int64
}

func (in PostexActionInput) validate() error {
	switch {
	case in.SessionID <= 0:
		return fmt.Errorf("%w: session_id is required", ErrPostexActionInvalid)
	case in.CompanyID <= 0 || in.AssetID <= 0 || in.AuthorizationID <= 0:
		return fmt.Errorf("%w: company, asset and authorization are required", ErrPostexActionInvalid)
	case in.TargetHost == "":
		return fmt.Errorf("%w: target_host is required", ErrPostexActionInvalid)
	case in.NetworkPath != "provider" && (in.TargetPort <= 0 || in.TargetPort > 65535):
		return fmt.Errorf("%w: target_port is required", ErrPostexActionInvalid)
	case in.NetworkPath == "provider" && in.TargetPort != 0:
		return fmt.Errorf("%w: provider actions must not carry a target_port", ErrPostexActionInvalid)
	case in.Action == "" || in.ClassifierVersion == "" || in.RiskTier == "":
		return fmt.Errorf("%w: action, risk_tier and classifier_version are required", ErrPostexActionInvalid)
	case in.NetworkPath != "direct" && in.NetworkPath != "task_egress" && in.NetworkPath != "provider":
		return fmt.Errorf("%w: invalid network_path", ErrPostexActionInvalid)
	case in.Status == "":
		return fmt.Errorf("%w: status is required", ErrPostexActionInvalid)
	case in.NetworkPath == "provider" && strings.TrimSpace(in.ProviderTaskType) == "":
		return fmt.Errorf("%w: provider_task_type is required for provider actions", ErrPostexActionInvalid)
	case in.NetworkPath != "provider" && strings.TrimSpace(in.ProviderTaskType) != "":
		return fmt.Errorf("%w: provider_task_type is only valid for provider actions", ErrPostexActionInvalid)
	case in.IdempotencyKey != "" && (in.ActorID == "" || in.RequestSHA256 == ""):
		return fmt.Errorf("%w: idempotency requires actor_id and request_sha256", ErrPostexActionInvalid)
	}
	return nil
}

func (d *DB) InsertPostexAction(ctx context.Context, in PostexActionInput) (*PostexAction, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	request := any("{}")
	if len(in.Request) > 0 {
		raw, err := json.Marshal(in.Request)
		if err != nil {
			return nil, err
		}
		request = string(raw)
	}
	var targetPort any
	if in.NetworkPath != "provider" {
		targetPort = in.TargetPort
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx, `
INSERT INTO postex_actions (
    session_id, company_id, asset_id, authorization_id, authorization_ref_snapshot,
    authorization_ends_at_snapshot, company_name_snapshot, asset_label_snapshot,
    attribution_method_snapshot, attribution_note_snapshot, attributed_by_snapshot,
    attributed_by_user_id_snapshot, attribution_revision_snapshot, target_host_source_snapshot,
    task_id, task_name_snapshot, target_host, target_port, network_path, action,
    provider_task_type, risk_tier, risk_reason, classifier_version, source, actor_id,
    agent_key, status, request, command, cwd_snapshot, idempotency_key, request_sha256,
    policy_epoch
) VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,
    $15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29::jsonb,$30,$31,$32,$33,$34
)
RETURNING id`,
		in.SessionID, in.CompanyID, in.AssetID, in.AuthorizationID, in.AuthorizationRef,
		in.AuthorizationEndsAt, in.CompanyName, in.AssetLabel,
		in.AttributionMethod, in.AttributionNote, in.AttributedBy,
		in.AttributedByUserID, in.AttributionRevision, in.TargetHostSource,
		in.TaskID, in.TaskName, in.TargetHost, targetPort, in.NetworkPath, in.Action,
		in.ProviderTaskType, in.RiskTier, in.RiskReason, in.ClassifierVersion, in.Source, in.ActorID,
		in.AgentKey, in.Status, request, in.Command, in.CWDSnapshot, in.IdempotencyKey, in.RequestSHA256,
		in.PolicyEpoch,
	).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) && strings.TrimSpace(in.IdempotencyKey) != "" {
			_ = tx.Rollback()
			existing, lookupErr := d.postexActionByIdempotency(ctx, in.SessionID, in.ActorID, in.IdempotencyKey)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if existing.RequestSHA256 != in.RequestSHA256 {
				return nil, ErrPostexActionConflict
			}
			return existing, nil
		}
		return nil, err
	}
	if err := recordAccessActivityTx(ctx, tx, in, id); err != nil {
		return nil, err
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       accessActorType(in.Source),
		ActorID:         in.ActorID,
		ActorUserID:     in.ActorUserID,
		CompanyID:       int64Ptr(in.CompanyID),
		AssetID:         int64Ptr(in.AssetID),
		PostexSessionID: int64Ptr(in.SessionID),
		PostexActionID:  &id,
		Action:          "access.action.queued",
		Target:          in.TargetHost,
		After: map[string]any{
			"action":    in.Action,
			"task_id":   in.TaskID,
			"risk_tier": in.RiskTier,
			"status":    in.Status,
			"command":   in.Command,
			"network":   in.NetworkPath,
			"source":    in.Source,
			"actor_id":  in.ActorID,
		},
		NetworkPath: in.NetworkPath,
		RiskTier:    in.RiskTier,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetPostexAction(ctx, id)
}

// recordAccessActivityTx adds a compact task-audit entry for a newly created
// Access action. Commands and output deliberately stay in postex_actions: the
// task transcript only needs enough metadata to explain what happened and link
// back to the Access workspace. Running this inside the insert transaction also
// keeps idempotent retries from producing duplicate activity rows.
func recordAccessActivityTx(ctx context.Context, tx *sql.Tx, in PostexActionInput, actionID int64) error {
	if in.TaskID <= 0 {
		return nil
	}
	var explorationID int64
	err := tx.QueryRowContext(ctx, `
SELECT exploration_id FROM tasks WHERE id=$1 AND deleted_at IS NULL`, in.TaskID).Scan(&explorationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	metadata, err := json.Marshal(map[string]any{
		"action_id":          actionID,
		"session_id":         in.SessionID,
		"task_id":            in.TaskID,
		"company_id":         in.CompanyID,
		"asset_id":           in.AssetID,
		"network_path":       in.NetworkPath,
		"action":             in.Action,
		"provider_task_type": in.ProviderTaskType,
		"risk_tier":          in.RiskTier,
		"risk_reason":        in.RiskReason,
		"status":             in.Status,
		"source":             in.Source,
		"actor_id":           in.ActorID,
		"agent_key":          in.AgentKey,
	})
	if err != nil {
		return err
	}
	channel := "WebShell"
	if in.NetworkPath == "provider" {
		channel = "C2"
	}
	actionLabel := in.Action
	if in.ProviderTaskType != "" {
		actionLabel = in.ProviderTaskType
	}
	_, err = (&ExplorationStore{expID: explorationID}).appendActivity(tx, Activity{
		Worker:   "system",
		Kind:     "access_action",
		Tool:     "Access",
		IsError:  in.Status == "failed" || in.Status == "denied",
		Summary:  fmt.Sprintf("%s %s · %s · %s", channel, actionLabel, in.TargetHost, in.Status),
		Metadata: metadata,
	})
	return err
}

func (d *DB) postexActionByIdempotency(ctx context.Context, sessionID int64, actorID, key string) (*PostexAction, error) {
	var id int64
	var storedHash string
	err := d.QueryRowContext(ctx, `
SELECT id, request_sha256 FROM postex_actions
WHERE session_id=$1 AND actor_id=$2 AND idempotency_key=$3`, sessionID, actorID, key).Scan(&id, &storedHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPostexActionConflict
		}
		return nil, err
	}
	action, err := d.GetPostexAction(ctx, id)
	if err != nil {
		return nil, err
	}
	action.RequestSHA256 = storedHash
	return action, nil
}

// ClaimNextPostexAction leases one queued action. The lease is evidence for
// the reconciler; the dispatcher renews it while a WebShell request runs.
func (d *DB) ClaimNextPostexAction(ctx context.Context) (*PostexAction, error) {
	var id int64
	err := d.QueryRowContext(ctx, `
WITH picked AS (
    SELECT id FROM postex_actions
    WHERE status='queued'
      AND (next_poll_at IS NULL OR next_poll_at <= now())
    ORDER BY id
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
UPDATE postex_actions a
SET status='dispatching',
    dispatch_lease_expires_at=now() + interval '2 minutes',
    started_at=COALESCE(started_at, now())
FROM picked
WHERE a.id=picked.id
RETURNING a.id`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d.GetPostexAction(ctx, id)
}

// StartPostexAction atomically moves a claimed action into execution. If a
// cancel arrived while the dispatcher was revalidating, it records cancelled
// instead of sending the request.
func (d *DB) StartPostexAction(ctx context.Context, id int64) (string, error) {
	var status string
	err := d.QueryRowContext(ctx, `
UPDATE postex_actions
SET status=CASE WHEN status='dispatching' THEN 'running' ELSE 'cancelled' END,
    started_at=COALESCE(started_at, now()),
    finished_at=CASE WHEN status='cancelling' THEN now() ELSE finished_at END,
    error=CASE WHEN status='cancelling' THEN 'cancelled before dispatch' ELSE error END,
    dispatch_lease_expires_at=CASE WHEN status='cancelling' THEN NULL ELSE dispatch_lease_expires_at END
WHERE id=$1 AND status IN ('dispatching','cancelling')
RETURNING status`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: action %d is not dispatchable", ErrPostexActionInvalid, id)
	}
	return status, err
}

// FinishPostexAction writes the terminal result of one execution attempt.
func (d *DB) FinishPostexAction(ctx context.Context, id int64, status string, exitCode *int, preview, sha string, size int64, truncated bool, errText string, durationMS int64) error {
	switch status {
	case "success", "failed", "timeout", "cancelled", "unknown":
	default:
		return fmt.Errorf("%w: invalid terminal status %q", ErrPostexActionInvalid, status)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var companyID, assetID, sessionID int64
	var targetHost, riskTier, networkPath string
	err = tx.QueryRowContext(ctx, `
UPDATE postex_actions
SET status=$2, exit_code=$3, output_preview=$4, output_sha256=$5, output_bytes=$6,
    output_truncated=$7, error=$8, duration_ms=$9, finished_at=now(),
    unknown_at=CASE WHEN $2='unknown' THEN now() ELSE unknown_at END,
    dispatch_lease_expires_at=NULL
WHERE id=$1 AND status IN ('dispatching','running','cancelling')
RETURNING company_id, asset_id, session_id, target_host, risk_tier, network_path`,
		id, status, exitCode, preview, sha, size, truncated, errText, durationMS).
		Scan(&companyID, &assetID, &sessionID, &targetHost, &riskTier, &networkPath)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       "system",
		ActorID:         "dispatcher",
		CompanyID:       &companyID,
		AssetID:         &assetID,
		PostexSessionID: &sessionID,
		PostexActionID:  &id,
		Action:          "access.action.finished",
		Target:          targetHost,
		After: map[string]any{
			"status":       status,
			"exit_code":    exitCode,
			"output_bytes": size,
			"truncated":    truncated,
			"error":        errText,
		},
		NetworkPath: networkPath,
		RiskTier:    riskTier,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// DenyPostexAction is the fail-closed transition used when dispatch
// revalidation finds that authorization, target or transport changed.
func (d *DB) DenyPostexAction(ctx context.Context, id int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "access policy changed"
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var companyID, assetID, sessionID int64
	var targetHost, riskTier, networkPath string
	err = tx.QueryRowContext(ctx, `
UPDATE postex_actions
SET status='denied', error=$2, finished_at=now(), dispatch_lease_expires_at=NULL
WHERE id=$1 AND status IN ('awaiting_approval','queued','dispatching','running','cancelling')
RETURNING company_id, asset_id, session_id, target_host, risk_tier, network_path`, id, reason).
		Scan(&companyID, &assetID, &sessionID, &targetHost, &riskTier, &networkPath)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := recordAccessAuditTx(ctx, tx, AccessAuditEvent{
		ActorType:       "system",
		ActorID:         "dispatcher",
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

// ResolveActiveAuthorization returns the newest active company authorization
// whose scope covers host. An empty scope inherits the approved company scope.
func (d *DB) ResolveActiveAuthorization(ctx context.Context, companyID int64, host string) (*CompanyAuthorization, error) {
	if companyID <= 0 {
		return nil, ErrAccessAuthorization
	}
	rows, err := d.QueryContext(ctx, `
SELECT id, company_id, authorized_by, authorization_ref, starts_at, ends_at,
       status, COALESCE(document_url,''), scope_snapshot, revoked_by, revoked_at, created_at
FROM company_authorizations
WHERE company_id=$1 AND status='active' AND starts_at <= now() AND ends_at > now()
ORDER BY ends_at DESC, id DESC`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanCompanyAuthorization(rows, time.Now())
		if err != nil {
			return nil, err
		}
		if item.Active && item.Scope.AllowsHost(host) {
			return &item, nil
		}
	}
	return nil, ErrAccessAuthorization
}

// ActionAuthorization re-reads the authorization snapshot of a queued action.
// A revoked or expired authorization never falls back to another active row.
func (d *DB) ActionAuthorization(ctx context.Context, authorizationID, companyID int64, host string) (*CompanyAuthorization, error) {
	row := d.QueryRowContext(ctx, `
SELECT id, company_id, authorized_by, authorization_ref, starts_at, ends_at,
       status, COALESCE(document_url,''), scope_snapshot, revoked_by, revoked_at, created_at
FROM company_authorizations
WHERE id=$1 AND company_id=$2`, authorizationID, companyID)
	item, err := scanCompanyAuthorization(row, time.Now())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAccessAuthorization
	}
	if err != nil {
		return nil, err
	}
	if !item.Active || !item.Scope.AllowsHost(host) {
		return nil, ErrAccessAuthorization
	}
	return &item, nil
}

func accessActorType(source string) string {
	switch source {
	case "ai":
		return "agent"
	case "system":
		return "system"
	default:
		return "user"
	}
}

func int64Ptr(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}

// WebshellSessionInput is the identity snapshot a successful probe stores for
// a panel-direct WebShell session.
type WebshellSessionInput struct {
	CompanyID        int64
	AssetID          int64
	ConnectionID     int64
	TaskID           int64
	Actor            string
	ActorUserID      *int64
	TargetHost       string
	TargetPort       int
	TargetHostSource string
	Hostname         string
	OS               string
	State            map[string]any
}

func (d *DB) UpsertWebshellSession(ctx context.Context, in WebshellSessionInput) (*PostexSession, error) {
	state := any("{}")
	if len(in.State) > 0 {
		raw, err := json.Marshal(in.State)
		if err != nil {
			return nil, err
		}
		state = string(raw)
	}
	var id int64
	err := d.QueryRowContext(ctx, `
INSERT INTO postex_sessions (
    kind, session_kind, company_id, asset_id, attribution_status, attribution_method,
    attributed_by, attributed_by_user_id, attributed_at, attribution_revision,
    webshell_connection_id, origin_task_id, status, hostname, os,
    target_host, target_port, target_host_source, state, first_seen_at, last_seen_at
) VALUES (
    'webshell','http',$1,$2,'confirmed','identity_match',
    $3,$4,now(),0,
    $5,$6,'active',$7,$8,
    $9,$10,$11,$12::jsonb,now(),now()
)
ON CONFLICT (webshell_connection_id) WHERE kind='webshell' AND status NOT IN ('closed','killed')
DO UPDATE SET
    status='active',
    asset_id=EXCLUDED.asset_id,
    target_host=EXCLUDED.target_host,
    target_port=EXCLUDED.target_port,
    target_host_source=EXCLUDED.target_host_source,
    hostname=CASE WHEN EXCLUDED.hostname <> '' THEN EXCLUDED.hostname ELSE postex_sessions.hostname END,
    os=CASE WHEN EXCLUDED.os <> '' THEN EXCLUDED.os ELSE postex_sessions.os END,
    state=EXCLUDED.state,
    attributed_by=EXCLUDED.attributed_by,
    attributed_by_user_id=COALESCE(EXCLUDED.attributed_by_user_id, postex_sessions.attributed_by_user_id),
    origin_task_id=COALESCE(postex_sessions.origin_task_id, EXCLUDED.origin_task_id),
    attribution_revision=CASE
        WHEN postex_sessions.asset_id IS DISTINCT FROM EXCLUDED.asset_id
          OR postex_sessions.target_host IS DISTINCT FROM EXCLUDED.target_host
          OR postex_sessions.target_port IS DISTINCT FROM EXCLUDED.target_port
        THEN postex_sessions.attribution_revision + 1
        ELSE postex_sessions.attribution_revision
    END,
    last_seen_at=now(),
    updated_at=now()
RETURNING id`,
		in.CompanyID, in.AssetID, in.Actor, in.ActorUserID,
		in.ConnectionID, in.TaskID, in.Hostname, in.OS,
		in.TargetHost, in.TargetPort, in.TargetHostSource, state,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return d.GetPostexSession(ctx, id)
}

// TaskCoversAsset is the company scope plus explicit task asset link check.
func (d *DB) TaskCoversAsset(ctx context.Context, taskID, companyID, assetID int64) (bool, error) {
	if taskID <= 0 || companyID <= 0 || assetID <= 0 {
		return false, nil
	}
	var ok bool
	err := d.QueryRowContext(ctx, `
SELECT
    EXISTS(SELECT 1 FROM tasks t WHERE t.id=$1 AND t.deleted_at IS NULL)
AND EXISTS(SELECT 1 FROM task_scope ts
           WHERE ts.task_id=$1 AND ts.kind='company' AND ts.company_id=$2
             AND ts.approved_by_operator=true)
AND EXISTS(SELECT 1 FROM task_asset_links l WHERE l.task_id=$1 AND l.asset_id=$3)`,
		taskID, companyID, assetID).Scan(&ok)
	return ok, err
}

// TaskCoversCompany is the scope check for company-level C2 control-plane
// objects (listeners and payloads). Those objects have no asset yet, so the
// task only needs an operator-approved company scope plus an active task.
func (d *DB) TaskCoversCompany(ctx context.Context, taskID, companyID int64) (bool, error) {
	if taskID <= 0 || companyID <= 0 {
		return false, nil
	}
	var ok bool
	err := d.QueryRowContext(ctx, `
SELECT
    EXISTS(SELECT 1 FROM tasks t WHERE t.id=$1 AND t.deleted_at IS NULL)
AND EXISTS(SELECT 1 FROM task_scope ts
           WHERE ts.task_id=$1 AND ts.kind='company' AND ts.company_id=$2
             AND ts.approved_by_operator=true)`,
		taskID, companyID).Scan(&ok)
	return ok, err
}

// TaskCoveredCompanies returns the operator-approved companies for a live task.
// It is used to filter company-scoped C2 control-plane listings for an agent.
func (d *DB) TaskCoveredCompanies(ctx context.Context, taskID int64) ([]int64, error) {
	if taskID <= 0 {
		return nil, nil
	}
	rows, err := d.QueryContext(ctx, `
SELECT DISTINCT ts.company_id
FROM task_scope ts
JOIN tasks t ON t.id=ts.task_id AND t.deleted_at IS NULL
WHERE ts.task_id=$1 AND ts.kind='company' AND ts.company_id IS NOT NULL
  AND ts.approved_by_operator=true
ORDER BY ts.company_id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
