package postex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

// The panel-to-adapter protocol is newline-delimited JSON over a Unix socket.
// Credentials ride in the request and are never persisted by the adapter.
type adapterRequest struct {
	ID          string          `json:"id"`
	Op          string          `json:"op"`
	Target      C2Target        `json:"target"`
	SessionKind string          `json:"session_kind,omitempty"`
	ExternalID  string          `json:"external_id,omitempty"`
	TargetOS    string          `json:"target_os,omitempty"`
	Spec        TaskSpec        `json:"spec,omitempty"`
	Listener    *C2ListenerSpec `json:"listener,omitempty"`
	Payload     *C2PayloadSpec  `json:"payload,omitempty"`
	TaskID      string          `json:"task_id,omitempty"`
	Kind        string          `json:"kind,omitempty"`
}

type adapterResponse struct {
	ID        string                  `json:"id"`
	OK        bool                    `json:"ok"`
	Error     string                  `json:"error,omitempty"`
	Health    C2Health                `json:"health,omitempty"`
	Sessions  []db.C2SessionSnapshot  `json:"sessions,omitempty"`
	Listeners []db.C2ListenerSnapshot `json:"listeners,omitempty"`
	Listener  *db.C2ListenerSnapshot  `json:"listener,omitempty"`
	Generated *C2GeneratedPayload     `json:"generated,omitempty"`
	Outcome   C2RunOutcome            `json:"outcome,omitempty"`
}

// SocketC2Adapter is the panel-side client. A missing socket is a
// configuration error, never a silent no-op.
type SocketC2Adapter struct {
	SocketPath string
	Timeout    time.Duration
	seq        atomic.Uint64
}

// Configured reports whether an adapter socket was provided. A configured
// socket may still be unreachable; an empty path is a deployment error.
func (a *SocketC2Adapter) Configured() bool {
	return a != nil && strings.TrimSpace(a.SocketPath) != ""
}

func NewSocketC2Adapter(path string) *SocketC2Adapter {
	return &SocketC2Adapter{SocketPath: strings.TrimSpace(path), Timeout: 45 * time.Second}
}

func (a *SocketC2Adapter) call(ctx context.Context, req adapterRequest) (*adapterResponse, error) {
	if !a.Configured() {
		return nil, ErrC2NotConfigured
	}
	if req.ID == "" {
		req.ID = fmt.Sprintf("%d", a.seq.Add(1))
	}
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	if req.Op == "payload_generate" {
		timeout = 10 * time.Minute
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", a.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("sliver adapter socket: %w", err)
	}
	defer conn.Close()
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, fmt.Errorf("sliver adapter write: %w", err)
	}
	var resp adapterResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return nil, fmt.Errorf("sliver adapter read: %w", err)
	}
	if resp.ID != "" && resp.ID != req.ID {
		return nil, errors.New("sliver adapter response id mismatch")
	}
	if !resp.OK {
		if resp.Error == "" {
			resp.Error = "adapter failed"
		}
		return nil, errors.New(resp.Error)
	}
	return &resp, nil
}

func (a *SocketC2Adapter) Test(ctx context.Context, target C2Target) (C2Health, error) {
	resp, err := a.call(ctx, adapterRequest{Op: "test", Target: target})
	if err != nil {
		return C2Health{}, err
	}
	return resp.Health, nil
}

func (a *SocketC2Adapter) Sync(ctx context.Context, target C2Target) ([]db.C2SessionSnapshot, error) {
	resp, err := a.call(ctx, adapterRequest{Op: "sync", Target: target})
	if err != nil {
		return nil, err
	}
	return resp.Sessions, nil
}

func (a *SocketC2Adapter) SyncListeners(ctx context.Context, target C2Target) ([]db.C2ListenerSnapshot, error) {
	resp, err := a.call(ctx, adapterRequest{Op: "listeners", Target: target})
	if err != nil {
		return nil, err
	}
	return resp.Listeners, nil
}

func (a *SocketC2Adapter) StartListener(ctx context.Context, target C2Target, spec C2ListenerSpec) (db.C2ListenerSnapshot, error) {
	resp, err := a.call(ctx, adapterRequest{Op: "listener_start", Target: target, Listener: &spec})
	if err != nil {
		return db.C2ListenerSnapshot{}, err
	}
	if resp.Listener == nil {
		return db.C2ListenerSnapshot{}, errors.New("sliver adapter returned no listener snapshot")
	}
	return *resp.Listener, nil
}

func (a *SocketC2Adapter) StopListener(ctx context.Context, target C2Target, externalJobID string) error {
	_, err := a.call(ctx, adapterRequest{Op: "listener_stop", Target: target, ExternalID: externalJobID})
	return err
}

func (a *SocketC2Adapter) GeneratePayload(ctx context.Context, target C2Target, spec C2PayloadSpec) (C2GeneratedPayload, error) {
	resp, err := a.call(ctx, adapterRequest{Op: "payload_generate", Target: target, Payload: &spec})
	if err != nil {
		return C2GeneratedPayload{}, err
	}
	if resp.Generated == nil {
		return C2GeneratedPayload{}, errors.New("sliver adapter returned no generated payload")
	}
	return *resp.Generated, nil
}

func (a *SocketC2Adapter) DeletePayloadBuild(ctx context.Context, target C2Target, name string) error {
	_, err := a.call(ctx, adapterRequest{
		Op:      "payload_delete",
		Target:  target,
		Payload: &C2PayloadSpec{Name: name},
	})
	return err
}

func (a *SocketC2Adapter) Run(ctx context.Context, target C2Target, sessionKind, externalID, targetOS string, spec TaskSpec) (C2RunOutcome, error) {
	resp, err := a.call(ctx, adapterRequest{
		Op:          "run",
		Target:      target,
		SessionKind: sessionKind,
		ExternalID:  externalID,
		TargetOS:    targetOS,
		Spec:        spec,
	})
	if err != nil {
		return C2RunOutcome{}, err
	}
	return resp.Outcome, nil
}

func (a *SocketC2Adapter) Poll(ctx context.Context, target C2Target, sessionKind, externalID, taskID, kind string) (C2RunOutcome, error) {
	resp, err := a.call(ctx, adapterRequest{
		Op:          "poll",
		Target:      target,
		SessionKind: sessionKind,
		ExternalID:  externalID,
		TaskID:      taskID,
		Kind:        kind,
	})
	if err != nil {
		return C2RunOutcome{}, err
	}
	return resp.Outcome, nil
}

func (a *SocketC2Adapter) Cancel(ctx context.Context, target C2Target, sessionKind, externalID, taskID string) error {
	_, err := a.call(ctx, adapterRequest{
		Op:          "cancel",
		Target:      target,
		SessionKind: sessionKind,
		ExternalID:  externalID,
		TaskID:      taskID,
	})
	return err
}
