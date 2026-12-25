package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

func TestCDPInteractiveActionsMockServer(t *testing.T) {
	var mu sync.Mutex
	var calls []map[string]any
	jpegB64 := base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10})
	historyIdx := 1

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if json.Unmarshal(raw, &req) != nil {
				continue
			}
			mu.Lock()
			calls = append(calls, map[string]any{"method": req.Method, "params": req.Params})
			mu.Unlock()

			switch req.Method {
			case "Page.navigate":
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"frameId": "f1"}})
				_ = conn.WriteJSON(map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
			case "Runtime.evaluate":
				_ = conn.WriteJSON(map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"result": map[string]any{
							"value": map[string]any{
								"url":   "https://example.com/app",
								"title": "Example App",
							},
						},
					},
				})
			case "Page.captureScreenshot":
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{"data": jpegB64}})
			case "Page.getNavigationHistory":
				_ = conn.WriteJSON(map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"currentIndex": historyIdx,
						"entries": []map[string]any{
							{"id": 10, "url": "https://example.com/prev", "title": "Prev"},
							{"id": 11, "url": "https://example.com/app", "title": "Example App"},
							{"id": 12, "url": "https://example.com/next", "title": "Next"},
						},
					},
				})
			case "Page.navigateToHistoryEntry":
				if idVal, ok := req.Params["entryId"].(float64); ok {
					switch int(idVal) {
					case 10:
						historyIdx = 0
					case 11:
						historyIdx = 1
					case 12:
						historyIdx = 2
					}
				}
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			default:
				_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			}
		}
	}))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	mgr := &browserAgentManager{}
	defer mgr.executeAction(context.Background(), browserActionRequest{Action: "close"})

	// 1. status before session starts does not launch browser
	st := mgr.executeAction(context.Background(), browserActionRequest{Action: "status"})
	if !st.OK || st.Running {
		t.Fatalf("expected OK and Running=false before start, got %+v", st)
	}

	// 2. navigate with JPEG frame
	nav := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "navigate",
		URL:    "https://example.com/app",
		Format: "jpeg",
		WSURL:  wsURL,
	})
	if !nav.OK || !nav.Running || nav.Seq == 0 || nav.Format != "jpeg" || nav.Screenshot == "" || nav.Title != "Example App" {
		t.Fatalf("unexpected navigate result: %+v", nav)
	}
	prevSeq := nav.Seq

	// 3. mouse_click
	clk := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "mouse_click",
		X:      240,
		Y:      180,
		WSURL:  wsURL,
	})
	if !clk.OK || clk.Seq <= prevSeq || clk.Screenshot == "" || clk.Format != "jpeg" {
		t.Fatalf("unexpected mouse_click result: %+v", clk)
	}
	prevSeq = clk.Seq

	// 4. scroll
	scr := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "scroll",
		X:      300,
		Y:      200,
		DeltaY: 160,
		WSURL:  wsURL,
	})
	if !scr.OK || scr.Seq <= prevSeq {
		t.Fatalf("unexpected scroll result: %+v", scr)
	}
	prevSeq = scr.Seq

	// 5. key printable text + Enter
	txt := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "key",
		Text:   "hello",
		WSURL:  wsURL,
	})
	if !txt.OK || txt.Seq <= prevSeq {
		t.Fatalf("unexpected key text result: %+v", txt)
	}
	ent := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "key",
		Key:    "Enter",
		WSURL:  wsURL,
	})
	if !ent.OK || ent.Seq <= txt.Seq {
		t.Fatalf("unexpected key Enter result: %+v", ent)
	}

	// 6. resize to mobile
	rsz := mgr.executeAction(context.Background(), browserActionRequest{
		Action: "resize",
		Width:  390,
		Height: 844,
		WSURL:  wsURL,
	})
	if !rsz.OK || rsz.ViewportW != 390 || rsz.ViewportH != 844 {
		t.Fatalf("unexpected resize result: %+v", rsz)
	}

	// 7. back / forward / reload
	bk := mgr.executeAction(context.Background(), browserActionRequest{Action: "back", WSURL: wsURL})
	if !bk.OK {
		t.Fatalf("back failed: %+v", bk)
	}
	fw := mgr.executeAction(context.Background(), browserActionRequest{Action: "forward", WSURL: wsURL})
	if !fw.OK {
		t.Fatalf("forward failed: %+v", fw)
	}
	rl := mgr.executeAction(context.Background(), browserActionRequest{Action: "reload", WSURL: wsURL})
	if !rl.OK {
		t.Fatalf("reload failed: %+v", rl)
	}

	// 8. verify CDP method payloads dispatched
	mu.Lock()
	var sawMoved, sawPressed, sawReleased, sawWheel, sawInsertText, sawEnterKey, sawMobileResize, sawHistNav, sawReload bool
	for _, c := range calls {
		m, _ := c["method"].(string)
		p, _ := c["params"].(map[string]any)
		switch m {
		case "Input.dispatchMouseEvent":
			typ, _ := p["type"].(string)
			if typ == "mouseMoved" && p["x"] == float64(240) && p["y"] == float64(180) {
				sawMoved = true
			}
			if typ == "mousePressed" && p["x"] == float64(240) && p["y"] == float64(180) {
				sawPressed = true
			}
			if typ == "mouseReleased" && p["x"] == float64(240) && p["y"] == float64(180) {
				sawReleased = true
			}
			if typ == "mouseWheel" && p["deltaY"] == float64(160) {
				sawWheel = true
			}
		case "Input.insertText":
			if p["text"] == "hello" {
				sawInsertText = true
			}
		case "Input.dispatchKeyEvent":
			if p["key"] == "Enter" && p["windowsVirtualKeyCode"] == float64(13) {
				sawEnterKey = true
			}
		case "Emulation.setDeviceMetricsOverride":
			if p["width"] == float64(390) && p["mobile"] == true {
				sawMobileResize = true
			}
		case "Page.navigateToHistoryEntry":
			sawHistNav = true
		case "Page.reload":
			sawReload = true
		}
	}
	mu.Unlock()
	if !sawMoved || !sawPressed || !sawReleased || !sawWheel || !sawInsertText || !sawEnterKey || !sawMobileResize || !sawHistNav || !sawReload {
		t.Fatalf("missing CDP calls: moved=%v pressed=%v released=%v wheel=%v insertText=%v enterKey=%v mobileResize=%v histNav=%v reload=%v",
			sawMoved, sawPressed, sawReleased, sawWheel, sawInsertText, sawEnterKey, sawMobileResize, sawHistNav, sawReload)
	}

	// 9. close resets Running
	cl := mgr.executeAction(context.Background(), browserActionRequest{Action: "close"})
	if !cl.OK || cl.Running {
		t.Fatalf("expected closed Running=false, got %+v", cl)
	}
	stAfter := mgr.executeAction(context.Background(), browserActionRequest{Action: "status"})
	if !stAfter.OK || stAfter.Running {
		t.Fatalf("expected status Running=false after close, got %+v", stAfter)
	}
}
