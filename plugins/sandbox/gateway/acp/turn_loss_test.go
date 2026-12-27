package acp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestTurnLossRequiresSupervisorEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, boot, current string
		status              int
		lost                bool
	}{
		{"missing", "boot", "", 410, true},
		{"replacement", "boot", "boot.next", 410, true},
		{"restart", "next", "", 410, true},
		{"unsigned", "", "", 410, false},
		{"proxy", "boot", "", 404, false},
		{"still alive", "boot", "boot.worker", 410, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, port := desktopBridge(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != link.TurnObservePath || r.Header.Get("X-Grasp-Platform-Authorization") != "" {
					t.Error("unexpected operation")
				}
				if tc.boot != "" {
					w.Header().Set(link.TurnLossHeader, link.TurnLossProof([]byte("fixture"), r.URL.RequestURI(), "boot.worker", tc.boot, tc.current))
				}
				w.WriteHeader(tc.status)
			})
			ctx := WithTurnOrigin(WithExecution(t.Context(), "A", 3), "chat", "launch", "boot.worker")
			c := testTurnClient(host, port).WithRuntimeBinding("launch")
			defer c.Close()
			result, err := c.ResumeTurn(ctx, "A", nil)
			if result != nil || errors.Is(err, ErrWorkerLost) != tc.lost || errors.Is(err, ErrResumePending) == tc.lost {
				t.Fatal("unverified outcome", result, err)
			}
			c = testTurnClient(host, port).WithRuntimeBinding("launch")
			c.chatGeneration = ""
			err = c.ConfirmTurn(ctx, "reply:A", 2)
			if err == nil || errors.Is(err, ErrWorkerLost) != tc.lost {
				t.Fatal("invalid final delivery outcome", err)
			}
		})
	}
}

func TestTurnOriginAndCommittedCompletion(t *testing.T) {
	ctx := WithTurnOrigin(WithExecution(t.Context(), "A", 4), "chat", "launch", "boot.worker")
	for _, tc := range []struct {
		chat, binding string
		want          error
	}{
		{"chat", "other", ErrWorkerLost}, {"other", "launch", ErrWorkerLost}, {"chat", "", ErrResumePending},
	} {
		c := NewACPClient("localhost", 0).WithChatID(tc.chat).WithRuntimeBinding(tc.binding).WithTurnDialer(func(context.Context, string) (net.Conn, error) {
			t.Fatal("contacted another incarnation")
			return nil, nil
		})
		if _, err := c.ResumeTurn(ctx, "A", nil); !errors.Is(err, tc.want) {
			t.Fatal("wrong launch outcome", err)
		}
	}
	op := link.TurnOperation("A")
	first := tagged(chunkFrame("final"), op)
	first["turnSeq"] = 1
	last := firstDone(op)
	last["turnSeq"] = 2
	var prefix []json.RawMessage
	for _, frame := range []any{first, last} {
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		prefix = append(prefix, raw)
	}
	c := NewACPClient("localhost", 0).WithChatID("chat").WithRuntimeBinding("launch")
	result, err := c.ResumeTurn(WithTurnStream(ctx, 2, prefix, nil), "A", func(json.RawMessage) { t.Error("replayed committed event") })
	if err != nil || result == nil || !result.doneSeen || strings.TrimSpace(result.Narration) != "final" {
		t.Fatal("lost committed completion", result, err)
	}
}
