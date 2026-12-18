package traffic

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

func recordTestFlow(t *testing.T, tr *Traffic, method, rawURL string, reqHeaders, respHeaders map[string]string, reqBody, respBody string) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	reqH := http.Header{}
	for k, v := range reqHeaders {
		reqH.Set(k, v)
	}
	respH := http.Header{"Content-Type": []string{"application/json"}}
	for k, v := range respHeaders {
		respH.Set(k, v)
	}
	status := 200
	if s := respHeaders["Status"]; s != "" {
		status = 0
		for _, c := range s {
			status = status*10 + int(c-'0')
		}
		delete(respH, "Status")
	}
	f := &mproxy.Flow{
		Request:  &mproxy.Request{Method: method, URL: u, Proto: "HTTP/1.1", Header: reqH, Body: []byte(reqBody)},
		Response: &mproxy.Response{StatusCode: status, Header: respH, Body: []byte(respBody)},
	}
	tr.record(f)
}

func exchangeIDs(t *testing.T, tr *Traffic) []string {
	t.Helper()
	rows, err := tr.DB().Query(`SELECT id FROM exchanges ORDER BY ts, rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestSurfaceAndAISurface(t *testing.T) {
	tr, _ := openTraffic(t)
	recordTestFlow(t, tr, "POST", "http://api.example.test/v1/chat/completions?q=SECRETQUERY",
		map[string]string{"Authorization": "Bearer sk-test-secret-value-1234567890"},
		nil, `{"model":"gpt-4o-mini","messages":[{"role":"user","content":"hi"}],"tools":[{"function":{"name":"lookup_user","parameters":{"type":"object"}}}]}`,
		`{"model":"gpt-4o-mini","choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	recordTestFlow(t, tr, "POST", "http://api.example.test/v1/orders?dry=1",
		map[string]string{"Content-Type": "application/json", "X-API-Key": "key-abcdef123456"},
		nil, `{"customer_id": 42, "note":"not-a-secret"}`, `{"id":"ord_abc12345","status":"new"}`)

	surface, err := tr.Surface(context.Background(), "api.example.test", 10)
	if err != nil {
		t.Fatal(err)
	}
	if surface.RouteCount != 2 {
		t.Fatalf("routes = %d, want 2: %+v", surface.RouteCount, surface.Routes)
	}
	for _, r := range surface.Routes {
		if strings.Contains(r.Template, "SECRETQUERY") || strings.Contains(r.Template, "key-abcdef") {
			t.Fatalf("surface leaked a value: %+v", r)
		}
	}
	if strings.Contains(surface.Routes[0].SampleID+strings.Join(surface.Routes[0].QueryParams, ","), "SECRETQUERY") {
		t.Fatalf("query value leaked into surface: %+v", surface.Routes[0])
	}

	ai, err := tr.AISurface(context.Background(), "api.example.test", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ai.Endpoints) == 0 || !strings.Contains(strings.Join(ai.Endpoints[0].Categories, ","), "llm_chat") {
		t.Fatalf("AI surface missed chat endpoint: %+v", ai)
	}
	if len(ai.ObservedModels) == 0 || ai.ObservedModels[0] != "gpt-4o-mini" {
		t.Fatalf("models = %v, want gpt-4o-mini", ai.ObservedModels)
	}
	if len(ai.ObservedTools) == 0 || ai.ObservedTools[0] != "lookup_user" {
		t.Fatalf("tools = %v, want lookup_user", ai.ObservedTools)
	}
}

func TestSignalsAccessGapsAndBlindDiff(t *testing.T) {
	tr, _ := openTraffic(t)
	recordTestFlow(t, tr, "GET", "http://app.example.test/api/profile?id=1001",
		map[string]string{"Origin": "https://evil.example", "Cookie": "session=alice-session"},
		map[string]string{"Access-Control-Allow-Origin": "https://evil.example", "Access-Control-Allow-Credentials": "true",
			"Set-Cookie": "session=alice-session; Path=/"},
		"", `{"ok":true,"q":"hello"}`)
	recordTestFlow(t, tr, "GET", "http://app.example.test/api/orders?id=2001",
		map[string]string{"Cookie": "session=bob-session"}, nil, "", `{"ok":true}`)
	recordTestFlow(t, tr, "GET", "http://app.example.test/api/admin",
		map[string]string{"Authorization": "Bearer token-aaa"},
		map[string]string{"Status": "401"}, "", `{"error":"denied"}`)

	signals, err := tr.SignalsWithOptions(context.Background(), SignalOptions{Host: "app.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, s := range signals.Signals {
		kinds[s.Kind] = true
		if strings.Contains(s.Detail, "alice-session") || strings.Contains(s.Key, "alice-session") {
			t.Fatalf("signal leaked cookie value: %+v", s)
		}
	}
	if !kinds["cors_misconfig"] || !kinds["cookie_flags"] {
		t.Fatalf("missing expected passive signals: %+v", signals.Signals)
	}

	gaps, err := tr.AccessGaps(context.Background(), SignalOptions{Host: "app.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	gapKinds := map[string]bool{}
	for _, s := range gaps.Signals {
		gapKinds[s.Kind] = true
		if strings.Contains(s.Template+s.Detail+s.Context, "token-aaa") {
			t.Fatalf("access gap leaked credential: %+v", s)
		}
	}
	if !gapKinds["access_single_identity"] || !gapKinds["access_refused_only"] {
		t.Fatalf("missing access gaps: %+v", gaps.Signals)
	}

	ids := exchangeIDs(t, tr)
	diff, err := tr.DiffBlind(context.Background(), BlindDiffRequest{
		BaselineIDs: ids[:1], ProbeIDs: ids[1:2], FalseIDs: ids[:1],
	})
	if err != nil {
		t.Fatal(err)
	}
	if diff.Boolean == nil {
		t.Fatalf("expected boolean oracle result: %+v", diff)
	}
}

func TestObjectFlowAndIdentityDiff(t *testing.T) {
	tr, _ := openTraffic(t)
	recordTestFlow(t, tr, "POST", "http://api.example.test/v1/orders",
		map[string]string{"Authorization": "Bearer alice-token"},
		map[string]string{"Status": "201", "Location": "/v1/orders/ord_abc12345"},
		`{"item":"book"}`, `{"id":"ord_abc12345","owner":"alice","status":"new"}`)
	recordTestFlow(t, tr, "GET", "http://api.example.test/v1/orders/ord_abc12345",
		map[string]string{"Authorization": "Bearer bob-token"},
		nil, "", `{"id":"ord_abc12345","owner":"bob","status":"new"}`)
	recordTestFlow(t, tr, "GET", "http://api.example.test/v1/orders/ord_abc12345",
		map[string]string{"Authorization": "Bearer carol-token"},
		map[string]string{"Status": "403"}, "", `{"error":"forbidden"}`)

	flow, err := tr.ObjectFlow(context.Background(), "api.example.test", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(flow.Candidates) == 0 || flow.Candidates[0].Kind != "cross_actor_2xx_overlap" {
		t.Fatalf("missing cross-actor overlap: %+v", flow)
	}
	if flow.Candidates[0].ProducerSampleID == flow.Candidates[0].ConsumerSampleID {
		t.Fatalf("candidate used the same exchange: %+v", flow.Candidates[0])
	}

	ids := exchangeIDs(t, tr)
	ident, err := tr.DiffIdentity(context.Background(), ids[0], ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if ident.Credentials != "different" || ident.BodyEqual == nil || *ident.BodyEqual {
		t.Fatalf("unexpected identity diff: %+v", ident)
	}
	if len(ident.ChangedJSONFields) == 0 || !strings.Contains(strings.Join(ident.ChangedJSONFields, ","), "owner") {
		t.Fatalf("changed fields = %v, want owner path", ident.ChangedJSONFields)
	}
}

func TestIdentityDiffUnreadableBodyIsUnknown(t *testing.T) {
	tr, _ := openTraffic(t)
	recordTestFlow(t, tr, "GET", "http://api.example.test/v1/orders/1",
		map[string]string{"Authorization": "Bearer alice-token"}, nil, "", `{"id":1,"owner":"alice"}`)
	recordTestFlow(t, tr, "GET", "http://api.example.test/v1/orders/1",
		map[string]string{"Authorization": "Bearer bob-token"}, nil, "", `{"id":1,"owner":"bob"}`)
	ids := exchangeIDs(t, tr)
	blob := strings.Repeat("a", 64)
	if _, err := tr.DB().Exec(`UPDATE exchange_bodies SET resp_blob=?, resp_body=NULL WHERE id=?`, blob, ids[1]); err != nil {
		t.Fatal(err)
	}
	diff, err := tr.DiffIdentity(context.Background(), ids[0], ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if diff.BodyEqual != nil {
		t.Fatalf("unreadable body must not compare equal/unequal: %+v", diff)
	}
	if !strings.Contains(strings.Join(diff.Limitations, "\n"), "blob body unavailable") {
		t.Fatalf("missing body limitation: %+v", diff.Limitations)
	}
}

func TestObjectFlowNumericID(t *testing.T) {
	tr, _ := openTraffic(t)
	recordTestFlow(t, tr, "GET", "http://api.example.test/api/items?page=1",
		map[string]string{"Authorization": "Bearer alice-token"}, nil, "", `{"items":[{"id":4242,"name":"widget"}]}`)
	recordTestFlow(t, tr, "GET", "http://api.example.test/api/items/4242",
		map[string]string{"Authorization": "Bearer alice-token"}, nil, "", `{"id":4242,"name":"widget"}`)
	recordTestFlow(t, tr, "GET", "http://api.example.test/api/items/4242",
		map[string]string{"Authorization": "Bearer bob-token"}, nil, "", `{"id":4242,"name":"widget"}`)
	flow, err := tr.ObjectFlow(context.Background(), "api.example.test", 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range flow.Candidates {
		if c.IDKind == "numeric" && c.Kind == "cross_actor_2xx_overlap" && strings.Contains(c.ConsumerRoute, "/api/items") {
			found = true
		}
	}
	if !found {
		t.Fatalf("numeric object flow not detected: %+v", flow.Candidates)
	}
}
