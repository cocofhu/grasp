package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

// blockingFake holds workflow turns to test bounded, ordered admission.
type blockingFake struct {
	*sessionExecutionFixture
	mu           sync.Mutex
	releasedRuns map[string]bool
	languages    map[string]lang.Tag
	held         atomic.Bool
}

func newBlockingFake() *blockingFake {
	b := &blockingFake{sessionExecutionFixture: newSessionExecutionFixture(), releasedRuns: map[string]bool{}, languages: map[string]lang.Tag{}}
	b.held.Store(true)
	return b
}
func (b *blockingFake) Open(context.Context, api.SessionSpec) (api.Session, error) { return b, nil }
func (b *blockingFake) Get(context.Context, string) (api.Session, error)           { return b, nil }

// language is the language the provider last received for a node.
func (b *blockingFake) language(runID, nodeID string) lang.Tag {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.languages[runID+"|"+nodeID]
}

func (b *blockingFake) ReleaseAll() {
	b.held.Store(false)
}

func (b *blockingFake) releaseRun(runID string) {
	b.mu.Lock()
	b.releasedRuns[runID] = true
	b.mu.Unlock()
}

func (b *blockingFake) Submit(ctx context.Context, req api.Turn) (string, error) {
	b.mu.Lock()
	b.languages[req.RunID+"|"+req.NodeID] = req.Language
	b.mu.Unlock()
	for b.held.Load() {
		b.mu.Lock()
		released := b.releasedRuns[req.RunID]
		b.mu.Unlock()
		if released {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return b.sessionExecutionFixture.Submit(ctx, req)
}

func slowGraph() models.Graph {
	return models.Graph{
		Nodes: []models.Node{
			{ID: "input", Type: "input"},
			{ID: "work", Type: "agent", Caps: capsPlain, Config: map[string]any{"agent_profile": "t", "prompt": "work"}},
			{ID: "output", Type: "output"},
		},
		Edges: []models.Edge{
			{ID: "e1", Source: "input", Target: "work"},
			{ID: "e2", Source: "work", Target: "output", Kind: models.EdgeSuccess},
		},
	}
}

func countRunsByStatus(t *testing.T, db *gorm.DB, status string) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&models.Run{}).Where("status = ?", status).Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", status, err)
	}
	return n
}

func setupBlockingEngine(t *testing.T, g models.Graph, maxRuns int) (*Engine, *gorm.DB, *blockingFake) {
	t.Helper()
	eng, db := setupEngineGraph(t, g)
	p := newBlockingFake()
	eng.Sessions = p
	eng.SetMaxConcurrent(maxRuns)
	return eng, db, p
}

func waitAdmissionUntil(t *testing.T, fn func() bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// TestAdmissionConcurrentLimit verifies the run cap limits visible running
// runs and queues the overflow (f1/f2).
func TestAdmissionConcurrentLimit(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := eng.StartRun("wf", nil, "test"); err != nil {
				t.Errorf("StartRun: %v", err)
			}
		}()
	}
	wg.Wait()

	waitAdmissionUntil(t, func() bool {
		return countRunsByStatus(t, db, "running") == 5 && countRunsByStatus(t, db, "queued") == 3
	}, 10*time.Second)

	if got := countRunsByStatus(t, db, "running"); got != 5 {
		t.Fatalf("running = %d, want 5", got)
	}
	if got := countRunsByStatus(t, db, "queued"); got != 3 {
		t.Fatalf("queued = %d, want 3", got)
	}

	p.ReleaseAll()
	waitAdmissionUntil(t, func() bool {
		return countRunsByStatus(t, db, "running") == 0 && countRunsByStatus(t, db, "queued") == 0
	}, 15*time.Second)
}

// TestAdmissionSamePriorityFIFO admits the oldest queued run first when a slot
// frees and all queued runs share the same priority (default normal).
func TestAdmissionSamePriorityFIFO(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 2)

	runA, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun A: %v", err)
	}
	runB, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun B: %v", err)
	}
	runC, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun C: %v", err)
	}

	waitAdmissionUntil(t, func() bool {
		return countRunsByStatus(t, db, "running") == 2 && countRunsByStatus(t, db, "queued") == 1
	}, 3*time.Second)

	waitAdmissionUntil(t, func() bool {
		var sr models.StateRun
		return db.Where("run_id = ? AND node_id = ? AND status = ?", runA.ID, "work", "running").First(&sr).Error == nil
	}, 3*time.Second)

	p.releaseRun(runA.ID)
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", runA.ID)
		return r.Status == "completed"
	}, 5*time.Second)
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", runC.ID)
		return r.Status == "running"
	}, 5*time.Second)

	var b models.Run
	if err := db.First(&b, "id = ?", runB.ID).Error; err != nil {
		t.Fatalf("load run B: %v", err)
	}
	if b.Status != "running" {
		t.Fatalf("run B status = %q, want running (still holds slot)", b.Status)
	}
}

