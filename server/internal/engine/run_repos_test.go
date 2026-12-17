package engine

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project/projecttest"
)

func TestStartRunSnapshotsBoundRepos(t *testing.T) {
	g := models.Graph{
		Nodes: []models.Node{{ID: "in", Type: "input"}, {ID: "out", Type: "output"}},
		Edges: []models.Edge{{ID: "e1", Source: "in", Target: "out"}},
	}
	eng, db := setupEngineGraph(t, g)
	for _, p := range []projecttest.Row{
		{ID: "p-web", Name: "web", RepoURL: "https://github.com/team/web.git", DefaultBranch: "main", RepoDirName: "web"},
		{ID: "p-api", Name: "api", RepoURL: "https://github.com/team/api.git", RepoDirName: "api"},
		{ID: "p-other", Name: "other", RepoURL: "https://github.com/team/other.git"},
	} {
		if err := projecttest.Create(db, &p); err != nil {
			t.Fatal(err)
		}
	}
	defaults := &models.WorkflowDefaults{Repos: []models.RepoChoice{{ProjectID: "p-web"}, {ProjectID: "p-api", Branch: "develop"}}}
	if err := db.Model(&workflowtest.Definition{ID: "wf"}).Select("Defaults").Updates(&workflowtest.Definition{Defaults: defaults}).Error; err != nil {
		t.Fatal(err)
	}
	start := func(picked *[]models.RepoChoice) (*models.Run, error) {
		return eng.StartRunWithFirstMessage("wf", nil, "test", "normal", nil, nil, "", nil, LaunchChoice{Repos: picked})
	}
	stored := func(t *testing.T, id string) []models.SessionRepo {
		t.Helper()
		var run models.Run
		if err := db.First(&run, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return run.Repos
	}

	all, err := start(nil)
	if err != nil {
		t.Fatal(err)
	}
	if repos := stored(t, all.ID); len(repos) != 2 || repos[0].RepoDirName != "web" || repos[0].Branch != "main" || repos[1].RepoDirName != "api" || repos[1].Branch != "develop" {
		t.Fatalf("all bound = %+v", repos)
	}

	subset, err := start(&[]models.RepoChoice{{ProjectID: "p-api", Branch: "feature/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if repos := stored(t, subset.ID); len(repos) != 1 || repos[0].ProjectID != "p-api" || repos[0].Branch != "feature/x" {
		t.Fatalf("subset = %+v", repos)
	}

	none, err := start(&[]models.RepoChoice{})
	if err != nil {
		t.Fatal(err)
	}
	if repos := stored(t, none.ID); len(repos) != 0 {
		t.Fatalf("explicit none = %+v", repos)
	}

	var before int64
	db.Model(&models.Run{}).Count(&before)
	if _, err := start(&[]models.RepoChoice{{ProjectID: "p-other"}}); !hasCode(err, apperr.RunRepoUnbound) {
		t.Fatalf("unbound repository accepted: %v", err)
	}
	if err := projecttest.Delete(db, "p-web"); err != nil {
		t.Fatal(err)
	}
	if _, err := start(nil); !hasCode(err, apperr.RunRepoDeleted) {
		t.Fatalf("deleted repository accepted: %v", err)
	}
	var after int64
	db.Model(&models.Run{}).Count(&after)
	if after != before {
		t.Fatal("a rejected repository choice created a run")
	}
	if repos := stored(t, all.ID); len(repos) != 2 {
		t.Fatal("a started run lost its snapshot")
	}
}
func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}
