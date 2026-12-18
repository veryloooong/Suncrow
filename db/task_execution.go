package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrTaskExecutionNotFound  = errors.New("task not found")
	ErrTaskExecutionInvalid   = errors.New("invalid task execution request")
	ErrTaskExecutionNotReady  = errors.New("task execution binding is not ready")
	ErrTaskExecutionForbidden = errors.New("task execution is not authorized")
	ErrEgressReservation      = errors.New("egress reservation is missing, revoked or expired")
	ErrEgressCapacity         = errors.New("egress reservation stream capacity is exhausted")
)

// ExecutionRunner is the minimal runner projection used by preflight.
type ExecutionRunner struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CompanyID    int64    `json:"company_id"`
	Mode         string   `json:"execution_mode"`
	Platform     string   `json:"platform"`
	Capabilities []string `json:"capabilities"`
	Capacity     int      `json:"capacity"`
	Active       int      `json:"active"`
}

// EgressReservation is the operator-visible reservation record. The plaintext
// token is never part of this struct.
type EgressReservation struct {
	ReservationID   string             `json:"reservation_id"`
	TaskID          int64              `json:"task_id"`
	CompanyID       int64              `json:"company_id"`
	WorkerID        string             `json:"worker_runner_id"`
	TunnelID        string             `json:"tunnel_runner_id"`
	ScopeRevision   int64              `json:"scope_revision"`
	Scope           AuthorizationScope `json:"scope"`
	Status          string             `json:"status"`
	MaxStreams      int                `json:"max_streams"`
	ActiveStreams   int                `json:"active_streams"`
	WorkerProxyURL  string             `json:"worker_proxy_url,omitempty"`
	WorkerSocks5URL string             `json:"worker_socks5_url,omitempty"`
	ExpiresAt       time.Time          `json:"expires_at"`
	LastUsedAt      *time.Time         `json:"last_used_at,omitempty"`
	CreatedAt       time.Time          `json:"created_at"`
}

// TaskExecutionBinding is the durable task <-> worker <-> tunnel binding.
type TaskExecutionBinding struct {
	TaskID               int64              `json:"task_id"`
	CompanyID            int64              `json:"company_id"`
	EgressCompanyID      int64              `json:"egress_company_id"`
	WorkerID             string             `json:"worker_runner_id,omitempty"`
	TunnelID             string             `json:"egress_runner_id,omitempty"`
	ScopeRevision        int64              `json:"scope_revision"`
	ScopeFrozenAt        *time.Time         `json:"scope_frozen_at,omitempty"`
	ExecutionState       string             `json:"execution_state"`
	RequiredCapabilities []string           `json:"required_capabilities"`
	Scope                AuthorizationScope `json:"scope"`
	Reservation          *EgressReservation `json:"reservation,omitempty"`
}

// TaskExecutionRoute is the small routing projection used before every
// sandbox exec. It avoids loading the full scope snapshot on the hot path.
type TaskExecutionRoute struct {
	WorkerID    string             `json:"worker_runner_id,omitempty"`
	State       string             `json:"execution_state"`
	Reservation *EgressReservation `json:"reservation,omitempty"`
}

// PausedWorkerTask is a task whose worker link dropped. TunnelID is the egress
// node it was paired with, so a reconnect can re-preflight the same pair
// instead of asking the operator to choose again.
type PausedWorkerTask struct {
	TaskID   int64
	TunnelID string
}

type TaskPreflightRequest struct {
	WorkerID             string   `json:"worker_runner_id"`
	TunnelID             string   `json:"egress_runner_id"`
	LocalWorker          bool     `json:"local_worker"`
	RequiredCapabilities []string `json:"required_capabilities"`
	TTLSeconds           int      `json:"ttl_seconds"`
	MaxStreams           int      `json:"max_streams"`
}

// TaskPreflightResult returns the binding plus the one-time plaintext token.
type TaskPreflightResult struct {
	Binding     TaskExecutionBinding `json:"binding"`
	Worker      ExecutionRunner      `json:"worker"`
	Tunnel      ExecutionRunner      `json:"tunnel"`
	EgressToken string               `json:"egress_token"`
}

// TaskScopeUpdate describes one live scope revision sent to a bound task. The
// panel must wait for both agent acks before treating it as applied.
type TaskScopeUpdate struct {
	TaskID        int64              `json:"task_id"`
	CompanyID     int64              `json:"company_id"`
	WorkerID      string             `json:"worker_runner_id,omitempty"`
	TunnelID      string             `json:"egress_runner_id"`
	ReservationID string             `json:"reservation_id"`
	Revision      int64              `json:"scope_revision"`
	Scope         AuthorizationScope `json:"scope"`
}

type TaskExecutionStore struct{ db *DB }

func (d *DB) TaskExecution() *TaskExecutionStore {
	return &TaskExecutionStore{db: d}
}

// TaskExecution lets callers that already hold a ProxyNodeStore (the agent
// link) reach the execution binding without threading *DB through.
func (s *ProxyNodeStore) TaskExecution() *TaskExecutionStore {
	return s.db.TaskExecution()
}

const (
	defaultEgressTTL = time.Hour
	minEgressTTL     = 5 * time.Minute
	maxEgressTTL     = 24 * time.Hour
)

// Preflight chooses or validates both runners, freezes the effective task
// scope, bumps the revision and creates a fresh reservation. Every step runs
// in one transaction so two preflights cannot leave two active reservations.
func (s *TaskExecutionStore) Preflight(
	ctx context.Context, taskID int64, req TaskPreflightRequest, actor string,
) (*TaskPreflightResult, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("%w: task id is required", ErrTaskExecutionInvalid)
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = defaultEgressTTL
	}
	if ttl < minEgressTTL {
		ttl = minEgressTTL
	}
	if ttl > maxEgressTTL {
		ttl = maxEgressTTL
	}
	maxStreams := req.MaxStreams
	if maxStreams <= 0 {
		maxStreams = 16
	}
	if maxStreams < 1 || maxStreams > 64 {
		return nil, fmt.Errorf("%w: max_streams must be between 1 and 64", ErrTaskExecutionInvalid)
	}
	required := normalizeCapabilities(req.RequiredCapabilities)
	if len(required) == 0 {
		required = []string{"exec", "egress"}
	}
	for _, cap := range required {
		if cap != "exec" && cap != "egress" && cap != "taskfs" && cap != "browser" &&
			cap != "mcp" && cap != "pcap" && cap != "docker" && cap != "kubernetes" {
			return nil, fmt.Errorf("%w: unsupported capability %q", ErrTaskExecutionInvalid, cap)
		}
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "operator"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var (
		companyID sql.NullInt64
		deletedAt sql.NullTime
		status    string
	)
	err = tx.QueryRowContext(ctx, `
SELECT company_id, deleted_at, COALESCE(status,'') FROM tasks WHERE id=$1 FOR UPDATE`, taskID).
		Scan(&companyID, &deletedAt, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskExecutionNotFound
	}
	if err != nil {
		return nil, err
	}
	if deletedAt.Valid {
		return nil, fmt.Errorf("%w: task is deleted", ErrTaskExecutionInvalid)
	}
	switch status {
	case "done", "failed", "timeout":
		return nil, fmt.Errorf("%w: task is already %s", ErrTaskExecutionInvalid, status)
	}
	primaryCompanyID, err := effectiveTaskCompanyTx(ctx, tx, taskID, companyID.Int64)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE tasks SET company_id=$2 WHERE id=$1 AND company_id IS NULL`,
		taskID, primaryCompanyID); err != nil {
		return nil, err
	}
	scopeCompanyIDs, err := taskScopeCompanyIDsTx(ctx, tx, taskID, primaryCompanyID)
	if err != nil {
		return nil, err
	}
	authorizationSnapshots, err := loadActiveAuthorizationScopesTx(ctx, tx, scopeCompanyIDs)
	if err != nil {
		return nil, err
	}

	scope, err := loadFrozenTaskScopeTx(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	if len(scope.Domains) == 0 && len(scope.CIDRs) == 0 {
		return nil, fmt.Errorf("%w: task has no approved egress scope", ErrTaskExecutionNotReady)
	}
	scope, err = constrainTaskScopeToAuthorization(scope, authorizationSnapshots)
	if err != nil {
		return nil, err
	}
	if len(scope.Domains) == 0 && len(scope.CIDRs) == 0 {
		return nil, fmt.Errorf(
			"%w: task scope is outside the active authorization snapshot",
			ErrTaskExecutionForbidden,
		)
	}
	if req.LocalWorker && strings.TrimSpace(req.WorkerID) != "" {
		return nil, fmt.Errorf(
			"%w: worker_runner_id cannot be set when local_worker is true",
			ErrTaskExecutionInvalid,
		)
	}
	worker, tunnel, err := selectEgressPairTx(
		ctx, tx, scopeCompanyIDs, primaryCompanyID, req, required, maxStreams, taskID, scope,
	)
	if err != nil {
		return nil, err
	}
	scopeRaw, err := json.Marshal(scope)
	if err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now()
WHERE task_id=$1 AND status='active'`, taskID); err != nil {
		return nil, err
	}
	workerArg := any(nil)
	if worker.ID != "" {
		workerArg = worker.ID
	}
	// The binding belongs to the company that owns the egress node. For a
	// single-company task that is the primary company; for a group task it may
	// be a subsidiary whose tunnel proved the whole scope reachable.
	egressCompanyID := tunnel.CompanyID
	if egressCompanyID <= 0 {
		return nil, fmt.Errorf("%w: tunnel %q has no company", ErrTaskExecutionNotReady, tunnel.Name)
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, `
UPDATE tasks
SET runner_id=$2, runner_bound_at=now(),
    egress_runner_id=$3, egress_runner_bound_at=now(), egress_company_id=$5,
    scope_revision=scope_revision+1, scope_frozen_at=now(),
    execution_state='assigned', required_capabilities=$4
WHERE id=$1
RETURNING scope_revision`, taskID, workerArg, tunnel.ID, required, egressCompanyID).Scan(&revision); err != nil {
		return nil, err
	}

	token, tokenHash, err := newEgressToken()
	if err != nil {
		return nil, err
	}
	reservationID := uuid.NewString()
	expiresAt := time.Now().Add(ttl)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO runner_egress_reservations
    (reservation_id, task_id, company_id, worker_runner_id, tunnel_runner_id,
     scope_revision, scope_snapshot, token_hash, created_by, expires_at, max_streams)
VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11)`,
		reservationID, taskID, egressCompanyID, workerArg, tunnel.ID, revision,
		string(scopeRaw), tokenHash, actor, expiresAt, maxStreams); err != nil {
		return nil, err
	}
	if err := recordAuditTx(ctx, tx, auditEntry{
		ActorType: "user", ActorID: actor, CompanyID: egressCompanyID,
		RunnerID: tunnel.ID, TaskID: &taskID,
		Action: "proxy.egress.prepare", Target: reservationID,
		After: map[string]any{
			"worker_runner_id":        worker.ID,
			"tunnel_runner_id":        tunnel.ID,
			"scope_revision":          revision,
			"expires_at":              expiresAt.UTC(),
			"domains":                 scope.Domains,
			"cidrs":                   scope.CIDRs,
			"authorization_snapshots": len(authorizationSnapshots),
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	binding, err := s.GetBinding(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return &TaskPreflightResult{
		Binding: *binding, Worker: worker, Tunnel: tunnel, EgressToken: token,
	}, nil
}

// tunnelReachabilityTx loads fresh reachability evidence for one tunnel. The
// preflight gate must use the same 24-hour evidence window as the coverage
// page; an older probe cannot prove that a route still works.
func tunnelReachabilityTx(
	ctx context.Context, tx *sql.Tx, tunnelID string,
) ([]proxyReachabilityRow, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT runner_id::text, kind, value, COALESCE(cidr::text,''),
       COALESCE(array_to_string(resolved_ips, ','),''),
       source, port, last_verified_at, COALESCE(latency_ms,0)
FROM runner_reachability
WHERE runner_id=$1
  AND source IN ('probe','reported')
  AND last_verified_at > now() - interval '24 hours'`, tunnelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []proxyReachabilityRow
	for rows.Next() {
		var (
			rec      proxyReachabilityRow
			resolved string
		)
		if err := rows.Scan(
			&rec.RunnerID, &rec.Kind, &rec.Value, &rec.CIDR, &resolved,
			&rec.Source, &rec.Port, &rec.LastVerified, &rec.LatencyMillis,
		); err != nil {
			return nil, err
		}
		if resolved != "" {
			rec.ResolvedIPs = strings.Split(resolved, ",")
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// missingScopeReachability returns the task scope entries a tunnel has not
// proven reachable recently. A CIDR entry is covered only by evidence for that
// CIDR or a wider network (a /24 probe does not prove the rest of a /16). A
// domain entry needs a fresh domain probe whose resolved address is usable
// under the same task CIDRs.
func missingScopeReachability(
	scope AuthorizationScope, records []proxyReachabilityRow,
) []string {
	var cidrs []netip.Prefix
	for _, raw := range scope.CIDRs {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil {
			cidrs = append(cidrs, prefix.Masked())
		}
	}
	var missing []string
	for _, cidr := range scope.CIDRs {
		if cidrReachabilityCovered(cidr, records) {
			continue
		}
		missing = append(missing, "cidr:"+cidr)
	}
	for _, domain := range scope.Domains {
		if domainReachabilityCovered(domain, cidrs, records) {
			continue
		}
		missing = append(missing, "domain:"+domain)
	}
	return missing
}

func cidrReachabilityCovered(scope string, records []proxyReachabilityRow) bool {
	scopePrefix, err := netip.ParsePrefix(strings.TrimSpace(scope))
	if err != nil {
		return false
	}
	scopePrefix = scopePrefix.Masked()
	for _, rec := range records {
		if rec.Kind != "cidr" {
			continue
		}
		reachable, err := netip.ParsePrefix(strings.TrimSpace(rec.Value))
		if err != nil {
			continue
		}
		reachable = reachable.Masked()
		if reachable.Addr().BitLen() == scopePrefix.Addr().BitLen() &&
			reachable.Bits() <= scopePrefix.Bits() &&
			reachable.Contains(scopePrefix.Addr()) {
			return true
		}
	}
	return false
}

func domainReachabilityCovered(
	scope string, taskCIDRs []netip.Prefix, records []proxyReachabilityRow,
) bool {
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(scope), "."))
	domain = strings.TrimPrefix(domain, "*.")
	domain = strings.TrimPrefix(domain, ".")
	if domain == "" {
		return false
	}
	for _, rec := range records {
		if rec.Kind != "domain" {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rec.Value), "."))
		if name != domain && !strings.HasSuffix(name, "."+domain) {
			continue
		}
		for _, raw := range rec.ResolvedIPs {
			addr, err := netip.ParseAddr(strings.TrimSpace(raw))
			if err != nil {
				continue
			}
			addr = addr.Unmap()
			if addrInPrefixes(addr, taskCIDRs) {
				return true
			}
			if !isNonPublicAddr(addr) {
				return true
			}
		}
	}
	return false
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// isNonPublicAddr mirrors the egress policy's private/special-address rule:
// private, loopback, link-local, multicast and unspecified addresses are only
// usable when the task CIDRs explicitly include them.
func isNonPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified()
}

