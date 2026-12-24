package projects_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestProjectOwnershipAcrossAdmissionAndRetry(t *testing.T) {
	forWorkspaceDatabases(t, checkProjectOwnership)
}

func checkProjectOwnership(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	service := projects.New(db, nil, nil, nil)
	t.Cleanup(service.Stop)

	// Both accounts use the same request key and payload.
	input := api.ProjectInput{RequestID: uuid.NewString(), Name: "Notes"}
	create := func(actor string) api.Project {
		t.Helper()
		p, err := service.CreateProject(ctx, actor, input)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	alice, bob := create("alice"), create("bob")
	if alice.ID == bob.ID || create("alice").ID != alice.ID || create("bob").ID != bob.ID {
		t.Fatal("project retries must stay with the creating account")
	}
	list, err := service.List(ctx, "bob")
	if err != nil || len(list) != 1 || list[0].ID != bob.ID {
		t.Fatalf("wrong project selection: %+v, %v", list, err)
	}
	loc, err := service.Resolve(ctx, "alice", alice.ID, "")
	if err != nil || loc.ProjectOwner != "alice" {
		t.Fatalf("invalid sandbox binding: %+v, %v", loc, err)
	}
	data, err := json.Marshal(loc)
	if err != nil || bytes.Contains(data, []byte(loc.ProjectOwner)) {
		t.Fatalf("internal owner in serialized location: %s, %v", data, err)
	}
	admit := func(actor string, loc api.Location) error {
		return db.Transaction(func(tx *gorm.DB) error {
			return service.LockSession(database.WithTx(ctx, tx), actor, loc)
		})
	}
	status(t, admit("bob", loc), http.StatusNotFound)
	stale := loc
	stale.ProjectOwner = "bob"
	status(t, admit("alice", stale), http.StatusConflict)
	if err := admit("alice", loc); err != nil {
		t.Fatal(err)
	}
}

// SaveSelection writes workspace progress first. A mismatch on the project
// owner must roll back that write even when both revisions still match.
func TestProjectOwnerMismatchRollsBackSelection(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	rows := store.New(f.db)
	p, err := rows.Project(ctx, "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	space, err := rows.Space(ctx, p.ID, p.DefaultSpaceID)
	if err != nil {
		t.Fatal(err)
	}
	p.Owner = "bob"
	before := space.Revision
	status(t, rows.SaveSelection(ctx, &p, &space), http.StatusConflict)
	current, err := rows.Space(ctx, p.ID, p.DefaultSpaceID)
	if err != nil || space.Revision != before || current.Revision != before {
		t.Fatalf("workspace revision moved from %d to %d, %v", before, current.Revision, err)
	}
}
