package postex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

// C2Target is the provider configuration handed to the local adapter for one
// call. Credential stays in panel/adapter memory and is never logged.
type C2Target struct {
	ProviderID     int64           `json:"provider_id"`
	Endpoint       string          `json:"endpoint"`
	TLSMode        string          `json:"tls_mode"`
	TLSFingerprint string          `json:"tls_fingerprint,omitempty"`
	Credential     json.RawMessage `json:"credential"`
}

// TaskSpec is the narrow provider task vocabulary. Argv never implies a
// shell; ShellCommand is explicit and is classified L4+.
type TaskSpec struct {
	Kind            string   `json:"kind"`
	Argv            []string `json:"argv,omitempty"`
	ShellCommand    string   `json:"shell_command,omitempty"`
	Path            string   `json:"path,omitempty"`
	Pid             int      `json:"pid,omitempty"`
	Data            []byte   `json:"data,omitempty"`
	IntervalSeconds int      `json:"interval_seconds,omitempty"`
	JitterPercent   int      `json:"jitter_percent,omitempty"`
}

// C2RunOutcome is the normalized result of one adapter call. Beacon enqueue
// returns Done=false plus ExternalTaskID; a poll or interactive exec returns
// Done=true.
type C2RunOutcome struct {
	Done           bool   `json:"done"`
	ExternalTaskID string `json:"external_task_id,omitempty"`
	Stdout         []byte `json:"stdout,omitempty"`
	Stderr         []byte `json:"stderr,omitempty"`
	ExitCode       *int   `json:"exit_code,omitempty"`
	Error          string `json:"error,omitempty"`
	Cancelled      bool   `json:"cancelled,omitempty"`
	FileName       string `json:"file_name,omitempty"`
	ContentType    string `json:"content_type,omitempty"`
	ArtifactData   []byte `json:"artifact_data,omitempty"`
}

type C2Health struct {
	Version   string `json:"version"`
	LatencyMS int64  `json:"latency_ms"`
}

type C2ListenerSpec struct {
	Protocol          string   `json:"protocol"`
	Host              string   `json:"host,omitempty"`
	Label             string   `json:"label,omitempty"`
	Port              int      `json:"port,omitempty"`
	Domain            string   `json:"domain,omitempty"`
	Domains           []string `json:"domains,omitempty"`
	ACME              bool     `json:"acme,omitempty"`
	DisableOTP        bool     `json:"disable_otp,omitempty"`
	LongPollTimeoutMS int64    `json:"long_poll_timeout_ms,omitempty"`
	LongPollJitterMS  int64    `json:"long_poll_jitter_ms,omitempty"`
	WGNPort           int      `json:"wg_n_port,omitempty"`
	WGKeyPort         int      `json:"wg_key_port,omitempty"`
}

type C2ListenerRequest struct {
	ProviderID  int64
	Spec        C2ListenerSpec
	ActorID     string
	ActorUserID *int64
	Source      string
	TaskID      *int64
	AgentKey    string
}

type C2PayloadSpec struct {
	Name                  string `json:"name"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	Format                string `json:"format,omitempty"`
	IsBeacon              bool   `json:"is_beacon"`
	BeaconIntervalSeconds int    `json:"beacon_interval_seconds,omitempty"`
	BeaconJitterPercent   int    `json:"beacon_jitter_percent,omitempty"`
	C2URL                 string `json:"c2_url"`
	WGNPort               int    `json:"wg_n_port,omitempty"`
	WGKeyPort             int    `json:"wg_key_port,omitempty"`
	WGPeerTunIP           string `json:"wg_peer_tun_ip,omitempty"`
}

type C2GeneratedPayload struct {
	Name                  string `json:"name"`
	ImplantBuildID        string `json:"implant_build_id"`
	Filename              string `json:"filename"`
	Format                string `json:"format"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	IsBeacon              bool   `json:"is_beacon"`
	BeaconIntervalSeconds int    `json:"beacon_interval_seconds"`
	BeaconJitterPercent   int    `json:"beacon_jitter_percent"`
	C2URL                 string `json:"c2_url"`
	Data                  []byte `json:"data,omitempty"`
}

