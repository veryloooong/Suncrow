package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/link"
)

func (s *Server) proxyNodeStore() *db.ProxyNodeStore {
	if s.m.pg == nil {
		return nil
	}
	return s.m.pg.ProxyNodes()
}

func (s *Server) proxyEnabled() bool {
	return s.m.pg != nil
}

func writeProxyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrProxyNodeNotFound):
		writeErr(w, http.StatusNotFound, "proxy node not found")
	case errors.Is(err, db.ErrProxyNodeConflict):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrProxyNodeInUse):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrProxyEnrollmentExpired), errors.Is(err, db.ErrProxyEnrollmentUsed):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrProxyNodeNotEnrolled):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrProxyNodeUnauthorized):
		writeErr(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, db.ErrProxyEnrollmentInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrProxyNodeInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, db.ErrProxyAuthorizationMissing), errors.Is(err, db.ErrProxyScopeEmpty):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, link.ErrProxyLinkOffline):
		writeErr(w, http.StatusConflict, "proxy node link is offline")
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func decodeProxyBody(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

type proxyEnrollmentTokenRequest struct {
	ProxyURL string `json:"proxy_url"`
}

func (s *Server) proxyListNodes(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	q := r.URL.Query()
	filter := db.ProxyNodeFilter{
		Query:    q.Get("q"),
		Status:   q.Get("status"),
		Mode:     q.Get("mode"),
		Channel:  q.Get("channel"),
		Abnormal: q.Get("abnormal") == "true",
		Limit:    atoiDefault(q.Get("limit"), 200),
		Offset:   atoiDefault(q.Get("cursor"), 0),
	}
	if v := q.Get("company_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid company_id")
			return
		}
		filter.CompanyID = id
	}
	nodes, err := store.List(r.Context(), filter)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	next := filter.Offset + len(nodes)
	if len(nodes) < filter.Limit {
		next = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nodes, "next_cursor": next})
}

func (s *Server) proxyCreateNode(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var req db.ProxyNodeCreate
	if !decodeProxyBody(w, r, &req) {
		return
	}
	node, err := store.Create(r.Context(), req, s.approver(r))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, node)
}

// proxyEnrollmentToken returns the one-time installer command. The plaintext
// token exists only in this response and in the operator's clipboard.
func (s *Server) proxyEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if strings.TrimSpace(s.agentListenAddr) == "" {
		writeErr(w, http.StatusServiceUnavailable, "agent link is disabled")
		return
	}
	var req proxyEnrollmentTokenRequest
	if r.Body != nil {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "read request body: "+err.Error())
			return
		}
		if strings.TrimSpace(string(raw)) != "" {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
				return
			}
		}
	}
	normalizedProxy, err := link.NormalizeProxy(req.ProxyURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid proxy_url: "+err.Error())
		return
	}
	ca, err := s.ensureAgentCA()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "agent-link CA unavailable")
		return
	}
	token, err := link.NewEnrollmentToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "generate enrollment token failed")
		return
	}
	expiresAt := time.Now().Add(15 * time.Minute)
	enrollment, err := store.CreateEnrollmentToken(r.Context(), r.PathValue("id"), link.TokenHash(token), expiresAt, s.approver(r))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	if normalizedProxy != "" {
		s.agentEnrollProxies.put(link.TokenHash(token), normalizedProxy, enrollment.ExpiresAt)
	}
	in := s.proxyEnrollmentCommandInput(r, enrollment, token, ca)
	commands := buildProxyEnrollmentCommands(in)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":                           token,
		"expires_at":                      enrollment.ExpiresAt,
		"ca_fingerprint":                  ca.Fingerprint(),
		"panel_url":                       in.PanelURL,
		"execution_mode":                  enrollment.ExecutionMode,
		"build_channel":                   enrollment.BuildChannel,
		"command_linux":                   commands.OneClickLinux,
		"command_windows":                 commands.OneClickWindows,
		"one_click_linux":                 commands.OneClickLinux,
		"one_click_windows":               commands.OneClickWindows,
		"install_command_linux":           commands.InstallLinux,
		"install_command_windows":         commands.InstallWindows,
		"download_command_linux":          commands.DownloadLinux,
		"setup_command_linux":             commands.SetupLinux,
		"download_command_windows":        commands.DownloadWindows,
		"setup_command_windows":           commands.SetupWindows,
		"binary_path_linux":               commands.BinaryPathLinux,
		"binary_path_windows":             commands.BinaryPathWindows,
		"direct_download_command_linux":   commands.DirectDownloadLinux,
		"direct_run_command_linux":        commands.DirectRunLinux,
		"direct_download_command_windows": commands.DirectDownloadWindows,
		"direct_run_command_windows":      commands.DirectRunWindows,
		"direct_binary_linux":             commands.DirectBinaryLinux,
		"direct_binary_windows":           commands.DirectBinaryWindows,
		"auto_download_linux":             len(in.LinuxChecksums) > 0,
		"auto_download_windows":           in.WindowsChecksum != "",
	})
}

