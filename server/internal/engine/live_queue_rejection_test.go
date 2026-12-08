package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	preview "github.com/cocofhu/grasp/internal/preview"
	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

func TestLiveQueueRejectionRestoresSession(t *testing.T) {
	eng, db, provider, runID := setupLive(t)
	const nodeID = "preview"

	hold := make(chan struct{})
	started := make(chan struct{})
	provider.mu.Lock()
	provider.reviseHold = hold
	provider.reviseHook = func(_ runtime.NodeReq, _ string) {
		select {
		case <-started:
		default:
			close(started)
		}
	}
	provider.mu.Unlock()
	t.Cleanup(func() {
		close(hold)
		_ = eng.CancelReviewSession(runID, nodeID)
		_ = eng.waitReviewReadyForTest(runID, nodeID, 5*time.Second)
	})

	if _, err := eng.EnqueueReviewTurnAs("user:test", runID, nodeID, "active review", nil, nil, string(models.ReviewTurnSourceNode), ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("active review did not reach the provider")
	}
	for range MaxReviewQueueItems {
		if _, err := eng.EnqueueReviewTurnAs("user:test", runID, nodeID, "queued review", nil, nil, string(models.ReviewTurnSourceNode), ""); err != nil {
			t.Fatal(err)
		}
	}

	const newSID = "new-queue-full"
	if session, err := eng.ReactLiveAs("user:test", runID, nodeID, genEvent(newSID)); session != nil || !errors.Is(err, errReviewQueueFull) {
		t.Fatalf("new session returned %+v and %v, want review queue full", session, err)
	}
	if session, err := eng.liveSession(runID, nodeID, newSID); session != nil || err != nil {
		t.Fatalf("new session still stored after rejection: %+v, %v", session, err)
	}

	previous := previewtest.LiveSession{
		ID: "existing-queue-full", RunID: runID, NodeID: nodeID, Owner: "user:test",
		Mode: models.LiveSessionModeReplace, State: models.LiveStateReady,
		Error: "original message", Count: 2, Variants: []models.LiveVariant{{N: 1}, {N: 2}},
	}
	if err := db.Create(&previous).Error; err != nil {
		t.Fatal(err)
	}
	accept := models.LiveEvent{Op: models.LiveOpAccept, SID: previous.ID, Variant: 2, Params: map[string]any{"width": 12}}
	if session, err := eng.ReactLiveAs("user:test", runID, nodeID, accept); session != nil || !errors.Is(err, errReviewQueueFull) {
		t.Fatalf("accept returned %+v and %v, want review queue full", session, err)
	}
	restored, err := eng.liveSession(runID, nodeID, previous.ID)
	if err != nil || restored == nil {
		t.Fatalf("existing session missing after rejection: %+v, %v", restored, err)
	}
	if restored.State != previous.State || restored.Error != previous.Error || restored.RetryAccept || restored.Selected != 0 || restored.FinalParams != nil || !restored.CreatedAt.Equal(previous.CreatedAt) || len(restored.Variants) != 2 {
		t.Fatalf("rejected accept changed the existing session: %+v", restored)
	}
}

// heldLiveMarkerScan lets a report arrive while settlement is waiting on the sandbox.
type heldLiveMarkerScan struct {
	runtime.ExecProvider
	started chan<- struct{}
	finish  <-chan struct{}
}

func (s *heldLiveMarkerScan) LiveMarkerSIDs(ctx context.Context, _, _ string) ([]string, bool, error) {
	close(s.started)
	select {
	case <-s.finish:
		return nil, true, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

func (s *heldLiveMarkerScan) InstallLiveGuard(context.Context, string, string, lang.Tag) {}

func TestLiveSettlementPreservesReportDuringMarkerScan(t *testing.T) {
	_, db, _, runID := setupLive(t)
	const (
		nodeID = "preview"
		sid    = "live-scanning"
	)
	started, finish := make(chan struct{}), make(chan struct{})
	scanner := &heldLiveMarkerScan{started: started, finish: finish}
	eng := &Engine{db: db, provider: scanner, broker: NewBroker(), liveSessions: preview.NewSessions(db)}
	var release sync.Once
	endScan := func() { release.Do(func() { close(finish) }) }
	defer endScan()

	row := previewtest.LiveSession{
		ID: sid, RunID: runID, NodeID: nodeID, Owner: "user:test",
		Mode: models.LiveSessionModeReplace, State: models.LiveStateGenerating, Count: 2,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	settled := make(chan struct{})
	go func() {
		eng.settleLiveAfterTurn(runID, nodeID, sid, false)
		close(settled)
	}()
	defer func() {
		endScan()
		<-settled
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("settlement did not reach the sandbox marker scan")
	}
	written := make(chan error, 1)
	go func() {
		_, err := eng.ApplyLiveReport(runID, nodeID, mcp.LiveReport{
			SID: sid, State: models.LiveStateReady, Variants: []models.LiveVariant{{N: 1}, {N: 2}},
		})
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the marker scan prevented concurrent reporting")
	}
	endScan()
	<-settled

	stored, err := eng.liveSession(runID, nodeID, sid)
	if err != nil || stored == nil || stored.State != models.LiveStateReady || len(stored.Variants) != 2 {
		t.Fatalf("settlement overwrote the newer report: %+v, %v", stored, err)
	}
}
