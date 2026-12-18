package agent

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/LCUstiEcho/suncrow/intercept"
	"github.com/LCUstiEcho/suncrow/sandbox"
)

// RecordingProxyTaskURL signs a recording-proxy URL for one task. The server
// wires it from the live Traffic instance so each recording proxy verifies
// attribution with its own key.
type RecordingProxyTaskURL func(rawURL, taskID string, paced bool) string

type recordingProxyRegistration struct {
	fn    RecordingProxyTaskURL
	owner *byte
}

var recordingProxyTaskURL atomic.Pointer[recordingProxyRegistration]

// RegisterRecordingProxyTaskURL installs the per-process task URL signer and
// returns a cleanup that clears it only while this registration is still the
// active one. That keeps a closing Manager from clearing a newer registration.
func RegisterRecordingProxyTaskURL(fn RecordingProxyTaskURL) (unregister func()) {
	if fn == nil {
		return func() {}
	}
	reg := &recordingProxyRegistration{fn: fn, owner: new(byte)}
	recordingProxyTaskURL.Store(reg)
	return func() {
		for {
			cur := recordingProxyTaskURL.Load()
			if cur == nil || cur.owner != reg.owner {
				return
			}
			if recordingProxyTaskURL.CompareAndSwap(cur, nil) {
				return
			}
		}
	}
}

// RecordingProxyTaskURLFor marks rawURL with the current task's signed
// attribution when a signer is installed. Without one, or for invalid input,
// rawURL is returned unchanged.
func RecordingProxyTaskURLFor(rawURL, taskID string, paced bool) string {
	reg := recordingProxyTaskURL.Load()
	if reg == nil || reg.fn == nil || rawURL == "" || taskID == "" {
		return rawURL
	}
	return reg.fn(rawURL, taskID, paced)
}

// RecordingProxyTaskID resolves the positive numeric task id of the current
// tool call, checking the run attribution first and falling back to the target
// gate, sandbox metadata, and optional egress policy.
func RecordingProxyTaskID(ctx context.Context, policy *sandbox.EgressPolicy) string {
	if ctx != nil {
		if ri := RunInfoFrom(ctx); ri.TaskID > 0 {
			return strconv.FormatInt(ri.TaskID, 10)
		}
		if scope, ok := intercept.TargetScopeFromContext(ctx); ok {
			if id := positiveTaskID(scope.TaskID); id != "" {
				return id
			}
		}
		if info, ok := SandboxRunInfoFromContext(ctx); ok {
			if id := positiveTaskID(info.TaskID); id != "" {
				return id
			}
		}
	}
	if policy != nil {
		return positiveTaskID(policy.TaskID)
	}
	return ""
}

func positiveTaskID(raw string) string {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}