type C2PayloadRequest struct {
	ProviderID  int64
	ListenerID  int64
	Spec        C2PayloadSpec
	ActorID     string
	ActorUserID *int64
	Source      string
	TaskID      *int64
	AgentKey    string
}

// C2Adapter is implemented by the local adapter client. The main process must
// not import Sliver generated code.
type C2Adapter interface {
	Test(ctx context.Context, target C2Target) (C2Health, error)
	Sync(ctx context.Context, target C2Target) ([]db.C2SessionSnapshot, error)
	SyncListeners(ctx context.Context, target C2Target) ([]db.C2ListenerSnapshot, error)
	StartListener(ctx context.Context, target C2Target, spec C2ListenerSpec) (db.C2ListenerSnapshot, error)
	StopListener(ctx context.Context, target C2Target, externalJobID string) error
	GeneratePayload(ctx context.Context, target C2Target, spec C2PayloadSpec) (C2GeneratedPayload, error)
	DeletePayloadBuild(ctx context.Context, target C2Target, name string) error
	Run(ctx context.Context, target C2Target, sessionKind, externalID, targetOS string, spec TaskSpec) (C2RunOutcome, error)
	Poll(ctx context.Context, target C2Target, sessionKind, externalID, taskID, kind string) (C2RunOutcome, error)
	Cancel(ctx context.Context, target C2Target, sessionKind, externalID, taskID string) error
}

type C2TaskRequest struct {
	SessionID        int64
	TaskID           int64
	Action           string
	ProviderTaskType string
	Command          string
	Path             string
	Pid              int
	ArtifactID       int64
	IntervalSeconds  int
	JitterPercent    int
	Reason           string
	ActorID          string
	ActorUserID      *int64
	IdempotencyKey   string
	Source           string
	AgentKey         string
}

type canonicalC2Request struct {
	Action           string `json:"action"`
	ProviderTaskType string `json:"provider_task_type,omitempty"`
	TaskID           int64  `json:"task_id"`
	Command          string `json:"command,omitempty"`
	Path             string `json:"path,omitempty"`
	Pid              int    `json:"pid,omitempty"`
	ArtifactID       int64  `json:"artifact_id,omitempty"`
	ArtifactSHA256   string `json:"artifact_sha256,omitempty"`
	IntervalSeconds  int    `json:"interval_seconds,omitempty"`
	JitterPercent    int    `json:"jitter_percent,omitempty"`
}

// C2TaskRisk is the server-side floor for provider task types. It is kept
// separate from Classify because these are typed RPCs, not shell strings.
func C2TaskRisk(kind string) RiskAssessment {
	switch strings.TrimSpace(kind) {
	case "ps", "pwd":
		return RiskAssessment{Tier: "L2", Reason: "read-only process/working directory query"}
	case "cd":
		return RiskAssessment{Tier: "L3", Reason: "changes the session working directory"}
	case "terminate_process":
		return RiskAssessment{Tier: "L4", Reason: "terminates a process on the target"}
	case "kill_implant":
		return RiskAssessment{Tier: "L5", Reason: "kills the implant and ends the session"}
	case "reconfigure":
		return RiskAssessment{Tier: "L5", Reason: "changes beacon scheduling or C2 endpoint"}
	default:
		return RiskAssessment{Tier: "L5", Reason: "unknown provider task type"}
	}
}

func c2ProviderTaskType(action, providerTaskType string) (string, error) {
	switch action {
	case "exec":
		return "exec", nil
	case "file_list":
		return "ls", nil
	case "download":
		return "download", nil
	case "upload":
		return "upload", nil
	case "task":
		switch providerTaskType {
		case "ps", "pwd", "cd", "terminate_process", "kill_implant", "reconfigure":
			return providerTaskType, nil
		default:
			return "", fmt.Errorf("%w: unsupported provider task type %q", ErrInvalidRequest, providerTaskType)
		}
	default:
		return "", fmt.Errorf("%w: C2 does not support action %q", ErrInvalidRequest, action)
	}
}

