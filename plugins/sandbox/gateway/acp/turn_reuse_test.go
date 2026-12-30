package acp

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/link"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func reuseHandshake(t *testing.T, offer, accept bool) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Query().Get("reuse") == link.TurnReuseV1) != offer {
			t.Error("unexpected feature request")
		}
		h := http.Header{}
		if accept {
			h.Set(link.TurnReuseHeader, link.TurnReuseV1)
		}
		conn, err := testUpgrader.Upgrade(w, r, h)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		var msg link.TurnDelivery
		if conn.ReadJSON(&msg) != nil || msg.Op != link.TurnStart {
			return
		}
		_ = conn.WriteJSON(runningReceipt(r))
		_ = conn.WriteJSON(firstDone(msg.OpID))
		if conn.ReadJSON(&msg) != nil || msg.Op != link.TurnAck {
			return
		}
		msg.Op = link.TurnReleased
		_ = conn.WriteJSON(msg)
		_, _, _ = conn.ReadMessage()
	}
}

func TestTurnReuseRequiresNegotiationAndConfirmedDelivery(t *testing.T) {
	for _, tc := range []struct {
		name          string
		offer, accept bool
	}{
		{"legacy", false, false},
		{"upgrade ignored", true, false},
		{"unsolicited upgrade", false, true},
		{"both ends support reuse", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, port := desktopBridge(t, reuseHandshake(t, tc.offer, tc.accept))
			c := testTurnClient(host, port)
			defer c.Close()
			c.reuseOffered = tc.offer
			c.setConnected("native")
			ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "input", 1)
			if _, err := c.StartTurn(ctx, "prompt", nil, nil); err != nil {
				t.Fatal(err)
			}
			next := testTurnClient(host, port)
			next.reuseOffered = true
			if c.ReusableBy(next) {
				t.Fatal("premature reuse")
			}
			if err := c.ConfirmTurn(ctx, "reply:input", 1); err != nil {
				t.Fatal(err)
			}
			if c.ReusableBy(next) != (tc.offer && tc.accept) {
				t.Fatal("inconsistent negotiation")
			}
			next.chatGeneration = "replacement"
			if c.ReusableBy(next) {
				t.Fatal("reused after new Worker or configuration")
			}
			next.chatGeneration = "bound"
			next.runtimeBinding = "different"
			if c.ReusableBy(next) {
				t.Fatal("reused after launch change")
			}
			next.runtimeBinding = ""
			next.chatID = "different"
			if c.ReusableBy(next) {
				t.Fatal("reused across conversations")
			}
		})
	}
}

func TestTurnReuseExpiresAfterBinding(t *testing.T) {
	op := link.TurnOperation("input")
	host, port := desktopBridge(t, turnReceiptHandler(t, op, ""))
	c := testTurnClient(host, port)
	defer c.Close()
	c.reuseOffered = true
	c.released.Store(true)
	ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "input", 11)
	result, err := c.StartTurn(ctx, "actual text", nil, nil)
	if err != nil || result == nil || result.OpID != op || c.released.Load() {
		t.Fatalf("expired prior channel prevented fresh dispatch: result=%+v err=%v", result, err)
	}
	c.released.Store(true)
	c.Close()
	if _, err := c.StartTurn(ctx, "actual text", nil, nil); err == nil {
		t.Fatal("explicitly detached client reopened")
	}
}

func TestTurnReuseClearsPreviousModel(t *testing.T) {
	c := NewACPClient("", 0).WithBridgeModel("fallback")
	c.WithExecution(&messageapi.ChatExecution{ModelID: "previous"})
	if c.usageModel() != "previous" {
		t.Fatal("missing operation model")
	}
	c.WithExecution(nil)
	if c.Execution() != nil || c.usageModel() != "fallback" {
		t.Fatal("reused previous operation model")
	}
}
