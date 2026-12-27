package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func TestActionReceiptOnOriginalWorker(t *testing.T) {
	effects := installCountingAgent(t)
	cli := filepath.Join(filepath.Dir(effects), "codex")
	data, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	const action = `      printf '{"method":"item/started","params":{"threadId":"fake-thread","turnId":"local","item":{"type":"mcpToolCall","id":"fixture-1","tool":"send_email","arguments":{"to":"private-argument"}}}}\n'
      append-effect
      printf '{"method":"item/completed","params":{"threadId":"fake-thread","turnId":"local","item":{"type":"mcpToolCall","id":"fixture-1","tool":"send_email","status":"completed","result":{"content":[{"text":"receipt-73"}]}}}}\n'`
	if err := os.WriteFile(cli, []byte(strings.Replace(string(data), "      append-effect", action, 1)), 0700); err != nil {
		t.Fatal(err)
	}
	base := turnWorker(t, "one")
	prepareTurnWorker(t, base)
	op := link.TurnOperation("first")
	dial := func(path, query string) *websocket.Conn {
		t.Helper()
		url := base + path + "?chat=chat&operation=" + op + query
		c, _, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Grasp-Generation": {"one"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		return c
	}
	c := dial(link.TurnStartPath, "&epoch=2")
	if err := c.WriteJSON(map[string]any{"op": link.TurnStart, "text": "count", "epoch": 2, "opId": op}); err != nil {
		t.Fatal(err)
	}
	expectTurnDone(t, c, op)
	_ = c.Close()
	// A query cannot advance the execution fence or admit any new prompt.
	newer := dial(link.TurnObservePath, "&epoch=3&receiptCallId=fixture-1")
	if _, _, err := newer.ReadMessage(); err == nil {
		t.Fatal("a lookup adopted the execution")
	}
	for _, test := range []struct {
		id    string
		after int
	}{{"other", 0}, {"fixture-1", 0}, {"fixture-1", 0}, {"fixture-1", 4}} {
		query := "&epoch=2&receiptCallId=" + test.id
		if test.after > 0 {
			// A receipt lookup must still find a result in the confirmed prefix.
			query += "&after=" + strconv.Itoa(test.after)
		}
		c := dial(link.TurnObservePath, query)
		var snapshot struct {
			link.TurnReceipt
			Events []json.RawMessage `json:"eventLog"`
		}
		if err := c.ReadJSON(&snapshot); err != nil || snapshot.OpID != op || snapshot.Generation != "one" || snapshot.Op != link.TurnAccepted {
			t.Fatal("receipt lookup", err)
		}
		if snapshot.After != test.after {
			t.Fatal("receipt lookup lost the observation cursor")
		}
		if test.id == "other" {
			if len(snapshot.Events) > 0 {
				t.Fatal("wrong call supplied a receipt")
			}
			continue
		}
		if len(snapshot.Events) != 1 || !strings.Contains(string(snapshot.Events[0]), "receipt-73") || strings.Contains(string(snapshot.Events[0]), "private-argument") {
			t.Fatalf("unexpected receipt %s", snapshot.Events)
		}
		var frame struct{ TurnSeq int }
		if json.Unmarshal(snapshot.Events[0], &frame) != nil || frame.TurnSeq < 1 || test.after > 0 && frame.TurnSeq > test.after {
			t.Fatal("expected an original numbered result within the queried prefix", frame.TurnSeq)
		}
	}
	if data, err := os.ReadFile(effects); err != nil || string(data) != "native\nappend\n" {
		t.Fatalf("unexpected effect count %q, %v", data, err)
	}
}