func (s *Server) proxyEnrollmentCommandInput(r *http.Request, enrollment *db.ProxyEnrollment, token string, ca *link.CA) proxyEnrollmentCommandInput {
	baseURL := s.agentBaseURL(r)
	dataDirLinux := "/var/lib/suncrow/agent"
	dataDirWindows := `C:\ProgramData\Suncrow\agent`
	panelBase := panelBaseURL(r)
	linuxSums := map[string]string{}
	if panelBase != "" {
		for _, arch := range []string{"amd64", "arm64"} {
			path, ok := s.findAgentBinary(enrollment.BuildChannel, "linux", arch)
			if !ok {
				continue
			}
			if sum, err := agentBinarySHA256(path); err == nil {
				linuxSums[arch] = sum
			}
		}
	}
	windowsSum := ""
	if panelBase != "" {
		if path, ok := s.findAgentBinary(enrollment.BuildChannel, "windows", "amd64"); ok {
			if sum, err := agentBinarySHA256(path); err == nil {
				windowsSum = sum
			}
		}
	}
	return proxyEnrollmentCommandInput{
		Channel:         enrollment.BuildChannel,
		Mode:            enrollment.ExecutionMode,
		PanelURL:        baseURL,
		DownloadBaseURL: panelBase,
		Token:           token,
		CAFingerprint:   ca.Fingerprint(),
		DataDirLinux:    dataDirLinux,
		DataDirWindows:  dataDirWindows,
		ProxyURL:        s.agentEnrollProxies.get(link.TokenHash(token)),
		WorkerMode:      enrollment.ExecutionMode == "worker",
		LinuxChecksums:  linuxSums,
		WindowsChecksum: windowsSum,
	}
}

func enrollmentBinaryNames(channel string) (linux, windows string) {
	if channel == "legacy" {
		return "./suncrow-runner-legacy", `.\suncrow-runner-legacy.exe`
	}
	return "./suncrow-runner", `.\suncrow-runner.exe`
}

func windowsQuote(value string) string {
	value = strings.ReplaceAll(value, "`", "``")
	value = strings.ReplaceAll(value, `"`, "`\"")
	value = strings.ReplaceAll(value, "$", "`$")
	return `"` + value + `"`
}

func (s *Server) proxyGetNode(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	node, err := store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	audit, err := store.ListAudit(r.Context(), node.ID, 50)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": node, "audit_tail": audit})
}

func (s *Server) proxyPatchNode(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var patch db.ProxyNodePatch
	if !decodeProxyBody(w, r, &patch) {
		return
	}
	node, err := store.Update(r.Context(), r.PathValue("id"), patch, s.approver(r))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) proxyApproveNode(w http.ResponseWriter, r *http.Request) {
	s.proxyLifecycleNoBody(w, r, func(store *db.ProxyNodeStore, id, actor string) (*db.ProxyNode, error) {
		return store.Approve(r.Context(), id, actor)
	})
}

func (s *Server) proxyRejectNode(w http.ResponseWriter, r *http.Request) {
	s.proxyLifecycleWithReason(w, r, func(store *db.ProxyNodeStore, id, reason, actor string) (*db.ProxyNode, error) {
		return store.Reject(r.Context(), id, reason, actor)
	})
}

func (s *Server) proxyDrainNode(w http.ResponseWriter, r *http.Request) {
	s.proxyLifecycleWithReason(w, r, func(store *db.ProxyNodeStore, id, reason, actor string) (*db.ProxyNode, error) {
		return store.Drain(r.Context(), id, reason, actor)
	})
}

func (s *Server) proxyRevokeNode(w http.ResponseWriter, r *http.Request) {
	s.proxyLifecycleWithReason(w, r, func(store *db.ProxyNodeStore, id, reason, actor string) (*db.ProxyNode, error) {
		return store.Revoke(r.Context(), id, reason, actor)
	})
}

