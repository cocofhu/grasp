package projects_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
)

func TestRolloutProjectWrites(t *testing.T) {
	ctx := t.Context()
	db := projectDB(t)
	applied := 0
	open := func(source string) *projects.Service {
		t.Setenv("GRASP_ROLLOUT_SOURCE_TABLES", source)
		s := projects.New(db, nil, nil, nil)
		t.Cleanup(s.Stop)
		s.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
		s.SetWorkspaceSessions(&sessionRemoval{})
		s.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
			return projectstate.ResourceImpact{}, nil
		}, func(context.Context, string, string, projectstate.LifecycleAction) error {
			applied++
			return nil
		}, func(context.Context, string, []string, bool) error { return nil })
		return s
	}
	legacy, current := open("46"), open("55")
	p, err := legacy.CreateProject(ctx, "owner", api.ProjectInput{Name: "App", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	change := membership.Change{Username: "member", Role: membership.Developer, Execution: true, Revision: p.Revision}
	if _, err := legacy.ChangeMember(ctx, "owner", p.ID, "", change); !apperr.IsCode(err, apperr.APIServiceUnavailable) {
		t.Fatal("new execution grant", err)
	}
	if _, err := current.ChangeMember(ctx, "owner", p.ID, "", change); err != nil {
		t.Fatal(err)
	}
	roster, err := legacy.Members(ctx, "owner", p.ID)
	if err != nil || len(roster.Members) != 2 {
		t.Fatal(roster, err)
	}
	if _, err := legacy.ChangeMember(ctx, "owner", p.ID, "", membership.Change{Username: "member", Remove: true, Revision: roster.Revision}); err != nil {
		t.Fatal("revocation", err)
	}
	for _, action := range []projectstate.LifecycleAction{projectstate.ArchiveProject, projectstate.DeleteProject} {
		preview, err := legacy.Lifecycle(ctx, "owner", p.ID, "", projectstate.LifecycleRequest{Action: action})
		if err != nil || preview.Confirmation == "" {
			t.Fatal(preview, err)
		}
		in := projectstate.LifecycleRequest{Action: action, Name: p.Name, Confirmation: preview.Confirmation, Expires: preview.Expires}
		if _, err = legacy.Lifecycle(ctx, "owner", p.ID, "", in); !apperr.IsCode(err, apperr.APIServiceUnavailable) || applied != 0 || !legacy.ProjectActive(ctx, "owner", p.ID) {
			t.Fatal("started a transition with legacy writers", err)
		}
		if action == projectstate.DeleteProject {
			done, err := current.Lifecycle(ctx, "owner", p.ID, "", in)
			if err != nil || !done.Complete {
				t.Fatal(done, err)
			}
			replay, err := legacy.Lifecycle(ctx, "owner", p.ID, "", in)
			if err != nil || replay.Operation != done.Operation || applied != 1 {
				t.Fatal("replay", replay, err)
			}
		}
	}
}
