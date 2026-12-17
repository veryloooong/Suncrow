package postex

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/intercept"
)

var (
	ErrAccessDisabled        = errors.New("access plane is disabled")
	ErrInvalidRequest        = errors.New("invalid Access request")
	ErrIdempotencyRequired   = errors.New("Idempotency-Key is required")
	ErrTaskRequired          = errors.New("task_id is required")
	ErrTaskScope             = errors.New("task scope does not cover the connection asset")
	ErrTargetMismatch        = errors.New("target does not match the bound asset")
	ErrSessionNotExecutable  = errors.New("Access session cannot execute this action")
	ErrC2NotConfigured       = errors.New("C2 adapter is not configured")
	ErrC2Disabled            = errors.New("C2 is disabled")
	ErrC2ProviderNotReady    = errors.New("C2 provider is not ready")
	ErrCancelUnsupported     = errors.New("interactive C2 actions cannot be cancelled after dispatch")
	ErrTaskEgressUnavailable = errors.New("task_egress is not available in P1")
)

// TargetApprovalPendingError means the target has no pin yet. No action and no
// session state are created; the caller retries after approval.
type TargetApprovalPendingError struct {
	PendingID int64
	Host      string
	Port      int
}

func (e *TargetApprovalPendingError) Error() string {
	return "target approval pending"
}

// RiskApprovalError means the action needs a human decision that P1 does not
// implement yet. It is a 422, never a silent execution.
type RiskApprovalError struct {
	Assessment RiskAssessment
}

func (e *RiskApprovalError) Error() string {
	return "risk tier requires approval: " + e.Assessment.Reason
}

type TargetBlockedError struct {
	Code   string
	Reason string
}

func (e *TargetBlockedError) Error() string {
	if e.Reason == "" {
		return "target gate blocked the action: " + e.Code
	}
	return "target gate blocked the action: " + e.Reason
}

type Service struct {
	DB          *db.DB
	Interceptor *intercept.Interceptor
	WebShell    Transport
	C2          C2Adapter
	Artifacts   *ArtifactStore
	Payloads    *C2PayloadStore
	Locks       *KeyedMutex
	C2Locks     *KeyedMutex
	// TargetGate is injectable for tests; nil means intercept.GateRenderedURL.
	TargetGate func(ctx context.Context, toolName, rawURL string) intercept.TargetResult
	// Dial is injectable for tests; nil means intercept.PinnedDialerDirect.
	Dial DialContextFunc

	cancelMu sync.Mutex
	running  map[int64]runningAction
}

type runningAction struct {
	sessionID int64
	cancel    context.CancelFunc
}

func NewService(store *db.DB, ic *intercept.Interceptor) *Service {
	return &Service{
		DB:          store,
		Interceptor: ic,
		WebShell:    NewFormTransport(),
		Locks:       NewKeyedMutex(),
		C2Locks:     NewKeyedMutex(),
		running:     make(map[int64]runningAction),
	}
}

func (s *Service) registerRunning(actionID, sessionID int64, cancel context.CancelFunc) {
	s.cancelMu.Lock()
	defer s.cancelMu.Unlock()
	if s.running == nil {
		s.running = make(map[int64]runningAction)
	}
	s.running[actionID] = runningAction{sessionID: sessionID, cancel: cancel}
}

func (s *Service) unregisterRunning(actionID int64) {
	s.cancelMu.Lock()
	running, ok := s.running[actionID]
	if ok {
		delete(s.running, actionID)
	}
	s.cancelMu.Unlock()
	if ok {
		running.cancel()
	}
}

// CancelAction cancels the local request context for a running action. The
// target may already have executed it, so the action converges as unknown
// unless a real result was already recorded.
func (s *Service) CancelAction(actionID int64) {
	s.cancelMu.Lock()
	running, ok := s.running[actionID]
	s.cancelMu.Unlock()
	if ok {
		running.cancel()
	}
}