func (s *Server) proxyDeleteNode(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if err := store.Delete(r.Context(), r.PathValue("id"), s.approver(r)); err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) proxyLifecycleNoBody(
	w http.ResponseWriter, r *http.Request,
	fn func(*db.ProxyNodeStore, string, string) (*db.ProxyNode, error),
) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	node, err := fn(store, r.PathValue("id"), s.approver(r))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) proxyLifecycleWithReason(
	w http.ResponseWriter, r *http.Request,
	fn func(*db.ProxyNodeStore, string, string, string) (*db.ProxyNode, error),
) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !decodeProxyBody(w, r, &body) {
			return
		}
	}
	node, err := fn(store, r.PathValue("id"), strings.TrimSpace(body.Reason), s.approver(r))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) proxyNodeAudit(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	items, err := store.ListAudit(r.Context(), r.PathValue("id"), atoiDefault(r.URL.Query().Get("limit"), 100))
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": 0})
}

func (s *Server) proxyAccessAudit(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	q := r.URL.Query()
	now := time.Now()
	from, to := now.Add(-24*time.Hour), now
	var err error
	if v := q.Get("from"); v != "" {
		from, err = time.Parse(time.RFC3339, v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid from: use RFC3339")
			return
		}
	}
	if v := q.Get("to"); v != "" {
		to, err = time.Parse(time.RFC3339, v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid to: use RFC3339")
			return
		}
	}
	if to.Before(from) || to.Sub(from) > 31*24*time.Hour {
		writeErr(w, http.StatusBadRequest, "time range must be between 0 and 31 days")
		return
	}
	filter := db.ProxyAccessAuditFilter{
		Kind:     q.Get("kind"),
		Decision: q.Get("decision"),
		Query:    q.Get("q"),
		From:     from,
		To:       to,
		Limit:    atoiDefault(q.Get("limit"), 100),
	}
	if v := q.Get("company_id"); v != "" {
		filter.CompanyID, err = strconv.ParseInt(v, 10, 64)
		if err != nil || filter.CompanyID <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid company_id")
			return
		}
	}
	if v := q.Get("node_id"); v != "" {
		filter.RunnerID = v
	}
	if v := q.Get("task_id"); v != "" {
		filter.TaskID, err = strconv.ParseInt(v, 10, 64)
		if err != nil || filter.TaskID <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid task_id")
			return
		}
	}
	if filter.Kind != "" && filter.Kind != "connect" && filter.Kind != "dns" && filter.Kind != "handshake" {
		writeErr(w, http.StatusBadRequest, "invalid kind")
		return
	}
	if filter.Decision != "" && filter.Decision != "allow" && filter.Decision != "deny" {
		writeErr(w, http.StatusBadRequest, "invalid decision")
		return
	}
	items, err := store.ListAccessAudit(r.Context(), filter)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "next_cursor": 0,
		"from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339),
	})
}

func (s *Server) proxySummary(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var companyID int64
	if v := r.URL.Query().Get("company_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid company_id")
			return
		}
		companyID = id
	}
	out, err := store.Summary(r.Context(), companyID)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) proxyCoverage(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var companyID int64
	if v := r.URL.Query().Get("company_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid company_id")
			return
		}
		companyID = id
	}
	coverage, err := store.Coverage(r.Context(), companyID)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, coverage)
}

type proxyProbeRequest struct {
	CompanyID int64  `json:"company_id"`
	NodeID    string `json:"node_id"`
	Target    string `json:"target"`
	Port      int    `json:"port"`
	Scheme    string `json:"scheme"`
}

type proxyProbeResponse struct {
	RequestID  string `json:"request_id"`
	CompanyID  int64  `json:"company_id"`
	NodeID     string `json:"node_id"`
	NodeName   string `json:"node_name"`
	Target     string `json:"target"`
	Port       int    `json:"port"`
	Scheme     string `json:"scheme"`
	Reachable  bool   `json:"reachable"`
	LatencyMS  int    `json:"latency_ms"`
	ResolvedIP string `json:"resolved_ip,omitempty"`
	Error      string `json:"error,omitempty"`
}

