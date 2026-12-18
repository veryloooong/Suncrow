package intercept

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

const (
	// APIDocsGuardEnv controls the stateful API-documentation write gate
	// ("on" by default; "off"/"false"/"0"/"no" disables it).
	APIDocsGuardEnv = "SUNCROW_API_DOCS_GUARD"
	// APIDocsTTLEnv sets how long one API-documentation read keeps the write
	// gate armed for that host and task (integer seconds, default 7200).
	APIDocsTTLEnv = "SUNCROW_API_DOCS_TTL_S"
	// DefaultAPIDocsTTL is 2h: one recon pass that dumped a spec keeps the
	// same host's writes under approval for the rest of a normal test round.
	DefaultAPIDocsTTL      = 2 * time.Hour
	maxAPIDocsTTLSeconds   = 86400
	defaultAPIDocsGuardMsg = "Approval needed: this task read the target's API documentation and this call would change data through that API. A published spec is not permission to mutate it; review the endpoint and payload before approving."
)

// APIDocsMatchTarget is the rule match_target used by the API-documentation
// write gate. The row is never evaluated by the plain rule pass (that pass only
// knows tool_name/tool_input): it carries the pattern that defines what counts
// as a spec endpoint, plus the action, message, priority and timeout the gate
// uses. Because it is an ordinary row, operators can disable it, retune its
// timeout, or delete it from the rules page.
const APIDocsMatchTarget = "api_docs"

// APIDocsGuardEnabled reports whether the stateful API-documentation write gate
// is on (default on).
func APIDocsGuardEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(APIDocsGuardEnv))) {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// APIDocsTTL returns the configured arming window. Invalid values fall back to
// the default instead of disabling the gate.
func APIDocsTTL() time.Duration {
	raw := strings.TrimSpace(os.Getenv(APIDocsTTLEnv))
	if raw == "" {
		return DefaultAPIDocsTTL
	}
	secs, err := strconv.Atoi(raw)
	if err != nil || secs <= 0 || secs > maxAPIDocsTTLSeconds {
		return DefaultAPIDocsTTL
	}
	return time.Duration(secs) * time.Second
}

// apiDocsActorKey scopes the arming state to one task (or, in a chat session,
// one conversation). Without a scope a read in one engagement could gate
// writes in another, so an unscoped call never arms or asks.
func apiDocsActorKey(ctx context.Context) (string, bool) {
	if actor, ok := StatefulActorFromContext(ctx); ok && strings.TrimSpace(actor.TaskID) != "" {
		return "task:" + actor.TaskID, true
	}
	if convID := ConvIDFromContext(ctx); convID != 0 {
		return "conv:" + strconv.FormatInt(convID, 10), true
	}
	return "", false
}

// APIDocsRule returns the enabled api_docs rule and its compiled pattern. It is
// the single source of truth for the gate's pattern, action and timeout.
func (i *Interceptor) APIDocsRule() (db.InterceptRule, *regexp.Regexp, bool) {
	rules, err := i.rules()
	if err != nil {
		return db.InterceptRule{}, nil, false
	}
	for _, r := range rules {
		if r.MatchTarget == APIDocsMatchTarget && r.Enabled && !r.bad && r.re != nil {
			return r.InterceptRule, r.re, true
		}
	}
	return db.InterceptRule{}, nil, false
}

// ObserveAPIDocsCall arms the write gate for the hosts whose API documentation
// this call read. Only a non-mutating call that names a spec endpoint counts:
// enumerating a spec is recon, and a write is what the gate is for.
func (i *Interceptor) ObserveAPIDocsCall(ctx context.Context, toolName string, input json.RawMessage, rendered string) {
	if !APIDocsGuardEnabled() {
		return
	}
	key, ok := apiDocsActorKey(ctx)
	if !ok {
		return
	}
	_, re, ok := i.APIDocsRule()
	if !ok {
		return
	}
	text := rendered
	if strings.TrimSpace(text) == "" {
		text = string(input)
	}
	if text == "" || !re.MatchString(text) {
		return
	}
	hosts, mutating := ClassifyHTTPAction(toolName, input, rendered, "")
	if mutating {
		return
	}
	armed := apiDocsHostsInText(text, re)
	if len(armed) == 0 {
		armed = hosts
	}
	if len(armed) == 0 {
		return
	}
	now := time.Now()
	ttl := APIDocsTTL()
	i.apiDocsMu.Lock()
	defer i.apiDocsMu.Unlock()
	if i.apiDocsSeen == nil {
		i.apiDocsSeen = map[string]time.Time{}
	}
	for k, ts := range i.apiDocsSeen {
		if now.Sub(ts) > ttl {
			delete(i.apiDocsSeen, k)
		}
	}
	for _, h := range armed {
		h = canonicalHost(h)
		if h == "" {
			continue
		}
		i.apiDocsSeen[key+"\x00"+h] = now
	}
}

// APIDocsWriteAsk answers whether this mutating call touches a host whose API
// documentation the same task already read. It returns the api_docs rule's
// decision so the approval record carries a real rule id, name and timeout.
func (i *Interceptor) APIDocsWriteAsk(ctx context.Context, toolName string, input json.RawMessage, rendered string) (Decision, bool) {
	if !APIDocsGuardEnabled() {
		return Decision{}, false
	}
	key, ok := apiDocsActorKey(ctx)
	if !ok {
		return Decision{}, false
	}
	rule, _, ok := i.APIDocsRule()
	if !ok || rule.Action != "ask" && rule.Action != "deny" {
		return Decision{}, false
	}
	hosts, mutating := ClassifyHTTPAction(toolName, input, rendered, "")
	if !mutating || len(hosts) == 0 {
		return Decision{}, false
	}
	now := time.Now()
	ttl := APIDocsTTL()
	i.apiDocsMu.Lock()
	defer i.apiDocsMu.Unlock()
	for _, h := range hosts {
		ts, seen := i.apiDocsSeen[key+"\x00"+canonicalHost(h)]
		if !seen {
			continue
		}
		if now.Sub(ts) > ttl {
			delete(i.apiDocsSeen, key+"\x00"+canonicalHost(h))
			continue
		}
		return apiDocsDecision(rule), true
	}
	return Decision{}, false
}

// apiDocsHostsInText extracts the hosts named by spec URLs in the text. A
// command may touch several hosts; only the ones whose URL is a spec endpoint
// arm the gate.
func apiDocsHostsInText(text string, re *regexp.Regexp) []string {
	var out []string
	for _, raw := range scriptURLRe.FindAllString(text, 16) {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || !re.MatchString(raw) {
			continue
		}
		out = append(out, u.Hostname())
	}
	return out
}

func apiDocsDecision(r db.InterceptRule) Decision {
	msg := r.Message
	if strings.TrimSpace(msg) == "" {
		msg = defaultAPIDocsGuardMsg
	}
	configJSON, _ := json.Marshal(r)
	return Decision{
		RuleName:       r.Name,
		ConfigDigest:   digestInput(configJSON),
		Action:         "ask",
		Message:        msg,
		RuleID:         r.ID,
		TimeoutEnabled: r.TimeoutEnabled,
		TimeoutSeconds: r.TimeoutSeconds,
		TimeoutAction:  r.TimeoutAction,
	}
}

// ClearAPIDocsState drops every armed host. Used by tests.
func (i *Interceptor) ClearAPIDocsState() {
	i.apiDocsMu.Lock()
	defer i.apiDocsMu.Unlock()
	i.apiDocsSeen = nil
}
