package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/postex"
)

type c2ProviderBody struct {
	Name           string          `json:"name"`
	CompanyID      int64           `json:"company_id"`
	Endpoint       string          `json:"endpoint"`
	TLSMode        string          `json:"tls_mode"`
	TLSFingerprint string          `json:"tls_fingerprint"`
	Credential     json.RawMessage `json:"credential"`
}

type c2ProviderPatch struct {
	Name           *string         `json:"name"`
	Endpoint       *string         `json:"endpoint"`
	TLSMode        *string         `json:"tls_mode"`
	TLSFingerprint *string         `json:"tls_fingerprint"`
	Credential     json.RawMessage `json:"credential"`
}

type c2PayloadBody struct {
	ListenerID            int64  `json:"listener_id"`
	Name                  string `json:"name"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	Format                string `json:"format"`
	IsBeacon              *bool  `json:"is_beacon"`
	BeaconIntervalSeconds int    `json:"beacon_interval_seconds"`
	BeaconJitterPercent   int    `json:"beacon_jitter_percent"`
	C2URL                 string `json:"c2_url"`
	WGNPort               int    `json:"wg_n_port"`
	WGKeyPort             int    `json:"wg_key_port"`
	WGPeerTunIP           string `json:"wg_peer_tun_ip"`
}

func c2ProviderAuditView(p *db.C2Provider) map[string]any {
	if p == nil {
		return nil
	}
	return map[string]any{
		"id":              p.ID,
		"name":            p.Name,
		"kind":            p.Kind,
		"company_id":      p.CompanyID,
		"endpoint":        p.Endpoint,
		"credential_set":  p.CredentialSet,
		"tls_mode":        p.TLSMode,
		"tls_fingerprint": p.TLSFingerprint,
		"status":          p.Status,
		"version":         p.Version,
	}
}

// GET /api/c2/providers
func (s *Server) listC2Providers(w http.ResponseWriter, r *http.Request) {
	company := accessQueryInt64(r, "company")
	if company == 0 {
		company = accessQueryInt64(r, "company_id")
	}
	items, err := s.accessDB().ListC2Providers(r.Context(), db.C2ProviderFilter{
		CompanyID: company,
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": items, "count": len(items)})
}

// POST /api/c2/providers
func (s *Server) createC2Provider(w http.ResponseWriter, r *http.Request) {
	var in c2ProviderBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	_, actor := s.accessActor(r)
	item, err := s.accessDB().CreateC2Provider(r.Context(), db.C2ProviderInput{
		Name:           in.Name,
		CompanyID:      in.CompanyID,
		Endpoint:       in.Endpoint,
		TLSMode:        in.TLSMode,
		TLSFingerprint: in.TLSFingerprint,
		Credential:     in.Credential,
	}, actor)
	if err != nil {
		if errors.Is(err, db.ErrC2ProviderInvalid) && strings.Contains(err.Error(), "already exists") {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeAccessError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.created",
		Target:    item.Name,
		After:     c2ProviderAuditView(item),
	})
	writeJSON(w, http.StatusCreated, item)
}

// GET /api/c2/providers/{id}
func (s *Server) getC2Provider(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	item, err := s.accessDB().GetC2Provider(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// PATCH /api/c2/providers/{id}
func (s *Server) updateC2Provider(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	var in c2ProviderPatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	current, err := s.accessDB().GetC2Provider(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	item, err := s.accessDB().UpdateC2Provider(r.Context(), id, db.C2ProviderUpdate{
		Name:           in.Name,
		Endpoint:       in.Endpoint,
		TLSMode:        in.TLSMode,
		TLSFingerprint: in.TLSFingerprint,
		Credential:     in.Credential,
	})
	if err != nil {
		if errors.Is(err, db.ErrC2ProviderInvalid) && strings.Contains(err.Error(), "already exists") {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeAccessError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.updated",
		Target:    item.Name,
		Before:    c2ProviderAuditView(current),
		After:     c2ProviderAuditView(item),
	})
	writeJSON(w, http.StatusOK, item)
}

// DELETE /api/c2/providers/{id} disables the control plane; it never sends a
// kill to Sliver.
func (s *Server) disableC2Provider(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	item, err := s.accessDB().DisableC2Provider(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.disabled",
		Target:    item.Name,
		After:     c2ProviderAuditView(item),
	})
	writeJSON(w, http.StatusOK, item)
}

// POST /api/c2/providers/{id}/enable
func (s *Server) enableC2Provider(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	item, err := s.accessDB().EnableC2Provider(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrC2ProviderEnabled) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeAccessError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.enabled",
		Target:    item.Name,
		After:     c2ProviderAuditView(item),
	})
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) c2ProviderForAdapter(w http.ResponseWriter, r *http.Request) (*db.C2Provider, db.AccessPlaneConfig, bool) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return nil, db.AccessPlaneConfig{}, false
	}
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return nil, cfg, false
	}
	provider, err := s.accessDB().GetC2Provider(r.Context(), id)
	if err != nil {
		writeAccessError(w, err)
		return nil, cfg, false
	}
	if provider.Status == "disabled" {
		writeErr(w, http.StatusConflict, "C2 provider is disabled; enable it first")
		return nil, cfg, false
	}
	// Test is a read-only health check: it stays available while C2 is off so
	// an admin can verify a server before enabling the plane. Sync imports
	// sessions and must wait for c2.enabled=true.
	return provider, cfg, true
}

// POST /api/c2/providers/{id}/test
func (s *Server) testC2Provider(w http.ResponseWriter, r *http.Request) {
	provider, _, ok := s.c2ProviderForAdapter(w, r)
	if !ok {
		return
	}
	svc, _, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	health, err := svc.TestC2Provider(r.Context(), provider.ID)
	companyID := provider.CompanyID
	if err != nil {
		s.recordAccessAudit(r, db.AccessAuditEvent{
			CompanyID: &companyID,
			Action:    "c2.provider.test",
			Target:    provider.Name,
			After:     map[string]any{"result": "failed", "error": err.Error()},
		})
		if errors.Is(err, postex.ErrC2NotConfigured) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error": "Sliver adapter is not configured",
				"code":  "sliver_adapter_not_configured",
			})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  "C2 provider test failed",
			"code":   "c2_provider_unreachable",
			"detail": err.Error(),
		})
		return
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.test",
		Target:    provider.Name,
		After:     map[string]any{"result": "healthy", "version": health.Version},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "healthy",
		"version":    health.Version,
		"latency_ms": health.LatencyMS,
	})
}

// POST /api/c2/providers/{id}/sync
func (s *Server) syncC2Provider(w http.ResponseWriter, r *http.Request) {
	provider, cfg, ok := s.c2ProviderForAdapter(w, r)
	if !ok {
		return
	}
	if !cfg.C2Enabled {
		writeErr(w, http.StatusConflict, "C2 is disabled")
		return
	}
	svc, disp, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	summary, err := svc.SyncC2Provider(r.Context(), provider.ID)
	companyID := provider.CompanyID
	if err != nil {
		s.recordAccessAudit(r, db.AccessAuditEvent{
			CompanyID: &companyID,
			Action:    "c2.provider.sync",
			Target:    provider.Name,
			After:     map[string]any{"result": "failed", "error": err.Error()},
		})
		if errors.Is(err, postex.ErrC2NotConfigured) {
			writeJSON(w, http.StatusNotImplemented, map[string]any{
				"error": "Sliver adapter is not configured",
				"code":  "sliver_adapter_not_configured",
			})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  "C2 provider sync failed",
			"code":   "c2_provider_sync_failed",
			"detail": err.Error(),
		})
		return
	}
	if disp != nil {
		disp.Notify()
	}
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.provider.sync",
		Target:    provider.Name,
		After:     map[string]any{"result": "ok", "summary": summary},
	})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "summary": summary})
}

func c2ListenerAuditView(item *db.C2Listener) map[string]any {
	if item == nil {
		return nil
	}
	var port any
	if item.Port != nil {
		port = *item.Port
	}
	return map[string]any{
		"id":              item.ID,
		"provider_id":     item.ProviderID,
		"provider_name":   item.ProviderName,
		"company_id":      item.CompanyID,
		"external_job_id": item.ExternalJobID,
		"name":            item.Name,
		"label":           item.Label,
		"protocol":        item.Protocol,
		"host":            item.Host,
		"port":            port,
		"domains":         item.Domains,
		"status":          item.Status,
		"started_by":      item.StartedBy,
		"stopped_by":      item.StoppedBy,
		"spec":            item.Spec,
	}
}

func c2PayloadAuditView(item *db.C2Payload) map[string]any {
	if item == nil {
		return nil
	}
	out := map[string]any{
		"id":                      item.ID,
		"company_id":              item.CompanyID,
		"provider_id":             item.ProviderID,
		"provider_name":           item.ProviderName,
		"name":                    item.Name,
		"implant_build_id":        item.ImplantBuildID,
		"filename":                item.Filename,
		"format":                  item.Format,
		"os":                      item.OS,
		"arch":                    item.Arch,
		"is_beacon":               item.IsBeacon,
		"beacon_interval_seconds": item.BeaconIntervalSeconds,
		"beacon_jitter_percent":   item.BeaconJitterPercent,
		"c2_url":                  item.C2URL,
		"size_bytes":              item.SizeBytes,
		"sha256":                  item.SHA256,
		"source":                  item.Source,
		"created_by":              item.CreatedBy,
	}
	if item.ListenerID != nil {
		out["listener_id"] = *item.ListenerID
	}
	if item.TaskID != nil {
		out["task_id"] = *item.TaskID
	}
	return out
}

func (s *Server) c2ControlContext(w http.ResponseWriter, r *http.Request, write bool) (db.AccessPlaneConfig, *postex.Service, bool) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return cfg, nil, false
	}
	if !s.accessReadable(w, r, cfg) {
		return cfg, nil, false
	}
	if write && !s.accessWritable(w, cfg) {
		return cfg, nil, false
	}
	svc, _, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return cfg, nil, false
	}
	return cfg, svc, true
}

func writeC2ControlError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, postex.ErrC2NotConfigured):
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "Sliver adapter is not configured",
			"code":  "sliver_adapter_not_configured",
		})
	case errors.Is(err, os.ErrNotExist), errors.Is(err, db.ErrC2ProviderNotFound),
		errors.Is(err, db.ErrC2ListenerNotFound), errors.Is(err, db.ErrC2PayloadNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, postex.ErrAccessDisabled), errors.Is(err, postex.ErrC2Disabled),
		errors.Is(err, postex.ErrC2ProviderNotReady), errors.Is(err, db.ErrC2ProviderDisabled),
		errors.Is(err, db.ErrC2PayloadConflict), errors.Is(err, db.ErrC2ProviderEnabled):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrC2ListenerInvalid), errors.Is(err, db.ErrC2PayloadInvalid),
		errors.Is(err, db.ErrC2ProviderInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, postex.ErrInvalidRequest), errors.Is(err, postex.ErrTaskScope):
		status := http.StatusBadRequest
		if errors.Is(err, postex.ErrTaskScope) {
			status = http.StatusForbidden
		}
		writeErr(w, status, err.Error())
	default:
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  "C2 provider operation failed",
			"code":   "c2_provider_operation_failed",
			"detail": err.Error(),
		})
	}
}

// GET /api/c2/listeners returns the synchronized listener inventory, including
// listeners started and stopped through Suncrow.
func (s *Server) listC2Listeners(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return
	}
	if !s.accessReadable(w, r, cfg) {
		return
	}
	company := accessQueryInt64(r, "company")
	if company == 0 {
		company = accessQueryInt64(r, "company_id")
	}
	items, err := s.accessDB().ListC2Listeners(r.Context(), db.C2ListenerFilter{
		CompanyID:  company,
		ProviderID: accessQueryInt64(r, "provider"),
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		Limit:      accessQueryInt(r, "limit", 100),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"listeners": items, "count": len(items)})
}

// POST /api/c2/providers/{id}/listeners
func (s *Server) createC2Listener(w http.ResponseWriter, r *http.Request) {
	providerID, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	_, svc, ok := s.c2ControlContext(w, r, true)
	if !ok {
		return
	}
	var in postex.C2ListenerSpec
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	userID, actor := s.accessActor(r)
	var uid *int64
	if userID > 0 {
		uid = &userID
	}
	item, err := svc.CreateC2Listener(r.Context(), postex.C2ListenerRequest{
		ProviderID:  providerID,
		Spec:        in,
		ActorID:     actor,
		ActorUserID: uid,
		Source:      "human",
	})
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.listener.started",
		Target:    item.Name,
		After:     c2ListenerAuditView(item),
	})
	writeJSON(w, http.StatusCreated, item)
}

// POST /api/c2/listeners/{id}/stop
func (s *Server) stopC2Listener(w http.ResponseWriter, r *http.Request) {
	listenerID, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 listener id")
		return
	}
	_, svc, ok := s.c2ControlContext(w, r, true)
	if !ok {
		return
	}
	current, err := s.accessDB().GetC2Listener(r.Context(), listenerID)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	if current.Status == "stopped" {
		writeErr(w, http.StatusConflict, "listener is already stopped")
		return
	}
	_, actor := s.accessActor(r)
	item, err := svc.StopC2Listener(r.Context(), listenerID, actor)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.listener.stopped",
		Target:    item.Name,
		Before:    c2ListenerAuditView(current),
		After:     c2ListenerAuditView(item),
	})
	writeJSON(w, http.StatusOK, item)
}

// GET /api/c2/payloads
func (s *Server) listC2Payloads(w http.ResponseWriter, r *http.Request) {
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	company := accessQueryInt64(r, "company")
	if company == 0 {
		company = accessQueryInt64(r, "company_id")
	}
	items, err := s.accessDB().ListC2Payloads(r.Context(), db.C2PayloadFilter{
		CompanyID:  company,
		ProviderID: accessQueryInt64(r, "provider"),
		ListenerID: accessQueryInt64(r, "listener"),
		Limit:      accessQueryInt(r, "limit", 100),
	})
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"payloads": items, "count": len(items)})
}

// POST /api/c2/providers/{id}/payloads
func (s *Server) generateC2Payload(w http.ResponseWriter, r *http.Request) {
	providerID, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 provider id")
		return
	}
	_, svc, ok := s.c2ControlContext(w, r, true)
	if !ok {
		return
	}
	var in c2PayloadBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	beacon := true
	if in.IsBeacon != nil {
		beacon = *in.IsBeacon
	}
	userID, actor := s.accessActor(r)
	var uid *int64
	if userID > 0 {
		uid = &userID
	}
	item, err := svc.GenerateC2Payload(r.Context(), postex.C2PayloadRequest{
		ProviderID: providerID,
		ListenerID: in.ListenerID,
		Spec: postex.C2PayloadSpec{
			Name:                  in.Name,
			OS:                    in.OS,
			Arch:                  in.Arch,
			Format:                in.Format,
			IsBeacon:              beacon,
			BeaconIntervalSeconds: in.BeaconIntervalSeconds,
			BeaconJitterPercent:   in.BeaconJitterPercent,
			C2URL:                 in.C2URL,
			WGNPort:               in.WGNPort,
			WGKeyPort:             in.WGKeyPort,
			WGPeerTunIP:           in.WGPeerTunIP,
		},
		ActorID:     actor,
		ActorUserID: uid,
		Source:      "human",
	})
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.payload.generated",
		Target:    item.Name,
		After:     c2PayloadAuditView(item),
	})
	writeJSON(w, http.StatusCreated, item)
}

// GET /api/c2/payloads/{id}
func (s *Server) getC2Payload(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 payload id")
		return
	}
	cfg, ok := s.loadAccessConfig(w)
	if !ok || !s.accessReadable(w, r, cfg) {
		return
	}
	item, err := s.accessDB().GetC2Payload(r.Context(), id)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// DELETE /api/c2/payloads/{id}
func (s *Server) deleteC2Payload(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 payload id")
		return
	}
	_, svc, ok := s.c2ControlContext(w, r, true)
	if !ok {
		return
	}
	current, err := s.accessDB().GetC2Payload(r.Context(), id)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	_, actor := s.accessActor(r)
	item, err := svc.DeleteC2Payload(r.Context(), id, actor)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.payload.deleted",
		Target:    item.Name,
		Before:    c2PayloadAuditView(current),
		After:     c2PayloadAuditView(item),
	})
	writeJSON(w, http.StatusOK, item)
}

func safeC2DownloadName(raw string, fallback string) string {
	name := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
	if name == "" {
		return fallback
	}
	return name
}

// GET /api/c2/payloads/{id}/download
func (s *Server) downloadC2Payload(w http.ResponseWriter, r *http.Request) {
	id, ok := accessPathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid C2 payload id")
		return
	}
	cfg, ok := s.loadAccessConfig(w)
	if !ok {
		return
	}
	if !s.accessReadable(w, r, cfg) {
		return
	}
	if !cfg.Enabled {
		writeErr(w, http.StatusConflict, "access plane is disabled")
		return
	}
	if !cfg.C2Enabled {
		writeErr(w, http.StatusConflict, "C2 is disabled")
		return
	}
	svc, _, err := s.accessPlane()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	item, reader, err := svc.OpenC2Payload(r.Context(), id)
	if err != nil {
		writeC2ControlError(w, err)
		return
	}
	defer reader.Close()
	filename := safeC2DownloadName(item.Filename, fmt.Sprintf("payload-%d.bin", item.ID))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(item.SizeBytes, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, reader)
	companyID := item.CompanyID
	s.recordAccessAudit(r, db.AccessAuditEvent{
		CompanyID: &companyID,
		Action:    "c2.payload.downloaded",
		Target:    item.Name,
		After:     map[string]any{"id": item.ID, "filename": item.Filename, "sha256": item.SHA256, "size_bytes": item.SizeBytes},
	})
}
