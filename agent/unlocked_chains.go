package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
)

const maxUnlockedChains = 6

// UnlockedChain is a deterministic, graph-derived lead: verified capability or
// finding -> next hop. It is never evidence, a finding or a proof; every field
// is framed as untrusted derived data when shown to the planner.
type UnlockedChain struct {
	RuleID        string   `json:"rule_id"`
	Priority      int      `json:"priority"`
	Host          string   `json:"host,omitempty"`
	Summary       string   `json:"summary"`
	Prerequisites []string `json:"prerequisites"`
	NextStep      string   `json:"next_step"`
	EvidenceIDs   []int64  `json:"evidence_ids"`
	Provenance    string   `json:"provenance"`
}

var (
	chainHostRe = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,24}\b`)
	chainIPRe   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

func chainText(n *db.Node) (summary, detail, evidence string) {
	if n == nil {
		return "", "", ""
	}
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) != nil {
		return "", "", ""
	}
	summary, _ = p["summary"].(string)
	detail, _ = p["detail"].(string)
	evidence, _ = p["evidence"].(string)
	return summary, detail, evidence
}

func normalizeChainHost(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return ""
	}
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if cut := strings.IndexAny(raw, "/?# \t\r\n"); cut >= 0 {
		raw = raw[:cut]
	}
	if at := strings.LastIndexByte(raw, '@'); at >= 0 {
		raw = raw[at+1:]
	}
	if host, _, err := splitHostPortLoose(raw); err == nil && host != "" {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	raw = strings.TrimRight(raw, ".")
	if !chainHostRe.MatchString(raw) && !chainIPRe.MatchString(raw) {
		return ""
	}
	return raw
}

func splitHostPortLoose(raw string) (string, string, error) {
	i := strings.LastIndexByte(raw, ':')
	if i <= 0 || strings.Contains(raw[:i], ":") || strings.HasPrefix(raw, "[") {
		return raw, "", nil
	}
	return raw[:i], raw[i+1:], nil
}

func extractFactHost(n *db.Node, texts ...string) string {
	if n != nil {
		_, scope := decodePayloadScope(n.Payload)
		if scope != nil {
			if h := normalizeChainHost(scope.Host); h != "" {
				return h
			}
		}
	}
	for _, text := range texts {
		if m := chainHostRe.FindString(text); m != "" {
			if h := normalizeChainHost(m); h != "" {
				return h
			}
		}
		if m := chainIPRe.FindString(text); m != "" {
			if h := normalizeChainHost(m); h != "" {
				return h
			}
		}
	}
	return ""
}

func containsChainWord(low string, words ...string) bool {
	fields := strings.FieldsFunc(low, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})
	for _, w := range words {
		if slices.Contains(fields, strings.ToLower(strings.TrimSpace(w))) {
			return true
		}
	}
	return false
}

func chainSafeLabel(s string, maxRunes int) string {
	s = foldScopeLine(s, maxRunes)
	return redactPassiveText(s)
}

func isActionableFindingStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "false_positive", "duplicate", "ignored":
		return false
	}
	return true
}

func isAlreadyOpenKeyword(openTexts []string, host string, keywords ...string) bool {
	for _, txt := range openTexts {
		if host != "" && !strings.Contains(txt, host) {
			continue
		}
		for _, kw := range keywords {
			kw = strings.ToLower(strings.TrimSpace(kw))
			if kw == "" {
				continue
			}
			if strings.ContainsAny(kw, " _-") {
				if strings.Contains(txt, kw) {
					return true
				}
				continue
			}
			if containsChainWord(txt, kw) {
				return true
			}
		}
	}
	return false
}

// perceiveUnlockedChains evaluates a small set of deterministic, high-confidence
// rules over verified capabilities, actionable findings and open intents. It never
// reads or emits credential values, never turns similarity into a merge, and
// suppresses chains already covered by an open intent.
func perceiveUnlockedChains(facts, findings, openIntents []*db.Node) []UnlockedChain {
	openTexts := make([]string, 0, len(openIntents))
	for _, in := range openIntents {
		summ, _, _ := chainText(in)
		if strings.TrimSpace(summ) != "" {
			openTexts = append(openTexts, strings.ToLower(summ))
		}
	}

	type capRef struct {
		id   int64
		cap  capabilityPayload
		host string
	}
	var held, required []capRef
	for _, f := range facts {
		if f == nil {
			continue
		}
		cp, ok := isCapabilityNode(f)
		if !ok {
			continue
		}
		summ, detail, evidence := chainText(f)
		host := extractFactHost(f, cp.Object, cp.Evidence, summ)
		_ = detail
		_ = evidence
		switch strings.ToLower(strings.TrimSpace(cp.Status)) {
		case "held":
			if cp.Verified {
				held = append(held, capRef{id: f.ID, cap: cp, host: host})
			}
		case "required":
			required = append(required, capRef{id: f.ID, cap: cp, host: host})
		}
	}

	// Actionable findings indexed by coarse class and host.
	type findRef struct {
		id   int64
		host string
		text string
	}
	var ssrfFindings, objectFindings []findRef
	for _, fd := range findings {
		if fd == nil {
			continue
		}
		var p map[string]any
		if json.Unmarshal(fd.Payload, &p) != nil {
			continue
		}
		status, _ := p["status"].(string)
		if !isActionableFindingStatus(status) {
			continue
		}
		vc, _ := p["vulnclass"].(string)
		summ, detail, _ := chainText(fd)
		low := strings.ToLower(vc + " " + summ + " " + detail)
		host := extractFactHost(fd, vc, summ, detail)
		if strings.Contains(low, "ssrf") || strings.Contains(low, "server-side request") ||
			strings.Contains(low, "server side request") {
			ssrfFindings = append(ssrfFindings, findRef{id: fd.ID, host: host, text: summ})
		}
		if containsChainWord(low, "idor", "bola") || strings.Contains(low, "broken object") ||
			strings.Contains(low, "broken access control") || strings.Contains(low, "access control") {
			objectFindings = append(objectFindings, findRef{id: fd.ID, host: host, text: summ})
		}
	}

	// Distinct actor/holder names per host from verified capabilities/facts.
	actorHosts := map[string]map[string][]int64{}
	addActor := func(host, actor string, id int64) {
		host = normalizeChainHost(host)
		actor = strings.ToLower(strings.TrimSpace(actor))
		if host == "" || actor == "" {
			return
		}
		if actorHosts[host] == nil {
			actorHosts[host] = map[string][]int64{}
		}
		if len(actorHosts[host][actor]) < 4 {
			actorHosts[host][actor] = append(actorHosts[host][actor], id)
		}
	}
	for _, h := range held {
		addActor(h.host, h.cap.Holder, h.id)
	}
	for _, f := range facts {
		if f == nil {
			continue
		}
		if _, ok := isCapabilityNode(f); ok {
			continue
		}
		if !factNodeIsGain(f) {
			continue
		}
		_, scope := decodePayloadScope(f.Payload)
		if scope == nil || strings.TrimSpace(scope.Actor) == "" {
			continue
		}
		summ, _, _ := chainText(f)
		addActor(extractFactHost(f, summ), scope.Actor, f.ID)
	}

	var chains []UnlockedChain
	const provenanceNote = "derived_from_graph: deterministic lead, not a finding or proof; verify with recorded evidence before reporting"
	seen := map[string]bool{}
	add := func(c UnlockedChain) {
		key := c.RuleID + "|" + c.Host + "|" + fmt.Sprint(c.EvidenceIDs)
		if seen[key] {
			return
		}
		seen[key] = true
		chains = append(chains, c)
	}

	// Rule 1: capability bridge (verified held -> open required).
	for _, r := range required {
		verb := strings.TrimSpace(r.cap.Verb)
		obj := strings.TrimSpace(r.cap.Object)
		if verb == "" && obj == "" {
			continue
		}
		if isAlreadyOpenKeyword(openTexts, r.host, verb, obj) {
			continue
		}
		host := r.host
		var evidence []int64
		prereq := []string{fmt.Sprintf("required(%s:%s:%s)", chainSafeLabel(r.cap.Holder, 48), chainSafeLabel(verb, 48), chainSafeLabel(obj, 64))}
		next := fmt.Sprintf("acquire and verify the required capability %q on %q", chainSafeLabel(verb, 48), chainSafeLabel(obj, 64))
		if len(held) > 0 {
			h := held[0]
			if host == "" {
				host = h.host
			}
			prereq = append([]string{fmt.Sprintf("held_verified(%s:%s:%s)", chainSafeLabel(h.cap.Holder, 48), chainSafeLabel(h.cap.Verb, 48), chainSafeLabel(h.cap.Object, 64))}, prereq...)
			next = fmt.Sprintf("test whether held capability %q on %q can satisfy required capability %q on %q; only record it as held after verifying evidence",
				chainSafeLabel(h.cap.Verb, 48), chainSafeLabel(h.cap.Object, 64), chainSafeLabel(verb, 48), chainSafeLabel(obj, 64))
			evidence = append(evidence, h.id)
		}
		evidence = append(evidence, r.id)
		rule := "capability_gap"
		priority := 70
		if len(held) > 0 {
			rule, priority = "capability_bridge", 95
		}
		add(UnlockedChain{
			RuleID: rule, Priority: priority, Host: host,
			Summary:       fmt.Sprintf("required capability %q on %q is not covered by an open intent", chainSafeLabel(verb, 48), chainSafeLabel(obj, 64)),
			Prerequisites: prereq, NextStep: next, EvidenceIDs: evidence, Provenance: provenanceNote,
		})
	}

	// Rule 2: verified held capability with an unmet precondition.
	for _, h := range held {
		pre := strings.TrimSpace(h.cap.Precondition)
		if pre == "" {
			continue
		}
		if isAlreadyOpenKeyword(openTexts, h.host, pre) {
			continue
		}
		add(UnlockedChain{
			RuleID: "capability_precondition", Priority: 88, Host: h.host,
			Summary:       fmt.Sprintf("verified capability %q on %q depends on precondition %q", chainSafeLabel(h.cap.Verb, 48), chainSafeLabel(h.cap.Object, 64), chainSafeLabel(pre, 90)),
			Prerequisites: []string{"precondition: " + chainSafeLabel(pre, 120), fmt.Sprintf("held_verified(%s:%s:%s)", chainSafeLabel(h.cap.Holder, 48), chainSafeLabel(h.cap.Verb, 48), chainSafeLabel(h.cap.Object, 64))},
			NextStep:      fmt.Sprintf("verify or satisfy precondition %q, then re-test the held capability on %q with recorded evidence", chainSafeLabel(pre, 90), chainSafeLabel(h.cap.Object, 64)),
			EvidenceIDs:   []int64{h.id}, Provenance: provenanceNote,
		})
	}

	// Rule 3: verified SSRF finding or held SSRF capability -> internal pivot lead.
	type ssrfLead struct {
		id   int64
		host string
		text string
	}
	var ssrfLeads []ssrfLead
	for _, f := range ssrfFindings {
		ssrfLeads = append(ssrfLeads, ssrfLead{f.id, f.host, f.text})
	}
	for _, h := range held {
		low := strings.ToLower(h.cap.Verb + " " + h.cap.Object + " " + h.cap.Evidence)
		if strings.Contains(low, "ssrf") || strings.Contains(low, "server-side request") {
			ssrfLeads = append(ssrfLeads, ssrfLead{h.id, h.host, h.cap.Verb})
		}
	}
	for _, lead := range ssrfLeads {
		if isAlreadyOpenKeyword(openTexts, lead.host, "ssrf", "pivot", "internal", "metadata") {
			continue
		}
		add(UnlockedChain{
			RuleID: "ssrf_pivot", Priority: 92, Host: lead.host,
			Summary:       fmt.Sprintf("verified SSRF primitive on %s can seed an internal pivot test within approved scope", displayChainHost(lead.host)),
			Prerequisites: []string{"verified_ssrf_primitive(" + displayChainHost(lead.host) + ")", "operator-approved internal scope for the target addresses"},
			NextStep:      "use the verified SSRF primitive to test approved internal addresses and loopback/metadata endpoints; record each observed response as a fact or capability, then compare with traffic_identity_diff before claiming reachability",
			EvidenceIDs:   []int64{lead.id}, Provenance: provenanceNote,
		})
	}

	// Rule 4: object access matrix (BOLA/IDOR finding or >=2 actors on one host).
	for _, f := range objectFindings {
		if isAlreadyOpenKeyword(openTexts, f.host, "bola", "idor", "matrix", "cross-actor", "object access") {
			continue
		}
		add(UnlockedChain{
			RuleID: "object_access_matrix", Priority: 90, Host: f.host,
			Summary:       fmt.Sprintf("actionable object-access finding on %s supports an actor x object matrix", displayChainHost(f.host)),
			Prerequisites: []string{"actionable_object_access_finding(" + displayChainHost(f.host) + ")", "second recorded actor/identity"},
			NextStep:      "enumerate sibling object identifiers on the same route and replay the request with each recorded actor; compare responses with traffic_identity_diff and record a finding only on a verified cross-actor unauthorized success",
			EvidenceIDs:   []int64{f.id}, Provenance: provenanceNote,
		})
	}
	for host, actors := range actorHosts {
		if len(actors) < 2 {
			continue
		}
		if isAlreadyOpenKeyword(openTexts, host, "bola", "idor", "matrix", "cross-actor", "object access") {
			continue
		}
		names := make([]string, 0, len(actors))
		var evidence []int64
		for actor, ids := range actors {
			names = append(names, chainSafeLabel(actor, 32))
			if len(ids) > 0 && len(evidence) < 4 {
				evidence = append(evidence, ids[0])
			}
		}
		slices.Sort(names)
		slices.Sort(evidence)
		add(UnlockedChain{
			RuleID: "object_access_matrix", Priority: 78, Host: host,
			Summary:       fmt.Sprintf("%d distinct actors/identities are verified on %s; an object-access matrix has not been opened", len(actors), displayChainHost(host)),
			Prerequisites: []string{"multiple_verified_actors(" + displayChainHost(host) + "): " + strings.Join(names, ", ")},
			NextStep:      "test whether one actor can access another actor's object on object-like routes for this host; compare both exchanges with traffic_identity_diff before claiming unauthorized access",
			EvidenceIDs:   evidence, Provenance: provenanceNote,
		})
	}

	slices.SortFunc(chains, func(a, b UnlockedChain) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		if c := strings.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		if c := strings.Compare(a.Host, b.Host); c != 0 {
			return c
		}
		return slices.Compare(a.EvidenceIDs, b.EvidenceIDs)
	})
	if len(chains) > maxUnlockedChains {
		chains = chains[:maxUnlockedChains]
	}
	return chains
}

func displayChainHost(host string) string {
	if strings.TrimSpace(host) == "" {
		return "(no host recorded)"
	}
	return host
}