// GetBinding returns the durable binding and its newest active reservation.
func (s *TaskExecutionStore) GetBinding(ctx context.Context, taskID int64) (*TaskExecutionBinding, error) {
	if taskID <= 0 {
		return nil, ErrTaskExecutionNotFound
	}
	var (
		binding     TaskExecutionBinding
		worker      sql.NullString
		tunnel      sql.NullString
		frozenAt    sql.NullTime
		requiredRaw []byte
	)
	err := s.db.QueryRowContext(ctx, `
SELECT id, COALESCE(company_id,0), COALESCE(egress_company_id,company_id,0),
       runner_id::text, egress_runner_id::text,
       scope_revision, scope_frozen_at, execution_state,
       COALESCE(array_to_json(required_capabilities)::text,'[]')
FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(
		&binding.TaskID, &binding.CompanyID, &binding.EgressCompanyID, &worker, &tunnel,
		&binding.ScopeRevision, &frozenAt, &binding.ExecutionState, &requiredRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskExecutionNotFound
	}
	if err != nil {
		return nil, err
	}
	if worker.Valid {
		binding.WorkerID = worker.String
	}
	if tunnel.Valid {
		binding.TunnelID = tunnel.String
	}
	if frozenAt.Valid {
		t := frozenAt.Time
		binding.ScopeFrozenAt = &t
	}
	if binding.CompanyID <= 0 {
		if resolved, err := effectiveTaskCompanyTx(ctx, s.db, taskID, 0); err == nil {
			binding.CompanyID = resolved
		}
	}
	binding.RequiredCapabilities = decodeStringArray(requiredRaw)
	binding.Scope = AuthorizationScope{Domains: []string{}, CIDRs: []string{}}
	if binding.CompanyID > 0 {
		if scope, err := loadFrozenTaskScopeDB(ctx, s.db, taskID); err == nil {
			binding.Scope = scope
		}
	}
	reservation, err := s.activeReservationForTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	binding.Reservation = reservation
	return &binding, nil
}

// CurrentScope recomputes the effective task scope from the current task rows
// and active company authorizations. It is used only by an explicit operator
// scope edit; frozen company inventory is not widened by a routine read.
func (s *TaskExecutionStore) CurrentScope(
	ctx context.Context, taskID int64,
) (AuthorizationScope, error) {
	if taskID <= 0 {
		return AuthorizationScope{}, ErrTaskExecutionNotFound
	}
	// Not a read-only transaction: loadActiveAuthorizationScopesTx uses
	// FOR SHARE to keep a concurrent revoke from racing the recompute.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AuthorizationScope{}, err
	}
	defer tx.Rollback()
	var companyID sql.NullInt64
	err = tx.QueryRowContext(ctx, `
SELECT company_id FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&companyID)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthorizationScope{}, ErrTaskExecutionNotFound
	}
	if err != nil {
		return AuthorizationScope{}, err
	}
	primaryCompanyID, err := effectiveTaskCompanyTx(ctx, tx, taskID, companyID.Int64)
	if err != nil {
		return AuthorizationScope{}, err
	}
	companyIDs, err := taskScopeCompanyIDsTx(ctx, tx, taskID, primaryCompanyID)
	if err != nil {
		return AuthorizationScope{}, err
	}
	snapshots, err := loadActiveAuthorizationScopesTx(ctx, tx, companyIDs)
	if err != nil {
		return AuthorizationScope{}, err
	}
	scope, err := loadFrozenTaskScopeTx(ctx, tx, taskID)
	if err != nil {
		return AuthorizationScope{}, err
	}
	scope, err = constrainTaskScopeToAuthorization(scope, snapshots)
	if err != nil {
		return AuthorizationScope{}, err
	}
	if err := tx.Commit(); err != nil {
		return AuthorizationScope{}, err
	}
	return scope, nil
}

// TunnelReachabilityGaps exposes the preflight gate for a live scope edit. An
// operator may add a target after the reservation was created; the tunnel must
// already have fresh evidence for it before the new revision is published.
func (s *TaskExecutionStore) TunnelReachabilityGaps(
	ctx context.Context, tunnelID string, scope AuthorizationScope,
) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	records, err := tunnelReachabilityTx(ctx, tx, tunnelID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return missingScopeReachability(scope, records), nil
}

