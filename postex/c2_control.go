package postex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

var c2PayloadNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func normalizeC2Host(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return "", nil
	}
	if len(host) > 255 || strings.ContainsAny(host, " \t\r\n/\\@?#*") {
		return "", fmt.Errorf("%w: listener host contains invalid characters", ErrInvalidRequest)
	}
	if net.ParseIP(host) != nil {
		return host, nil
	}
	if strings.Contains(host, ":") {
		return "", fmt.Errorf("%w: listener host must be an IP address or hostname", ErrInvalidRequest)
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("%w: listener host is not a valid hostname", ErrInvalidRequest)
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
				return "", fmt.Errorf("%w: listener host is not a valid hostname", ErrInvalidRequest)
			}
		}
	}
	return host, nil
}

func normalizeC2Domain(raw string) (string, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if domain == "" {
		return "", nil
	}
	if len(domain) > 253 || strings.ContainsAny(domain, " \t\r\n/\\@?#*") {
		return "", fmt.Errorf("%w: listener domain is not valid", ErrInvalidRequest)
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", fmt.Errorf("%w: listener domain is not valid", ErrInvalidRequest)
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return "", fmt.Errorf("%w: listener domain is not valid", ErrInvalidRequest)
			}
		}
	}
	return domain, nil
}

func normalizeC2Domains(raw []string, singular string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	add := func(value string) error {
		domain, err := normalizeC2Domain(value)
		if err != nil {
			return err
		}
		if domain != "" && !seen[domain] {
			seen[domain] = true
			out = append(out, domain)
		}
		return nil
	}
	if err := add(singular); err != nil {
		return nil, err
	}
	for _, item := range raw {
		if err := add(item); err != nil {
			return nil, err
		}
	}
	if len(out) > 64 {
		return nil, fmt.Errorf("%w: at most 64 domains are allowed", ErrInvalidRequest)
	}
	return out, nil
}

