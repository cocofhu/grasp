package codex

import (
	"context"
	"testing"
	"time"

	"backend/internal/provider"
)

func TestCompactRequiresMatchingItemAndTurn(t *testing.T) {
	for mode, want := range map[string]provider.CompactState{
		"ok": provider.CompactCompleted, "unsupported": provider.CompactUnsupported,
		"missing": provider.CompactUnknown, "failure": provider.CompactFailed, "wait": provider.CompactCancelled,
	} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GRASP_FAKE_COMPACT", mode)
			s, rec := open(t, provider.OpenOptions{})
			sid := s.SessionID()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if mode == "wait" {
				go func() {
					for ctx.Err() == nil {
						s.mu.Lock()
						active := s.turn != nil && s.turn.id != ""
						s.mu.Unlock()
						if active {
							cancel()
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
			if result := s.Compact(ctx); result.State != want {
				t.Fatalf("result = %+v, want %s", result, want)
			}
			if rec.text("agent_message_chunk") != "" {
				t.Fatal("summary leaked")
			}
			if titles := rec.updates("session_info_update"); len(titles) != 0 {
				t.Fatalf("title emitted during compaction: %v", titles)
			}
			if _, err := prompt(t, s, nil, "hello"); err != nil || s.SessionID() != sid {
				t.Fatalf("resume: %v", err)
			}
			if titles := rec.updates("session_info_update"); mode != "unsupported" && (len(titles) != 1 || titles[0]["title"] != "Late title") {
				t.Fatalf("missing deferred title on next prompt: %v", titles)
			}
		})
	}
}
