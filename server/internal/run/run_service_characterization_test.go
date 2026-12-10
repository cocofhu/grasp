package run_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/identity"
	"github.com/cocofhu/grasp/internal/lifecycle"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/project"
	runmodule "github.com/cocofhu/grasp/internal/run"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/keyowner"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
)

func TestRunDeleteStatusGate(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := lifecycle.NewRunService(db)

	if err := s.Delete("ghost"); !errors.Is(err, runmodule.ErrRunNotFound) {
		t.Fatalf("missing run: %v", err)
	}

	for _, status := range []string{"queued", "running", "waiting_human"} {
		id := "r-" + status
		db.Create(&models.Run{ID: id, WorkflowID: "wf", Status: models.RunStatus(status)})
		err := s.Delete(id)
		if !errors.Is(err, runmodule.ErrRunNotDeletable) {
			t.Fatalf("status %s: want ErrRunNotDeletable, got %v", status, err)
		}
		if _, ok := s.Get(id); !ok {
			t.Fatalf("status %s: run should still exist", status)
		}
	}

	for _, status := range []string{"completed", "failed", "cancelled"} {
		id := "r-ok-" + status
		db.Create(&models.Run{ID: id, WorkflowID: "wf", Status: models.RunStatus(status)})
		if err := s.Delete(id); err != nil {
			t.Fatalf("status %s delete: %v", status, err)
		}
		if _, ok := s.Get(id); ok {
			t.Fatalf("status %s: run should be gone", status)
		}
		// Second delete is a safe not-found failure.
		if err := s.Delete(id); !errors.Is(err, runmodule.ErrRunNotFound) {
			t.Fatalf("status %s second delete: %v", status, err)
		}
	}
}