// UpdateActiveScope advances the task and active reservation to a new scope
// revision. The caller sends the same revision over the control link and must
// release the reservation if either agent cannot apply it.
func (s *TaskExecutionStore) UpdateActiveScope(
	ctx context.Context, taskID int64, scope AuthorizationScope, actor, reason string,
) (*TaskScopeUpdate, error) {
	if taskID <= 0 {
		return nil, ErrTaskExecutionNotFound
	}
	if len(scope.Domains) == 0 && len(scope.CIDRs) == 0 {
		return nil, fmt.Errorf("%w: new scope is empty", ErrTaskExecutionInvalid)
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "operator"
	}
	scopeRaw, err := json.Marshal(scope)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var lockedTaskID int64
	err = tx.QueryRowContext(ctx, `
SELECT id FROM tasks WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, taskID).
		Scan(&lockedTaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskExecutionNotFound
	}
	if err != nil {
		return nil, err
	}

	var (
		reservationID   string
		egressCompanyID int64
		worker          sql.NullString
		tunnel          string
		oldRevision     int64
		oldRaw          []byte
	)
	err = tx.QueryRowContext(ctx, `
SELECT reservation_id::text, company_id, worker_runner_id::text, tunnel_runner_id::text,
       scope_revision, scope_snapshot
FROM runner_egress_reservations
WHERE task_id=$1 AND status='active' AND expires_at > now()
ORDER BY id DESC
LIMIT 1
FOR UPDATE`, taskID).Scan(
		&reservationID, &egressCompanyID, &worker, &tunnel, &oldRevision, &oldRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrEgressReservation
	}
	if err != nil {
		return nil, err
	}
	if egressCompanyID <= 0 {
		return nil, fmt.Errorf("%w: reservation has no egress company", ErrEgressReservation)
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, `
UPDATE tasks
SET scope_revision=scope_revision+1, scope_frozen_at=now()
WHERE id=$1
RETURNING scope_revision`, taskID).Scan(&revision); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET scope_revision=$2, scope_snapshot=$3::jsonb
WHERE reservation_id=$1 AND status='active'`, reservationID, revision, string(scopeRaw)); err != nil {
		return nil, err
	}
	oldScope, _ := authorizationScopeFromRaw(oldRaw)
	if err := recordAuditTx(ctx, tx, auditEntry{
		ActorType: "user", ActorID: actor, CompanyID: egressCompanyID,
		RunnerID: tunnel, TaskID: &taskID,
		Action: "proxy.egress.scope_update", Target: reservationID,
		After: map[string]any{
			"worker_runner_id": worker.String,
			"tunnel_runner_id": tunnel,
			"reason":           strings.TrimSpace(reason),
			"old_revision":     oldRevision,
			"scope_revision":   revision,
			"old_domains":      oldScope.Domains,
			"old_cidrs":        oldScope.CIDRs,
			"domains":          scope.Domains,
			"cidrs":            scope.CIDRs,
		},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &TaskScopeUpdate{
		TaskID: taskID, CompanyID: egressCompanyID,
		WorkerID: worker.String, TunnelID: tunnel,
		ReservationID: reservationID, Revision: revision, Scope: scope,
	}, nil
}

// FailClosedScopeUpdate revokes the active reservation and moves the task to a
// paused state while keeping the runner binding. Clearing the binding would
// turn the task into "unbound", which the router treats as permission to fall
// back to the panel's legacy local path; that must never happen after a scope
// update failure.
func (s *TaskExecutionStore) FailClosedScopeUpdate(
	ctx context.Context, taskID int64, reason string,
) error {
	if taskID <= 0 {
		return ErrTaskExecutionNotFound
	}
	reason = strings.TrimSpace(reason)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var (
		companyID sql.NullInt64
		worker    sql.NullString
		tunnel    sql.NullString
	)
	err = tx.QueryRowContext(ctx, `
SELECT COALESCE(egress_company_id,company_id,0), runner_id::text, egress_runner_id::text
FROM tasks WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, taskID).
		Scan(&companyID, &worker, &tunnel)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskExecutionNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now(), active_streams=0
WHERE task_id=$1 AND status='active'`, taskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE tasks
SET execution_state='paused_scope_update'
WHERE id=$1`, taskID); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, auditEntry{
		ActorType: "system", ActorID: "scope-update", CompanyID: companyID.Int64,
		RunnerID: tunnel.String, TaskID: &taskID,
		Action: "proxy.egress.scope_update_failed",
		Target: fmt.Sprintf("task:%d", taskID),
		After: map[string]any{
			"worker_runner_id": nullStringValue(worker),
			"tunnel_runner_id": nullStringValue(tunnel),
			"reason":           reason,
		},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// Release revokes the active reservation and clears the runner binding while
// preserving scope_frozen_at and scope_revision as history.
func (s *TaskExecutionStore) Release(ctx context.Context, taskID int64, actor, reason string) error {
	if taskID <= 0 {
		return ErrTaskExecutionNotFound
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "operator"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var companyID int64
	var worker, tunnel sql.NullString
	err = tx.QueryRowContext(ctx, `
SELECT COALESCE(egress_company_id,company_id,0), runner_id::text, egress_runner_id::text
FROM tasks WHERE id=$1 FOR UPDATE`, taskID).Scan(&companyID, &worker, &tunnel)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTaskExecutionNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now()
WHERE task_id=$1 AND status='active'`, taskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE tasks
SET runner_id=NULL, runner_bound_at=NULL, egress_runner_id=NULL,
    egress_runner_bound_at=NULL, egress_company_id=NULL, execution_state='unbound',
    required_capabilities='{}'
WHERE id=$1`, taskID); err != nil {
		return err
	}
	if err := recordAuditTx(ctx, tx, auditEntry{
		ActorType: "user", ActorID: actor, CompanyID: companyID, TaskID: &taskID,
		Action: "proxy.egress.release", Target: fmt.Sprintf("task:%d", taskID),
		After: map[string]any{
			"worker_runner_id": nullStringValue(worker),
			"tunnel_runner_id": nullStringValue(tunnel),
			"reason":           strings.TrimSpace(reason),
		},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ValidateEgressToken checks a worker-presented token against the reservation,
// the worker identity and the tunnel's current availability.
func (s *TaskExecutionStore) ValidateEgressToken(
	ctx context.Context, token, workerID string,
) (*EgressReservation, error) {
	return s.validateEgressToken(ctx, token, workerID)
}

// ValidateLocalEgressToken checks a token presented by the panel-local egress
// front door. Local reservations have no remote worker identity, but still
// require the same live tunnel and frozen scope as a worker reservation.
func (s *TaskExecutionStore) ValidateLocalEgressToken(
	ctx context.Context, token string,
) (*EgressReservation, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, "sc_egress_") || len(token) < 20 {
		return nil, ErrEgressReservation
	}
	sum := sha256.Sum256([]byte(token))
	row := s.db.QueryRowContext(ctx, `
SELECT r.reservation_id::text, r.task_id, r.company_id,
       r.worker_runner_id::text, r.tunnel_runner_id::text,
       r.scope_revision, r.scope_snapshot, r.status, r.max_streams,
       r.active_streams, r.worker_proxy_url, r.worker_socks5_url,
       r.expires_at, r.last_used_at, r.created_at
FROM runner_egress_reservations r
JOIN runners t ON t.id=r.tunnel_runner_id
JOIN tasks task ON task.id=r.task_id
WHERE r.token_hash=$1 AND r.worker_runner_id IS NULL
  AND r.status='active' AND r.expires_at > now()
  AND task.runner_id IS NULL AND task.deleted_at IS NULL
  AND t.status='online' AND t.desired_state='active'
  AND t.execution_mode='tunnel'`, hex.EncodeToString(sum[:]))
	item, err := scanEgressReservation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrEgressReservation
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *TaskExecutionStore) validateEgressToken(
	ctx context.Context, token, workerID string,
) (*EgressReservation, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, "sc_egress_") || len(token) < 20 {
		return nil, ErrEgressReservation
	}
	sum := sha256.Sum256([]byte(token))
	row := s.db.QueryRowContext(ctx, `
SELECT r.reservation_id::text, r.task_id, r.company_id,
       r.worker_runner_id::text, r.tunnel_runner_id::text,
       r.scope_revision, r.scope_snapshot, r.status, r.max_streams,
       r.active_streams, r.worker_proxy_url, r.worker_socks5_url,
       r.expires_at, r.last_used_at, r.created_at
FROM runner_egress_reservations r
JOIN runners t ON t.id=r.tunnel_runner_id
WHERE r.token_hash=$1 AND r.worker_runner_id::text = $2
  AND r.status='active' AND r.expires_at > now()
  AND t.status='online' AND t.desired_state='active'
  AND t.execution_mode='tunnel'`, hex.EncodeToString(sum[:]), workerID)
	item, err := scanEgressReservation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrEgressReservation
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// AcquireEgressStream reserves one per-task stream slot in the panel database.
// The tunnel enforces the same limit locally; this copy is for operator
// visibility and fails fast before a stream leaves the panel.
func (s *TaskExecutionStore) AcquireEgressStream(ctx context.Context, reservationID string) error {
	if strings.TrimSpace(reservationID) == "" {
		return ErrEgressReservation
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET active_streams=active_streams+1, last_used_at=now()
WHERE reservation_id=$1 AND status='active' AND expires_at > now()
  AND active_streams < max_streams`, reservationID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrEgressCapacity
	}
	return nil
}

// ReleaseEgressStream decrements the panel-side slot counter. It is safe to
// call after revocation; the row remains and the counter never goes negative.
func (s *TaskExecutionStore) ReleaseEgressStream(ctx context.Context, reservationID string) error {
	if strings.TrimSpace(reservationID) == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET active_streams=GREATEST(active_streams-1, 0)
WHERE reservation_id=$1`, reservationID)
	return err
}

// RevokeLocalReservations invalidates panel-local reservations that cannot be
// used after a panel restart. The plaintext token only lived in the panel's
// front-door memory, so keeping the row active would reserve tunnel capacity
// for a task that can never authenticate again. The operator must run
// preflight again to mint a new token.
func (s *TaskExecutionStore) RevokeLocalReservations(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now(), active_streams=0
WHERE status='active' AND worker_runner_id IS NULL`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// SetWorkerBridge records the per-task bridge endpoint returned by the worker
// after its listener is ready. The URL is later injected into runner exec
// requests; an empty value is never accepted for the HTTP proxy.
func (s *TaskExecutionStore) SetWorkerBridge(
	ctx context.Context, reservationID, proxyURL, socks5URL string,
) error {
	reservationID = strings.TrimSpace(reservationID)
	proxyURL = strings.TrimSpace(proxyURL)
	socks5URL = strings.TrimSpace(socks5URL)
	if reservationID == "" {
		return ErrEgressReservation
	}
	if err := validateBridgeURL(proxyURL, "http"); err != nil {
		return err
	}
	if socks5URL != "" {
		if err := validateBridgeURL(socks5URL, "socks5", "socks5h"); err != nil {
			return err
		}
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET worker_proxy_url=$2, worker_socks5_url=$3
WHERE reservation_id=$1 AND status='active' AND expires_at > now()`,
		reservationID, proxyURL, socks5URL)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrEgressReservation
	}
	return nil
}

func validateBridgeURL(raw string, schemes ...string) error {
	if raw == "" {
		return fmt.Errorf("%w: worker bridge URL is empty", ErrEgressReservation)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: invalid worker bridge URL", ErrEgressReservation)
	}
	ok := false
	for _, scheme := range schemes {
		if strings.EqualFold(u.Scheme, scheme) {
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("%w: unsupported worker bridge scheme %q", ErrEgressReservation, u.Scheme)
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("%w: worker bridge URL must be host:port", ErrEgressReservation)
	}
	if n, err := net.LookupPort("tcp", port); err != nil || n <= 0 || n > 65535 {
		return fmt.Errorf("%w: invalid worker bridge port", ErrEgressReservation)
	}
	return nil
}

// ExecutionRoute returns the worker binding and active reservation for a task.
// A task with no worker binding is the panel-local path and returns an empty
// WorkerID.
func (s *TaskExecutionStore) ExecutionRoute(
	ctx context.Context, taskID int64,
) (*TaskExecutionRoute, error) {
	if taskID <= 0 {
		return nil, ErrTaskExecutionNotFound
	}
	var (
		worker, tunnel sql.NullString
		route          TaskExecutionRoute
	)
	err := s.db.QueryRowContext(ctx, `
SELECT runner_id::text, egress_runner_id::text, execution_state
FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&worker, &tunnel, &route.State)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskExecutionNotFound
	}
	if err != nil {
		return nil, err
	}
	if worker.Valid {
		route.WorkerID = worker.String
	}
	if route.WorkerID != "" || tunnel.Valid {
		reservation, err := s.activeReservationForTask(ctx, taskID)
		if err != nil {
			return nil, err
		}
		route.Reservation = reservation
	}
	return &route, nil
}

// ActiveReservationForTask exposes the newest active reservation for callers
// that need the worker bridge endpoints without loading the full binding.
func (s *TaskExecutionStore) ActiveReservationForTask(
	ctx context.Context, taskID int64,
) (*EgressReservation, error) {
	return s.activeReservationForTask(ctx, taskID)
}

// ActiveReservationsForTunnel is used to reinstall reservations after a tunnel
// reconnects. The tunnel cannot recover its in-memory map any other way.
func (s *TaskExecutionStore) ActiveReservationsForTunnel(
	ctx context.Context, tunnelID string,
) ([]EgressPrepareRecord, error) {
	if strings.TrimSpace(tunnelID) == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT r.reservation_id::text, r.task_id, r.company_id,
       r.worker_runner_id::text, r.tunnel_runner_id::text,
       r.scope_revision, r.scope_snapshot, r.status, r.max_streams,
       r.active_streams, r.worker_proxy_url, r.worker_socks5_url,
       r.expires_at, r.last_used_at, r.created_at,
       r.token_hash
FROM runner_egress_reservations r
WHERE r.tunnel_runner_id=$1 AND r.status='active' AND r.expires_at > now()
ORDER BY r.id`, tunnelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EgressPrepareRecord
	for rows.Next() {
		var (
			item   EgressPrepareRecord
			raw    []byte
			worker sql.NullString
		)
		if err := rows.Scan(
			&item.ReservationID, &item.TaskID, &item.CompanyID,
			&worker, &item.TunnelID, &item.ScopeRevision, &raw,
			&item.Status, &item.MaxStreams, &item.ActiveStreams,
			&item.WorkerProxyURL, &item.WorkerSocks5URL,
			&item.ExpiresAt, &item.LastUsedAt, &item.CreatedAt, &item.TokenHash,
		); err != nil {
			return nil, err
		}
		item.WorkerID = worker.String
		scope, err := authorizationScopeFromRaw(raw)
		if err != nil {
			return nil, err
		}
		item.Scope = scope
		out = append(out, item)
	}
	return out, rows.Err()
}

// EgressPrepareRecord adds the token hash to a reservation for control-message
// reinstalls. It is never serialized to the browser.
type EgressPrepareRecord struct {
	EgressReservation
	TokenHash string `json:"-"`
}

// PauseTasksForUnavailableRunners pauses tasks whose worker or tunnel is no
// longer online, or whose egress reservation has expired, and revokes their
// reservations. It returns the affected tasks.
func (s *TaskExecutionStore) PauseTasksForUnavailableRunners(ctx context.Context) ([]int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
WITH unavailable AS (
    SELECT t.id
    FROM tasks t
    WHERE t.deleted_at IS NULL
      AND t.execution_state IN ('queued','assigned','dispatched','running')
      AND (t.runner_id IS NOT NULL OR t.egress_runner_id IS NOT NULL)
      AND (
        EXISTS (SELECT 1 FROM runners r
                WHERE r.id=t.runner_id
                  AND (r.status<>'online' OR r.desired_state<>'active'))
        OR EXISTS (SELECT 1 FROM runners r
                   WHERE r.id=t.egress_runner_id
                     AND (r.status<>'online' OR r.desired_state<>'active'))
        OR EXISTS (SELECT 1 FROM runner_egress_reservations res
                   WHERE res.task_id=t.id AND res.status='active'
                     AND res.expires_at <= now())
      )
)
UPDATE tasks t
SET execution_state='paused_runner_offline'
FROM unavailable u
WHERE t.id=u.id
RETURNING t.id`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return nil, tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now(), active_streams=0
WHERE task_id = ANY($1::bigint[]) AND status='active'`, ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		taskID := id
		if err := recordAuditTx(ctx, tx, auditEntry{
			ActorType: "system", ActorID: "runner-reaper", TaskID: &taskID,
			Action: "proxy.egress.pause", Target: fmt.Sprintf("task:%d", taskID),
			After: map[string]any{"reason": "bound runner is offline or egress reservation expired"},
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// PauseTasksForWorker pauses every live task bound to a worker and revokes the
// reservations. A worker cannot recover the plaintext token after a reconnect
// because only its hash is stored, so the operator must run preflight again.
func (s *TaskExecutionStore) PauseTasksForWorker(
	ctx context.Context, workerID, reason string,
) (int64, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
UPDATE tasks
SET execution_state='paused_runner_offline'
WHERE deleted_at IS NULL AND runner_id=$1
  AND execution_state IN ('queued','assigned','dispatched','running')
RETURNING id`, workerID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now(), active_streams=0
WHERE task_id = ANY($1::bigint[]) AND status='active'`, ids); err != nil {
		return 0, err
	}
	for _, id := range ids {
		taskID := id
		if err := recordAuditTx(ctx, tx, auditEntry{
			ActorType: "system", ActorID: "agent-link", TaskID: &taskID,
			Action: "proxy.egress.pause", Target: fmt.Sprintf("task:%d", taskID),
			After: map[string]any{
				"worker_runner_id": workerID,
				"reason":           strings.TrimSpace(reason),
			},
		}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}

// PausedTasksForWorker lists tasks still waiting for their bound worker after a
// link drop. Tasks without a previous tunnel cannot be restored automatically;
// they stay paused for an operator preflight that chooses one.
func (s *TaskExecutionStore) PausedTasksForWorker(
	ctx context.Context, workerID string,
) ([]PausedWorkerTask, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, COALESCE(egress_runner_id::text, '')
FROM tasks
WHERE deleted_at IS NULL
  AND runner_id=$1
  AND execution_state='paused_runner_offline'
  AND egress_runner_id IS NOT NULL
ORDER BY id`, workerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PausedWorkerTask
	for rows.Next() {
		var item PausedWorkerTask
		if err := rows.Scan(&item.TaskID, &item.TunnelID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// PausedWorkersForTunnel lists workers that still hold paused tasks paired
// with this tunnel, so a tunnel reconnect can retry reservation recovery after
// the worker has already come back.
func (s *TaskExecutionStore) PausedWorkersForTunnel(
	ctx context.Context, tunnelID string,
) ([]string, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	if tunnelID == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT runner_id::text
FROM tasks
WHERE deleted_at IS NULL
  AND egress_runner_id=$1
  AND runner_id IS NOT NULL
  AND execution_state='paused_runner_offline'
ORDER BY runner_id::text`, tunnelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RevokeActiveReservation cleans up a reservation created by a failed
// reconnect restore without clearing the durable worker/tunnel binding, so a
// later retry can reuse the same pair.
func (s *TaskExecutionStore) RevokeActiveReservation(
	ctx context.Context, taskID int64, actor, reason string,
) error {
	if taskID <= 0 {
		return ErrTaskExecutionNotFound
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "system"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var companyID int64
	if err := tx.QueryRowContext(ctx, `
SELECT COALESCE(egress_company_id, company_id, 0) FROM tasks WHERE id=$1 FOR UPDATE`,
		taskID).Scan(&companyID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTaskExecutionNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE runner_egress_reservations
SET status='revoked', revoked_at=now(), active_streams=0
WHERE task_id=$1 AND status='active'`, taskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE tasks
SET execution_state='paused_runner_offline'
WHERE id=$1 AND deleted_at IS NULL AND execution_state='assigned'`, taskID); err != nil {
		return err
	}
	task := taskID
	if err := recordAuditTx(ctx, tx, auditEntry{
		ActorType: "system", ActorID: actor, CompanyID: companyID, TaskID: &task,
		Action: "proxy.egress.restore_failed", Target: fmt.Sprintf("task:%d", taskID),
		After: map[string]any{"reason": strings.TrimSpace(reason)},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *TaskExecutionStore) activeReservationForTask(
	ctx context.Context, taskID int64,
) (*EgressReservation, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT reservation_id::text, task_id, company_id,
       worker_runner_id::text, tunnel_runner_id::text,
       scope_revision, scope_snapshot, status, max_streams,
       active_streams, worker_proxy_url, worker_socks5_url,
       expires_at, last_used_at, created_at
FROM runner_egress_reservations
WHERE task_id=$1 AND status='active' AND expires_at > now()
ORDER BY id DESC LIMIT 1`, taskID)
	item, err := scanEgressReservation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func scanEgressReservation(row authorizationScanner) (EgressReservation, error) {
	var (
		item     EgressReservation
		raw      []byte
		worker   sql.NullString
		lastUsed sql.NullTime
	)
	if err := row.Scan(
		&item.ReservationID, &item.TaskID, &item.CompanyID, &worker,
		&item.TunnelID, &item.ScopeRevision, &raw, &item.Status,
		&item.MaxStreams, &item.ActiveStreams,
		&item.WorkerProxyURL, &item.WorkerSocks5URL,
		&item.ExpiresAt, &lastUsed,
		&item.CreatedAt,
	); err != nil {
		return item, err
	}
	item.WorkerID = worker.String
	scope, err := authorizationScopeFromRaw(raw)
	if err != nil {
		return item, err
	}
	item.Scope = scope
	if lastUsed.Valid {
		t := lastUsed.Time
		item.LastUsedAt = &t
	}
	return item, nil
}

func authorizationScopeFromRaw(raw []byte) (AuthorizationScope, error) {
	scope := AuthorizationScope{Domains: []string{}, CIDRs: []string{}}
	if len(raw) == 0 {
		return scope, nil
	}
	var stored struct {
		Domains []string `json:"domains"`
		CIDRs   []string `json:"cidrs"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return scope, err
	}
	entries, err := parseAuthorizationScope(raw)
	if err != nil {
		return scope, err
	}
	scope.Domains = []string{}
	scope.CIDRs = []string{}
	for _, entry := range entries {
		switch entry.Kind {
		case "domain":
			scope.Domains = append(scope.Domains, entry.Value)
		case "cidr":
			scope.CIDRs = append(scope.CIDRs, entry.Value)
		}
	}
	return scope, nil
}

func selectExecutionRunnerTx(
	ctx context.Context, tx *sql.Tx, companyID int64, mode, runnerID string,
	required []string, reserveStreams int, excludeTaskID int64,
) (ExecutionRunner, error) {
	base := `
SELECT r.id::text, r.name, r.company_id, r.execution_mode, r.platform, r.capabilities,
       r.capacity,
       CASE WHEN r.execution_mode='worker' THEN r.running_tasks
            ELSE r.active_proxy_streams END,
       COALESCE(q.max_tasks, r.capacity),
       COALESCE(q.max_proxy_streams, r.capacity),
       COALESCE(q.max_streams_per_task, 16)
FROM runners r
LEFT JOIN runner_quotas q ON q.runner_id=r.id
WHERE r.company_id=$1 AND r.execution_mode=$2
  AND r.status='online' AND r.desired_state='active'`
	var row *sql.Row
	if strings.TrimSpace(runnerID) != "" {
		row = tx.QueryRowContext(ctx, base+` AND r.id=$3 FOR UPDATE OF r`,
			companyID, mode, strings.TrimSpace(runnerID))
	} else {
		row = tx.QueryRowContext(ctx, base+`
ORDER BY
  (CASE WHEN r.execution_mode='worker' THEN r.running_tasks
        ELSE r.active_proxy_streams END)::float /
  GREATEST(CASE WHEN r.execution_mode='worker' THEN COALESCE(q.max_tasks, r.capacity)
                ELSE COALESCE(q.max_proxy_streams, r.capacity) END, 1),
  lower(r.name), r.id
LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, companyID, mode)
	}
	var (
		runner                                ExecutionRunner
		capsRaw                               []byte
		maxTasks, maxProxy, maxStreamsPerTask int
	)
	err := row.Scan(
		&runner.ID, &runner.Name, &runner.CompanyID, &runner.Mode, &runner.Platform, &capsRaw,
		&runner.Capacity, &runner.Active, &maxTasks, &maxProxy, &maxStreamsPerTask,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return runner, fmt.Errorf("%w: no online %s node is available on this company", ErrTaskExecutionNotReady, mode)
	}
	if err != nil {
		return runner, err
	}
	runner.Capabilities = decodeStringArray(capsRaw)
	for _, cap := range required {
		if !containsFold(runner.Capabilities, cap) {
			return runner, fmt.Errorf("%w: %s node %q does not advertise %q", ErrTaskExecutionNotReady, mode, runner.Name, cap)
		}
	}
	// The runner row is locked above. Count active reservations in a separate
	// statement so a concurrent preflight that waited on the lock is counted
	// after it commits, not from the stale snapshot of the SELECT above.
	var reservedTasks, reservedStreams int
	if err := tx.QueryRowContext(ctx, `
SELECT
  (SELECT count(*)::int
     FROM runner_egress_reservations
    WHERE worker_runner_id=$1 AND status='active'
      AND expires_at > now() AND task_id <> $2),
  (SELECT COALESCE(sum(max_streams),0)::int
     FROM runner_egress_reservations
    WHERE tunnel_runner_id=$1 AND status='active'
      AND expires_at > now() AND task_id <> $2)`,
		runner.ID, excludeTaskID,
	).Scan(&reservedTasks, &reservedStreams); err != nil {
		return runner, err
	}
	limit := maxTasks
	if mode == "tunnel" {
		limit = maxProxy
	}
	if mode == "worker" {
		used := reservedTasks
		if runner.Active > used {
			used = runner.Active
		}
		if limit > 0 && used+1 > limit {
			return runner, fmt.Errorf(
				"%w: %s node %q is at capacity (%d/%d tasks reserved)",
				ErrTaskExecutionNotReady, mode, runner.Name, used, limit,
			)
		}
	} else {
		if maxStreamsPerTask > 0 && reserveStreams > maxStreamsPerTask {
			return runner, fmt.Errorf(
				"%w: %s node %q allows at most %d streams per task (requested %d)",
				ErrTaskExecutionNotReady, mode, runner.Name, maxStreamsPerTask, reserveStreams,
			)
		}
		used := reservedStreams
		if runner.Active > used {
			used = runner.Active
		}
		if limit > 0 && used+reserveStreams > limit {
			return runner, fmt.Errorf(
				"%w: %s node %q has insufficient egress capacity (%d reserved + %d requested > %d)",
				ErrTaskExecutionNotReady, mode, runner.Name, used, reserveStreams, limit,
			)
		}
	}
	return runner, nil
}

// selectEgressPairTx binds one execution worker and one egress tunnel. The
// tunnel is chosen first because it must prove the whole frozen scope
// reachable; the worker is then taken from the same company. A group task may
// target several subsidiaries, so the tunnel search spans every authorized
// company instead of only tasks.company_id.
func selectEgressPairTx(
	ctx context.Context, tx *sql.Tx,
	companyIDs []int64, primaryCompanyID int64, req TaskPreflightRequest,
	required []string, maxStreams int, taskID int64, scope AuthorizationScope,
) (ExecutionRunner, ExecutionRunner, error) {
	var worker, tunnel ExecutionRunner
	if len(companyIDs) == 0 {
		return worker, tunnel, fmt.Errorf("%w: task has no authorized company", ErrTaskExecutionForbidden)
	}

	var workerCompanyID int64
	if !req.LocalWorker && strings.TrimSpace(req.WorkerID) != "" {
		id, err := runnerCompanyByIDTx(ctx, tx, req.WorkerID, "worker")
		if err != nil {
			return worker, tunnel, err
		}
		if !containsCompanyID(companyIDs, id) {
			return worker, tunnel, fmt.Errorf(
				"%w: worker node is not in an authorized company", ErrTaskExecutionForbidden,
			)
		}
		workerCompanyID = id
	}

	tunnelCaps := []string{"proxy"}
	if strings.TrimSpace(req.TunnelID) != "" {
		companyID, err := runnerCompanyByIDTx(ctx, tx, req.TunnelID, "tunnel")
		if err != nil {
			return worker, tunnel, err
		}
		if !containsCompanyID(companyIDs, companyID) {
			return worker, tunnel, fmt.Errorf(
				"%w: tunnel node is not in an authorized company", ErrTaskExecutionForbidden,
			)
		}
		if workerCompanyID > 0 && workerCompanyID != companyID {
			return worker, tunnel, fmt.Errorf(
				"%w: worker and tunnel must belong to the same company", ErrTaskExecutionNotReady,
			)
		}
		tunnel, err = selectExecutionRunnerTx(
			ctx, tx, companyID, "tunnel", req.TunnelID, tunnelCaps, maxStreams, taskID,
		)
		if err != nil {
			return worker, tunnel, err
		}
		if err := ensureTunnelCoversScopeTx(ctx, tx, tunnel, scope); err != nil {
			return worker, tunnel, err
		}
	} else {
		candidates := companyIDs
		if workerCompanyID > 0 {
			// An explicit worker pins the tunnel to its company so a task never
			// runs commands on one company's host while exiting through another.
			candidates = []int64{workerCompanyID}
		}
		var err error
		tunnel, err = selectCoveringTunnelTx(
			ctx, tx, candidates, primaryCompanyID, maxStreams, taskID, scope,
		)
		if err != nil {
			return worker, tunnel, err
		}
	}

	if workerCompanyID > 0 && workerCompanyID != tunnel.CompanyID {
		return worker, tunnel, fmt.Errorf(
			"%w: worker and tunnel must belong to the same company", ErrTaskExecutionNotReady,
		)
	}

	if req.LocalWorker {
		worker = ExecutionRunner{
			Name: "Panel local worker", CompanyID: tunnel.CompanyID,
			Mode: "worker", Platform: "panel", Capabilities: required, Capacity: 1,
		}
	} else {
		var err error
		worker, err = selectExecutionRunnerTx(
			ctx, tx, tunnel.CompanyID, "worker", req.WorkerID, required, 1, taskID,
		)
		if err != nil {
			return worker, tunnel, err
		}
	}
	if worker.ID != "" && worker.ID == tunnel.ID {
		return worker, tunnel, fmt.Errorf(
			"%w: worker and tunnel must be different nodes", ErrTaskExecutionNotReady,
		)
	}
	return worker, tunnel, nil
}

// selectCoveringTunnelTx walks candidate tunnels in load order, locking one at
// a time, and returns the first whose fresh reachability evidence covers the
// entire frozen scope. Primary-company tunnels are preferred when several
// companies can carry the same scope.
func selectCoveringTunnelTx(
	ctx context.Context, tx *sql.Tx,
	companyIDs []int64, primaryCompanyID int64, maxStreams int, taskID int64,
	scope AuthorizationScope,
) (ExecutionRunner, error) {
	var tunnel ExecutionRunner
	if len(companyIDs) == 0 {
		return tunnel, fmt.Errorf("%w: task has no authorized company", ErrTaskExecutionForbidden)
	}
	excluded := []string{}
	lastReason := ""
	for {
		var (
			id        string
			companyID int64
		)
		err := tx.QueryRowContext(ctx, `
SELECT r.id::text, r.company_id
FROM runners r
LEFT JOIN runner_quotas q ON q.runner_id=r.id
WHERE r.company_id = ANY($1::bigint[]) AND r.execution_mode='tunnel'
  AND r.status='online' AND r.desired_state='active'
  AND NOT (r.id::text = ANY($2::text[]))
ORDER BY (CASE WHEN r.company_id=$3 THEN 0 ELSE 1 END),
         r.active_proxy_streams::float /
           GREATEST(COALESCE(q.max_proxy_streams, r.capacity), 1),
         lower(r.name), r.id
LIMIT 1 FOR UPDATE OF r SKIP LOCKED`,
			companyIDs, excluded, primaryCompanyID,
		).Scan(&id, &companyID)
		if errors.Is(err, sql.ErrNoRows) {
			if lastReason != "" {
				return tunnel, fmt.Errorf(
					"%w: no authorized tunnel can carry the full scope (%s)",
					ErrTaskExecutionNotReady, lastReason,
				)
			}
			return tunnel, fmt.Errorf(
				"%w: no online tunnel in the task's authorized companies covers the full egress scope; run a reachability probe for the scope first",
				ErrTaskExecutionNotReady,
			)
		}
		if err != nil {
			return tunnel, err
		}
		records, err := tunnelReachabilityTx(ctx, tx, id)
		if err != nil {
			return tunnel, err
		}
		if missing := missingScopeReachability(scope, records); len(missing) > 0 {
			lastReason = fmt.Sprintf("tunnel %s misses %s", id, strings.Join(missing, ", "))
			excluded = append(excluded, id)
			continue
		}
		tunnel, err = selectExecutionRunnerTx(
			ctx, tx, companyID, "tunnel", id, []string{"proxy"}, maxStreams, taskID,
		)
		if err != nil {
			lastReason = err.Error()
			excluded = append(excluded, id)
			continue
		}
		return tunnel, nil
	}
}

func ensureTunnelCoversScopeTx(
	ctx context.Context, tx *sql.Tx, tunnel ExecutionRunner, scope AuthorizationScope,
) error {
	records, err := tunnelReachabilityTx(ctx, tx, tunnel.ID)
	if err != nil {
		return err
	}
	if missing := missingScopeReachability(scope, records); len(missing) > 0 {
		return fmt.Errorf(
			"%w: tunnel %q has no fresh reachability evidence for %s; run a reachability probe for the task scope first",
			ErrTaskExecutionNotReady, tunnel.Name, strings.Join(missing, ", "),
		)
	}
	return nil
}

func runnerCompanyByIDTx(
	ctx context.Context, tx *sql.Tx, runnerID, mode string,
) (int64, error) {
	var companyID int64
	err := tx.QueryRowContext(ctx, `
SELECT company_id FROM runners WHERE id=$1 AND execution_mode=$2`,
		strings.TrimSpace(runnerID), mode).Scan(&companyID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf(
			"%w: %s node %q was not found", ErrTaskExecutionNotReady, mode, runnerID,
		)
	}
	if err != nil {
		return 0, err
	}
	return companyID, nil
}

func containsCompanyID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func loadFrozenTaskScopeTx(ctx context.Context, tx *sql.Tx, taskID int64) (AuthorizationScope, error) {
	scope := AuthorizationScope{Domains: []string{}, CIDRs: []string{}}
	seenDom := map[string]bool{}
	seenCIDR := map[string]bool{}
	add := func(kind, value string) {
		var (
			entry ProxyScopeEntry
			ok    bool
			err   error
		)
		switch kind {
		case "domain", "root_domain", "subdomain":
			entry, ok, err = normalizeProbeScope(kind, value, "")
		case "cidr", "ip", "ip_range":
			entry, ok, err = normalizeProbeScope(kind, "", value)
		default:
			return
		}
		if err != nil || !ok {
			return
		}
		if entry.Kind == "domain" {
			if !seenDom[entry.Value] {
				seenDom[entry.Value] = true
				scope.Domains = append(scope.Domains, entry.Value)
			}
		} else if !seenCIDR[entry.Value] {
			seenCIDR[entry.Value] = true
			scope.CIDRs = append(scope.CIDRs, entry.Value)
		}
	}
	rows, err := tx.QueryContext(ctx, `
SELECT kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,''), COALESCE(company_id,0)
FROM task_scope
WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false`, taskID)
	if err != nil {
		return scope, err
	}
	var companyIDs []int64
	seenCompany := map[int64]bool{}
	for rows.Next() {
		var kind, domain, netText, value string
		var companyID int64
		if err := rows.Scan(&kind, &domain, &netText, &value, &companyID); err != nil {
			rows.Close()
			return scope, err
		}
		switch kind {
		case "company":
			if companyID > 0 && !seenCompany[companyID] {
				seenCompany[companyID] = true
				companyIDs = append(companyIDs, companyID)
			}
		case "domain", "root_domain", "subdomain":
			if domain != "" {
				add("domain", domain)
			} else {
				add("domain", value)
			}
		case "cidr", "ip", "ip_range":
			if netText != "" {
				add("cidr", netText)
			} else {
				add("cidr", value)
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return scope, err
	}
	rows.Close()
	if len(companyIDs) > 0 {
		egressRows, err := tx.QueryContext(ctx, `
SELECT kind, value FROM task_scope_egress
WHERE task_id=$1 AND company_id = ANY($2::bigint[])`, taskID, companyIDs)
		if err != nil {
			return scope, err
		}
		for egressRows.Next() {
			var kind, value string
			if err := egressRows.Scan(&kind, &value); err != nil {
				egressRows.Close()
				return scope, err
			}
			add(kind, value)
		}
		if err := egressRows.Err(); err != nil {
			egressRows.Close()
			return scope, err
		}
		egressRows.Close()
	}
	ruleRows, err := tx.QueryContext(ctx, `
SELECT kind, pattern FROM task_intercept_rules
WHERE task_id=$1 AND enabled=true AND action='allow'`, taskID)
	if err != nil {
		return scope, err
	}
	for ruleRows.Next() {
		var kind, pattern string
		if err := ruleRows.Scan(&kind, &pattern); err != nil {
			ruleRows.Close()
			return scope, err
		}
		switch kind {
		case "exact_domain", "domain_suffix":
			add("domain", pattern)
		case "cidr", "exact_ip":
			add("cidr", pattern)
		}
	}
	if err := ruleRows.Err(); err != nil {
		ruleRows.Close()
		return scope, err
	}
	ruleRows.Close()
	return scope, nil
}

func loadFrozenTaskScopeDB(ctx context.Context, db *DB, taskID int64) (AuthorizationScope, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return AuthorizationScope{}, err
	}
	defer tx.Rollback()
	scope, err := loadFrozenTaskScopeTx(ctx, tx, taskID)
	if err != nil {
		return scope, err
	}
	return scope, tx.Commit()
}

// rowQuerier is the read surface shared by *DB and *sql.Tx.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// effectiveTaskCompanyTx resolves the company that anchors runner selection
// and the egress reservation. tasks.company_id is the legacy single-company
// column; the current create path records company links in task_scope, so a
// NULL anchor falls back to the first operator-approved company grant in
// insertion order. The ordering is stable because insertTaskCompanies inserts
// the grants in one statement and ids grow monotonically.
func effectiveTaskCompanyTx(
	ctx context.Context, q rowQuerier, taskID, companyID int64,
) (int64, error) {
	if companyID > 0 {
		return companyID, nil
	}
	var resolved int64
	err := q.QueryRowContext(ctx, `
SELECT company_id FROM task_scope
WHERE task_id=$1 AND kind='company' AND company_id IS NOT NULL
  AND approved_by_operator=true AND COALESCE(expanded,false)=false
ORDER BY id
LIMIT 1`, taskID).Scan(&resolved)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: task has no approved company", ErrTaskExecutionNotReady)
	}
	if err != nil {
		return 0, err
	}
	if resolved <= 0 {
		return 0, fmt.Errorf("%w: task has no approved company", ErrTaskExecutionNotReady)
	}
	return resolved, nil
}

// taskScopeCompanyIDsTx returns the task's owning company plus every company
// explicitly granted in its frozen scope. A task may target several companies
// (for example several subsidiaries in one group), so preflight must authorize
// all of them, not only tasks.company_id.
func taskScopeCompanyIDsTx(
	ctx context.Context, tx *sql.Tx, taskID, taskCompanyID int64,
) ([]int64, error) {
	ids := []int64{taskCompanyID}
	seen := map[int64]bool{taskCompanyID: true}
	rows, err := tx.QueryContext(ctx, `
SELECT company_id FROM task_scope
WHERE task_id=$1 AND kind='company' AND company_id IS NOT NULL
  AND approved_by_operator=true AND COALESCE(expanded,false)=false
UNION
SELECT company_id FROM task_scope_egress WHERE task_id=$1`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// loadActiveAuthorizationScopesTx returns the active authorization snapshots
// for every company the task can touch. FOR SHARE makes a concurrent revoke
// wait until preflight commits, so a reservation cannot be created from an
// authorization that was revoked in the same instant. Every referenced company
// must have an active authorization; one missing company fails the preflight.
func loadActiveAuthorizationScopesTx(
	ctx context.Context, tx *sql.Tx, companyIDs []int64,
) ([][]byte, error) {
	if len(companyIDs) == 0 {
		return nil, fmt.Errorf("%w: task has no company", ErrTaskExecutionForbidden)
	}
	rows, err := tx.QueryContext(ctx, `
SELECT company_id, scope_snapshot
FROM company_authorizations
WHERE company_id = ANY($1::bigint[]) AND status='active'
  AND starts_at <= now() AND ends_at > now()
ORDER BY company_id, ends_at DESC, id DESC
FOR SHARE`, companyIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	authorized := map[int64]bool{}
	for rows.Next() {
		var (
			companyID int64
			raw       []byte
		)
		if err := rows.Scan(&companyID, &raw); err != nil {
			return nil, err
		}
		authorized[companyID] = true
		out = append(out, append([]byte(nil), raw...))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, companyID := range companyIDs {
		if !authorized[companyID] {
			return nil, fmt.Errorf(
				"%w: company %d has no active authorization",
				ErrTaskExecutionForbidden, companyID,
			)
		}
	}
	return out, nil
}

// constrainTaskScopeToAuthorization intersects the task's approved scope with
// the union of all active authorization snapshots. An empty snapshot means
// "use the approved company scope", so it does not narrow anything; a
// non-empty snapshot can only remove entries. Multiple active snapshots are
// unioned exactly like ProxyNodeStore.ProbeScope, then intersected with the
// task scope. The result is always a subset of the task scope.
func constrainTaskScopeToAuthorization(
	taskScope AuthorizationScope, snapshots [][]byte,
) (AuthorizationScope, error) {
	var (
		authorized []ProxyScopeEntry
		seen       = map[string]bool{}
	)
	for _, raw := range snapshots {
		entries, err := parseAuthorizationScope(raw)
		if err != nil {
			return AuthorizationScope{}, err
		}
		for _, entry := range entries {
			key := entry.Kind + "\x00" + entry.Value
			if seen[key] {
				continue
			}
			seen[key] = true
			authorized = append(authorized, entry)
		}
	}
	taskEntries := authorizationScopeProxyEntries(taskScope)
	if len(authorized) == 0 {
		return authorizationScopeFromProxyEntries(taskEntries), nil
	}
	return authorizationScopeFromProxyEntries(intersectProxyScopes(authorized, taskEntries)), nil
}

func authorizationScopeProxyEntries(scope AuthorizationScope) []ProxyScopeEntry {
	var (
		out  []ProxyScopeEntry
		seen = map[string]bool{}
	)
	for _, domain := range scope.Domains {
		entry, ok, err := normalizeProbeScope("domain", domain, "")
		if err != nil || !ok {
			continue
		}
		key := entry.Kind + "\x00" + entry.Value
		if !seen[key] {
			seen[key] = true
			out = append(out, entry)
		}
	}
	for _, cidr := range scope.CIDRs {
		entry, ok, err := normalizeProbeScope("cidr", "", cidr)
		if err != nil || !ok {
			continue
		}
		key := entry.Kind + "\x00" + entry.Value
		if !seen[key] {
			seen[key] = true
			out = append(out, entry)
		}
	}
	sortProxyScopes(out)
	return out
}

func authorizationScopeFromProxyEntries(entries []ProxyScopeEntry) AuthorizationScope {
	scope := AuthorizationScope{Domains: []string{}, CIDRs: []string{}}
	for _, entry := range entries {
		switch entry.Kind {
		case "domain":
			scope.Domains = append(scope.Domains, entry.Value)
		case "cidr":
			scope.CIDRs = append(scope.CIDRs, entry.Value)
		}
	}
	return scope
}

func newEgressToken() (string, string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", err
	}
	token := "sc_egress_" + base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:]), nil
}

func normalizeCapabilities(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range in {
		capability := strings.ToLower(strings.TrimSpace(raw))
		if capability == "" || seen[capability] {
			continue
		}
		seen[capability] = true
		out = append(out, capability)
	}
	return out
}

func decodeStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

func nullStringValue(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}
