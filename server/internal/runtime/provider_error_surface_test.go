package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

const providerQuotaErr = "The free trial quota for the service has been exhausted and postpaid billing is not enabled, so the service cannot be accessed. Please go to Console > Online Inference Service to enable postpaid billing."

func TestChatFailureHelper(t *testing.T) {
	if chatFailure(nil) != "" {
		t.Fatal("nil result must be empty")
	}
	if chatFailure(&sandbox.ChatResult{}) != "" {
		t.Fatal("clean result must be empty")
	}
	got := chatFailure(&sandbox.ChatResult{Failed: true})
	if got != "stopReason=failed" {
		t.Fatalf("Failed without body: got %q", got)
	}
	got = chatFailure(&sandbox.ChatResult{Failed: true, StopReason: "refusal"})
	if got != "stopReason=refusal" {
		t.Fatalf("refusal without body: got %q", got)
	}
	got = chatFailure(&sandbox.ChatResult{ErrorText: "  quota gone  "})
	if got != "quota gone" {
		t.Fatalf("ErrorText trim: got %q", got)
	}
	long := strings.Repeat("x", chatFailureMaxLen+50)
	got = chatFailure(&sandbox.ChatResult{ErrorText: long})
	if len(got) != chatFailureMaxLen+len("…") {
		t.Fatalf("truncate len=%d", len(got))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("truncate suffix: %q", got[len(got)-3:])
	}
}

func TestReactReplySurfacesProviderRefusal(t *testing.T) {
	for _, firstTurn := range []bool{true, false} {
		name := "reply"
		if firstTurn {
			name = "first turn"
		}
		t.Run(name, func(t *testing.T) {
			p, _, _, _, req := reactSetup(t, func(int) chatFunc {
				return func(turn int) turnAction {
					if turn == 0 && !firstTurn {
						return turnAction{
							narration: "need info",
							questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}}}},
						}
					}
					return turnAction{stopReason: "refusal"}
				}
			})
			result := clarifyFirstTurn(p, req)
			if !firstTurn {
				if result.Done {
					t.Fatal("opening question must pause")
				}
				hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
				result = p.ReactReply(context.Background(), req, hist, "answer", nil, false)
			}
			if result.Done || !strings.Contains(result.Msg, "澄清回复失败") || !strings.Contains(result.Msg, "stopReason=refusal") {
				t.Fatalf("refusal must keep dialogue open with its failure: %+v", result)
			}
			if result.FailureKind != models.ReplyFailureClarifyReply {
				t.Fatalf("refusal kind = %q", result.FailureKind)
			}
			if !p.HasLiveSession(req.RunID, req.NodeID) {
				t.Fatal("session must stay parked after refusal")
			}
		})
	}
}

func TestClarifyFailedOpenMessageUsesFailureKind(t *testing.T) {
	for _, test := range []struct {
		text    string
		kind    models.ReplyFailureKind
		outcome models.ReplyOutcome
		want    bool
	}{
		{"Could not connect.", models.ReplyFailureClarifySessionLost, "", true},
		{"The reply timed out.", models.ReplyFailureClarifyReply, "", true},
		{"(澄清回复失败:boom)", "", models.OutcomeFailed, true},
		{"(澄清会话已失效,自动重建沙箱失败,请稍后重试)", "", "", true},
		{"(已中断)", "", "", true},
		{"(澄清回复失败:boom)", "", models.OutcomeOK, false},
	} {
		msg := models.ReactMessage{Role: "agent", Text: test.text, FailureKind: test.kind, Outcome: test.outcome}
		if got := isClarifyFailedOpenMessage(msg); got != test.want {
			t.Errorf("isClarifyFailedOpenMessage(%q, %q) = %v, want %v", test.text, test.kind, got, test.want)
		}
	}
}

func TestWithFailureBanner(t *testing.T) {
	banner := func(l lang.Tag) string {
		return prompts.Text(l, prompts.TurnClarifyReplyFailed, prompts.Args{"Detail": "boom"})
	}
	if got := withFailureBanner("", banner(lang.ZH)); got != "(澄清回复失败:boom)" {
		t.Fatalf("empty narration: %q", got)
	}
	if got := withFailureBanner("partial", banner(lang.ZH)); got != "partial\n(澄清回复失败:boom)" {
		t.Fatalf("append: %q", got)
	}
	if got := withFailureBanner("", banner(lang.EN)); got != "(Clarification reply failed: boom)" {
		t.Fatalf("English banner: %q", got)
	}
}

