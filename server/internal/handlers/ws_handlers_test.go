package handlers_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"

	"github.com/gorilla/websocket"
)

// wsURL converts an http(s) test-server URL + path into a ws:// dial URL.
func wsURL(base, path string) string {
	return "ws" + strings.TrimPrefix(base, "http") + path
}

func TestRunEventsWS(t *testing.T) {
	h := newHarness(t)
	h.db.Create(&models.Run{ID: "rw", Status: "running", StartedAt: time.Now(), Graph: models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}},
	}})
	srv := httptest.NewServer(h.r)
	defer srv.Close()

	c, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/api/runs/rw/events"), h.wsHeader())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	// First frame is the snapshot.
	_, msg, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "snapshot") {
		t.Fatalf("snapshot frame: %v %s", err, msg)
	}
	// A broker publish is forwarded to the socket as the next frame.
	h.h.Eng.Broker().Publish("rw", []byte(`{"type":"state","nodeId":"in"}`))
	_, msg2, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(msg2), "state") {
		t.Fatalf("broker frame: %v %s", err, msg2)
	}
}

// Snapshot uses the same runDetailDTO as GetRun, so it must carry the run title
// and must not blank it after connect.
func TestRunEventsWSSnapshotIncludesTitle(t *testing.T) {
	h := newHarness(t)
	if err := h.db.Create(&models.Run{
		ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{Owner: "admin", NodeID: "in"}, ID: "rw-title", WorkflowID: "wf-self", WorkflowName: "自我迭代",
		Title: "这个行高有点高了", Status: "running", StartedAt: time.Now(),
		Graph: models.Graph{Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}}},
	}).Error; err != nil {
		t.Fatalf("seed run: %v", err)
	}
	srv := httptest.NewServer(h.r)
	defer srv.Close()

	c, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/api/runs/rw-title/events"), h.wsHeader())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("snapshot frame: %v", err)
	}
	var frame struct {
		Type string         `json:"type"`
		Run  map[string]any `json:"run"`
	}
	if err := json.Unmarshal(msg, &frame); err != nil {
		t.Fatalf("decode snapshot: %v %s", err, msg)
	}
	if frame.Type != "snapshot" {
		t.Fatalf("type=%q want snapshot", frame.Type)
	}
	if frame.Run["title"] != "这个行高有点高了" {
		t.Fatalf("snapshot run.title=%v", frame.Run["title"])
	}
	if frame.Run["workflowName"] != "自我迭代" {
		t.Fatalf("snapshot workflowName=%v", frame.Run["workflowName"])
	}
	if _, ok := frame.Run["workflowSession"].(map[string]any); !ok {
		t.Fatalf("missing workflow session: %+v", frame.Run)
	}

	detail := h.do("GET", "/api/runs/rw-title", nil)
	if detail.Code != 200 {
		t.Fatalf("get run: %d %s", detail.Code, detail.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(detail.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["title"] != frame.Run["title"] {
		t.Fatalf("GetRun title=%v snapshot title=%v", got["title"], frame.Run["title"])
	}
	if _, ok := got["workflowSession"].(map[string]any); !ok {
		t.Fatal("GET run omitted workflow session")
	}
}

func TestSandboxTerminalWS(t *testing.T) {
	h := newHarness(t)
	h.db.Create(&models.Sandbox{Name: "grasp-sb-tw", Purpose: "solo", Status: "stopped"})
	var row models.Sandbox
	h.db.Where("name = ?", "grasp-sb-tw").First(&row)

	srv := httptest.NewServer(h.r)
	defer srv.Close()

	c, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/api/sandboxes/"+uintToStr(row.ID)+"/terminal"), h.wsHeader())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	// OpenTerminal fails (container not running) -> error frame then close.
	_, msg, err := c.ReadMessage()
	if err != nil || !strings.Contains(string(msg), "error") {
		t.Fatalf("terminal error frame: %v %s", err, msg)
	}
}
