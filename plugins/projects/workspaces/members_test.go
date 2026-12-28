package projects_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
)

func TestMembersAcrossNodes(t *testing.T) {
	ctx := t.Context()
	db := projectDB(t)
	a, b := projects.New(db, nil, nil, nil), projects.New(db, nil, nil, nil)
	active := func(_ context.Context, user string) error {
		if user == "disabled" {
			return errors.New("inactive")
		}
		return nil
	}
	fail := false
	writes := 0
	audit := func(context.Context, string, string, string, string) error {
		if fail {
			return errors.New("offline")
		}
		writes++
		return nil
	}
	a.SetMemberHooks(active, audit)
	b.SetMemberHooks(active, audit)
	project, err := a.CreateProject(ctx, "owner", api.ProjectInput{Name: "Shop", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	id := project.ID
	change := func(actor, target string, role membership.Role, ok bool) {
		t.Helper()
		r, err := a.Members(ctx, actor, id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = b.ChangeMember(ctx, actor, id, "", membership.Change{Username: target, Role: role, Revision: r.Revision, Remove: role == ""})
		if (err == nil) != ok {
			t.Fatalf("change by %s to %s: %v", actor, target, err)
		}
	}
	change("owner", "disabled", membership.Viewer, false)
	change("owner", "bob", membership.Admin, true)
	change("owner", "sue", membership.Admin, true)
	change("bob", "sue", membership.Viewer, false)
	change("bob", "owner", "", false)
	change("bob", "bob", membership.Admin, false)
	change("bob", "viewer", membership.Viewer, true)
	change("bob", "viewer", membership.Viewer, false)
	change("viewer", "viewer", membership.Admin, false)
	fail = true
	change("owner", "viewer", "", false)
	fail = false
	if r, err := b.Members(ctx, "viewer", id); err != nil || len(r.Members) != 1 {
		t.Fatal(r, err)
	}
	if list, err := a.SharedProjects(ctx, "viewer"); err != nil || len(list) != 1 || list[0].SetupScripts != nil {
		t.Fatal(list, err)
	}
	if _, err := a.Resolve(ctx, "viewer", id, ""); err == nil {
		t.Fatal("execution leaked")
	}
	if _, err := a.ChangeMember(ctx, "owner", id, "", membership.Change{Username: "bob", Remove: true, Revision: project.Revision}); err == nil {
		t.Fatal("stale write")
	}
	change("bob", "viewer", membership.Developer, true)
	change("viewer", "viewer", "", true)
	if list, err := a.SharedProjects(ctx, "viewer"); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if _, err := a.Members(ctx, "viewer", id); err == nil || writes != 5 {
		t.Fatal("revoke or audit failed", writes)
	}
}

func TestSharedProjectsBatchAndDisabledOwner(t *testing.T) {
	ctx := t.Context()
	s := projects.New(projectDB(t), nil, nil, nil)
	defer s.Stop()
	checks := map[string]int{}
	disabled := false
	s.SetMemberHooks(func(_ context.Context, user string) error {
		checks[user]++
		if disabled && user == "owner" {
			return errors.New("disabled")
		}
		return nil
	}, func(context.Context, string, string, string, string) error { return nil })
	for _, name := range []string{"a", "b", "c"} {
		p, err := s.CreateProject(ctx, "owner", api.ProjectInput{Name: name, RequestID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.ChangeMember(ctx, "owner", p.ID, "", membership.Change{Username: "viewer", Role: membership.Viewer, Revision: p.Revision}); err != nil {
			t.Fatal(err)
		}
	}
	clear(checks)
	list, err := s.SharedProjects(ctx, "viewer")
	if err != nil || len(list) != 3 || checks["owner"] != 1 || checks["viewer"] != 1 {
		t.Fatal(list, checks, err)
	}
	for _, p := range list {
		if len(p.Spaces) != 1 || p.Spaces[0].ID != p.DefaultSpaceID {
			t.Fatal(p)
		}
	}
	disabled = true
	if list, err := s.SharedProjects(ctx, "viewer"); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if _, err := s.Members(ctx, "viewer", list[0].ID); err == nil {
		t.Fatal("granted access with disabled owner")
	}
}
