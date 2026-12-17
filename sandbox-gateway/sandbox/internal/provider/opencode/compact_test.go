package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"backend/internal/provider"
)

func TestSummarizeRequiresEvidence(t *testing.T) {
	for mode, want := range map[string]provider.CompactState{
		"sse": provider.CompactCompleted, "replay": provider.CompactCompleted, "stale": provider.CompactUnknown,
		"empty": provider.CompactSkipped, "error": provider.CompactFailed, "refused": provider.CompactFailed,
	} {
		t.Run(mode, func(t *testing.T) {
			s := newSession(nil, provider.OpenOptions{}, nil, nil, nil)
			s.id = "root"
			var sent atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/session/root/message":
					if mode == "empty" {
						_, _ = fmt.Fprint(w, "[]")
						return
					}
					extra := ""
					if mode == "replay" && sent.Load() > 0 {
						extra = `,{"info":{"role":"user","id":"trigger"},"parts":[{"type":"compaction"}]},{"info":{"id":"new","parentID":"trigger","role":"assistant","summary":true,"finish":"stop"}}`
					}
					_, _ = fmt.Fprint(w, `[{"info":{"id":"old","role":"assistant","summary":true,"finish":"stop"}},{"info":{"id":"seed","role":"user","model":{"providerID":"p","modelID":"m"},"summary":{"title":"previous"}}}`+extra+"]")
				case "/session/root/summarize":
					var body struct {
						ProviderID, ModelID string
						Auto                *bool
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body.ProviderID != "p" || body.ModelID != "m" || body.Auto == nil || *body.Auto {
						t.Error("wrong manual model request")
					}
					sent.Add(1)
					if mode == "refused" {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					s.onEvent(json.RawMessage(`{"type":"session.compacted","properties":{"sessionID":"child"}}`))
					s.onEvent(json.RawMessage(`{"type":"session.idle","properties":{"sessionID":"root"}}`))
					if mode == "error" {
						s.onEvent(json.RawMessage(`{"type":"session.error","properties":{"sessionID":"root","error":{"name":"rejected"}}}`))
						s.onEvent(json.RawMessage(`{"type":"session.idle","properties":{"sessionID":"root"}}`))
					}
					_, _ = fmt.Fprint(w, "true")
					if mode == "sse" {
						w.(http.Flusher).Flush()
						s.onEvent(json.RawMessage(`{"type":"message.updated","properties":{"sessionID":"root","info":{"id":"new","role":"assistant","summary":true,"tokens":{"input":102,"output":15}}}}`))
						s.onEvent(json.RawMessage(`{"type":"session.compacted","properties":{"sessionID":"root"}}`))
						s.onEvent(json.RawMessage(`{"type":"session.status","properties":{"sessionID":"root","status":{"type":"idle"}}}`))
					}
				case "/session/root/children":
					_, _ = fmt.Fprint(w, "[]")
				case "/session/status":
					_, _ = fmt.Fprint(w, "{}")
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			s.srv = &server{base: srv.URL, client: srv.Client(), done: make(chan struct{})}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			if got := s.Compact(ctx); got.State != want || sent.Load() > 1 || (mode == "sse" && got.Usage["default"].InputTokens != 102) {
				t.Fatalf("%s: %+v, sent %d", mode, got, sent.Load())
			}
		})
	}
}