func (s *Service) c2Target(ctx context.Context, providerID int64) (C2Target, *db.C2Provider, error) {
	provider, err := s.DB.GetC2Provider(ctx, providerID)
	if err != nil {
		return C2Target{}, nil, err
	}
	cred, err := s.DB.C2ProviderCredential(ctx, providerID)
	if err != nil {
		return C2Target{}, provider, err
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return C2Target{}, provider, err
	}
	return C2Target{
		ProviderID:     provider.ID,
		Endpoint:       provider.Endpoint,
		TLSMode:        provider.TLSMode,
		TLSFingerprint: provider.TLSFingerprint,
		Credential:     raw,
	}, provider, nil
}

// TestC2Provider is a read-only health check. It works while c2.enabled=false
// so an administrator can verify a server before enabling the plane.
func (s *Service) TestC2Provider(ctx context.Context, providerID int64) (C2Health, error) {
	if s.C2 == nil {
		return C2Health{}, ErrC2NotConfigured
	}
	if checker, ok := s.C2.(interface{ Configured() bool }); ok && !checker.Configured() {
		return C2Health{}, ErrC2NotConfigured
	}
	target, provider, err := s.c2Target(ctx, providerID)
	if err != nil {
		return C2Health{}, err
	}
	if provider.Status == "disabled" {
		return C2Health{}, db.ErrC2ProviderDisabled
	}
	health, err := s.C2.Test(ctx, target)
	if err != nil {
		_ = s.DB.SetC2ProviderHealth(context.WithoutCancel(ctx), providerID, "degraded", "", redact(err.Error()))
		return C2Health{}, err
	}
	if err := s.DB.SetC2ProviderHealth(ctx, providerID, "healthy", health.Version, ""); err != nil {
		return C2Health{}, err
	}
	return health, nil
}

