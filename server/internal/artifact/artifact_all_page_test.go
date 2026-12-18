package artifact_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"

	"github.com/cocofhu/grasp/internal/models"
)

func TestArtifactAllPage(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifact.NewLegacyService(db)
	db.Create(&models.SoloSession{ID: "r-art", UserID: "alice", Title: "Run Title"})
	id, err := arts.Save("r-art", "n", "a.md", "markdown", "hi")
	if err != nil {
		t.Fatal(err)
	}
	page, total := arts.AllPage(artifactapi.Filter{UserID: "alice"}, 1, 10)
	if total < 1 || len(page) < 1 {
		t.Fatalf("AllPage: total=%d n=%d", total, len(page))
	}
	for _, a := range page {
		if a.Content != "" {
			t.Fatalf("AllPage should omit Content, got %q for %s", a.Content, a.Name)
		}
		if a.Name == "" || a.SizeBytes == 0 {
			t.Fatalf("AllPage meta incomplete: %+v", a)
		}
		if a.RunTitle != "Run Title" {
			t.Fatalf("AllPage run_title: got %q", a.RunTitle)
		}
	}
	rec, ok := arts.GetByID(id)
	if !ok || rec.Content != "hi" {
		t.Fatalf("GetByID should include Content: %+v ok=%v", rec, ok)
	}
	if _, total = arts.AllPage(artifactapi.Filter{UserID: "alice", Q: "a_"}, 1, 10); total != 0 {
		t.Fatalf("LIKE wildcard must be escaped, total=%d", total)
	}
	if _, total = arts.AllPage(artifactapi.Filter{UserID: "alice"}, 1, 10); total != 1 {
		t.Fatalf("unfiltered page total=%d", total)
	}
}

func TestArtifactAllPageByRun(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifact.NewLegacyService(db)
	now := time.Now()

	// Three runs under wf; run-new has two artifacts (newest latestAt).
	db.Create(&models.SoloSession{ID: "run-old", UserID: "alice", Title: "Old Run"})
	db.Create(&models.SoloSession{ID: "run-mid", UserID: "alice", Title: "Mid Run"})
	db.Create(&models.SoloSession{ID: "run-new", UserID: "alice", Title: "New Run"})
	db.Create(&models.SoloSession{ID: "run-other", UserID: "bob", Title: "Other WF"})
	db.Create(&models.SoloSession{ID: "run-loose", UserID: "charlie", Title: "Loose"})

	db.Create(&models.Artifact{ID: "a-old", RunID: "run-old", SessionID: "run-old", NodeID: "n", Name: "old.md", CreatedAt: now.Add(-3 * time.Hour)})
	db.Create(&models.Artifact{ID: "a-mid", RunID: "run-mid", SessionID: "run-mid", NodeID: "n", Name: "mid.md", CreatedAt: now.Add(-2 * time.Hour)})
	db.Create(&models.Artifact{ID: "a-new1", RunID: "run-new", SessionID: "run-new", NodeID: "plan", Name: "plan.json", CreatedAt: now.Add(-time.Hour)})
	db.Create(&models.Artifact{ID: "a-new2", RunID: "run-new", SessionID: "run-new", NodeID: "research", Name: "research.json", CreatedAt: now})
	db.Create(&models.Artifact{ID: "a-other", RunID: "run-other", SessionID: "run-other", NodeID: "n", Name: "other.md", CreatedAt: now})
	db.Create(&models.Artifact{ID: "a-loose", RunID: "run-loose", SessionID: "run-loose", NodeID: "n", Name: "loose.md", CreatedAt: now})

	// Page size 2 Runs: newest two are run-new + run-mid; total Run count = 3 under wf.
	page1, total := arts.AllPageByRun(artifactapi.Filter{UserID: "alice"}, 1, 2)
	if total != 3 {
		t.Fatalf("AllPageByRun total want 3 Runs, got %d", total)
	}
	runIDs := uniqueRunIDs(page1)
	if len(runIDs) != 2 {
		t.Fatalf("page1 want 2 Runs, got %v (arts=%d)", runIDs, len(page1))
	}
	if runIDs[0] != "run-new" || runIDs[1] != "run-mid" {
		t.Fatalf("page1 order want [run-new, run-mid], got %v", runIDs)
	}
	// Whole-Run: run-new must bring both artifacts (not split across pages).
	newCount := 0
	for _, a := range page1 {
		if a.RunID == "run-new" {
			newCount++
		}
	}
	if newCount != 2 {
		t.Fatalf("run-new whole-Run want 2 arts on page1, got %d", newCount)
	}

	page2, total2 := arts.AllPageByRun(artifactapi.Filter{UserID: "alice"}, 2, 2)
	if total2 != 3 {
		t.Fatalf("page2 total want 3, got %d", total2)
	}
	runIDs2 := uniqueRunIDs(page2)
	if len(runIDs2) != 1 || runIDs2[0] != "run-old" {
		t.Fatalf("page2 want [run-old], got %v", runIDs2)
	}
	// Cross-page integrity: run-new must not appear on page2.
	for _, a := range page2 {
		if a.RunID == "run-new" {
			t.Fatal("run-new must not be split onto page2")
		}
	}

	// Search hits research.json only → still returns whole run-new (plan.json too).
	hit, hitTotal := arts.AllPageByRun(artifactapi.Filter{UserID: "alice", Q: "research"}, 1, 20)
	if hitTotal != 1 {
		t.Fatalf("search total want 1 Run, got %d", hitTotal)
	}
	hitRuns := uniqueRunIDs(hit)
	if len(hitRuns) != 1 || hitRuns[0] != "run-new" {
		t.Fatalf("search want run-new, got %v", hitRuns)
	}
	if len(hit) != 2 {
		t.Fatalf("search whole-Run want 2 arts, got %d names=%v", len(hit), artifactNames(hit))
	}
	names := map[string]bool{}
	for _, a := range hit {
		names[a.Name] = true
		if a.RunTitle != "New Run" {
			t.Fatalf("search run_title want New Run, got %q", a.RunTitle)
		}
	}
	if !names["plan.json"] || !names["research.json"] {
		t.Fatalf("search whole-Run missing files: %v", names)
	}

	other, n := arts.AllPageByRun(artifactapi.Filter{UserID: "bob", SessionID: "run-other"}, 1, 20)
	if n != 1 || len(other) != 1 || other[0].Name != "other.md" {
		t.Fatalf("wrong owner: %+v total=%d", other, n)
	}
	if _, n = arts.AllPageByRun(artifactapi.Filter{UserID: "alice", SessionID: "run-other"}, 1, 20); n != 0 {
		t.Fatal("foreign session exposed")
	}
	if _, n = arts.AllPageByRun(artifactapi.Filter{}, 1, 20); n != 0 {
		t.Fatal("anonymous catalog exposed")
	}
	empty, eTotal := arts.AllPageByRun(artifactapi.Filter{UserID: "alice", Q: "zzznomatch999"}, 1, 20)
	if eTotal != 0 || len(empty) != 0 {
		t.Fatalf("no match want 0, got total=%d n=%d", eTotal, len(empty))
	}
}

func uniqueRunIDs(arts []models.Artifact) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range arts {
		if !seen[a.RunID] {
			seen[a.RunID] = true
			out = append(out, a.RunID)
		}
	}
	return out
}

func artifactNames(arts []models.Artifact) []string {
	out := make([]string, len(arts))
	for i, a := range arts {
		out[i] = a.Name
	}
	return out
}
