package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
)

func (s *Server) runAccessApprovalReconciler(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if s.accessDB() != nil {
			if _, err := s.accessDB().ReconcilePostexApprovals(ctx); err != nil && ctx.Err() == nil {
				// The next tick retries; an approval failure must not take down
				// the other singletons in this process.
				logAccessReconcileError(err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func logAccessReconcileError(err error) {
	// Kept in a helper so tests can replace it without pulling in slog config.
	accessReconcileLog(err)
}

var accessReconcileLog = func(err error) {
	// local import avoids adding log/slog to every access file
	slog.Warn("[access] approval reconciler failed", "err", err)
}

// accessPlane builds the P1 execution service once per server process and
// starts its dispatcher. The dispatcher exits with the server context.
func (s *Server) accessPlane() (*postex.Service, *postex.Dispatcher, error) {
	s.accessOnce.Do(func() {
		if s == nil || s.m == nil || s.m.pg == nil {
			s.accessErr = errors.New("access plane is not configured")
			return
		}
		if s.m.interceptor == nil {
			s.accessErr = errors.New("target gate is not configured")
			return
		}
		s.accessSvc = postex.NewService(s.m.pg, s.m.interceptor)
		s.accessSvc.Artifacts = postex.NewArtifactStore(s.m.pg, filepath.Join(s.dataDir, "postex-artifacts"))
		s.accessSvc.Payloads = postex.NewC2PayloadStore(s.m.pg, filepath.Join(s.dataDir, "c2-payloads"))
		s.accessSvc.C2 = postex.NewSocketC2Adapter(os.Getenv("SUNCROW_C2_ADAPTER_SOCKET"))
		s.accessDisp = postex.NewDispatcher(s.accessSvc)
		ctx := s.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		s.accessDisp.Start(ctx)
	})
	return s.accessSvc, s.accessDisp, s.accessErr
}

func writeAccessServiceError(w http.ResponseWriter, err error) {
	if handledAccessGateError(w, err) {
		return
	}
	switch {
	case errors.Is(err, db.ErrWebShellConnectionNotFound),
		errors.Is(err, db.ErrPostexSessionNotFound),
		errors.Is(err, db.ErrPostexActionNotFound),
		errors.Is(err, db.ErrPostexArtifactNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, postex.ErrAccessDisabled), errors.Is(err, postex.ErrC2Disabled),
		errors.Is(err, postex.ErrC2ProviderNotReady), errors.Is(err, db.ErrC2PayloadConflict),
		errors.Is(err, db.ErrC2ProviderDisabled):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, postex.ErrIdempotencyRequired):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, postex.ErrTaskRequired), errors.Is(err, postex.ErrInvalidRequest):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrPostexActionConflict), errors.Is(err, postex.ErrTaskEgressUnavailable):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, postex.ErrTaskScope), errors.Is(err, postex.ErrSessionNotExecutable):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, postex.ErrTargetMismatch), errors.Is(err, db.ErrAccessTargetMismatch),
		errors.Is(err, db.ErrAccessAuthorization), errors.Is(err, db.ErrPostexNotWebShell),
		errors.Is(err, db.ErrPostexArtifactInvalid), errors.Is(err, postex.ErrArtifactRequired):
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, postex.ErrC2NotConfigured):
		writeErr(w, http.StatusNotImplemented, err.Error())
	default:
		writeAccessError(w, err)
	}
}

func handledAccessGateError(w http.ResponseWriter, err error) bool {
	var pending *postex.TargetApprovalPendingError
	if errors.As(err, &pending) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"status":               "target_approval_pending",
			"target_approval_id":   pending.PendingID,
			"retry_after_approval": true,
		})
		return true
	}
	var risk *postex.RiskApprovalError
	if errors.As(err, &risk) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":       "risk tier requires approval",
			"code":        "risk_requires_approval",
			"risk_tier":   risk.Assessment.Tier,
			"risk_reason": risk.Assessment.Reason,
		})
		return true
	}
	var blocked *postex.TargetBlockedError
	if errors.As(err, &blocked) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":  "target gate blocked the action",
			"code":   blocked.Code,
			"reason": blocked.Reason,
		})
		return true
	}
	return false
}