// SyncC2Provider imports a provider session snapshot. Write access requires
// c2.enabled=true; a disabled provider must be enabled first.
func (s *Service) SyncC2Provider(ctx context.Context, providerID int64) (*db.C2SyncSummary, error) {
	if s.C2 == nil {
		return nil, ErrC2NotConfigured
	}
	cfg, err := s.DB.AccessPlaneConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	target, provider, err := s.c2Target(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if provider.Status == "disabled" {
		return nil, db.ErrC2ProviderDisabled
	}
	sessions, err := s.C2.Sync(ctx, target)
	if err != nil {
		_ = s.DB.SetC2ProviderHealth(context.WithoutCancel(ctx), providerID, "degraded", "", redact(err.Error()))
		_ = s.DB.MarkC2SessionOffline(context.WithoutCancel(ctx), providerID)
		return nil, err
	}
	summary, err := s.DB.SyncC2ProviderSessions(ctx, providerID, provider.CompanyID, sessions)
	if err != nil {
		return nil, err
	}
	// Listener mirroring is secondary to session sync. A provider that rejects
	// GetJobs must not erase healthy session inventory or block actions.
	listeners, listenerErr := s.C2.SyncListeners(ctx, target)
	if listenerErr != nil {
		summary.ListenerError = redact(listenerErr.Error())
	} else {
		listenerSummary, err := s.DB.SyncC2ProviderListeners(ctx, providerID, provider.CompanyID, listeners)
		if err != nil {
			summary.ListenerError = redact(err.Error())
		} else {
			summary.ListenersSeen = listenerSummary.Seen
			summary.ListenersStale = listenerSummary.Stale
		}
	}
	if err := s.DB.SetC2ProviderHealth(ctx, providerID, "healthy", provider.Version, ""); err != nil {
		return nil, err
	}
	if summary.KilledHit > 0 {
		_ = s.DB.SetC2ProviderHealth(ctx, providerID, "degraded", provider.Version, "a killed external id reappeared")
	}
	return summary, nil
}

func (s *Service) previewC2(ctx context.Context, session *db.PostexSession, req PreviewRequest) (*PreviewResult, error) {
	cfg, err := s.DB.AccessPlaneConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	if _, _, err := s.loadC2Session(ctx, session); err != nil {
		return nil, err
	}
	if err := s.checkC2TaskAndIdentity(ctx, req.TaskID, session); err != nil {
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
	case "file_list", "download", "upload":
		risk = FileRisk(action)
	case "task":
		risk = C2TaskRisk(req.ProviderTaskType)
	default:
		return nil, fmt.Errorf("%w: C2 does not support action %s", ErrInvalidRequest, action)
	}
	return &PreviewResult{
		RiskTier:         risk.Tier,
		RiskReason:       risk.Reason,
		RequiresApproval: risk.RequiresApproval(),
		TargetStatus:     session.AttributionMethod,
		NetworkPath:      "provider",
	}, nil
}

func (s *Service) loadC2Session(ctx context.Context, session *db.PostexSession) (*db.C2Provider, string, error) {
	if session == nil || session.Kind != "c2" {
		return nil, "", db.ErrPostexNotC2
	}
	if session.C2ProviderID == nil || *session.C2ProviderID <= 0 {
		return nil, "", ErrSessionNotExecutable
	}
	switch session.Status {
	case "active", "idle":
	default:
		return nil, "", fmt.Errorf("%w: session is %s", ErrSessionNotExecutable, session.Status)
	}
	if session.AttributionStatus != "confirmed" || session.AssetID == nil || *session.AssetID <= 0 || strings.TrimSpace(session.AttributionMethod) == "" {
		return nil, "", fmt.Errorf("%w: session is not attributed to an asset", ErrSessionNotExecutable)
	}
	if strings.TrimSpace(session.TargetHost) == "" {
		return nil, "", fmt.Errorf("%w: session has no target host", ErrSessionNotExecutable)
	}
	provider, err := s.DB.GetC2Provider(ctx, *session.C2ProviderID)
	if err != nil {
		return nil, "", err
	}
	if provider.Status == "disabled" {
		return nil, "", db.ErrC2ProviderDisabled
	}
	if provider.Status != "healthy" {
		return nil, "", fmt.Errorf("%w: provider is %s; test and sync it first", ErrSessionNotExecutable, provider.Status)
	}
	authHost, err := s.DB.AssetTargetHost(*session.AssetID)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(authHost) == "" {
		authHost = session.TargetHost
	}
	return provider, authHost, nil
}

func (s *Service) checkC2TaskAndIdentity(ctx context.Context, taskID int64, session *db.PostexSession) error {
	if taskID <= 0 {
		return ErrTaskRequired
	}
	ok, err := s.DB.TaskCoversAsset(ctx, taskID, session.CompanyID, derefID(session.AssetID))
	if err != nil {
		return err
	}
	if !ok {
		return ErrTaskScope
	}
	if session.AttributionMethod == "operator_attested" {
		if strings.TrimSpace(session.AttributionNote) == "" || session.AttributedByUserID == nil {
			return fmt.Errorf("%w: operator attestation metadata is incomplete", ErrTargetMismatch)
		}
		valid, err := s.DB.ValidateOperatorAttestation(ctx, *session.AttributedByUserID)
		if err != nil {
			return err
		}
		if !valid {
			return fmt.Errorf("%w: operator attestation subject is no longer an active SystemAdmin", ErrTargetMismatch)
		}
		return nil
	}
	match, err := s.DB.AssetMatchesTarget(derefID(session.AssetID), session.TargetHost, 0, true)
	if err != nil {
		return err
	}
	if !match {
		return ErrTargetMismatch
	}
	return nil
}

// SendTask inserts a C2 exec/file/task action. L1/L2 go straight to the
// dispatcher; L3+ wait for the shared asynchronous approval flow.
func (s *Service) SendTask(ctx context.Context, req C2TaskRequest) (*db.PostexAction, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return nil, ErrIdempotencyRequired
	}
	req.Action = strings.TrimSpace(req.Action)
	specType, err := c2ProviderTaskType(req.Action, strings.TrimSpace(req.ProviderTaskType))
	if err != nil {
		return nil, err
	}
	session, err := s.DB.GetPostexSession(ctx, req.SessionID)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.loadC2Session(ctx, session); err != nil {
		return nil, err
	}
	if err := s.checkC2TaskAndIdentity(ctx, req.TaskID, session); err != nil {
		return nil, err
	}

	if req.Action == "exec" && strings.TrimSpace(req.Command) == "" {
		return nil, fmt.Errorf("%w: command is required", ErrInvalidRequest)
	}
	if req.Action == "file_list" && strings.TrimSpace(req.Path) == "" {
		req.Path = "."
	}
	if (req.Action == "download" || req.Action == "upload" || specType == "cd") && strings.TrimSpace(req.Path) == "" {
		return nil, fmt.Errorf("%w: path is required", ErrInvalidRequest)
	}
	if specType == "terminate_process" && req.Pid <= 0 {
		return nil, fmt.Errorf("%w: pid is required", ErrInvalidRequest)
	}
	if specType == "reconfigure" {
		if req.IntervalSeconds <= 0 {
			return nil, fmt.Errorf("%w: positive interval_seconds is required", ErrInvalidRequest)
		}
		if req.JitterPercent < 0 || req.JitterPercent > 100 {
			return nil, fmt.Errorf("%w: jitter_percent must be between 0 and 100", ErrInvalidRequest)
		}
	}
	var artifact *db.PostexArtifact
	if req.Action == "upload" {
		if req.ArtifactID <= 0 {
			return nil, ErrArtifactRequired
		}
		artifact, err = s.DB.GetPostexArtifact(ctx, req.ArtifactID)
		if err != nil {
			return nil, err
		}
		if artifact.DeletedAt != nil || artifact.CompanyID != session.CompanyID || artifact.SessionID != session.ID {
			return nil, fmt.Errorf("%w: artifact does not belong to this session", ErrInvalidRequest)
		}
	}

	var risk RiskAssessment
	switch req.Action {
	case "exec":
		risk = Classify(req.Command)
	case "file_list", "download", "upload":
		risk = FileRisk(req.Action)
	case "task":
		risk = C2TaskRisk(specType)
	}
	status := "queued"
	if risk.RequiresApproval() {
		status = "awaiting_approval"
	}
	authHost, err := s.DB.AssetTargetHost(derefID(session.AssetID))
	if err != nil {
		return nil, err
	}
	if authHost == "" {
		authHost = session.TargetHost
	}
	auth, err := s.DB.ResolveActiveAuthorization(ctx, session.CompanyID, authHost)
	if err != nil {
		return nil, err
	}
	taskName, err := s.taskName(ctx, req.TaskID)
	if err != nil {
		return nil, err
	}
	canonical := canonicalC2Request{
		Action:           req.Action,
		ProviderTaskType: specType,
		TaskID:           req.TaskID,
		Command:          req.Command,
		Path:             req.Path,
		Pid:              req.Pid,
		IntervalSeconds:  req.IntervalSeconds,
		JitterPercent:    req.JitterPercent,
	}
	if artifact != nil {
		canonical.ArtifactID = artifact.ID
		canonical.ArtifactSHA256 = artifact.SHA256
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "human"
	}
	request := map[string]any{
		"reason":             strings.TrimSpace(req.Reason),
		"path":               req.Path,
		"pid":                req.Pid,
		"provider_task_type": specType,
		"interval_seconds":   req.IntervalSeconds,
		"jitter_percent":     req.JitterPercent,
	}
	if artifact != nil {
		request["artifact_id"] = artifact.ID
		request["artifact_sha256"] = artifact.SHA256
		request["artifact_bytes"] = artifact.SizeBytes
	}
	action, err := s.DB.InsertPostexAction(ctx, db.PostexActionInput{
		SessionID:           session.ID,
		CompanyID:           session.CompanyID,
		AssetID:             derefID(session.AssetID),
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
		TargetHostSource:    session.TargetHostSource,
		TaskID:              req.TaskID,
		TaskName:            taskName,
		TargetHost:          session.TargetHost,
		TargetPort:          0,
		NetworkPath:         "provider",
		Action:              req.Action,
		ProviderTaskType:    specType,
		RiskTier:            risk.Tier,
		RiskReason:          risk.Reason,
		ClassifierVersion:   ClassifierVersion,
		Source:              source,
		ActorID:             req.ActorID,
		ActorUserID:         req.ActorUserID,
		AgentKey:            req.AgentKey,
		Status:              status,
		Command:             req.Command,
		Request:             request,
		IdempotencyKey:      req.IdempotencyKey,
		RequestSHA256:       hex.EncodeToString(sum[:]),
		PolicyEpoch:         cfg.PolicyEpoch,
	})
	if err != nil {
		return nil, err
	}
	if artifact != nil {
		_ = s.DB.AttachPostexArtifactToAction(ctx, artifact.ID, action.ID)
	}
	if status == "awaiting_approval" {
		tool := "access_" + req.Action
		if req.Action == "task" {
			tool = "access_" + specType
		}
		if err := s.applyApproval(ctx, action, risk, tool, c2Summary(req.Action, session.TargetHost, specType, req.Path)); err != nil {
			return nil, err
		}
		return s.DB.GetPostexAction(ctx, action.ID)
	}
	return action, nil
}