// TestAdmissionMixedPriority promotes higher priority queued runs before lower
// ones, regardless of creation order.
func TestAdmissionMixedPriority(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 1)

	runLow, err := eng.StartRunWithPriority("wf", nil, "test", "low", nil, nil)
	if err != nil {
		t.Fatalf("StartRun low: %v", err)
	}
	waitRunStatus(t, db, runLow.ID, "running")

	runNormal, err := eng.StartRunWithPriority("wf", nil, "test", "normal", nil, nil)
	if err != nil {
		t.Fatalf("StartRun normal: %v", err)
	}
	runHigh, err := eng.StartRunWithPriority("wf", nil, "test", "high", nil, nil)
	if err != nil {
		t.Fatalf("StartRun high: %v", err)
	}
	waitAdmissionUntil(t, func() bool {
		return countRunsByStatus(t, db, "queued") == 2
	}, 3*time.Second)

	p.releaseRun(runLow.ID)
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", runLow.ID)
		return r.Status == "completed"
	}, 5*time.Second)
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", runHigh.ID)
		return r.Status == "running"
	}, 5*time.Second)

	var normal models.Run
	db.First(&normal, "id = ?", runNormal.ID)
	if normal.Status != "queued" {
		t.Fatalf("normal status = %q, want queued (high admitted first)", normal.Status)
	}

	p.ReleaseAll()
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", runNormal.ID)
		return r.Status == "running" || r.Status == "completed"
	}, 5*time.Second)
}

// TestStartRunDefaultPriorityIsNormal ensures empty/missing priority persists as normal.
func TestStartRunDefaultPriorityIsNormal(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	var stored models.Run
	if err := db.First(&stored, "id = ?", run.ID).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	if stored.Priority != models.PriorityNormal {
		t.Fatalf("priority = %d, want %d", stored.Priority, models.PriorityNormal)
	}
	p.ReleaseAll()
}

// TestUpdateRunPriorityTerminalRejected covers completed/failed/cancelled rejection.
func TestUpdateRunPriorityTerminalRejected(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	p.ReleaseAll()
	waitAdmissionUntil(t, func() bool {
		var r models.Run
		db.First(&r, "id = ?", run.ID)
		return r.Status == "completed"
	}, 5*time.Second)

	if _, err := eng.UpdateRunPriority(run.ID, "high"); err == nil {
		t.Fatal("expected error updating terminal run priority")
	}
}

// TestUpdateRunPriorityInvalidLabel rejects unknown priority strings.
func TestUpdateRunPriorityInvalidLabel(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)
	run, err := eng.StartRun("wf", nil, "test")
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if _, err := eng.UpdateRunPriority(run.ID, "urgent"); err == nil {
		t.Fatal("expected invalid priority error")
	}
	var stored models.Run
	db.First(&stored, "id = ?", run.ID)
	if stored.Priority != models.PriorityNormal {
		t.Fatalf("priority mutated on invalid update: %d", stored.Priority)
	}
	p.ReleaseAll()
}

// TestStartRunFromPublishedForcesNormal ensures v1/non-UI path cannot set priority.
func TestStartRunFromPublishedForcesNormal(t *testing.T) {
	eng, db, p := setupBlockingEngine(t, slowGraph(), 5)
	// Mark workflow published with a version snapshot.
	if err := db.Model(&workflowtest.Definition{}).Where("id = ?", "wf").Updates(map[string]any{
		"published_version": 1, "version": 1,
	}).Error; err != nil {
		t.Fatalf("publish wf: %v", err)
	}
	run, err := eng.StartRunFromPublished("wf", nil, "", nil, nil)
	if err != nil {
		t.Fatalf("StartRunFromPublished: %v", err)
	}
	if run.Priority != models.PriorityNormal {
		t.Fatalf("priority = %d, want normal", run.Priority)
	}
	if run.Trigger != models.TriggerAPI {
		t.Fatalf("trigger = %q, want api", run.Trigger)
	}
	p.ReleaseAll()
}
