package agent

import (
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
)

const (
	stagnationHostStreakMin = 8
	stagnationHostRepeats   = 3
)

// stagnationInput carries the gain-aware facts the planner needs to decide
// whether repeated work is really wasted: findings, verified capabilities and
// same-host verified facts count as gains; active intents, unlocked chains and
// open observation blindspots block a verify_or_close recommendation.
type stagnationInput struct {
	Done              []*db.Node
	Findings          []*db.Node
	Facts             []*db.Node
	ActiveIntents     int
	HasUnlockedChains bool
	HasOpenBlindspots bool
	OverviewOK        bool
}

// factNodeIsGain reports whether a fact represents verified progress: a held
// verified capability, or an observed fact tied to recorded activity / operator
// input with a positive outcome. Target-response text, inferred facts and
// negative/blocked/incomplete outcomes are not gains.
func factNodeIsGain(n *db.Node) bool {
	if n == nil || n.Kind != db.KindFact {
		return false
	}
	if cp, ok := isCapabilityNode(n); ok {
		return strings.EqualFold(cp.Status, "held") && cp.Verified
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) != nil {
		return false
	}
	if o, _ := p["outcome"].(string); o != "" && o != "verified" {
		return false
	}
	if s, _ := p["source"].(string); strings.EqualFold(strings.TrimSpace(s), factSourceTargetResponse) {
		return false
	}
	if c, _ := p["confidence"].(string); !strings.EqualFold(strings.TrimSpace(c), "observed") {
		return false
	}
	prov, _ := p["provenance"].(string)
	switch strings.ToLower(strings.TrimSpace(prov)) {
	case factProvenanceRecorded, factProvenanceOperator:
		return true
	default:
		return false
	}
}

func findingNodeIsActionable(n *db.Node) bool {
	if n == nil || n.Kind != db.KindFinding {
		return false
	}
	return isActionableFindingStatus(findingPayloadStatus(n))
}

