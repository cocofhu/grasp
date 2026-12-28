package projects_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
)

func (r *sessionRemoval) OtherProjectSessions(context.Context, string, string) (int, error) {
	return r.foreign, nil
}

func TestProjectLifecycleAcrossNodes(t *testing.T) {
	forWorkspaceDatabases(t, checkProjectLifecycle)
}

func checkProjectLifecycle(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	a, b := projects.New(db, nil, nil, nil), projects.New(db, nil, nil, nil)
	sessions := &sessionRemoval{}
	fail := true
	calls := 0
	for _, s := range []*projects.Service{a, b} {
		s.SetWorkspaceSessions(sessions)
		s.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
			return projectstate.ResourceImpact{}, nil
		}, func(ctx context.Context, user, id string, action projectstate.LifecycleAction) error {
			calls++
			if b.ProjectActive(ctx, user, id) {
				t.Fatal("admitted while fenced")
			}
			if fail {
				return errors.New("backup unavailable")
			}
			return nil
		}, func(context.Context, string, []string, bool) error { return nil })
	}
	input := api.ProjectInput{Name: "Shop", RequestID: uuid.NewString()}
	p, err := a.CreateProject(ctx, "owner", input)
	if err != nil {
		t.Fatal(err)
	}
	preview := func(action projectstate.LifecycleAction) projectstate.LifecycleRequest {
		v, err := a.Lifecycle(ctx, "owner", p.ID, "", projectstate.LifecycleRequest{Action: action})
		if err != nil || v.Confirmation == "" || len(v.Blockers) > 0 {
			t.Fatal(v, err)
		}
		return projectstate.LifecycleRequest{Action: action, Confirmation: v.Confirmation, Expires: v.Expires}
	}
	send := func(in projectstate.LifecycleRequest, ok bool) projectstate.LifecycleView {
		t.Helper()
		out, err := b.Lifecycle(ctx, "owner", p.ID, "", in)
		if (err == nil) != ok {
			t.Fatal(out, err)
		}
		return out
	}
	if _, err = a.Lifecycle(ctx, "peer", p.ID, "", projectstate.LifecycleRequest{Action: projectstate.ArchiveProject}); err == nil {
		t.Fatal("wrong owner")
	}
	sessions.foreign = 1
	restricted, err := a.Lifecycle(ctx, "owner", p.ID, "", projectstate.LifecycleRequest{Action: projectstate.DeleteProject})
	if err != nil || restricted.OtherSessions != 1 || len(restricted.Blockers) == 0 {
		t.Fatal(restricted, err)
	}
	sessions.foreign = 0
	first := preview(projectstate.ArchiveProject)
	expired := first
	expired.Expires = 1
	send(expired, false)
	sessions.chats = []api.RemovalSession{{ID: "chat", SpaceID: p.DefaultSpaceID}}
	send(first, false)
	failed := send(preview(projectstate.ArchiveProject), true)
	if !failed.Pending || !failed.Failed || failed.Complete || failed.Operation == "" {
		t.Fatal(failed)
	}
	list, err := a.Archives(ctx, "owner")
	if err != nil || len(list) != 1 || list[0].Operation != failed.Operation {
		t.Fatal(list, err)
	}
	fail = false
	if !send(projectstate.LifecycleRequest{Resume: failed.Operation, Action: projectstate.ArchiveProject}, true).Complete {
		t.Fatal("resume")
	}
	if b.ProjectActive(ctx, "owner", p.ID) {
		t.Fatal("archive visible")
	}
	if !send(preview(projectstate.RestoreProject), true).Complete || !a.ProjectActive(ctx, "owner", p.ID) {
		t.Fatal("restore")
	}
	del := preview(projectstate.DeleteProject)
	del.Name = "shop"
	send(del, false)
	del.Name = "Shop"
	result := send(del, true)
	if !result.Complete || result.Name != "" || !sessions.remove {
		t.Fatal(result)
	}
	if send(del, true).Operation != result.Operation || calls != 4 {
		t.Fatal("duplicate operation")
	}
	if _, err := a.CreateProject(ctx, "owner", input); err == nil {
		t.Fatal("creation replay")
	}
}