// proxyReachabilityProbe is the only operator-facing entry into the proxy
// data plane. It requires an active company authorization, re-checks the
// target against the frozen scope, opens one short-lived yamux stream to an
// online tunnel node and records the handshake result as fresh evidence.
func (s *Server) proxyReachabilityProbe(w http.ResponseWriter, r *http.Request) {
	store := s.proxyNodeStore()
	if store == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	var body proxyProbeRequest
	if !decodeProxyBody(w, r, &body) {
		return
	}
	body.Target = normalizeProbeTarget(body.Target)
	body.NodeID = strings.TrimSpace(body.NodeID)
	body.Scheme = strings.TrimSpace(body.Scheme)
	if body.Scheme == "" {
		body.Scheme = "http-connect"
	}
	switch {
	case body.CompanyID <= 0:
		writeErr(w, http.StatusBadRequest, "company_id is required")
		return
	case body.Target == "" || len(body.Target) > 253:
		writeErr(w, http.StatusBadRequest, "target is required")
		return
	case body.Port <= 0 || body.Port > 65535:
		writeErr(w, http.StatusBadRequest, "port is invalid")
		return
	case body.Scheme != "http-connect" && body.Scheme != "socks5":
		writeErr(w, http.StatusBadRequest, "scheme must be http-connect or socks5")
		return
	}

	scopes, err := store.ProbeScope(r.Context(), body.CompanyID)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	if !db.ProxyScopeAllowsTarget(scopes, body.Target) {
		writeErr(w, http.StatusForbidden, "target is outside the approved company scope")
		return
	}
	domains, cidrs := splitProbeScopes(scopes)
	if len(domains) == 0 && len(cidrs) == 0 {
		writeProxyError(w, db.ErrProxyScopeEmpty)
		return
	}

	node, err := s.selectProbeNode(r, store, body.CompanyID, body.NodeID)
	if err != nil {
		writeProxyError(w, err)
		return
	}

	requestID := uuid.NewString()
	deadline := time.Now().Add(10 * time.Second)
	preq := link.ProxyRequest{
		V:            1,
		Purpose:      link.ProxyPurposeReachability,
		CompanyID:    body.CompanyID,
		Scheme:       body.Scheme,
		Host:         body.Target,
		Port:         body.Port,
		ScopeDomains: domains,
		ScopeCIDRs:   cidrs,
		Deadline:     deadline.UTC(),
		RequestID:    requestID,
	}
	if err := preq.ValidateReachabilityProbe(time.Now()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	stream, err := s.openAgentProxyStream(node.ID, preq)
	if err != nil {
		writeProxyError(w, err)
		return
	}
	defer stream.Close()
	_ = stream.SetDeadline(deadline)

	started := time.Now()
	var resolvedIP string
	switch body.Scheme {
	case "http-connect":
		resolvedIP, err = probeHTTPConnect(stream, body.Target, body.Port)
	case "socks5":
		resolvedIP, err = probeSOCKS5(stream, body.Target, body.Port)
	}
	latency := int(time.Since(started).Milliseconds())
	probeErr := err

	access := db.ProxyAccessEvent{
		CompanyID: body.CompanyID, RunnerID: node.ID,
		Target:    net.JoinHostPort(body.Target, strconv.Itoa(body.Port)),
		RequestID: requestID, RequestedBy: s.approver(r), Protocol: body.Scheme,
		Purpose: link.ProxyPurposeReachability, RemoteAddr: peerIP(r),
	}
	access.ResolvedIP = resolvedIP
	if probeErr != nil {
		access.Action = "proxy.deny"
		access.Reason = truncateProbeReason(probeErr.Error())
	} else {
		access.Action = "proxy.connect"
		kind, value, port := probeEvidence(body.Target, body.Port)
		recErr := store.RecordProxyReachability(r.Context(), db.ProxyReachabilityInput{
			RunnerID: node.ID, Kind: kind, Value: value, ResolvedIP: resolvedIP,
			Source: "probe", Port: port, LatencyMS: latency,
			Detail: map[string]any{
				"request_id": requestID, "scheme": body.Scheme,
				"target": body.Target, "port": body.Port, "resolved_ip": resolvedIP,
			},
		})
		if recErr != nil {
			access.Reason = truncateProbeReason("evidence write failed: " + recErr.Error())
		}
	}
	_ = store.RecordProxyAccess(r.Context(), access)

	out := proxyProbeResponse{
		RequestID: requestID, CompanyID: body.CompanyID, NodeID: node.ID, NodeName: node.Name,
		Target: body.Target, Port: body.Port, Scheme: body.Scheme,
		Reachable: probeErr == nil, LatencyMS: latency, ResolvedIP: resolvedIP,
	}
	if probeErr != nil {
		out.Error = probeErr.Error()
	} else if access.Reason != "" {
		out.Error = access.Reason
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) selectProbeNode(
	r *http.Request, store *db.ProxyNodeStore, companyID int64, nodeID string,
) (*db.ProxyNode, error) {
	if nodeID != "" {
		node, err := store.Get(r.Context(), nodeID)
		if err != nil {
			return nil, err
		}
		if node.CompanyID != companyID {
			return nil, db.ErrProxyNodeNotFound
		}
		if node.ExecutionMode != "tunnel" || node.Status != "online" || node.DesiredState != "active" {
			return nil, link.ErrProxyLinkOffline
		}
		if s.agentLinkFor(node.ID) == nil {
			return nil, link.ErrProxyLinkOffline
		}
		return node, nil
	}
	nodes, err := store.List(r.Context(), db.ProxyNodeFilter{
		CompanyID: companyID, Status: "online", Mode: "tunnel", Limit: 100,
	})
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		if s.agentLinkFor(nodes[i].ID) != nil {
			return &nodes[i], nil
		}
	}
	return nil, link.ErrProxyLinkOffline
}

func splitProbeScopes(scopes []db.ProxyScopeEntry) (domains, cidrs []string) {
	for _, scope := range scopes {
		switch scope.Kind {
		case "domain":
			domains = append(domains, scope.Value)
		case "cidr":
			cidrs = append(cidrs, scope.Value)
		}
	}
	return domains, cidrs
}

func normalizeProbeTarget(target string) string {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "[") && strings.HasSuffix(target, "]") {
		inner := target[1 : len(target)-1]
		if _, err := netip.ParseAddr(inner); err == nil {
			return inner
		}
	}
	return target
}