func c2Summary(action, host, taskType, path string) string {
	if action == "task" {
		return fmt.Sprintf("%s on %s", taskType, host)
	}
	if path != "" {
		return fmt.Sprintf("%s on %s (%s)", action, host, path)
	}
	return fmt.Sprintf("%s on %s", action, host)
}

func (s *Service) c2SpecForAction(ctx context.Context, action *db.PostexAction) (TaskSpec, error) {
	switch action.Action {
	case "exec":
		return TaskSpec{Kind: "exec", ShellCommand: action.Command}, nil
	case "file_list":
		return TaskSpec{Kind: "ls", Path: requestString(action.Request, "path")}, nil
	case "download":
		return TaskSpec{Kind: "download", Path: requestString(action.Request, "path")}, nil
	case "upload":
		artifactID, _ := numericJSON(action.Request["artifact_id"])
		if artifactID <= 0 || s.Artifacts == nil {
			return TaskSpec{}, ErrArtifactRequired
		}
		artifact, err := s.DB.GetPostexArtifact(ctx, artifactID)
		if err != nil {
			return TaskSpec{}, err
		}
		data, err := s.Artifacts.ReadAll(ctx, artifact)
		if err != nil {
			return TaskSpec{}, err
		}
		return TaskSpec{Kind: "upload", Path: requestString(action.Request, "path"), Data: data}, nil
	case "task":
		pid, _ := numericJSON(action.Request["pid"])
		interval, _ := numericJSON(action.Request["interval_seconds"])
		jitter, _ := numericJSON(action.Request["jitter_percent"])
		return TaskSpec{
			Kind:            action.ProviderTaskType,
			Path:            requestString(action.Request, "path"),
			Pid:             int(pid),
			IntervalSeconds: int(interval),
			JitterPercent:   int(jitter),
		}, nil
	default:
		return TaskSpec{}, fmt.Errorf("%w: unsupported C2 action %s", ErrInvalidRequest, action.Action)
	}
}

