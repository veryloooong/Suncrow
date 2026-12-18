package traffic

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LCUstiEcho/suncrow/egress"
	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

func TestCitedExchangeIDs(t *testing.T) {
	const (
		ownID  = "1700000000-0001"
		longID = "1700000000-12345"
		harID  = "har-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		badHAR = "har-0123456789abcdef"
	)
	got := CitedExchangeIDs("see " + ownID + "," + longID + ", again " + ownID + ", plus traffic_" + harID + " and " + harID + "; ignore " + badHAR + ", 170000000-0001 and x" + ownID + " and " + ownID + "y")
	want := []string{ownID, longID, harID}
	if len(got) != len(want) {
		t.Fatalf("CitedExchangeIDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("CitedExchangeIDs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := CitedExchangeIDs("no traffic reference here"); got != nil {
		t.Fatalf("CitedExchangeIDs without ids = %v", got)
	}
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func TestTaskProxyURLAndVerification(t *testing.T) {
	tr, _ := openTraffic(t)
	other, _ := openTraffic(t)
	const proxyURL = "http://127.0.0.1:8788"

	marked := tr.TaskProxyURL(proxyURL, "42", false)
	u, err := url.Parse(marked)
	if err != nil {
		t.Fatal(err)
	}
	if u.User == nil || u.User.Username() != TaskMarkerUser {
		t.Fatalf("unpaced userinfo = %v, want user %q", u.User, TaskMarkerUser)
	}
	pass, _ := u.User.Password()
	if !strings.HasPrefix(pass, "42.") {
		t.Fatalf("unpaced password %q, want task prefix", pass)
	}
	auth := basicAuth(TaskMarkerUser, pass)
	if got := tr.verifyTaskAttribution(auth); got != "42" {
		t.Fatalf("verify own attribution = %q, want 42", got)
	}
	if got := other.verifyTaskAttribution(auth); got != "" {
		t.Fatalf("other proxy key accepted attribution: %q", got)
	}
	tampered := strings.Replace(pass, "42.", "41.", 1)
	if got := tr.verifyTaskAttribution(basicAuth(TaskMarkerUser, tampered)); got != "" {
		t.Fatalf("tampered task id accepted: %q", got)
	}
	if got := tr.verifyTaskAttribution(basicAuth("other-user", pass)); got != "" {
		t.Fatalf("wrong proxy user accepted: %q", got)
	}
	if got := tr.verifyTaskAttribution(basicAuth(TaskMarkerUser, "42")); got != "" {
		t.Fatalf("missing signature accepted: %q", got)
	}

	paced := tr.TaskProxyURL(proxyURL, "43", true)
	pu, err := url.Parse(paced)
	if err != nil {
		t.Fatal(err)
	}
	if pu.User == nil || pu.User.Username() != egress.PaceUser {
		t.Fatalf("paced userinfo = %v, want user %q", pu.User, egress.PaceUser)
	}
	pacedPass, _ := pu.User.Password()
	pacedAuth := basicAuth(egress.PaceUser, pacedPass)
	if !egress.IsPaceMarker(pacedAuth) {
		t.Fatal("paced signed URL no longer recognized as pace marker")
	}
	if got := tr.verifyTaskAttribution(pacedAuth); got != "43" {
		t.Fatalf("verify paced attribution = %q, want 43", got)
	}

	for _, id := range []string{"", "0", "-1", "abc", "042", "999999999999999999999999"} {
		if got := tr.TaskProxyURL(proxyURL, id, false); got != proxyURL {
			t.Errorf("TaskProxyURL(%q) = %q, want unchanged", id, got)
		}
	}
	for _, raw := range []string{"", "http://u:p@127.0.0.1:8788", "127.0.0.1:8788", "://bad"} {
		if got := tr.TaskProxyURL(raw, "42", false); got != raw {
			t.Errorf("TaskProxyURL(%q) = %q, want unchanged", raw, got)
		}
	}
	var nilTraffic *Traffic
	if got := nilTraffic.TaskProxyURL(proxyURL, "42", false); got != proxyURL {
		t.Fatalf("nil Traffic signed URL: %q", got)
	}
	if got := nilTraffic.verifyTaskAttribution(auth); got != "" {
		t.Fatalf("nil Traffic verified attribution: %q", got)
	}
}

func TestTLSWebSocketHandshakeDoesNotRetainFlowTask(t *testing.T) {
	tr, _ := openTraffic(t)
	marked := tr.TaskProxyURL("http://127.0.0.1:8788", "42", false)
	u, err := url.Parse(marked)
	if err != nil {
		t.Fatal(err)
	}
	pass, _ := u.User.Password()
	auth := basicAuth(u.User.Username(), pass)
	cc := &mproxy.ClientConn{Tls: true}
	sink := tr.proxy.Addons[0].(*sink)
	newFlow := func(upgrade string) *mproxy.Flow {
		h := make(http.Header)
		h.Set("Proxy-Authorization", auth)
		if upgrade != "" {
			h.Set("Upgrade", upgrade)
		}
		return &mproxy.Flow{
			ConnContext: &mproxy.ConnContext{ClientConn: cc},
			Request:     &mproxy.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "https", Host: "ws.example"}, Header: h},
		}
	}

	ws := newFlow("websocket")
	sink.Requestheaders(ws)
	if got := tr.taskIDForConn(cc); got != "42" {
		t.Fatalf("connection task = %q, want 42", got)
	}
	if _, ok := tr.flowTasks.Load(keyOf(ws)); ok {
		t.Fatal("discarded TLS WebSocket handshake flow retained a task entry")
	}

	plain := newFlow("")
	sink.Requestheaders(plain)
	if v, ok := tr.flowTasks.Load(keyOf(plain)); !ok || v.(string) != "42" {
		t.Fatalf("normal TLS flow task = %v, %v; want 42", v, ok)
	}
}

func TestExchangeExistsForTask(t *testing.T) {
	tr, _ := openTraffic(t)
	insert := func(id, taskID string) {
		t.Helper()
		if _, err := tr.DB().Exec(`INSERT INTO exchanges(id,ts,host,method,url_template,url,status,content_type,req_len,resp_len,path,task_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, 1700000000, "task.example", "GET", "/", "https://task.example/", 200, "text/plain", 0, 2, "", taskID); err != nil {
			t.Fatal(err)
		}
	}
	insert("1700000000-0001", "42")
	insert("1700000000-0002", "7")
	insert("1700000000-0003", "")

	ctx := context.Background()
	for _, c := range []struct {
		name   string
		taskID int64
		id     string
		want   bool
	}{
		{"own", 42, "1700000000-0001", true},
		{"cross task", 42, "1700000000-0002", false},
		{"unowned", 42, "1700000000-0003", false},
		{"missing", 42, "1700000000-9999", false},
		{"zero task", 0, "1700000000-0001", false},
		{"negative task", -1, "1700000000-0001", false},
	} {
		ok, err := tr.ExchangeExistsForTask(ctx, c.taskID, c.id)
		if err != nil || ok != c.want {
			t.Errorf("%s: ExchangeExistsForTask = %v, %v; want %v, nil", c.name, ok, err, c.want)
		}
	}
	var nilTraffic *Traffic
	if ok, err := nilTraffic.ExchangeExistsForTask(ctx, 42, "1700000000-0001"); err == nil || ok {
		t.Fatalf("nil Traffic = %v, %v; want false, error", ok, err)
	}
	closed, _ := openTraffic(t)
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	if ok, err := closed.ExchangeExistsForTask(ctx, 42, "1700000000-0001"); err == nil || ok {
		t.Fatalf("closed store = %v, %v; want false, error", ok, err)
	}
}

func TestTaskAttributionThroughProxy(t *testing.T) {
	prev := egress.CurrentProfile()
	t.Cleanup(func() { egress.SetProfile(prev) })
	egress.SetProfile(egress.Profile{Name: "off"})

	var leaked atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			leaked.Add(1)
		}
		_, _ = w.Write([]byte("ok"))
	})
	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)
	tlsSrv := httptest.NewTLSServer(handler)
	t.Cleanup(tlsSrv.Close)
	tlsURL := strings.Replace(tlsSrv.URL, "127.0.0.1", "localhost", 1)

	tr, _, proxyURL := startProxy(t)
	signed := proxyClient(t, tr, tr.TaskProxyURL(proxyURL, "42", false))
	get(t, signed, plain.URL+"/plain")
	get(t, signed, tlsURL+"/secure-one")
	get(t, signed, tlsURL+"/secure-two")

	paced := proxyClient(t, tr, tr.TaskProxyURL(proxyURL, "43", true))
	get(t, paced, tlsURL+"/paced")

	unmarked := proxyClient(t, tr, proxyURL)
	get(t, unmarked, plain.URL+"/unowned")

	deadline := time.Now().Add(3 * time.Second)
	for {
		var total int
		if err := tr.DB().QueryRow(`SELECT COUNT(*) FROM exchanges`).Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("recorded %d exchanges, want 5", total)
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, c := range []struct {
		path   string
		taskID string
	}{
		{"/plain", "42"},
		{"/secure-one", "42"},
		{"/secure-two", "42"},
		{"/paced", "43"},
		{"/unowned", ""},
	} {
		var got string
		if err := tr.DB().QueryRow(`SELECT task_id FROM exchanges WHERE url LIKE ?`, "%"+c.path).Scan(&got); err != nil {
			t.Fatalf("read %s task_id: %v", c.path, err)
		}
		if got != c.taskID {
			t.Errorf("%s task_id = %q, want %q", c.path, got, c.taskID)
		}
	}
	if leaked.Load() != 0 {
		t.Fatalf("Proxy-Authorization reached the target %d time(s)", leaked.Load())
	}
	rows, err := tr.DB().Query(`SELECT req_head FROM exchange_bodies`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var reqHead string
		if err := rows.Scan(&reqHead); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(reqHead), "proxy-authorization") {
			t.Fatalf("Proxy-Authorization persisted in recorded request: %q", reqHead)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestExchangesTaskIDMigration(t *testing.T) {
	dir := t.TempDir()
	indexDir := filepath.Join(dir, "_index")
	if err := os.MkdirAll(indexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy, err := sql.Open("sqlite", "file:"+filepath.Join(indexDir, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE exchanges (
  id TEXT PRIMARY KEY, ts INTEGER, host TEXT, method TEXT, url_template TEXT,
  url TEXT, status INTEGER, content_type TEXT, req_len INTEGER, resp_len INTEGER, path TEXT
)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO exchanges(id,ts,host,method,url_template,url,status,content_type,req_len,resp_len,path)
VALUES('1700000000-0001',1700000000,'legacy.example','GET','/','https://legacy.example/',200,'text/plain',0,2,'')`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	tr, err := Open(dir, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	var hasTaskID bool
	rows, err := tr.DB().Query(`PRAGMA table_info(exchanges)`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		if name == "task_id" {
			hasTaskID = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !hasTaskID {
		t.Fatal("migrated exchanges table has no task_id column")
	}
	var idx int
	if err := tr.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_ex_task_ts'`).Scan(&idx); err != nil || idx != 1 {
		t.Fatalf("idx_ex_task_ts count=%d err=%v, want 1", idx, err)
	}
	var oldTaskID string
	if err := tr.DB().QueryRow(`SELECT task_id FROM exchanges WHERE id='1700000000-0001'`).Scan(&oldTaskID); err != nil || oldTaskID != "" {
		t.Fatalf("legacy row task_id=%q err=%v, want empty", oldTaskID, err)
	}
	if _, err := tr.DB().Exec(`INSERT INTO exchanges(id,ts,host,method,url_template,url,status,content_type,req_len,resp_len,path,task_id)
VALUES('1700000000-0002',1700000000,'migrated.example','GET','/','https://migrated.example/',200,'text/plain',0,2,'','42')`); err != nil {
		t.Fatalf("insert with task_id after migration: %v", err)
	}
	ok, err := tr.ExchangeExistsForTask(context.Background(), 42, "1700000000-0002")
	if err != nil || !ok {
		t.Fatalf("migrated store ownership lookup = %v, %v; want true, nil", ok, err)
	}
}

func TestTrafficArchivePreservesTaskID(t *testing.T) {
	src, err := Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	const (
		id   = "1700000000-0042"
		host = "archive-task.example"
	)
	if _, err := src.DB().Exec(`INSERT INTO exchanges(id,ts,host,method,url_template,url,status,content_type,req_len,resp_len,path,task_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, 1700000000, host, "GET", "/", "https://"+host+"/", 200, "text/plain", 0, 2, "", "42"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB().Exec(`INSERT INTO exchange_bodies(id,req_head,req_body,resp_head,resp_body)
VALUES(?,?,?,?,?)`, id, "GET / HTTP/1.1\nHost: "+host, []byte{}, "HTTP/1.1 200 OK", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	archiveDir := filepath.Join(t.TempDir(), "traffic")
	if n, err := src.ExportHosts([]string{host}, archiveDir); err != nil || n != 1 {
		t.Fatalf("ExportHosts = %d, %v", n, err)
	}
	dst, err := Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if n, err := dst.ImportArchive(archiveDir); err != nil || n != 1 {
		t.Fatalf("ImportArchive = %d, %v", n, err)
	}
	var taskID string
	if err := dst.DB().QueryRow(`SELECT task_id FROM exchanges WHERE id=?`, id).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	if taskID != "42" {
		t.Fatalf("restored task_id = %q, want 42", taskID)
	}
}
