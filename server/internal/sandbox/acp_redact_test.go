package sandbox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/gorilla/websocket"
)

func TestACPRedactsAgentCredentialValues(t *testing.T) {
	textutil.AgentSecretLiterals.Set("cred-acp-test", "Admin", []string{"p@ss-w0rd-xyz\"q"})
	t.Cleanup(func() { textutil.AgentSecretLiterals.Drop("cred-acp-test") })
	h, p := wsServer(t, func(conn *websocket.Conn, op string, _ map[string]any) {
		switch op {
		case "connect":
			_ = conn.WriteJSON(map[string]any{"op": "connected", "sessionId": "sess-1"})
		case "chat":
			_ = conn.WriteJSON(chunkFrame(`the password is p@ss-w0rd-xyz"q, done`))
			_ = conn.WriteJSON(doneFrame())
		}
	})
	c := connectAndClient(t, h, p)
	res, err := c.ChatStructured(context.Background(), "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Narration != "the password is [REDACTED:Admin], done" {
		t.Fatalf("narration = %q", res.Narration)
	}
	for _, raw := range res.RawEvents {
		if strings.Contains(string(raw), "w0rd") || !json.Valid(raw) {
			t.Fatalf("raw event = %s", raw)
		}
	}
}