func normalizeC2ListenerSpec(spec C2ListenerSpec) (C2ListenerSpec, error) {
	spec.Protocol = strings.ToLower(strings.TrimSpace(spec.Protocol))
	host, err := normalizeC2Host(spec.Host)
	if err != nil {
		return C2ListenerSpec{}, err
	}
	spec.Host = host
	spec.Label = strings.TrimSpace(spec.Label)
	if len(spec.Label) > 128 {
		return C2ListenerSpec{}, fmt.Errorf("%w: listener label must be <= 128 bytes", ErrInvalidRequest)
	}
	domains, err := normalizeC2Domains(spec.Domains, spec.Domain)
	if err != nil {
		return C2ListenerSpec{}, err
	}
	spec.Domain = ""
	if len(domains) > 0 {
		spec.Domain = domains[0]
	}
	spec.Domains = domains
	if spec.Port < 0 || spec.Port > 65535 {
		return C2ListenerSpec{}, fmt.Errorf("%w: listener port must be between 1 and 65535", ErrInvalidRequest)
	}
	if spec.LongPollTimeoutMS < 0 || spec.LongPollJitterMS < 0 {
		return C2ListenerSpec{}, fmt.Errorf("%w: long-poll timeout and jitter must not be negative", ErrInvalidRequest)
	}
	const maxLongPollMS = int64(24 * time.Hour / time.Millisecond)
	if spec.LongPollTimeoutMS > maxLongPollMS || spec.LongPollJitterMS > maxLongPollMS {
		return C2ListenerSpec{}, fmt.Errorf("%w: long-poll timeout or jitter exceeds 24 hours", ErrInvalidRequest)
	}

	switch spec.Protocol {
	case "mtls":
		if len(spec.Domains) > 0 || spec.ACME || spec.DisableOTP || spec.LongPollTimeoutMS > 0 || spec.LongPollJitterMS > 0 {
			return C2ListenerSpec{}, fmt.Errorf("%w: mtls listener does not support domain, ACME, OTP or long-poll options", ErrInvalidRequest)
		}
		if spec.Port == 0 {
			spec.Port = 4444
		}
		spec.WGNPort, spec.WGKeyPort = 0, 0
	case "http", "https":
		if len(spec.Domains) > 1 {
			return C2ListenerSpec{}, fmt.Errorf("%w: http/https listeners accept at most one domain", ErrInvalidRequest)
		}
		if spec.ACME && spec.Protocol != "https" {
			return C2ListenerSpec{}, fmt.Errorf("%w: ACME is only valid for https listeners", ErrInvalidRequest)
		}
		if spec.Port == 0 {
			if spec.Protocol == "https" {
				spec.Port = 443
			} else {
				spec.Port = 80
			}
		}
		spec.WGNPort, spec.WGKeyPort = 0, 0
	case "dns":
		if len(spec.Domains) == 0 {
			return C2ListenerSpec{}, fmt.Errorf("%w: dns listener requires at least one domain", ErrInvalidRequest)
		}
		if spec.ACME || spec.DisableOTP || spec.LongPollTimeoutMS > 0 || spec.LongPollJitterMS > 0 {
			return C2ListenerSpec{}, fmt.Errorf("%w: dns listener does not support ACME, disabling OTP or long-poll options", ErrInvalidRequest)
		}
		if spec.Port == 0 {
			spec.Port = 53
		}
		spec.WGNPort, spec.WGKeyPort = 0, 0
	case "wg":
		if len(spec.Domains) > 0 || spec.ACME || spec.DisableOTP || spec.LongPollTimeoutMS > 0 || spec.LongPollJitterMS > 0 {
			return C2ListenerSpec{}, fmt.Errorf("%w: wg listener does not support domains, ACME, OTP or long-poll options", ErrInvalidRequest)
		}
		if spec.Port == 0 {
			spec.Port = 53
		}
		if spec.WGNPort == 0 {
			spec.WGNPort = 8888
		}
		if spec.WGKeyPort == 0 {
			spec.WGKeyPort = 1337
		}
		if spec.WGNPort < 1 || spec.WGNPort > 65535 || spec.WGKeyPort < 1 || spec.WGKeyPort > 65535 {
			return C2ListenerSpec{}, fmt.Errorf("%w: wg nport and key-port must be between 1 and 65535", ErrInvalidRequest)
		}
		if spec.WGNPort == spec.WGKeyPort {
			return C2ListenerSpec{}, fmt.Errorf("%w: wg nport and key-port must be different", ErrInvalidRequest)
		}
	default:
		return C2ListenerSpec{}, fmt.Errorf("%w: unsupported listener protocol %q", ErrInvalidRequest, spec.Protocol)
	}
	if spec.Port < 1 || spec.Port > 65535 {
		return C2ListenerSpec{}, fmt.Errorf("%w: listener port must be between 1 and 65535", ErrInvalidRequest)
	}
	return spec, nil
}

func parseC2PayloadURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", "", fmt.Errorf("%w: c2_url is required and must be <= 2048 bytes", ErrInvalidRequest)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid c2_url: %v", ErrInvalidRequest, err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "mtls", "http", "https", "dns", "wg":
	default:
		return "", "", fmt.Errorf("%w: c2_url scheme must be mtls, http, https, dns or wg", ErrInvalidRequest)
	}
	if u.User != nil || u.Fragment != "" {
		return "", "", fmt.Errorf("%w: c2_url must not contain userinfo or a fragment", ErrInvalidRequest)
	}
	host := u.Hostname()
	if host == "" || isWildcardC2Host(host) {
		return "", "", fmt.Errorf("%w: c2_url must contain a reachable host, not a wildcard/unspecified address", ErrInvalidRequest)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", "", fmt.Errorf("%w: c2_url port must be between 1 and 65535", ErrInvalidRequest)
		}
	}
	return scheme, raw, nil
}

