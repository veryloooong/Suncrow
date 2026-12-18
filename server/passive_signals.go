package server

import (
	"context"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/traffic"
)

const (
	passiveSignalMaxHosts       = 16
	passiveSignalPerHostLimit   = 100
	passiveSignalTotalBudget    = 2 * time.Second
	passiveSignalMinPerHostTime = 350 * time.Millisecond
)

type declaredSignalTarget struct {
	Host              string
	IncludeSubdomains bool
}

// taskPassiveTrafficSignals extracts high/medium deterministic leads from
// already-recorded traffic across the task's declared scope hosts only. It
// never scans auto-derived scope rows and sends no network requests.
func (s *Server) taskPassiveTrafficSignals(taskID int64) []agent.PassiveSignalSummary {
	if s == nil || s.m == nil || s.m.traffic == nil || s.m.pg == nil || taskID <= 0 {
		return nil
	}
	targets := s.declaredScopeTargetsForSignals(taskID)
	if len(targets) == 0 {
		return nil
	}
	perHost := passiveSignalTotalBudget / time.Duration(len(targets))
	if perHost < passiveSignalMinPerHostTime {
		perHost = passiveSignalMinPerHostTime
	}
	totalDeadline := time.Now().Add(passiveSignalTotalBudget)
	byKey := map[string]agent.PassiveSignalSummary{}
	for _, tgt := range targets {
		remaining := time.Until(totalDeadline)
		if remaining <= 0 {
			break
		}
		slice := perHost
		if slice > remaining {
			slice = remaining
		}
		ctx, cancel := context.WithTimeout(context.Background(), slice)
		rep, err := s.m.traffic.SignalsWithOptions(ctx, traffic.SignalOptions{
			Host: tgt.Host, IncludeSubdomains: tgt.IncludeSubdomains, Limit: passiveSignalPerHostLimit,
		})
		cancel()
		if err != nil {
			continue
		}
		for _, sig := range rep.Signals {
			if sig.Severity != "high" && sig.Severity != "medium" {
				continue
			}
			item := agent.PassiveSignalSummary{
				Key: sig.Key, Host: sig.Host, Severity: sig.Severity, Kind: sig.Kind,
				Method: sig.Method, Template: sig.Template, Param: sig.Param,
				Context: sig.Context, Detail: sig.Detail, Count: sig.Count,
				SampleID: sig.SampleID, Limitations: sig.Limitations,
			}
			if prev, exists := byKey[item.Key]; exists {
				if prev.Severity == "high" && item.Severity != "high" {
					continue
				}
				if item.Count < prev.Count {
					item.Count = prev.Count
				}
			}
			byKey[item.Key] = item
		}
	}
	if len(byKey) == 0 {
		return nil
	}
	collected := make([]agent.PassiveSignalSummary, 0, len(byKey))
	for _, item := range byKey {
		collected = append(collected, item)
	}
	sort.Slice(collected, func(i, j int) bool {
		ri, rj := passiveSeverityOrder(collected[i].Severity), passiveSeverityOrder(collected[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if collected[i].Count != collected[j].Count {
			return collected[i].Count > collected[j].Count
		}
		if collected[i].Host != collected[j].Host {
			return collected[i].Host < collected[j].Host
		}
		if collected[i].Kind != collected[j].Kind {
			return collected[i].Kind < collected[j].Kind
		}
		if collected[i].Template != collected[j].Template {
			return collected[i].Template < collected[j].Template
		}
		if collected[i].Param != collected[j].Param {
			return collected[i].Param < collected[j].Param
		}
		return collected[i].Context < collected[j].Context
	})
	return collected
}

func passiveSeverityOrder(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "high":
		return 0
	case "medium":
		return 1
	case "low":
		return 2
	default:
		return 3
	}
}

func (s *Server) declaredScopeTargetsForSignals(taskID int64) []declaredSignalTarget {
	var grants []db.ScopeEgress
	var scopeRows []db.TaskScope
	if s.m.pg != nil {
		grants, _ = s.m.pg.TaskEgressGrants(taskID)
	}
	if s.m.assets != nil {
		scopeRows, _ = s.m.assets.ListTaskScope(taskID)
	}
	return s.expandDeclaredSignalTargets(grants, scopeRows)
}

func (s *Server) expandDeclaredSignalTargets(grants []db.ScopeEgress, scopeRows []db.TaskScope) []declaredSignalTarget {
	idxByHost := map[string]int{}
	var out []declaredSignalTarget
	var prefixes []netip.Prefix
	add := func(raw string, includeSub bool) {
		h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		h = strings.TrimPrefix(h, "*.")
		if h == "" || strings.ContainsAny(h, "/*? \t\r\n") {
			return
		}
		if idx, ok := idxByHost[h]; ok {
			if includeSub {
				out[idx].IncludeSubdomains = true
			}
			return
		}
		if len(out) >= passiveSignalMaxHosts {
			return
		}
		idxByHost[h] = len(out)
		out = append(out, declaredSignalTarget{Host: h, IncludeSubdomains: includeSub})
	}
	addPrefix := func(raw string) {
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			if a, aerr := netip.ParseAddr(strings.TrimSpace(raw)); aerr == nil {
				add(a.Unmap().String(), false)
			}
			return
		}
		p = p.Masked()
		if p.IsSingleIP() {
			add(p.Addr().Unmap().String(), false)
			return
		}
		prefixes = append(prefixes, p)
	}
	for _, g := range grants {
		switch strings.ToLower(strings.TrimSpace(g.Kind)) {
		case "domain":
			add(g.Value, true)
		case "cidr":
			addPrefix(g.Value)
		}
	}
	for _, row := range scopeRows {
		if strings.EqualFold(strings.TrimSpace(row.Source), "auto") && !row.ApprovedByOperator {
			continue
		}
		switch row.Kind {
		case "root_domain":
			add(row.Domain, true)
		case "subdomain":
			add(row.Domain, false)
		case "domain":
			add(row.Domain, true)
		case "ip":
			add(row.Net, false)
		case "cidr":
			addPrefix(row.Net)
		}
	}
	// A multi-host approved CIDR has no single hostname to query: map it to
	// recorded hosts inside the prefix, newest-activity first, without exceeding
	// the target cap. No traffic is generated; Hosts() only reads the index.
	if s != nil && s.m != nil && s.m.traffic != nil && len(prefixes) > 0 && len(out) < passiveSignalMaxHosts {
		hosts, err := s.m.traffic.Hosts()
		if err == nil {
			for _, hc := range hosts {
				if len(out) >= passiveSignalMaxHosts {
					break
				}
				addr, perr := netip.ParseAddr(strings.TrimSpace(hc.Host))
				if perr != nil {
					continue
				}
				addr = addr.Unmap()
				if _, exists := idxByHost[strings.ToLower(addr.String())]; exists {
					continue
				}
				for _, p := range prefixes {
					if p.Contains(addr) {
						add(addr.String(), false)
						break
					}
				}
			}
		}
	}
	// A parent domain target that already includes subdomains covers explicit
	// subdomain targets of the same parent; drop the redundant scans.
	pruned := make([]declaredSignalTarget, 0, len(out))
	for _, tgt := range out {
		covered := false
		for _, parent := range out {
			if parent.IncludeSubdomains && parent.Host != tgt.Host && strings.HasSuffix(tgt.Host, "."+parent.Host) {
				covered = true
				break
			}
		}
		if !covered {
			pruned = append(pruned, tgt)
		}
	}
	return pruned
}
