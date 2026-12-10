package run

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestRunListPage(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)
	now := time.Now()
	for i, id := range []string{"r1", "r2", "r3"} {
		if err := db.Create(&models.Run{
			ID: id, WorkflowID: "wf", Status: "completed", StartedAt: now.Add(time.Duration(i) * time.Second),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	page, total, err := s.ListPage(nil, "wf", 1, 2)
	if err != nil || total != 3 || len(page) != 2 {
		t.Fatalf("page=%d total=%d err=%v", len(page), total, err)
	}
	page2, total2, err := s.ListPage(nil, "wf", 2, 2)
	if err != nil || total2 != 3 || len(page2) != 1 {
		t.Fatalf("page2=%d total2=%d err=%v", len(page2), total2, err)
	}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

// TestRunListPageReportsDBError: an unreadable database surfaces as an error
// (and a failing Ping) instead of an empty page.
func TestRunListPageReportsDBError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ListPage(nil, "", 1, 20); err == nil {
		t.Fatal("expected error from closed database")
	}
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("expected ping error from closed database")
	}
}

// Demo s4: claim remaining-human_gate tie-break must not alter list ORDER BY.
func TestRunListOrderIndependentOfClaimHumanGate(t *testing.T) {
	got := runListOrderBy("", "")
	if got.SQL != defaultRunListOrder || len(got.Vars) != 1 || got.Vars[0] != models.RunStatus("queued") {
		t.Fatalf("default list order = %+v, want %q with queued bound", got, defaultRunListOrder)
	}
	if !strings.Contains(defaultRunListOrder, "created_at") {
		t.Fatalf("expected created_at in list order: %q", defaultRunListOrder)
	}
	if strings.Contains(strings.ToLower(defaultRunListOrder), "human_gate") {
		t.Fatalf("list order must not include claim human_gate key: %q", defaultRunListOrder)
	}
	// Whitelist still only started_at|priority — no gate secondary key.
	if got := runListOrderBy("priority", "desc"); got.SQL != "priority DESC, id DESC" || len(got.Vars) != 0 {
		t.Fatalf("priority sort = %+v", got)
	}
}

// TestRunListOrderByLastActivity: the last_activity sort is whitelisted in
// both directions and falls back for legacy rows.
func TestRunListOrderByLastActivity(t *testing.T) {
	for dir, want := range map[string]string{"desc": "DESC", "asc": "ASC"} {
		got := runListOrderBy("last_activity", dir)
		if got.SQL != "COALESCE(last_activity_at, CASE WHEN status = ? THEN created_at ELSE started_at END) "+want+", id DESC" ||
			len(got.Vars) != 1 || got.Vars[0] != models.RunStatus("queued") {
			t.Fatalf("%s: %+v", dir, got)
		}
	}
	if got := runListOrderBy("last_activity", "sideways"); got.SQL != defaultRunListOrder ||
		len(got.Vars) != 1 || got.Vars[0] != models.RunStatus("queued") {
		t.Fatalf("bad order must fall back, got %+v", got)
	}
}

func TestRunService(t *testing.T) {
	db := newTestDB(t)
	s := New(db)
	if s.db != db {
		t.Fatal("Run service changed the original database connection")
	}
	if got := s.List(nil, "", ""); len(got) != 0 {
		t.Fatal("empty list")
	}
	if _, ok := s.Get("nope"); ok {
		t.Fatal("missing run")
	}

	now := time.Now()
	db.Create(&models.Run{ID: "r1", Status: "running", StartedAt: now})
	db.Create(&models.Run{ID: "r2", Status: "completed", StartedAt: now.Add(time.Second)})

	if len(s.List(nil, "", "")) != 2 {
		t.Fatal("list=2")
	}
	if run, ok := s.Get("r1"); !ok || run.Status != "running" {
		t.Fatalf("get r1: %+v %v", run, ok)
	}

	// StateRuns ordering + latest.
	db.Create(&models.StateRun{RunID: "r1", NodeID: "n1", Iteration: 1, OutputMd: "first"})
	db.Create(&models.StateRun{RunID: "r1", NodeID: "n1", Iteration: 2, OutputMd: "second"})
	states := s.States("r1")
	if len(states) != 2 || states[0].OutputMd != "first" {
		t.Fatalf("states order: %+v", states)
	}
	sr, ok := s.StateRun("r1", "n1")
	if !ok || sr.OutputMd != "second" {
		t.Fatalf("latest staterun: %+v %v", sr, ok)
	}
	if _, ok := s.StateRun("r1", "ghost"); ok {
		t.Fatal("missing node staterun")
	}

	// Variables.
	db.Create(&models.RunVariable{RunID: "r1", Name: "a", Value: 1})
	if len(s.Variables("r1")) != 1 {
		t.Fatal("vars")
	}

	// Gates.
	db.Create(&models.Gate{RunID: "r1", NodeID: "g1", Resolved: false, RequestedAt: now})
	db.Create(&models.StateRun{RunID: "r1", NodeID: "g1", Iteration: 0, Status: "waiting_human"})
	db.Create(&models.Gate{RunID: "r2", NodeID: "g2", Resolved: false, RequestedAt: now.Add(time.Second)})
	// r2 is completed — dangling unresolved gate must not enter the inbox even
	// if a stale waiting_human StateRun were present; terminal run excludes it.
	if g, ok := s.PendingGate("r1"); !ok || g.NodeID != "g1" {
		t.Fatalf("pending gate: %+v %v", g, ok)
	}
	if _, ok := s.PendingGate("rX"); ok {
		t.Fatal("no gate for rX")
	}
	pendingGates := func() int {
		var gates []models.Gate
		pendingGateScope(s.db).Find(&gates)
		return len(gates)
	}
	// Only r1's gate is actionable: r2 is completed, so its dangling gate is
	// excluded from the inbox.
	if pendingGates() != 1 {
		t.Fatal("all pending gates")
	}
	// Live run with unresolved gate but node already left waiting_human.
	db.Create(&models.Run{ID: "r3", Status: "running", StartedAt: now, CreatedAt: now})
	db.Create(&models.Gate{RunID: "r3", NodeID: "g3", Resolved: false, RequestedAt: now.Add(2 * time.Second)})
	db.Create(&models.StateRun{RunID: "r3", NodeID: "g3", Iteration: 0, Status: "completed"})
	if _, ok := s.PendingGate("r3"); ok {
		t.Fatal("transferred node gate must not be pending")
	}
	if pendingGates() != 1 {
		t.Fatal("transferred gate must stay out of pending gates")
	}

	// Conversations: active (done=false) preferred.
	db.Create(&models.ReactConversation{RunID: "r1", NodeID: "c1", Done: true})
	db.Create(&models.ReactConversation{RunID: "r1", NodeID: "c2", Done: false})
	if conv, ok := s.Conversation("r1"); !ok || conv.NodeID != "c2" {
		t.Fatalf("conversation active: %+v %v", conv, ok)
	}
	if len(s.Conversations("r1")) != 2 {
		t.Fatal("conversations list")
	}
	// When all done, latest completed returned.
	db.Model(&models.ReactConversation{}).Where("run_id = ?", "r1").Update("done", true)
	if conv, ok := s.Conversation("r1"); !ok || !conv.Done {
		t.Fatalf("conversation done fallback: %+v %v", conv, ok)
	}
	if _, ok := s.Conversation("rZ"); ok {
		t.Fatal("no conversation")
	}
}