// Oneshoot-style failure: bridge emits error_text then prompt_done{stopReason:failed}
// with a nil Go error. ReactReply must surface the provider body, not an empty card.
func TestReactReplySurfacesProviderErrorText(t *testing.T) {
	p, _, _, _, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{
					narration: "need info",
					questions: []models.ReactQuestion{
						{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}}},
					},
				}
			}
			return turnAction{errorText: providerQuotaErr, failed: true}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done {
		t.Fatal("opening question must pause")
	}
	hist := []models.ReactMessage{
		{Role: "agent", Text: "need info"},
		{Role: "human", Text: "answer"},
	}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, false)
	if reply.Done {
		t.Fatalf("provider failure must keep dialogue open, got %+v", reply)
	}
	if !strings.Contains(reply.Msg, "澄清回复失败") {
		t.Fatalf("missing failure banner: %q", reply.Msg)
	}
	if !strings.Contains(reply.Msg, "free trial quota") {
		t.Fatalf("missing provider error body: %q", reply.Msg)
	}
	if !p.HasLiveSession(req.RunID, req.NodeID) {
		t.Fatal("session must stay parked after provider failure")
	}
}

// A provider failure on the first message must keep the dialogue open with
// the failure banner instead of closing the node.
func TestClarifyFirstTurnSurfacesProviderErrorText(t *testing.T) {
	p, _, _, _, req := reactSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{errorText: providerQuotaErr, failed: true}
		}
	})
	first := clarifyFirstTurn(p, req)
	if first.Done {
		t.Fatalf("provider failure on the first turn must not finish the node, got %+v", first)
	}
	if !strings.Contains(first.Msg, "澄清回复失败") {
		t.Fatalf("missing failure banner: %q", first.Msg)
	}
	if !strings.Contains(first.Msg, "free trial quota") {
		t.Fatalf("missing provider error body: %q", first.Msg)
	}
	if !p.HasLiveSession(req.RunID, req.NodeID) {
		t.Fatal("session must stay parked after first-turn failure")
	}
}

func TestReviseInPlaceSurfacesProviderErrorText(t *testing.T) {
	p, _, _, _, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{
					narration: "draft",
					questions: []models.ReactQuestion{
						{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}}},
					},
				}
			}
			return turnAction{errorText: providerQuotaErr, failed: true}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done {
		t.Fatal("opening question must pause")
	}
	hist := []models.ReactMessage{
		{Role: "agent", Text: "draft"},
		{Role: "human", Text: "please revise"},
	}
	rev := p.ReviseInPlace(context.Background(), req, hist, "please revise", nil)
	if rev.Done {
		t.Fatalf("revise provider failure must not Done, got %+v", rev)
	}
	if rev.Err == nil {
		t.Fatal("revise provider failure must set Err")
	}
	if !strings.Contains(rev.Msg, "复审修改失败") {
		t.Fatalf("missing revise failure banner: %q", rev.Msg)
	}
	if !strings.Contains(rev.Msg, "free trial quota") {
		t.Fatalf("missing provider error body: %q", rev.Msg)
	}
}

// Top-level {op:error} after the agent already produced content used to be
// swallowed (hasContent → success). It must still land on the failure card.
func TestReactReplySurfacesTopLevelErrorWithContent(t *testing.T) {
	p, _, _, _, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{
					narration: "need info",
					questions: []models.ReactQuestion{
						{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}}},
					},
				}
			}
			return turnAction{narration: "partial thought", sendError: providerQuotaErr}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done {
		t.Fatal("opening question must pause")
	}
	hist := []models.ReactMessage{
		{Role: "agent", Text: "need info"},
		{Role: "human", Text: "answer"},
	}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, false)
	if reply.Done {
		t.Fatalf("top-level error with content must keep dialogue open, got %+v", reply)
	}
	if !strings.Contains(reply.Msg, "澄清回复失败") {
		t.Fatalf("missing failure banner: %q", reply.Msg)
	}
	if !strings.Contains(reply.Msg, "free trial quota") {
		t.Fatalf("missing provider error body: %q", reply.Msg)
	}
	if !strings.Contains(reply.Msg, "partial thought") {
		t.Fatalf("partial narration must be preserved: %q", reply.Msg)
	}
}