func TestRunDeleteCascadesAndKeepsWorkflow(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	wfSvc := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	runSvc := lifecycle.NewRunService(db)
	ctx := context.Background()
	keySvc := identity.NewWorkflowAPIKeys(db, keyowner.New(db).Check)

	wf := &workflowtest.Definition{ID: "wf-del-run", Name: "KeepMe", Graph: workflowtest.ValidGraph()}
	if err := wfSvc.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatal(err)
	}
	if _, err := keySvc.Create(ctx, "wf-del-run", "ops"); err != nil {
		t.Fatal(err)
	}

	const runID = "r-cascade"
	db.Create(&models.Run{ID: runID, WorkflowID: "wf-del-run", Status: "completed"})
	db.Create(&models.StateRun{RunID: runID, NodeID: "n"})
	db.Create(&models.RunVariable{RunID: runID, Name: "x"})
	db.Create(&models.Artifact{ID: "a-cascade", RunID: runID, Name: "doc"})
	db.Create(&models.Gate{RunID: runID, NodeID: "g"})
	db.Create(&models.ReactConversation{RunID: runID, NodeID: "c"})
	db.Create(&models.PreviewIssue{ID: "pi1", RunID: runID, NodeID: "preview", Body: "bug"})
	db.Create(&models.RunPreviewPort{RunID: runID, NodeID: "preview", Port: 3000, ProxyURL: "http://x"})
	db.Create(&models.SandboxLog{Name: "sbx-log-1", RunID: runID, NodeID: "n", Content: "log"})
	db.Create(&models.Sandbox{Name: "sbx-1", Purpose: "run", RunID: runID, Status: "stopped"})

	if err := runSvc.Delete(runID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var n int64
	for _, q := range []struct {
		name string
		cnt  func() int64
	}{
		{"run", func() int64 { db.Model(&models.Run{}).Where("id = ?", runID).Count(&n); return n }},
		{"state", func() int64 { db.Model(&models.StateRun{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"var", func() int64 { db.Model(&models.RunVariable{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"artifact", func() int64 { db.Model(&models.Artifact{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"gate", func() int64 { db.Model(&models.Gate{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"react", func() int64 { db.Model(&models.ReactConversation{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"previewIssue", func() int64 { db.Model(&models.PreviewIssue{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"previewPort", func() int64 { db.Model(&models.RunPreviewPort{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"sandboxLog", func() int64 { db.Model(&models.SandboxLog{}).Where("run_id = ?", runID).Count(&n); return n }},
		{"sandbox", func() int64 { db.Model(&models.Sandbox{}).Where("run_id = ?", runID).Count(&n); return n }},
	} {
		if got := q.cnt(); got != 0 {
			t.Fatalf("%s not cascaded: %d", q.name, got)
		}
	}

	if _, ok := wfSvc.Get("wf-del-run"); !ok {
		t.Fatal("WorkflowDef should remain")
	}
	if keys := keySvc.List(ctx, "wf-del-run"); len(keys) != 1 {
		t.Fatalf("WorkflowAPIKey should remain: %d", len(keys))
	}
}

func TestRunServiceListMixedSort(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	base := time.Date(2026, 7, 4, 18, 30, 0, 0, time.UTC)

	// running runs sort by started_at DESC
	db.Create(&models.Run{ID: "run-running-old", Status: "running", StartedAt: base.Add(10 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-running-new", Status: "running", StartedAt: base.Add(12 * time.Second), CreatedAt: base})

	// queued runs sort by created_at DESC (StartedAt zero)
	db.Create(&models.Run{ID: "run-queued-old", Status: "queued", CreatedAt: base.Add(8 * time.Second)})
	db.Create(&models.Run{ID: "run-queued-new", Status: "queued", CreatedAt: base.Add(11 * time.Second)})
	// tie-break: same created_at, higher id DESC
	db.Create(&models.Run{ID: "run-queued-tie-b", Status: "queued", CreatedAt: base.Add(9 * time.Second)})
	db.Create(&models.Run{ID: "run-queued-tie-a", Status: "queued", CreatedAt: base.Add(9 * time.Second)})

	// completed run sorts by started_at
	db.Create(&models.Run{ID: "run-completed", Status: "completed", StartedAt: base, CreatedAt: base.Add(-time.Hour)})

	got := s.List(nil, "", "")
	want := []string{
		"run-running-new",  // started_at 12s
		"run-queued-new",   // created_at 11s
		"run-running-old",  // started_at 10s
		"run-queued-tie-b", // created_at 9s, id tie-break DESC
		"run-queued-tie-a",
		"run-queued-old", // created_at 8s
		"run-completed",  // started_at 0
	}
	if len(got) != len(want) {
		t.Fatalf("list len = %d, want %d", len(got), len(want))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("index %d: got %s, want %s (full order: %v)", i, got[i].ID, id, idsOf(got))
		}
	}
}

func TestRunServiceListSortWhitelist(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	base := time.Date(2026, 7, 4, 18, 30, 0, 0, time.UTC)

	db.Create(&models.Run{ID: "run-high", Status: "running", Priority: models.PriorityHigh, StartedAt: base.Add(5 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-low", Status: "running", Priority: models.PriorityLow, StartedAt: base.Add(10 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-normal", Status: "completed", Priority: models.PriorityNormal, StartedAt: base.Add(8 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-queued", Status: "queued", Priority: models.PriorityNormal, CreatedAt: base.Add(12 * time.Second)})

	// Default / empty args: same hybrid-time DESC as TestRunServiceListMixedSort.
	defaultWant := []string{"run-queued", "run-low", "run-normal", "run-high"}
	for _, args := range [][]string{nil, {"", ""}, {"duration", "desc"}, {"priority", "up"}, {"started_at", ""}, {"", "desc"}} {
		got := s.List(nil, "", args...)
		if idsOf(got) == nil {
			t.Fatalf("args %#v: empty result", args)
		}
		for i, id := range defaultWant {
			if got[i].ID != id {
				t.Fatalf("default/illegal args %#v index %d: got %s, want %s (full: %v)", args, i, got[i].ID, id, idsOf(got))
			}
		}
	}

	prioDesc := s.List(nil, "", "priority", "desc")
	// Same priority: id DESC → run-queued before run-normal.
	wantPrioDesc := []string{"run-high", "run-queued", "run-normal", "run-low"}
	for i, id := range wantPrioDesc {
		if prioDesc[i].ID != id {
			t.Fatalf("priority desc index %d: got %s, want %s (full: %v)", i, prioDesc[i].ID, id, idsOf(prioDesc))
		}
	}

	prioAsc := s.List(nil, "", "priority", "asc")
	wantPrioAsc := []string{"run-low", "run-queued", "run-normal", "run-high"}
	for i, id := range wantPrioAsc {
		if prioAsc[i].ID != id {
			t.Fatalf("priority asc index %d: got %s, want %s (full: %v)", i, prioAsc[i].ID, id, idsOf(prioAsc))
		}
	}

	// started_at ASC: hybrid key ascending (oldest first).
	startedAsc := s.List(nil, "", "started_at", "asc")
	wantStartedAsc := []string{"run-high", "run-normal", "run-low", "run-queued"}
	for i, id := range wantStartedAsc {
		if startedAsc[i].ID != id {
			t.Fatalf("started_at asc index %d: got %s, want %s (full: %v)", i, startedAsc[i].ID, id, idsOf(startedAsc))
		}
	}

	startedDesc := s.List(nil, "", "started_at", "desc")
	for i, id := range defaultWant {
		if startedDesc[i].ID != id {
			t.Fatalf("started_at desc index %d: got %s, want %s (full: %v)", i, startedDesc[i].ID, id, idsOf(startedDesc))
		}
	}
}

func TestRunServiceListPageSortGlobalOrder(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	base := time.Date(2026, 7, 4, 18, 30, 0, 0, time.UTC)

	// Priorities 3,2,1 with two of each → global priority DESC across pages.
	ids := []string{"p3a", "p3b", "p2a", "p2b", "p1a", "p1b"}
	prios := []int{models.PriorityHigh, models.PriorityHigh, models.PriorityNormal, models.PriorityNormal, models.PriorityLow, models.PriorityLow}
	for i, id := range ids {
		db.Create(&models.Run{
			ID: id, Status: "completed", Priority: prios[i],
			StartedAt: base.Add(time.Duration(i) * time.Second), CreatedAt: base,
		})
	}

	page1, total, _ := s.ListPage(nil, "", 1, 2, "priority", "desc")
	page2, _, _ := s.ListPage(nil, "", 2, 2, "priority", "desc")
	page3, _, _ := s.ListPage(nil, "", 3, 2, "priority", "desc")
	if total != 6 {
		t.Fatalf("total=%d, want 6", total)
	}
	got := append(append(idsOf(page1), idsOf(page2)...), idsOf(page3)...)
	// Within same priority, id DESC tie-break.
	want := []string{"p3b", "p3a", "p2b", "p2a", "p1b", "p1a"}
	for i, id := range want {
		if got[i] != id {
			t.Fatalf("global order index %d: got %s, want %s (full: %v)", i, got[i], id, got)
		}
	}
}

func TestRunServiceListFilters(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := runmodule.New(db)
	base := time.Date(2026, 7, 4, 18, 30, 0, 0, time.UTC)

	db.Create(&models.Run{ID: "run-a", Status: "running", WorkflowID: "wf-1", StartedAt: base.Add(12 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-b", Status: "completed", WorkflowID: "wf-1", StartedAt: base.Add(10 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-c", Status: "running", WorkflowID: "wf-2", StartedAt: base.Add(8 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-d", Status: "failed", WorkflowID: "wf-2", StartedAt: base.Add(6 * time.Second), CreatedAt: base})
	db.Create(&models.Run{ID: "run-queued", Status: "queued", WorkflowID: "wf-1", CreatedAt: base.Add(11 * time.Second)})

	if len(s.List(nil, "", "")) != 5 {
		t.Fatalf("no filter: want 5 runs, got %d", len(s.List(nil, "", "")))
	}

	byStatus := s.List([]models.RunStatus{"running"}, "", "")
	if len(byStatus) != 2 {
		t.Fatalf("status filter: want 2, got %d", len(byStatus))
	}
	if byStatus[0].ID != "run-a" || byStatus[1].ID != "run-c" {
		t.Fatalf("status filter sort: got %v", idsOf(byStatus))
	}

	multiStatus := s.List([]models.RunStatus{"running", "failed"}, "", "")
	if len(multiStatus) != 3 {
		t.Fatalf("multi status OR: want 3, got %d", len(multiStatus))
	}
	wantMulti := []string{"run-a", "run-c", "run-d"}
	for i, id := range wantMulti {
		if multiStatus[i].ID != id {
			t.Fatalf("multi status index %d: got %s, want %s (full: %v)", i, multiStatus[i].ID, id, idsOf(multiStatus))
		}
	}

	byWf := s.List(nil, "wf-1", "")
	if len(byWf) != 3 {
		t.Fatalf("wf filter: want 3, got %d", len(byWf))
	}
	wantWf := []string{"run-a", "run-queued", "run-b"}
	for i, id := range wantWf {
		if byWf[i].ID != id {
			t.Fatalf("wf filter index %d: got %s, want %s (full: %v)", i, byWf[i].ID, id, idsOf(byWf))
		}
	}

	both := s.List([]models.RunStatus{"running"}, "wf-2", "")
	if len(both) != 1 || both[0].ID != "run-c" {
		t.Fatalf("AND filter: got %v, want [run-c]", idsOf(both))
	}

	multiAndWf := s.List([]models.RunStatus{"running", "failed"}, "wf-2", "")
	if len(multiAndWf) != 2 {
		t.Fatalf("multi status AND wf: want 2, got %d", len(multiAndWf))
	}
	wantMultiWf := []string{"run-c", "run-d"}
	for i, id := range wantMultiWf {
		if multiAndWf[i].ID != id {
			t.Fatalf("multi AND wf index %d: got %s, want %s", i, multiAndWf[i].ID, id)
		}
	}

	none := s.List([]models.RunStatus{"cancelled"}, "wf-1", "")
	if len(none) != 0 {
		t.Fatalf("empty intersection: got %v", idsOf(none))
	}
}

func idsOf(runs []models.Run) []string {
	out := make([]string, len(runs))
	for i, r := range runs {
		out[i] = r.ID
	}
	return out
}