func normalizeC2PayloadSpec(spec C2PayloadSpec) (C2PayloadSpec, error) {
	spec.Name = strings.TrimSpace(spec.Name)
	if !c2PayloadNameRE.MatchString(spec.Name) {
		return C2PayloadSpec{}, fmt.Errorf("%w: payload name must match [A-Za-z0-9][A-Za-z0-9_-]{0,63}", ErrInvalidRequest)
	}
	spec.OS = strings.ToLower(strings.TrimSpace(spec.OS))
	switch spec.OS {
	case "windows", "linux", "darwin", "freebsd", "openbsd":
	default:
		return C2PayloadSpec{}, fmt.Errorf("%w: payload os must be windows, linux, darwin, freebsd or openbsd", ErrInvalidRequest)
	}
	spec.Arch = strings.ToLower(strings.TrimSpace(spec.Arch))
	switch spec.Arch {
	case "amd64", "arm64", "386", "arm":
	default:
		return C2PayloadSpec{}, fmt.Errorf("%w: payload arch must be amd64, arm64, 386 or arm", ErrInvalidRequest)
	}
	spec.Format = strings.ToLower(strings.TrimSpace(spec.Format))
	if spec.Format == "" {
		spec.Format = "executable"
	}
	switch spec.Format {
	case "executable", "shared_lib", "shellcode", "service":
	default:
		return C2PayloadSpec{}, fmt.Errorf("%w: payload format must be executable, shared_lib, shellcode or service", ErrInvalidRequest)
	}
	if !spec.IsBeacon {
		spec.BeaconIntervalSeconds = 0
		spec.BeaconJitterPercent = 0
	} else {
		if spec.BeaconIntervalSeconds == 0 {
			spec.BeaconIntervalSeconds = 60
		}
		if spec.BeaconIntervalSeconds < 1 || spec.BeaconIntervalSeconds > 86400 {
			return C2PayloadSpec{}, fmt.Errorf("%w: beacon_interval_seconds must be between 1 and 86400", ErrInvalidRequest)
		}
		if spec.BeaconJitterPercent < 0 || spec.BeaconJitterPercent > 100 {
			return C2PayloadSpec{}, fmt.Errorf("%w: beacon_jitter_percent must be between 0 and 100", ErrInvalidRequest)
		}
	}
	scheme, normalizedURL, err := parseC2PayloadURL(spec.C2URL)
	if err != nil {
		return C2PayloadSpec{}, err
	}
	spec.C2URL = normalizedURL
	if scheme == "wg" {
		if spec.WGNPort == 0 {
			spec.WGNPort = 8888
		}
		if spec.WGKeyPort == 0 {
			spec.WGKeyPort = 1337
		}
		if spec.WGNPort < 1 || spec.WGNPort > 65535 || spec.WGKeyPort < 1 || spec.WGKeyPort > 65535 ||
			spec.WGNPort == spec.WGKeyPort {
			return C2PayloadSpec{}, fmt.Errorf("%w: wg nport and key-port must be distinct ports between 1 and 65535", ErrInvalidRequest)
		}
		spec.WGPeerTunIP = strings.TrimSpace(spec.WGPeerTunIP)
		if spec.WGPeerTunIP != "" {
			ip := net.ParseIP(spec.WGPeerTunIP)
			if ip == nil {
				return C2PayloadSpec{}, fmt.Errorf("%w: wg peer tun IP must be a valid IP address", ErrInvalidRequest)
			}
			if ip.Equal(net.ParseIP("100.64.0.1")) {
				return C2PayloadSpec{}, fmt.Errorf("%w: wg peer tun IP conflicts with the Sliver server tunnel IP 100.64.0.1; omit it to auto-assign", ErrInvalidRequest)
			}
		}
	} else {
		spec.WGNPort, spec.WGKeyPort, spec.WGPeerTunIP = 0, 0, ""
	}
	return spec, nil
}

func isWildcardC2Host(host string) bool {
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]")
	return host == "" || host == "*" || host == "0.0.0.0" || host == "::" || host == "::0"
}

func listenerProtocol(listener *db.C2Listener) string {
	if listener == nil {
		return ""
	}
	protocol := strings.ToLower(strings.TrimSpace(listener.Protocol))
	if specProtocol, ok := listener.Spec["protocol"].(string); ok && strings.TrimSpace(specProtocol) != "" {
		if protocol == "" || protocol == "udp" {
			return strings.ToLower(strings.TrimSpace(specProtocol))
		}
	}
	return protocol
}

func listenerWGPorts(listener *db.C2Listener) (int, int) {
	nport, keyport := 0, 0
	number := func(key string) int {
		switch value := listener.Spec[key].(type) {
		case float64:
			return int(value)
		case int:
			return value
		}
		return 0
	}
	nport = number("wg_n_port")
	keyport = number("wg_key_port")
	return nport, keyport
}

