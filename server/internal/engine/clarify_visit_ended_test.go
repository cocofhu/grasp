package engine

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

func TestClarifyReplyAfterCancelReturnsVisitEnded(t *testing.T) {
	eng, db, _ := setupEngineGraphP(t, clarifyOnlyGraph())
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "waiting_human")
	if err := eng.Cancel(run.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	waitRunStatus(t, db, run.ID, "cancelled")

	err = eng.ReactReply(run.ID, "predev", "普通用户消息", nil, nil, false)
	if !errors.Is(err, ErrClarifyVisitEnded) {
		t.Fatalf("err=%v want ErrClarifyVisitEnded", err)
	}
	var visit *ClarifyVisitEndedError
	if !errors.As(err, &visit) || visit.AutoRetryOnResume {
		t.Fatalf("want AutoRetryOnResume=false, got %#v err=%v", visit, err)
	}
	if visit.Error() != ClarifyVisitEndedMessage {
		t.Fatalf("error text=%q", visit.Error())
	}
}

func TestClarifyFirstMessageAfterCancelAutoRetry(t *testing.T) {
	eng, db, _ := setupEngineGraphP(t, clarifyOnlyGraph())
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "waiting_human")
	if err := eng.Cancel(run.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	waitRunStatus(t, db, run.ID, "cancelled")

	_, err = eng.EnqueueClarifyFirstMessageAs("", run.ID, "predev", "系统首条", nil)
	if !errors.Is(err, ErrClarifyVisitEnded) {
		t.Fatalf("err=%v want ErrClarifyVisitEnded", err)
	}
	var visit *ClarifyVisitEndedError
	if !errors.As(err, &visit) || !visit.AutoRetryOnResume {
		t.Fatalf("want AutoRetryOnResume=true, got %#v err=%v", visit, err)
	}
}

// collectVisitEndedFrame subscribes to the run broker and returns the first
// review error frame carrying code clarify_visit_ended.
func collectVisitEndedFrame(t *testing.T, eng *Engine, runID string) func() map[string]any {
	t.Helper()
	ch, unsub := eng.Broker().Subscribe(runID)
	got := make(chan map[string]any, 1)
	go func() {
		for msg := range ch {
			var f map[string]any
			if json.Unmarshal(msg, &f) != nil {
				continue
			}
			if f["type"] == "review" && f["event"] == "error" && f["code"] == "clarify_visit_ended" {
				got <- f
				return
			}
		}
	}()
	return func() map[string]any {
		defer unsub()
		select {
		case f := <-got:
			return f
		case <-time.After(waitPollTimeout):
			t.Fatal("no clarify_visit_ended error frame on the run broker")
			return nil
		}
	}
}

// A user turn queued (via the HTTP engine entry) behind a held turn, then
// Cancel: the turn-start drop is broadcast to every run subscriber, so it
// carries the contract and the sender's clientMessageId but never the
// dropped content.
func TestClarifyTurnStartDropFrameUserMessage(t *testing.T) {
	eng, db, p := setupEngineGraphP(t, clarifyOnlyGraph())
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "waiting_human")
	hold := make(chan struct{})
	p.mu.Lock()
	p.reactHold = hold
	p.mu.Unlock()
	if err := eng.ReactReply(run.ID, "predev", "第一条", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	waitClarifyReplyStarted(t, p, "predev")
	ann := []models.ReactAnnotation{{Selector: "#login", Note: "按钮放大"}}
	img := []models.PromptImage{{Ref: "blob:abc", MimeType: "image/png", Name: "shot.png"}}
	const cid = "7b1f3c2e-9d4a-4e8b-a1c5-2f6d8e0b4a91"
	if err := eng.ReactReplyLiveCtxWithIDAs("user:a", run.ID, "predev", cid, "排队的第二条", img, ann, nil); err != nil {
		t.Fatal(err)
	}
	wait := collectVisitEndedFrame(t, eng, run.ID)
	if err := eng.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "cancelled")
	close(hold)
	f := wait()

	if f["message"] != ClarifyVisitEndedMessage || f["autoRetryOnResume"] != false || f["nodeId"] != "predev" {
		t.Fatalf("frame=%v", f)
	}
	if _, ok := f["iteration"].(float64); !ok {
		t.Fatalf("iteration missing: %v", f)
	}
	if f["clientMessageId"] != cid {
		t.Fatalf("clientMessageId=%v want %s", f["clientMessageId"], cid)
	}
	if _, has := f["dropped"]; has {
		t.Fatalf("broadcast frame must not carry dropped content: %v", f)
	}
}

// The system first message dropped at turn start broadcasts
// autoRetryOnResume:true with no dropped text (no client typed it).
func TestClarifyTurnStartDropFrameFirstMessage(t *testing.T) {
	eng, db, p := setupEngineGraphP(t, clarifyOnlyGraph())
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "waiting_human")
	hold := make(chan struct{})
	p.mu.Lock()
	p.reactHold = hold
	p.mu.Unlock()
	if err := eng.ReactReply(run.ID, "predev", "第一条", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	waitClarifyReplyStarted(t, p, "predev")
	if _, err := eng.EnqueueClarifyFirstMessageAs("", run.ID, "predev", "系统首条", nil); err != nil {
		t.Fatal(err)
	}
	wait := collectVisitEndedFrame(t, eng, run.ID)
	if err := eng.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, run.ID, "cancelled")
	close(hold)
	f := wait()
	if f["autoRetryOnResume"] != true || f["message"] != ClarifyVisitEndedMessage {
		t.Fatalf("frame=%v", f)
	}
	if _, has := f["dropped"]; has {
		t.Fatalf("broadcast frame must not carry dropped: %v", f)
	}
	if _, has := f["clientMessageId"]; has {
		t.Fatalf("no id was sent; clientMessageId must be omitted: %v", f)
	}
}

// Busy is set before the turn-start visit check. Wait for the provider instead
// so Cancel cannot drop the first turn before the queued turn under test.
func waitClarifyReplyStarted(t *testing.T, p *fakeProvider, nodeID string) {
	t.Helper()
	deadline := time.Now().Add(waitPollTimeout)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		calls := p.reactReplyCalls[nodeID]
		p.mu.Unlock()
		if calls > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("clarify turn never entered the provider")
}
