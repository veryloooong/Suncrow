package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/gorilla/websocket"
)

func TestSharedBrowserBlockedToolNames(t *testing.T) {
	for _, name := range []string{
		"browser_run_code_unsafe",
		"mcp__playwright__browser_run_code_unsafe",
		"browser_file_upload",
		"browser_drop",
	} {
		if !sharedBrowserToolBlocked(name) {
			t.Errorf("blocked tool %q not recognized", name)
		}
	}
	for _, name := range []string{"browser_navigate", "browser_snapshot", "browser_click"} {
		if sharedBrowserToolBlocked(name) {
			t.Errorf("safe tool %q reported blocked", name)
		}
	}
}

func TestCDPOriginPolicy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43210/cdp/x/json/version", nil)
	if !sameOriginOrNoOrigin(req) {
		t.Fatal("non-browser client with no Origin refused")
	}
	req.Header.Set("Origin", "http://127.0.0.1:43210")
	if !sameOriginOrNoOrigin(req) {
		t.Fatal("same-origin page refused")
	}
	req.Header.Set("Origin", "https://evil.example")
	if sameOriginOrNoOrigin(req) {
		t.Fatal("cross-origin page accepted")
	}
	req.Header.Set("Origin", "null")
	if sameOriginOrNoOrigin(req) {
		t.Fatal("null Origin accepted")
	}
}

func TestCDPRevokeClosesActiveSocket(t *testing.T) {
	p2cR, p2cW := io.Pipe()
	c2pR, c2pW := io.Pipe()
	go func() {
		tr := newPipeCDPTransport(c2pW, p2cR)
		for {
			raw, err := tr.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int64  `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(raw, &req) != nil {
				continue
			}
			resp, _ := json.Marshal(map[string]any{"id": req.ID, "result": map[string]any{"ok": true}})
			_ = tr.WriteMessage(resp)
		}
	}()
	b := newSharedBrowser(context.Background(), sharedBrowserConfig{})
	b.conn = newPipeCDP(p2cW, c2pR, nil)
	defer b.conn.Close()
	ep, revoke, err := b.IssueMCPEndpoint("t1/i1")
	if err != nil {
		t.Fatalf("IssueMCPEndpoint: %v", err)
	}
	defer b.cdpProxy.Close()
	ws, _, err := websocket.DefaultDialer.Dial(ep, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer ws.Close()
	if err := ws.WriteJSON(map[string]any{"id": 1, "method": "Browser.getVersion"}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := ws.ReadJSON(&got); err != nil {
		t.Fatalf("read before revoke: %v", err)
	}
	revoke()
	_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := ws.ReadMessage(); err == nil {
		t.Fatal("active CDP WebSocket survived token revocation")
	}
}

func TestCDPDangerousToolRefusedEvenIfWired(t *testing.T) {
	tool := &sharedBrowserTool{b: nil, holder: "t1/i1"}
	tool.CoreTool = actool.Build(actool.Spec{Name: "browser_file_upload", Schema: map[string]any{"type": "object"}})
	res, err := tool.Call(context.Background(), json.RawMessage(`{}`), nil)
	if err != nil || !res.IsError || !strings.Contains(res.Flatten(), "disabled") {
		t.Fatalf("dangerous shared browser tool not refused: err=%v result=%q", err, res.Flatten())
	}
}
