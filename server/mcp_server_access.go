package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// ParseMCPAllowedCIDRs parses SUNCROW_MCP_ALLOWED_CIDRS: a comma-separated
// list of CIDRs or bare IP addresses. Empty means "not configured" (compatible
// default: console bearer auth governs access). A non-empty value that fails
// to parse is an error and must keep the server from starting, never silently
// widening access.
func ParseMCPAllowedCIDRs(s string) (prefixes []netip.Prefix, configured bool, err error) {
	if strings.TrimSpace(s) == "" {
		return nil, false, nil
	}
	prefixes, err = ParseTrustedProxies(s)
	if err != nil {
		return nil, false, fmt.Errorf("invalid SUNCROW_MCP_ALLOWED_CIDRS: %w", err)
	}
	return prefixes, true, nil
}

// WithMCPAllowedCIDRs restricts the MCP endpoint to clients whose resolved
// source address (clientIP, honoring only trusted proxies) matches one of the
// configured prefixes.
func WithMCPAllowedCIDRs(prefixes []netip.Prefix, configured bool) Option {
	return func(s *Server) {
		s.mcpAllowed = prefixes
		s.mcpAllowConfigured = configured
	}
}

// mcpSourceAllowed fails closed when an allowlist is configured: an
// unparseable peer address or a direct client outside every prefix is denied.
// X-Forwarded-For is only honored when the TCP peer is in trustedProxies
// (clientIP's rule), so an untrusted client cannot spoof itself into the list.
func (s *Server) mcpSourceAllowed(r *http.Request) bool {
	if !s.mcpAllowConfigured {
		return true
	}
	raw := clientIP(r, s.trustedProxies)
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	return isTrusted(addr, s.mcpAllowed)
}

func (s *Server) denyMCPBySource(w http.ResponseWriter, r *http.Request) bool {
	if s.mcpSourceAllowed(r) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	writeErr(w, http.StatusForbidden, "MCP client source is not allowed")
	return true
}