// CancelSession stops every local request for one WebShell session.
func (s *Service) CancelSession(sessionID int64) {
	s.cancelMu.Lock()
	cancels := make([]context.CancelFunc, 0)
	for _, running := range s.running {
		if running.sessionID == sessionID {
			cancels = append(cancels, running.cancel)
		}
	}
	s.cancelMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// CancelAll stops every in-flight WebShell request in this process. C2 tasks
// are not faked as cancelled: they remain running/cancelling until the
// provider confirms or the read-only reconciliation marks them unknown.
func (s *Service) CancelAll() {
	s.cancelMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.running))
	for _, running := range s.running {
		cancels = append(cancels, running.cancel)
	}
	s.cancelMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// ActionTerminal reports whether an action has reached its final state. A
// provider may still resolve an unknown action later, but tools must not keep
// a model request blocked waiting for that reconciliation.
func ActionTerminal(status string) bool {
	switch status {
	case "success", "failed", "denied", "timeout", "cancelled", "unknown":
		return true
	default:
		return false
	}
}

// WaitAction polls an action until it is terminal or timeout elapses. It is
// deliberately short-lived: approvals and long beacon sleeps return the
// action_id so the model can continue instead of holding an HTTP/tool call.
func (s *Service) WaitAction(ctx context.Context, actionID int64, timeout time.Duration) (*db.PostexAction, error) {
	if actionID <= 0 {
		return nil, db.ErrPostexActionNotFound
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		action, err := s.DB.GetPostexAction(ctx, actionID)
		if err != nil {
			return nil, err
		}
		if ActionTerminal(action.Status) {
			return action, nil
		}
		// Approval and queueing are human-gated states. Returning immediately
		// avoids turning a pending decision into a long-running model call.
		if action.Status == "awaiting_approval" {
			return action, nil
		}
		if !time.Now().Before(deadline) {
			return action, nil
		}
		select {
		case <-ctx.Done():
			return action, ctx.Err()
		case <-ticker.C:
		}
	}
}

type ProbeOutcome struct {
	Session *db.PostexSession `json:"session"`
	Probe   ProbeResult       `json:"probe"`
}

type ExecRequest struct {
	SessionID      int64
	TaskID         int64
	Command        string
	Reason         string
	ActorID        string
	ActorUserID    *int64
	IdempotencyKey string
	Source         string
	AgentKey       string
}

type PreviewRequest struct {
	SessionID        int64
	TaskID           int64
	Action           string
	ProviderTaskType string
	Command          string
	Path             string
	NewPath          string
}

type PreviewResult struct {
	RiskTier         string `json:"risk_tier"`
	RiskReason       string `json:"risk_reason"`
	RequiresApproval bool   `json:"requires_approval"`
	TargetStatus     string `json:"target_status"`
	NetworkPath      string `json:"network_path"`
}

func (s *Service) config(ctx context.Context) (db.AccessPlaneConfig, error) {
	if s == nil || s.DB == nil {
		return db.AccessPlaneConfig{}, errors.New("access plane is not configured")
	}
	cfg, err := s.DB.AccessPlaneConfig()
	if err != nil {
		return cfg, err
	}
	if !cfg.Enabled {
		return cfg, ErrAccessDisabled
	}
	return cfg, nil
}

func (s *Service) gate(ctx context.Context, toolName, rawURL string) intercept.TargetResult {
	if s.TargetGate != nil {
		return s.TargetGate(ctx, toolName, rawURL)
	}
	return intercept.GateRenderedURL(ctx, toolName, rawURL)
}

func (s *Service) dial() DialContextFunc {
	if s.Dial != nil {
		return s.Dial
	}
	return intercept.PinnedDialerDirect("WebShell")
}

func (s *Service) targetContext(ctx context.Context, taskID int64) context.Context {
	return intercept.WithTargetScope(ctx, intercept.TargetScope{
		TaskID:      strconv.FormatInt(taskID, 10),
		Enabled:     func() bool { return true },
		WaitBound:   0,
		Interceptor: s.Interceptor,
	})
}

