package main

import (
	"context"
	"fmt"
	"log"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/LCUstiEcho/suncrow/sandbox"
)

func envInt(name string, def int) int {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func main() {
	taskID := strings.TrimSpace(os.Getenv("SUNCROW_TASK_ID"))
	domains := sandbox.ParseCSV(os.Getenv("SUNCROW_SCOPE_DOMAINS"))
	cidrs := sandbox.ParseCSV(os.Getenv("SUNCROW_SCOPE_CIDRS"))
	denyDomains := sandbox.ParseCSV(os.Getenv("SUNCROW_DENY_DOMAINS"))
	denyCIDRs := sandbox.ParseCSV(os.Getenv("SUNCROW_DENY_CIDRS"))
	httpPort := envInt("SUNCROW_PROXY_PORT", sandbox.DefaultProxyPort)
	socksPort := envInt("SUNCROW_SOCKS_PORT", sandbox.DefaultSocksPort)
	logPath := strings.TrimSpace(os.Getenv("SUNCROW_EGRESS_LOG_PATH"))
	upstreamAddr := strings.TrimSpace(os.Getenv("SUNCROW_EGRESS_UPSTREAM_ADDR"))
	upstreamToken := strings.TrimSpace(os.Getenv("SUNCROW_EGRESS_UPSTREAM_TOKEN"))
	if logPath == "" && taskID != "" {
		logPath = fmt.Sprintf("/app/data/tasks/%s/egress.jsonl", taskID)
	}

	logger := sandbox.NewEgressLogger(taskID, logPath, os.Stdout)
	defer logger.Close()

	httpAddr := fmt.Sprintf(":%d", httpPort)
	socksAddr := fmt.Sprintf(":%d", socksPort)
	allowedSources := sandbox.ParseCSV(os.Getenv("SUNCROW_EGRESS_ALLOWED_SOURCE"))
	if upstreamAddr != "" {
		relay, err := sandbox.NewUpstreamRelay(upstreamAddr, allowedSources)
		if err != nil {
			log.Fatalf("[egress-proxy] invalid upstream relay: %v", err)
		}
		relay.Token = upstreamToken
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		log.Printf("[egress-proxy] upstream=%s http=%s socks5=%s", upstreamAddr, httpAddr, socksAddr)
		if err := relay.ListenAndServe(ctx, httpAddr, socksAddr); err != nil {
			log.Fatalf("[egress-proxy] upstream relay failed: %v", err)
		}
		return
	}

	policy, err := sandbox.NewEgressPolicyWithDeny(taskID, domains, cidrs, denyDomains, denyCIDRs, logger)
	if err != nil {
		log.Fatalf("[egress-proxy] invalid scope policy: %v", err)
	}
	var sourcePrefixes []netip.Prefix
	for _, raw := range allowedSources {
		pfx, err := netip.ParsePrefix(raw)
		if err != nil {
			log.Fatalf("[egress-proxy] invalid SUNCROW_EGRESS_ALLOWED_SOURCE entry %q: %v", raw, err)
		}
		if pfx.Addr().Is4In6() {
			log.Fatalf("[egress-proxy] SUNCROW_EGRESS_ALLOWED_SOURCE entry %q is IPv4-mapped; use the IPv4 CIDR", raw)
		}
		sourcePrefixes = append(sourcePrefixes, pfx.Masked())
	}
	// Ranges no scope may open, set by both backends (loopback, link-local,
	// metadata; cluster ranges, or the Docker networks and bridge gateways).
	for _, c := range sandbox.ParseCSV(os.Getenv("SUNCROW_NEVER_CIDRS")) {
		pfx, err := netip.ParsePrefix(c)
		if err != nil {
			log.Fatalf("[egress-proxy] invalid SUNCROW_NEVER_CIDRS entry %q: %v", c, err)
		}
		policy.Never = append(policy.Never, pfx.Masked())
	}
	proxy := sandbox.NewEgressProxy(policy)
	proxy.AllowedSources = sourcePrefixes

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("[egress-proxy] task=%s http=%s socks5=%s domains=%d cidrs=%d never=%d",
		taskID, httpAddr, socksAddr, len(domains), len(cidrs), len(policy.Never))
	if err := proxy.ListenAndServe(ctx, httpAddr, socksAddr); err != nil {
		log.Fatalf("[egress-proxy] failed: %v", err)
	}
}