func (s *Service) executeC2Action(ctx context.Context, action *db.PostexAction, session *db.PostexSession) error {
	cfg, err := s.config(ctx)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, err.Error())
		return err
	}
	if !cfg.C2Enabled {
		_ = s.DB.DenyPostexAction(ctx, action.ID, ErrC2Disabled.Error())
		return ErrC2Disabled
	}
	if action.PolicyEpoch != cfg.PolicyEpoch {
		_ = s.DB.DenyPostexAction(ctx, action.ID, "policy epoch changed")
		return errors.New("policy epoch changed")
	}
	provider, authHost, err := s.loadC2Session(ctx, session)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, err.Error())
		return err
	}
	if action.AttributionRevisionSnapshot != session.AttributionRevision {
		_ = s.DB.DenyPostexAction(ctx, action.ID, "attribution revision changed")
		return errors.New("attribution revision changed")
	}
	if action.TargetHost != session.TargetHost {
		_ = s.DB.DenyPostexAction(ctx, action.ID, "target changed")
		return errors.New("target changed")
	}
	if err := s.checkC2TaskAndIdentity(ctx, derefID(action.TaskID), session); err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, err.Error())
		return err
	}
	if _, err := s.DB.ActionAuthorization(ctx, action.AuthorizationID, action.CompanyID, authHost); err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, "authorization is no longer active")
		return err
	}
	spec, err := s.c2SpecForAction(ctx, action)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, err.Error())
		return err
	}
	target, _, err := s.c2Target(ctx, provider.ID)
	if err != nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, "provider credential is unavailable")
		return err
	}
	unlock := s.Locks.Lock(-session.ID)
	defer unlock()
	startStatus, err := s.DB.StartPostexAction(ctx, action.ID)
	if err != nil {
		return err
	}
	if startStatus == "cancelled" {
		return nil
	}
	if s.C2 == nil {
		_ = s.DB.DenyPostexAction(ctx, action.ID, ErrC2NotConfigured.Error())
		return ErrC2NotConfigured
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.registerRunning(action.ID, session.ID, cancel)
	defer s.unregisterRunning(action.ID)
	started := time.Now()
	out, err := s.C2.Run(runCtx, target, session.SessionKind, session.ExternalID, session.OS, spec)
	if err != nil {
		status := "failed"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			status = "unknown"
		}
		_ = s.DB.FinishPostexAction(context.WithoutCancel(ctx), action.ID, status, nil, "", "", 0, false, redact(err.Error()), time.Since(started).Milliseconds())
		return err
	}
	if !out.Done {
		interval := session.SleepSeconds
		if interval <= 0 {
			interval = 5
		}
		next := time.Now().Add(time.Duration(interval) * time.Second)
		return s.DB.MarkPostexActionRunning(context.WithoutCancel(ctx), action.ID, out.ExternalTaskID, next)
	}
	return s.finishC2Outcome(context.WithoutCancel(ctx), action, session, out, started)
}