func (s *Service) preflight(ctx context.Context, taskID int64, rawURL string) error {
	if s.Interceptor == nil {
		return &TargetBlockedError{Code: intercept.TargetGateUnavailable, Reason: "no interceptor is configured"}
	}
	res := s.gate(s.targetContext(ctx, taskID), "WebShell", rawURL)
	switch res.Code {
	case "":
		return nil
	case intercept.TargetApprovalPending:
		return &TargetApprovalPendingError{PendingID: res.PendingID, Host: res.Host, Port: res.Port}
	default:
		return &TargetBlockedError{Code: res.Code, Reason: res.Reason}
	}
}

func (s *Service) loadWebShellConnection(ctx context.Context, session *db.PostexSession) (*db.WebShellConnection, string, int, error) {
	if session == nil || session.Kind != "webshell" || session.WebshellConnectionID == nil {
		return nil, "", 0, ErrSessionNotExecutable
	}
	if session.Status == "closed" || session.Status == "killed" {
		return nil, "", 0, fmt.Errorf("%w: session is %s", ErrSessionNotExecutable, session.Status)
	}
	conn, err := s.DB.GetWebShellConnection(ctx, *session.WebshellConnectionID)
	if err != nil {
		return nil, "", 0, err
	}
	if conn.AssetID == nil || *conn.AssetID <= 0 {
		return nil, "", 0, fmt.Errorf("%w: connection must be bound to an asset", ErrInvalidRequest)
	}
	owner, err := s.DB.AssetCompany(*conn.AssetID)
	if err != nil || owner != conn.CompanyID {
		return nil, "", 0, ErrTargetMismatch
	}
	if conn.Status == "revoked" {
		return nil, "", 0, fmt.Errorf("%w: connection is revoked", ErrSessionNotExecutable)
	}
	host, port, err := conn.Target()
	if err != nil {
		return nil, "", 0, err
	}
	return conn, host, port, nil
}

func (s *Service) checkTaskAndIdentity(ctx context.Context, taskID, companyID, assetID int64, host string, port int, allowUnlisted bool) error {
	if taskID <= 0 {
		return ErrTaskRequired
	}
	ok, err := s.DB.TaskCoversAsset(ctx, taskID, companyID, assetID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrTaskScope
	}
	match, err := s.DB.AssetMatchesTarget(assetID, host, port, allowUnlisted)
	if err != nil {
		return err
	}
	if !match {
		return ErrTargetMismatch
	}
	return nil
}