// SuggestC2URL derives a reachable implant C2 URL from a listener. It refuses
// wildcard bind addresses because a payload connecting to 0.0.0.0 is useless.
func SuggestC2URL(listener *db.C2Listener) (string, error) {
	if listener == nil {
		return "", fmt.Errorf("%w: listener is required", ErrInvalidRequest)
	}
	protocol := listenerProtocol(listener)
	port := 0
	if listener.Port != nil {
		port = *listener.Port
	}
	host := strings.TrimSpace(listener.Host)
	domain := ""
	if len(listener.Domains) > 0 {
		domain = strings.TrimSpace(listener.Domains[0])
	}
	hostPort := func(host string, port int) string {
		if port <= 0 {
			return host
		}
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
	switch protocol {
	case "http", "https":
		chosen := domain
		if chosen == "" {
			chosen = host
		}
		if isWildcardC2Host(chosen) {
			return "", fmt.Errorf("%w: c2_url is required because the listener binds a wildcard address", ErrInvalidRequest)
		}
		u := &url.URL{Scheme: protocol, Host: hostPort(chosen, port)}
		if protocol == "http" {
			q := u.Query()
			q.Set("force-http", "true")
			q.Set("poll-timeout", "1s")
			u.RawQuery = q.Encode()
		}
		return u.String(), nil
	case "mtls":
		if isWildcardC2Host(host) {
			return "", fmt.Errorf("%w: c2_url is required because the listener binds a wildcard address", ErrInvalidRequest)
		}
		u := &url.URL{Scheme: "mtls", Host: hostPort(host, port)}
		return u.String(), nil
	case "dns":
		if domain == "" {
			return "", fmt.Errorf("%w: dns listener has no domain", ErrInvalidRequest)
		}
		u := &url.URL{Scheme: "dns", Host: domain}
		return u.String(), nil
	case "wg":
		if isWildcardC2Host(host) {
			return "", fmt.Errorf("%w: c2_url is required because the listener binds a wildcard address", ErrInvalidRequest)
		}
		u := &url.URL{Scheme: "wg", Host: hostPort(host, port)}
		return u.String(), nil
	default:
		return "", fmt.Errorf("%w: listener protocol %q cannot produce a c2_url", ErrInvalidRequest, protocol)
	}
}

func (s *Service) c2ControlProvider(ctx context.Context, providerID int64, requireHealthy bool) (*db.C2Provider, C2Target, error) {
	if s == nil || s.DB == nil {
		return nil, C2Target{}, errors.New("access plane is not configured")
	}
	if s.C2 == nil {
		return nil, C2Target{}, ErrC2NotConfigured
	}
	provider, err := s.DB.GetC2Provider(ctx, providerID)
	if err != nil {
		return nil, C2Target{}, err
	}
	if provider.Status == "disabled" {
		return nil, C2Target{}, db.ErrC2ProviderDisabled
	}
	if requireHealthy && provider.Status != "healthy" {
		return nil, C2Target{}, fmt.Errorf("%w: provider is %s; test and sync it first", ErrC2ProviderNotReady, provider.Status)
	}
	target, _, err := s.c2Target(ctx, providerID)
	if err != nil {
		return nil, C2Target{}, err
	}
	return provider, target, nil
}

func listenerSpecConfig(spec C2ListenerSpec) map[string]any {
	out := map[string]any{
		"protocol":             spec.Protocol,
		"host":                 spec.Host,
		"port":                 spec.Port,
		"domains":              spec.Domains,
		"acme":                 spec.ACME,
		"disable_otp":          spec.DisableOTP,
		"long_poll_timeout_ms": spec.LongPollTimeoutMS,
		"long_poll_jitter_ms":  spec.LongPollJitterMS,
		"wg_n_port":            spec.WGNPort,
		"wg_key_port":          spec.WGKeyPort,
	}
	if spec.Protocol == "http" || spec.Protocol == "https" {
		out["otp_enforced"] = !spec.DisableOTP
	}
	return out
}

func (s *Service) c2Lock() *KeyedMutex {
	if s != nil && s.C2Locks != nil {
		return s.C2Locks
	}
	return s.Locks
}

func (s *Service) CreateC2Listener(ctx context.Context, req C2ListenerRequest) (*db.C2Listener, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	spec, err := normalizeC2ListenerSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	provider, target, err := s.c2ControlProvider(ctx, req.ProviderID, true)
	if err != nil {
		return nil, err
	}
	unlock := s.c2Lock().Lock(provider.ID)
	defer unlock()
	snapshot, err := s.C2.StartListener(ctx, target, spec)
	if err != nil {
		return nil, err
	}
	snapshot.ExternalJobID = strings.TrimSpace(snapshot.ExternalJobID)
	if snapshot.ExternalJobID == "" {
		return nil, fmt.Errorf("%w: provider did not return a listener job id", ErrInvalidRequest)
	}
	snapshot.Host = spec.Host
	snapshot.Protocol = spec.Protocol
	if snapshot.Port <= 0 {
		snapshot.Port = spec.Port
	}
	if len(snapshot.Domains) == 0 {
		snapshot.Domains = append([]string(nil), spec.Domains...)
	}
	actor := strings.TrimSpace(req.ActorID)
	if actor == "" {
		actor = "unknown"
	}
	item, err := s.DB.UpsertC2ListenerStarted(ctx, provider.ID, provider.CompanyID, snapshot, spec.Label, actor, listenerSpecConfig(spec))
	if err != nil {
		_ = s.C2.StopListener(context.WithoutCancel(ctx), target, snapshot.ExternalJobID)
		return nil, err
	}
	return item, nil
}

func (s *Service) StopC2Listener(ctx context.Context, listenerID int64, actor string) (*db.C2Listener, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	if s.C2 == nil {
		return nil, ErrC2NotConfigured
	}
	listener, err := s.DB.GetC2Listener(ctx, listenerID)
	if err != nil {
		return nil, err
	}
	if listener.Status == "stopped" {
		return nil, fmt.Errorf("%w: listener is already stopped", ErrInvalidRequest)
	}
	_, target, err := s.c2ControlProvider(ctx, listener.ProviderID, false)
	if err != nil {
		return nil, err
	}
	unlock := s.c2Lock().Lock(listener.ProviderID)
	defer unlock()
	if err := s.C2.StopListener(ctx, target, listener.ExternalJobID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(actor) == "" {
		actor = "unknown"
	}
	return s.DB.MarkC2ListenerStopped(ctx, listener.ID, listener.ProviderID, actor)
}

func (s *Service) GenerateC2Payload(ctx context.Context, req C2PayloadRequest) (*db.C2Payload, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	if s.C2 == nil {
		return nil, ErrC2NotConfigured
	}
	if s.Payloads == nil {
		return nil, fmt.Errorf("C2 payload store is not configured")
	}
	provider, target, err := s.c2ControlProvider(ctx, req.ProviderID, true)
	if err != nil {
		return nil, err
	}
	unlock := s.c2Lock().Lock(provider.ID)
	defer unlock()
	spec := req.Spec
	var listenerID *int64
	if req.ListenerID > 0 {
		listener, err := s.DB.GetC2Listener(ctx, req.ListenerID)
		if err != nil {
			return nil, err
		}
		if listener.ProviderID != provider.ID || listener.CompanyID != provider.CompanyID {
			return nil, fmt.Errorf("%w: listener does not belong to this provider", ErrInvalidRequest)
		}
		if listener.Status != "online" {
			return nil, fmt.Errorf("%w: listener is %s; start a listener or sync the provider before generating a payload", ErrInvalidRequest, listener.Status)
		}
		id := listener.ID
		listenerID = &id
		if strings.TrimSpace(spec.C2URL) == "" {
			derived, err := SuggestC2URL(listener)
			if err != nil {
				return nil, err
			}
			spec.C2URL = derived
		}
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(spec.C2URL)), "wg://") {
			nport, keyport := listenerWGPorts(listener)
			if spec.WGNPort == 0 {
				spec.WGNPort = nport
			}
			if spec.WGKeyPort == 0 {
				spec.WGKeyPort = keyport
			}
		}
	}
	spec, err = normalizeC2PayloadSpec(spec)
	if err != nil {
		return nil, err
	}
	taken, err := s.DB.C2PayloadNameTaken(ctx, provider.ID, spec.Name)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, fmt.Errorf("%w: a payload with this name already exists for the provider", db.ErrC2PayloadConflict)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(spec.C2URL)), "wg://") && spec.WGPeerTunIP != "" {
		existing, err := s.DB.ListC2Payloads(ctx, db.C2PayloadFilter{ProviderID: provider.ID, Limit: 500})
		if err != nil {
			return nil, err
		}
		for _, item := range existing {
			if value, ok := item.Config["wg_peer_tun_ip"].(string); ok && strings.TrimSpace(value) == spec.WGPeerTunIP {
				return nil, fmt.Errorf("%w: wg peer tun IP %s is already used by payload %q; omit it to auto-assign", ErrInvalidRequest, spec.WGPeerTunIP, item.Name)
			}
		}
	}
	generated, err := s.C2.GeneratePayload(ctx, target, spec)
	if err != nil {
		return nil, err
	}
	if len(generated.Data) == 0 {
		_ = s.C2.DeletePayloadBuild(context.WithoutCancel(ctx), target, spec.Name)
		return nil, fmt.Errorf("%w: provider returned an empty payload", ErrInvalidRequest)
	}
	if int64(len(generated.Data)) > MaxC2PayloadBytes {
		_ = s.C2.DeletePayloadBuild(context.WithoutCancel(ctx), target, spec.Name)
		return nil, fmt.Errorf("%w: payload exceeds %d bytes", ErrInvalidRequest, MaxC2PayloadBytes)
	}
	filename := strings.TrimSpace(generated.Filename)
	if filename == "" {
		filename = spec.Name
	}
	actor := strings.TrimSpace(req.ActorID)
	if actor == "" {
		actor = "unknown"
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "human"
	}
	config := map[string]any{
		"name":                    spec.Name,
		"format":                  spec.Format,
		"os":                      spec.OS,
		"arch":                    spec.Arch,
		"is_beacon":               spec.IsBeacon,
		"beacon_interval_seconds": spec.BeaconIntervalSeconds,
		"beacon_jitter_percent":   spec.BeaconJitterPercent,
		"c2_url":                  spec.C2URL,
	}
	if listenerID != nil {
		config["listener_id"] = *listenerID
	}
	if spec.WGNPort > 0 {
		config["wg_n_port"] = spec.WGNPort
		config["wg_key_port"] = spec.WGKeyPort
		if spec.WGPeerTunIP != "" {
			config["wg_peer_tun_ip"] = spec.WGPeerTunIP
		}
	}
	payload, err := s.Payloads.Put(ctx, db.C2PayloadInput{
		CompanyID:             provider.CompanyID,
		ProviderID:            provider.ID,
		ListenerID:            listenerID,
		Name:                  spec.Name,
		ImplantBuildID:        generated.ImplantBuildID,
		Filename:              filename,
		Format:                spec.Format,
		OS:                    spec.OS,
		Arch:                  spec.Arch,
		IsBeacon:              spec.IsBeacon,
		BeaconIntervalSeconds: spec.BeaconIntervalSeconds,
		BeaconJitterPercent:   spec.BeaconJitterPercent,
		C2URL:                 spec.C2URL,
		Config:                config,
		CreatedBy:             actor,
		CreatedByUserID:       req.ActorUserID,
		Source:                source,
		TaskID:                req.TaskID,
	}, generated.Data)
	if err != nil {
		_ = s.C2.DeletePayloadBuild(context.WithoutCancel(ctx), target, spec.Name)
		return nil, err
	}
	return payload, nil
}