func (s *Service) finishC2Outcome(ctx context.Context, action *db.PostexAction, session *db.PostexSession, out C2RunOutcome, started time.Time) error {
	status := "success"
	errText := strings.TrimSpace(out.Error)
	exitCode := out.ExitCode
	if out.Cancelled {
		status = "cancelled"
	} else if errText != "" {
		status = "failed"
	} else if exitCode != nil && *exitCode != 0 {
		status = "failed"
	}
	output := append([]byte(nil), out.Stdout...)
	if len(out.Stderr) > 0 {
		if len(output) > 0 && output[len(output)-1] != '\n' {
			output = append(output, '\n')
		}
		output = append(output, out.Stderr...)
	}
	var size int64
	var sha string
	if len(out.ArtifactData) > 0 && s.Artifacts != nil {
		name := strings.TrimSpace(out.FileName)
		if name == "" {
			name = "c2-download.bin"
		}
		kind := "download"
		if action.Action == "file_list" {
			kind = "output"
		}
		artifact, putErr := s.Artifacts.PutEvidence(ctx, action.CompanyID, action.SessionID, kind, name, out.ContentType, bytes.NewReader(out.ArtifactData))
		if putErr != nil {
			status = "failed"
			errText = putErr.Error()
		} else {
			size = artifact.SizeBytes
			sha = artifact.SHA256
			_ = s.DB.AttachPostexArtifactToAction(ctx, artifact.ID, action.ID)
		}
	} else if len(output) > 0 {
		sum := sha256.Sum256(output)
		sha = hex.EncodeToString(sum[:])
		size = int64(len(output))
	}
	preview := string(output)
	truncated := false
	if len(preview) > maxPreviewBytes {
		preview = preview[:maxPreviewBytes]
		truncated = true
	}
	if err := s.DB.FinishPostexAction(ctx, action.ID, status, exitCode, preview, sha, size, truncated, errText, time.Since(started).Milliseconds()); err != nil {
		return err
	}
	if status == "success" && action.ProviderTaskType == "kill_implant" && session != nil {
		_ = s.DB.MarkC2SessionKilled(ctx, session.ID)
	}
	return nil
}