func probeEvidence(target string, port int) (kind, value string, evidencePort int) {
	if addr, err := netip.ParseAddr(strings.TrimSpace(target)); err == nil {
		return "cidr", addr.Unmap().String(), 0
	}
	return "domain", strings.ToLower(strings.TrimSuffix(target, ".")), port
}

func truncateProbeReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if len(reason) > 512 {
		return reason[:512]
	}
	return reason
}

func probeHTTPConnect(conn net.Conn, host string, port int) (string, error) {
	authority := net.JoinHostPort(host, strconv.Itoa(port))
	if _, err := fmt.Fprintf(conn,
		"CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Connection: Keep-Alive\r\n\r\n",
		authority, authority); err != nil {
		return "", fmt.Errorf("write CONNECT: %w", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return "", fmt.Errorf("read CONNECT response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("tunnel returned %s: %s", resp.Status, strings.TrimSpace(string(message)))
	}
	return strings.TrimSpace(resp.Header.Get("X-Suncrow-Resolved-IP")), nil
}

func probeSOCKS5(conn net.Conn, host string, port int) (string, error) {
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return "", fmt.Errorf("write SOCKS5 greeting: %w", err)
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil {
		return "", fmt.Errorf("read SOCKS5 greeting: %w", err)
	}
	if method[0] != 0x05 || method[1] != 0x00 {
		return "", fmt.Errorf("SOCKS5 server rejected no-auth method")
	}

	req := []byte{0x05, 0x01, 0x00}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if addr.Is4() {
			ip := addr.As4()
			req = append(req, 0x01)
			req = append(req, ip[:]...)
		} else {
			ip := addr.As16()
			req = append(req, 0x04)
			req = append(req, ip[:]...)
		}
	} else {
		if len(host) > 255 {
			return "", errors.New("SOCKS5 target host is too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := conn.Write(req); err != nil {
		return "", fmt.Errorf("write SOCKS5 CONNECT: %w", err)
	}

	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		return "", fmt.Errorf("read SOCKS5 reply: %w", err)
	}
	if reply[0] != 0x05 || reply[1] != 0x00 {
		return "", fmt.Errorf("SOCKS5 CONNECT failed with reply code %d", reply[1])
	}
	var addr netip.Addr
	switch reply[3] {
	case 0x01:
		var raw [4]byte
		if _, err := io.ReadFull(conn, raw[:]); err != nil {
			return "", err
		}
		addr, _ = netip.AddrFromSlice(raw[:])
	case 0x04:
		var raw [16]byte
		if _, err := io.ReadFull(conn, raw[:]); err != nil {
			return "", err
		}
		addr, _ = netip.AddrFromSlice(raw[:])
	case 0x03:
		var n [1]byte
		if _, err := io.ReadFull(conn, n[:]); err != nil {
			return "", err
		}
		name := make([]byte, int(n[0]))
		if _, err := io.ReadFull(conn, name); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("SOCKS5 reply has unsupported address type %d", reply[3])
	}
	var bound [2]byte
	if _, err := io.ReadFull(conn, bound[:]); err != nil {
		return "", err
	}
	if !addr.IsValid() || addr.IsUnspecified() {
		return "", nil
	}
	return addr.Unmap().String(), nil
}
