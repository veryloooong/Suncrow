package traffic

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"

	"github.com/LCUstiEcho/suncrow/egress"
	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

// TaskMarkerUser is the Proxy-Authorization user for unpaced recording-proxy
// clients (WebFetch, custom HTTP tools) that attribute traffic to a task.
// Local Bash uses egress.PaceUser so the same connection is both paced and
// attributed.
const TaskMarkerUser = "suncrow-task"

func newTaskAuthKey() []byte {
	return []byte(rand.Text())
}

// signTaskID computes a compact HMAC tag binding taskID to this proxy instance.
func (t *Traffic) signTaskID(taskID string) string {
	if t == nil || len(t.taskAuthKey) == 0 || taskID == "" {
		return ""
	}
	mac := hmac.New(sha256.New, t.taskAuthKey)
	_, _ = mac.Write([]byte(taskID))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:16])
}

// TaskProxyURL returns rawURL with per-task HMAC-authenticated proxy userinfo
// so connections to the recording proxy carry a verified task id. When paced
// is true, egress.PaceUser is used so the proxy also paces the connection;
// when false, TaskMarkerUser is used. rawURL is returned unchanged if it
// cannot be parsed, already carries userinfo, or taskID is invalid.
func (t *Traffic) TaskProxyURL(rawURL, taskID string, paced bool) string {
	if t == nil || len(t.taskAuthKey) == 0 {
		return rawURL
	}
	rawTaskID := taskID
	taskID = normalizeTaskID(rawTaskID)
	if taskID == "" || taskID != rawTaskID {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.User != nil {
		return rawURL
	}
	user := TaskMarkerUser
	if paced {
		user = egress.PaceUser
	}
	u.User = url.UserPassword(user, taskID+"."+t.signTaskID(taskID))
	return u.String()
}

// verifyTaskAttribution extracts and verifies a task id from a Basic
// Proxy-Authorization header minted by TaskProxyURL. Invalid, forged, or
// unattributed credentials return "".
func (t *Traffic) verifyTaskAttribution(proxyAuthorization string) string {
	if t == nil || len(t.taskAuthKey) == 0 {
		return ""
	}
	user, pass, ok := basicProxyCredentials(proxyAuthorization)
	if !ok || (user != egress.PaceUser && user != TaskMarkerUser) {
		return ""
	}
	dot := strings.LastIndexByte(pass, '.')
	if dot <= 0 || dot >= len(pass)-1 {
		return ""
	}
	rawTaskID := pass[:dot]
	taskID := normalizeTaskID(rawTaskID)
	if taskID == "" || taskID != rawTaskID {
		return ""
	}
	want := t.signTaskID(taskID)
	if want == "" || subtle.ConstantTimeCompare([]byte(pass[dot+1:]), []byte(want)) != 1 {
		return ""
	}
	return taskID
}

func basicProxyCredentials(proxyAuthorization string) (user, pass string, ok bool) {
	scheme, enc, ok := strings.Cut(strings.TrimSpace(proxyAuthorization), " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return "", "", false
	}
	dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return "", "", false
	}
	user, pass, ok = strings.Cut(string(dec), ":")
	return user, pass, ok
}

// normalizeTaskID returns the canonical decimal positive task id, or "".
func normalizeTaskID(raw string) string {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func flowClientConn(f *mproxy.Flow) *mproxy.ClientConn {
	if f == nil || f.ConnContext == nil {
		return nil
	}
	return f.ConnContext.ClientConn
}

// taskIDForConn returns the task attributed to a client connection, or "".
func (t *Traffic) taskIDForConn(c *mproxy.ClientConn) string {
	if t == nil || c == nil {
		return ""
	}
	if v, ok := t.connTasks.Load(c.Id); ok {
		if id, _ := v.(string); id != "" {
			return id
		}
	}
	return ""
}

// rememberFlowTask captures the connection's task id on the flow at request
// time, so a response recorded after the client disconnects keeps it.
func (t *Traffic) rememberFlowTask(f *mproxy.Flow) {
	if t == nil || f == nil {
		return
	}
	// A TLS WebSocket handshake flow is discarded by go-mitmproxy, which creates
	// a new flow for the stream and fires no Response/RequestError for the
	// handshake on failure. The stream inherits the connection's task instead.
	if f.ConnContext != nil && f.ConnContext.ClientConn != nil && f.ConnContext.ClientConn.Tls &&
		f.Request != nil && strings.EqualFold(strings.TrimSpace(f.Request.Header.Get("Upgrade")), "websocket") {
		return
	}
	if id := t.taskIDForConn(flowClientConn(f)); id != "" {
		t.flowTasks.Store(keyOf(f), id)
	}
}

// takeFlowTaskID returns and forgets the task id captured for this flow,
// falling back to the live connection attribution when it was not captured.
func (t *Traffic) takeFlowTaskID(f *mproxy.Flow) string {
	if t == nil || f == nil {
		return ""
	}
	if v, ok := t.flowTasks.LoadAndDelete(keyOf(f)); ok {
		if id, _ := v.(string); id != "" {
			return id
		}
	}
	return t.taskIDForConn(flowClientConn(f))
}

// forgetFlowTask drops any task id captured for a flow that ends without a
// recorded exchange (transport error, streamed large response, incomplete).
func (t *Traffic) forgetFlowTask(f *mproxy.Flow) {
	if t != nil && f != nil {
		t.flowTasks.Delete(keyOf(f))
	}
}