func extractHostsFromText(texts ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, text := range texts {
		for _, m := range chainHostRe.FindAllString(text, -1) {
			if h := normalizeChainHost(m); h != "" && !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
		for _, m := range chainIPRe.FindAllString(text, -1) {
			if h := normalizeChainHost(m); h != "" && !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	return out
}

func nodeHostSet(n *db.Node) map[string]bool {
	out := map[string]bool{}
	if n == nil {
		return out
	}
	if _, scope := decodePayloadScope(n.Payload); scope != nil {
		if h := normalizeChainHost(scope.Host); h != "" {
			out[h] = true
		}
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) == nil {
		for _, k := range []string{"summary", "detail", "evidence", "vulnclass"} {
			s, _ := p[k].(string)
			for _, h := range extractHostsFromText(s) {
				out[h] = true
			}
		}
	}
	return out
}

type stagnationGain struct {
	ID    int64
	Hosts map[string]bool
}

func collectStagnationGains(in stagnationInput) []stagnationGain {
	var gains []stagnationGain
	for _, f := range in.Findings {
		if findingNodeIsActionable(f) {
			gains = append(gains, stagnationGain{ID: f.ID, Hosts: nodeHostSet(f)})
		}
	}
	for _, f := range in.Facts {
		if factNodeIsGain(f) {
			gains = append(gains, stagnationGain{ID: f.ID, Hosts: nodeHostSet(f)})
		}
	}
	return gains
}

// hasGain resolves whether any gain was recorded after id. host restricts
// fact/capability gains to the same host; findings always count (a finding is
// progress in the direction regardless of which extracted host it names).
func hasGain(gains []stagnationGain, id int64, host string, findingIDs map[int64]bool) bool {
	for _, g := range gains {
		if g.ID <= id {
			continue
		}
		if findingIDs[g.ID] || host == "" || g.Hosts[host] {
			return true
		}
	}
	return false
}

// detectInfoGainStagnation upgrades the old repeat counter with gain awareness:
//   - pivot: a direction repeated >=3 times with no finding, verified capability
//     or same-host verified fact since its first attempt;
//   - pivot_surface: a host with >=8 consecutive zero-gain finished intents while
//     active intents, unlocked chains or open blindspots remain (or overview is
//     incomplete);
//   - verify_or_close: only when the host streak has none of those blockers and
//     the overview query succeeded without truncation.
func detectInfoGainStagnation(in stagnationInput) map[string]any {
	gains := collectStagnationGains(in)
	findingIDs := map[int64]bool{}
	for _, f := range in.Findings {
		if findingNodeIsActionable(f) {
			findingIDs[f.ID] = true
		}
	}

	type dir struct {
		firstID int64
		repeats int
		summary string
		hosts   map[string]bool
	}
	dirs := map[string]*dir{}
	var order []string
	for _, n := range in.Done {
		var payload map[string]any
		_ = json.Unmarshal(n.Payload, &payload)
		summ, _ := payload["summary"].(string)
		if strings.TrimSpace(summ) == "" {
			continue
		}
		fp := normalizeDirection(summ)
		if fp == "" {
			continue
		}
		d, ok := dirs[fp]
		if !ok {
			d = &dir{firstID: n.ID, summary: summ, hosts: nodeHostSet(n)}
			dirs[fp] = d
			order = append(order, fp)
		}
		if n.ID < d.firstID {
			d.firstID = n.ID
			d.summary = summ
		}
		for h := range nodeHostSet(n) {
			d.hosts[h] = true
		}
		d.repeats++
	}

	var directions []map[string]any
	for _, fp := range order {
		d := dirs[fp]
		if d.repeats < stagnationMinRepeats {
			continue
		}
		hosts := make([]string, 0, len(d.hosts))
		for h := range d.hosts {
			hosts = append(hosts, h)
		}
		slices.Sort(hosts)
		gained := false
		if len(hosts) == 0 {
			gained = hasGain(gains, d.firstID, "", findingIDs)
		} else {
			for _, h := range hosts {
				if hasGain(gains, d.firstID, h, findingIDs) {
					gained = true
					break
				}
			}
		}
		if gained {
			continue
		}
		entry := map[string]any{
			"direction": d.summary,
			"repeats":   d.repeats,
			"since":     d.firstID,
			"action":    "pivot",
		}
		if len(hosts) > 0 {
			entry["hosts"] = hosts
		}
		directions = append(directions, entry)
		if len(directions) >= 3 {
			break
		}
	}

	// Host-level zero-gain streaks over finished intents (chronological).
	byHost := map[string][]*db.Node{}
	for _, n := range in.Done {
		for h := range nodeHostSet(n) {
			byHost[h] = append(byHost[h], n)
		}
	}
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	slices.Sort(hosts)
	var hostEntries []map[string]any
	for _, host := range hosts {
		intents := byHost[host]
		if len(intents) < stagnationHostStreakMin {
			continue
		}
		slices.SortFunc(intents, func(a, b *db.Node) int {
			switch {
			case a.ID < b.ID:
				return -1
			case a.ID > b.ID:
				return 1
			default:
				return 0
			}
		})
		streak := 0
		streakSince := int64(0)
		for i := len(intents) - 1; i >= 0; i-- {
			cur := intents[i].ID
			next := int64(math.MaxInt64)
			if i+1 < len(intents) {
				next = intents[i+1].ID
			}
			gained := false
			for _, g := range gains {
				if g.ID <= cur || g.ID >= next {
					continue
				}
				if findingIDs[g.ID] || g.Hosts[host] {
					gained = true
					break
				}
			}
			if gained {
				break
			}
			streak++
			streakSince = cur
		}
		if streak < stagnationHostStreakMin {
			continue
		}
		action := "pivot_surface"
		var blockers []string
		if !in.OverviewOK {
			blockers = append(blockers, "overview_incomplete")
		}
		if in.ActiveIntents > 0 {
			blockers = append(blockers, "active_intents")
		}
		if in.HasUnlockedChains {
			blockers = append(blockers, "unlocked_chains")
		}
		if in.HasOpenBlindspots {
			blockers = append(blockers, "open_blindspots")
		}
		if len(blockers) == 0 {
			action = "verify_or_close"
		}
		entry := map[string]any{
			"host":             host,
			"zero_gain_streak": streak,
			"since":            streakSince,
			"action":           action,
		}
		if len(blockers) > 0 {
			entry["blocked_by"] = blockers
		}
		hostEntries = append(hostEntries, entry)
		if len(hostEntries) >= 5 {
			break
		}
	}

	if len(directions) == 0 && len(hostEntries) == 0 {
		return nil
	}
	instruction := "Gain-aware stagnation: a repeated direction without a new finding, verified capability or same-host verified fact is not progress — open a materially different direction instead of re-dispatching the same shape of work."
	if len(hostEntries) > 0 {
		instruction += " A host marked pivot_surface still has active intents, unlocked chains or open observation blindspots (or the overview was incomplete): do NOT recommend closing; pivot to those untested surfaces. Only a host marked verify_or_close with no listed blockers may be judged on existing evidence."
	} else {
		instruction += " Do not re-dispatch the listed directions; pivot or judge the goal on existing evidence only when no open intents, chains or blindspots remain."
	}
	return map[string]any{
		"directions":  directions,
		"hosts":       hostEntries,
		"instruction": instruction,
	}
}