func (s *Service) pollC2Action(ctx context.Context, action *db.PostexAction) error {
	if s.C2 == nil {
		return ErrC2NotConfigured
	}
	session, err := s.DB.GetPostexSession(ctx, action.SessionID)
	if err != nil {
		return err
	}
	provider, _, err := s.loadC2Session(ctx, session)
	if err != nil {
		return err
	}
	target, _, err := s.c2Target(ctx, provider.ID)
	if err != nil {
		return err
	}
	started := time.Now()
	if action.StartedAt != nil {
		started = *action.StartedAt
	}
	out, err := s.C2.Poll(ctx, target, session.SessionKind, session.ExternalID, action.ExternalTaskID, c2ActionKind(action))
	if err != nil {
		_ = s.DB.SetPostexActionNextPoll(context.WithoutCancel(ctx), action.ID, time.Now().Add(15*time.Second))
		return err
	}
	if !out.Done {
		interval := session.SleepSeconds
		if interval <= 0 {
			interval = 5
		}
		return s.DB.SetPostexActionNextPoll(context.WithoutCancel(ctx), action.ID, time.Now().Add(time.Duration(interval)*time.Second))
	}
	if action.AttributionRevisionSnapshot != session.AttributionRevision || action.TargetHost != session.TargetHost {
		return s.DB.FinishPostexAction(context.WithoutCancel(ctx), action.ID, "unknown", out.ExitCode, "", "", 0, false, "attribution or target changed while polling", time.Since(started).Milliseconds())
	}
	return s.finishC2Outcome(context.WithoutCancel(ctx), action, session, out, started)
}

func c2ActionKind(action *db.PostexAction) string {
	if action == nil {
		return ""
	}
	if action.Action == "task" {
		return action.ProviderTaskType
	}
	switch action.Action {
	case "exec":
		return "exec"
	case "file_list":
		return "ls"
	default:
		return action.Action
	}
}

// PollC2Action runs one due poll for an action already leased by the
// dispatcher.
func (s *Service) PollC2Action(ctx context.Context, actionID int64) error {
	action, err := s.DB.GetPostexAction(ctx, actionID)
	if err != nil {
		return err
	}
	if action.Status != "running" && action.Status != "cancelling" {
		return nil
	}
	err = s.pollC2Action(ctx, action)
	if err != nil {
		_ = s.DB.SetPostexActionNextPoll(context.WithoutCancel(ctx), action.ID, time.Now().Add(15*time.Second))
	}
	return err
}

// CancelC2Task asks the provider queue to cancel a beacon task. The action
// stays cancelling until the provider confirms or a real result arrives.
func (s *Service) CancelC2Task(ctx context.Context, action *db.PostexAction) error {
	if action == nil || action.ExternalTaskID == "" || s.C2 == nil {
		return nil
	}
	session, err := s.DB.GetPostexSession(ctx, action.SessionID)
	if err != nil {
		return err
	}
	if session.Kind != "c2" || session.C2ProviderID == nil {
		return db.ErrPostexNotC2
	}
	if session.SessionKind != "beacon" {
		return ErrCancelUnsupported
	}
	target, _, err := s.c2Target(ctx, *session.C2ProviderID)
	if err != nil {
		return err
	}
	return s.C2.Cancel(ctx, target, session.SessionKind, session.ExternalID, action.ExternalTaskID)
}