// Probe authenticates the connection, records the WebShell session identity
// and refreshes the connection/runtime state. It never creates an action.
func (s *Service) Probe(ctx context.Context, connectionID, taskID int64, actor string, actorUserID *int64) (*ProbeOutcome, error) {
	if _, err := s.config(ctx); err != nil {
		return nil, err
	}
	if connectionID <= 0 || taskID <= 0 {
		return nil, ErrTaskRequired
	}
	conn, err := s.DB.GetWebShellConnection(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	if conn.Status == "revoked" {
		return nil, fmt.Errorf("%w: connection is revoked", ErrInvalidRequest)
	}
	if conn.Transport != "direct" {
		return nil, ErrTaskEgressUnavailable
	}
	if conn.AssetID == nil || *conn.AssetID <= 0 {
		return nil, fmt.Errorf("%w: connection must be bound to an asset", ErrInvalidRequest)
	}
	host, port, err := conn.Target()
	if err != nil {
		return nil, err
	}
	if err := s.checkTaskAndIdentity(ctx, taskID, conn.CompanyID, *conn.AssetID, host, port, conn.AllowUnlistedPort); err != nil {
		return nil, err
	}
	if _, err := s.DB.ResolveActiveAuthorization(ctx, conn.CompanyID, host); err != nil {
		return nil, err
	}
	if err := s.preflight(ctx, taskID, conn.URL); err != nil {
		return nil, err
	}

	unlock := s.Locks.Lock(connectionID)
	defer unlock()

	secret, err := s.DB.WebShellConnectionSecret(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	rt := &Runtime{
		Password: secret.Password,
		Cookies:  secret.Cookies,
		Headers:  secret.Headers,
		Cwd:      conn.CWD,
		TargetOS: conn.TargetOS,
		Encoding: conn.Encoding,
	}
	res, err := s.WebShell.Probe(s.targetContext(ctx, taskID), conn, rt, s.dial())
	if err != nil {
		_ = s.DB.MarkWebShellProbe(ctx, connectionID, "offline", "", redact(err.Error()))
		return nil, err
	}
	if rt.Cookies != secret.Cookies {
		if err := s.DB.SaveWebShellRuntime(ctx, connectionID, rt.Cookies, "", res.TargetOS); err != nil {
			return nil, err
		}
	}
	if err := s.DB.MarkWebShellProbe(ctx, connectionID, "online", res.TargetOS, ""); err != nil {
		return nil, err
	}
	session, err := s.DB.UpsertWebshellSession(ctx, db.WebshellSessionInput{
		CompanyID:        conn.CompanyID,
		AssetID:          *conn.AssetID,
		ConnectionID:     connectionID,
		TaskID:           taskID,
		Actor:            actor,
		ActorUserID:      actorUserID,
		TargetHost:       host,
		TargetPort:       port,
		TargetHostSource: "url",
		Hostname:         host,
		OS:               res.TargetOS,
		State:            map[string]any{"cwd": rt.Cwd, "encoding": res.Encoding},
	})
	if err != nil {
		return nil, err
	}
	return &ProbeOutcome{Session: session, Probe: res}, nil
}

// Preview classifies an action without touching the target gate or creating
// rows.
func (s *Service) Preview(ctx context.Context, req PreviewRequest) (*PreviewResult, error) {
	if _, err := s.config(ctx); err != nil {
		return nil, err
	}
	session, err := s.DB.GetPostexSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if session.Kind == "c2" {
		return s.previewC2(ctx, session, req)
	}
	conn, host, port, err := s.loadWebShellConnection(ctx, session)
	if err != nil {
		return nil, err
	}
	if err := s.checkTaskAndIdentity(ctx, req.TaskID, conn.CompanyID, *conn.AssetID, host, port, conn.AllowUnlistedPort); err != nil {
		return nil, err
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "exec"
	}
	var risk RiskAssessment
	switch action {
	case "exec":
		risk = Classify(req.Command)
	case "file_list", "file_read", "file_write", "file_delete", "file_mkdir", "file_rename", "upload", "download":
		risk = FileRisk(action)
	default:
		return nil, fmt.Errorf("%w: unsupported action %s", ErrInvalidRequest, action)
	}
	return &PreviewResult{
		RiskTier:         risk.Tier,
		RiskReason:       risk.Reason,
		RequiresApproval: risk.RequiresApproval(),
		TargetStatus:     "identity_match",
		NetworkPath:      "direct",
	}, nil
}

type canonicalExecRequest struct {
	Action  string `json:"action"`
	TaskID  int64  `json:"task_id"`
	Command string `json:"command"`
	CWD     string `json:"cwd"`
}

// Exec inserts one queued exec action. L1/L2 actions are executed by the
// dispatcher; L3+ is rejected until the asynchronous approval flow exists.
func (s *Service) Exec(ctx context.Context, req ExecRequest) (*db.PostexAction, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, ErrIdempotencyRequired
	}
	session, err := s.DB.GetPostexSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	conn, host, port, err := s.loadWebShellConnection(ctx, session)
	if err != nil {
		if session != nil && session.Kind == "c2" {
			return nil, ErrC2NotConfigured
		}
		return nil, err
	}
	if conn.Transport != "direct" {
		return nil, ErrTaskEgressUnavailable
	}
	if conn.Status != "online" {
		return nil, fmt.Errorf("%w: connection is %s; probe it first", ErrSessionNotExecutable, conn.Status)
	}
	if session.CompanyID != conn.CompanyID || session.AssetID == nil || *session.AssetID != derefID(conn.AssetID) {
		return nil, ErrTargetMismatch
	}
	if err := s.checkTaskAndIdentity(ctx, req.TaskID, conn.CompanyID, *conn.AssetID, host, port, conn.AllowUnlistedPort); err != nil {
		return nil, err
	}
	if err := s.preflight(ctx, req.TaskID, conn.URL); err != nil {
		return nil, err
	}
	risk := Classify(req.Command)
	status := "queued"
	if risk.RequiresApproval() {
		status = "awaiting_approval"
	}
	auth, err := s.DB.ResolveActiveAuthorization(ctx, conn.CompanyID, host)
	if err != nil {
		return nil, err
	}
	taskName, err := s.taskName(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(canonicalExecRequest{Action: "exec", TaskID: req.TaskID, Command: req.Command, CWD: conn.CWD})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	resource := conn.AssetID
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "human"
	}
	action, err := s.DB.InsertPostexAction(ctx, db.PostexActionInput{
		SessionID:           session.ID,
		CompanyID:           conn.CompanyID,
		AssetID:             *conn.AssetID,
		AuthorizationID:     auth.ID,
		AuthorizationRef:    auth.AuthorizationRef,
		AuthorizationEndsAt: &auth.EndsAt,
		CompanyName:         session.CompanyName,
		AssetLabel:          session.AssetLabel,
		AttributionMethod:   session.AttributionMethod,
		AttributionNote:     session.AttributionNote,
		AttributedBy:        session.AttributedBy,
		AttributedByUserID:  session.AttributedByUserID,
		AttributionRevision: session.AttributionRevision,
		TargetHostSource:    "url",
		TaskID:              req.TaskID,
		TaskName:            taskName,
		TargetHost:          host,
		TargetPort:          port,
		NetworkPath:         "direct",
		Action:              "exec",
		RiskTier:            risk.Tier,
		RiskReason:          risk.Reason,
		ClassifierVersion:   ClassifierVersion,
		Source:              source,
		ActorID:             req.ActorID,
		ActorUserID:         req.ActorUserID,
		AgentKey:            req.AgentKey,
		Status:              status,
		Command:             req.Command,
		CWDSnapshot:         conn.CWD,
		Request: map[string]any{
			"reason": strings.TrimSpace(req.Reason),
			"asset":  resource,
		},
		IdempotencyKey: req.IdempotencyKey,
		RequestSHA256:  hex.EncodeToString(sum[:]),
		PolicyEpoch:    cfg.PolicyEpoch,
	})
	if err != nil {
		return nil, err
	}
	if status == "awaiting_approval" {
		if err := s.applyApproval(ctx, action, risk, "access_exec", "execute a command on "+host); err != nil {
			return nil, err
		}
		return s.DB.GetPostexAction(ctx, action.ID)
	}
	return action, nil
}

func (s *Service) taskName(ctx context.Context, taskID int64) (string, error) {
	var name string
	err := s.DB.QueryRowContext(ctx, `SELECT name FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTaskRequired
	}
	return name, err
}

func derefID(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func derefIntPtr(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func redact(text string) string {
	if len(text) > 512 {
		text = text[:512]
	}
	return strings.ReplaceAll(text, "\n", " ")
}

// ExecuteAction revalidates and runs one claimed action. The dispatcher owns
// the claim.
func (s *Service) ExecuteAction(ctx context.Context, actionID int64) error {
	cfg, err := s.config(ctx)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, err.Error())
		return err
	}
	action, err := s.DB.GetPostexAction(ctx, actionID)
	if err != nil {
		return err
	}
	if action.Status != "dispatching" && action.Status != "cancelling" {
		return fmt.Errorf("%w: action is %s", ErrInvalidRequest, action.Status)
	}
	if action.PolicyEpoch != cfg.PolicyEpoch {
		_ = s.DB.DenyPostexAction(ctx, actionID, "policy epoch changed")
		return errors.New("policy epoch changed")
	}
	session, err := s.DB.GetPostexSession(ctx, action.SessionID)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, "session is unavailable")
		return err
	}
	if session.Kind == "c2" {
		return s.executeC2Action(ctx, action, session)
	}
	conn, host, port, err := s.loadWebShellConnection(ctx, session)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, err.Error())
		return err
	}
	if conn.Status != "online" {
		_ = s.DB.DenyPostexAction(ctx, actionID, "connection is not online")
		return errors.New("connection is not online")
	}
	switch {
	case action.NetworkPath != "direct" || conn.Transport != action.NetworkPath:
		_ = s.DB.DenyPostexAction(ctx, actionID, "network path changed")
		return errors.New("network path changed")
	case action.AttributionRevisionSnapshot != session.AttributionRevision:
		_ = s.DB.DenyPostexAction(ctx, actionID, "attribution revision changed")
		return errors.New("attribution revision changed")
	case host != action.TargetHost || port != derefIntPtr(action.TargetPort):
		_ = s.DB.DenyPostexAction(ctx, actionID, "target changed")
		return errors.New("target changed")
	}
	covered, err := s.DB.TaskCoversAsset(ctx, derefID(action.TaskID), action.CompanyID, action.AssetID)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, "task scope could not be read")
		return err
	}
	if !covered {
		_ = s.DB.DenyPostexAction(ctx, actionID, "task scope changed")
		return errors.New("task scope changed")
	}
	if _, err := s.DB.ActionAuthorization(ctx, action.AuthorizationID, action.CompanyID, host); err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, "authorization is no longer active")
		return err
	}
	unlock := s.Locks.Lock(conn.ID)
	defer unlock()

	status, err := s.DB.StartPostexAction(ctx, actionID)
	if err != nil {
		return err
	}
	if status == "cancelled" {
		_ = s.DB.FinishClosingSession(ctx, action.SessionID)
		return nil
	}

	secret, err := s.DB.WebShellConnectionSecret(ctx, conn.ID)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, actionID, "secret is unavailable")
		return err
	}
	rt := &Runtime{
		Password: secret.Password,
		Cookies:  secret.Cookies,
		Headers:  secret.Headers,
		Cwd:      action.CWDSnapshot,
		TargetOS: conn.TargetOS,
		Encoding: conn.Encoding,
	}
	if rt.TargetOS == "" || rt.TargetOS == "auto" {
		rt.TargetOS = session.OS
	}
	runCtx, cancel := context.WithCancel(s.targetContext(ctx, derefID(action.TaskID)))
	s.registerRunning(actionID, action.SessionID, cancel)
	defer s.unregisterRunning(actionID)
	switch action.Action {
	case "file_list", "file_read", "file_write", "file_delete", "file_mkdir", "file_rename", "upload", "download":
		err := s.executeFileAction(runCtx, action, session, conn, rt)
		if rt.Cookies != secret.Cookies {
			_ = s.DB.SaveWebShellRuntime(context.WithoutCancel(ctx), conn.ID, rt.Cookies, "", "")
		}
		return err
	case "exec":
	default:
		_ = s.DB.DenyPostexAction(ctx, actionID, "unsupported action")
		return fmt.Errorf("%w: unsupported action %s", ErrInvalidRequest, action.Action)
	}
	started := time.Now()
	res, err := s.WebShell.Exec(runCtx, conn, rt, action.Command, s.dial())
	if err != nil {
		status := "failed"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = "unknown"
		}
		doneCtx := context.WithoutCancel(ctx)
		_ = s.DB.FinishPostexAction(doneCtx, actionID, status, nil, "", "", 0, false, redact(err.Error()), time.Since(started).Milliseconds())
		_ = s.DB.FinishClosingSession(doneCtx, action.SessionID)
		return err
	}
	if rt.Cookies != secret.Cookies {
		_ = s.DB.SaveWebShellRuntime(context.WithoutCancel(ctx), conn.ID, rt.Cookies, "", "")
	}
	finishStatus := "success"
	if runCtx.Err() != nil {
		finishStatus = "unknown"
	}
	err = s.DB.FinishPostexAction(context.WithoutCancel(ctx), actionID, finishStatus, nil, res.Preview(), res.OutputSHA256, res.Bytes, res.Truncated, "", res.DurationMS)
	_ = s.DB.FinishClosingSession(context.WithoutCancel(ctx), action.SessionID)
	return err
}