func (s *Service) DeleteC2Payload(ctx context.Context, payloadID int64, actor string) (*db.C2Payload, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.C2Enabled {
		return nil, ErrC2Disabled
	}
	if s.C2 == nil {
		return nil, ErrC2NotConfigured
	}
	if s.Payloads == nil {
		return nil, fmt.Errorf("C2 payload store is not configured")
	}
	payload, err := s.DB.GetC2Payload(ctx, payloadID)
	if err != nil {
		return nil, err
	}
	_, target, err := s.c2ControlProvider(ctx, payload.ProviderID, false)
	if err != nil {
		return nil, err
	}
	unlock := s.c2Lock().Lock(payload.ProviderID)
	defer unlock()
	if err := s.C2.DeletePayloadBuild(ctx, target, payload.Name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(actor) == "" {
		actor = "unknown"
	}
	if err := s.Payloads.Delete(ctx, payload, actor); err != nil {
		return nil, err
	}
	return payload, nil
}

func (s *Service) OpenC2Payload(ctx context.Context, payloadID int64) (*db.C2Payload, io.ReadCloser, error) {
	if s.Payloads == nil {
		return nil, nil, fmt.Errorf("C2 payload store is not configured")
	}
	payload, err := s.DB.GetC2Payload(ctx, payloadID)
	if err != nil {
		return nil, nil, err
	}
	reader, err := s.Payloads.Open(ctx, payload)
	if err != nil {
		return nil, nil, err
	}
	return payload, reader, nil
}
