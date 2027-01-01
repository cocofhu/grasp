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
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func (r *sessionRemoval) OtherProjectSessions(context.Context, string, string) (int, error) {
	return r.foreign, nil
}

func TestProjectLifecycleAcrossNodes(t *testing.T) {
	forWorkspaceDatabases(t, checkProjectLifecycle)
}

func TestSandboxAdmissionHoldsProjectLockUntilCommit(t *testing.T) {
	forWorkspaceDatabases(t, checkSandboxAdmissionLock)
}

func checkSandboxAdmissionLock(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	start := projects.New(db, nil, nil, nil)
	defer start.Stop()
	p, err := start.CreateProject(ctx, "owner", api.ProjectInput{Name: "Shop", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Connection(func(conn *gorm.DB) error {
		if err := limitRemovalLockWait(conn); err != nil {
			return err
		}
		remover := projects.New(conn, nil, nil, nil)
		defer remover.Stop()
		remover.SetWorkspaceSessions(new(sessionRemoval))
		remover.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
			return projectstate.ResourceImpact{}, nil
		}, func(context.Context, string, string, projectstate.LifecycleAction) error { return nil },
			func(context.Context, string, []string, bool) error { return nil })
		in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: p.Name}
		submit := func() (projectstate.LifecycleView, error) {
			return remover.Lifecycle(ctx, "owner", p.ID, "", in)
		}
		view, err := submit()
		if err != nil {
			return err
		}
		in.Confirmation, in.Expires = view.Confirmation, view.Expires
		if err := db.Transaction(func(tx *gorm.DB) error {
			admission := database.WithTx(ctx, tx)
			if !start.ProjectActive(admission, "owner", p.ID) || start.ProjectActive(admission, "other", p.ID) {
				return errors.New("incorrect sandbox admission scope")
			}
			if _, err := submit(); err == nil {
				return errors.New("deletion bypassed a sandbox reservation")
			}
			return nil
		}); err != nil {
			return err
		}
		done, err := submit()
		if err == nil && !done.Complete {
			return errors.New("deletion failed after reservation commit")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil || restricted.OtherSessions != 1 || len(restricted.Blockers) != 0 || len(restricted.Warnings) != 1 || restricted.Warnings[0] != "team" {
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
	_, err = b.RenameProject(ctx, "owner", p.ID, projectstate.RenameInput{Name: "Archived", Revision: &p.Revision})
	status(t, err, 404)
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

func TestProjectLifecycleRevalidatesBeforeRelease(t *testing.T) {
	ctx := t.Context()
	db := projectDB(t)
	a, b := projects.New(db, nil, nil, nil), projects.New(db, nil, nil, nil)
	a.SetWorkspaceSessions(&sessionRemoval{})
	var probes, applied int
	change := true
	a.SetLifecycle(func(ctx context.Context, user, id string, action projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		probes++
		report := projectstate.ResourceImpact{Stamp: "stable"}
		if change && probes == 3 {
			if b.ProjectActive(ctx, user, id) {
				t.Fatal("missing barrier")
			}
			report.Stamp = "changed"
		}
		return report, nil
	}, func(context.Context, string, string, projectstate.LifecycleAction) error {
		applied++
		return nil
	}, func(context.Context, string, []string, bool) error { return nil })
	p, err := a.CreateProject(ctx, "owner", api.ProjectInput{Name: "app", RequestID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	run := func(action projectstate.LifecycleAction) error {
		t.Helper()
		probes = 0
		in := projectstate.LifecycleRequest{Action: action, Name: p.Name}
		v, err := a.Lifecycle(ctx, "owner", p.ID, "", in)
		if err != nil {
			t.Fatal(err)
		}
		in.Confirmation, in.Expires = v.Confirmation, v.Expires
		_, err = a.Lifecycle(ctx, "owner", p.ID, "", in)
		return err
	}
	if err := run(projectstate.ArchiveProject); err == nil || applied != 0 || !b.ProjectActive(ctx, "owner", p.ID) {
		t.Fatal("changed archive scope", err, applied)
	}
	change = false
	if err := run(projectstate.ArchiveProject); err != nil || applied != 1 {
		t.Fatal(err, applied)
	}
	change = true
	if err := run(projectstate.RestoreProject); err == nil || applied != 1 || b.ProjectActive(ctx, "owner", p.ID) {
		t.Fatal("changed restore scope", err, applied)
	}
	list, err := b.Archives(ctx, "owner")
	if err != nil || len(list) != 1 || list[0].Pending || list[0].Action != projectstate.ArchiveProject {
		t.Fatal(list, err)
	}
	change = false
	if err := run(projectstate.RestoreProject); err != nil || !b.ProjectActive(ctx, "owner", p.ID) {
		t.Fatal(err)
	}
}

func TestDeleteProjectWarnsWithoutRequiringCheckout(t *testing.T) {
	f := newFixture(t, "web")
	ctx := t.Context()
	sessions := &sessionRemoval{}
	f.service.SetWorkspaceSessions(sessions)
	var resources projectstate.ResourceImpact
	var probeErr error
	removed := 0
	f.service.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		return resources, probeErr
	}, func(context.Context, string, string, projectstate.LifecycleAction) error {
		removed++
		return nil
	}, func(context.Context, string, []string, bool) error { return nil })
	review := func() projectstate.LifecycleView {
		t.Helper()
		v, err := f.service.Lifecycle(ctx, "alice", f.root.ID, "", projectstate.LifecycleRequest{Action: projectstate.DeleteProject})
		if err != nil || v.Repositories != 1 || v.Confirmation == "" {
			t.Fatal(v, err)
		}
		return v
	}
	initial := review()
	if len(initial.Blockers) != 0 || len(initial.Warnings) != 0 {
		t.Fatal(initial.Blockers)
	}
	req := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name, Confirmation: initial.Confirmation, Expires: initial.Expires}
	resources = projectstate.ResourceImpact{Allocated: true, Points: 1, Stamp: "saved"}
	stopped := review()
	if len(stopped.Blockers) != 0 || len(stopped.Warnings) != 1 || stopped.Warnings[0] != "checkout" {
		t.Fatal(stopped)
	}
	resources.Running = true
	resources.Unverified = true
	if v := review(); len(v.Blockers) != 0 || len(v.Warnings) != 1 || v.Warnings[0] != "unknown" {
		t.Fatal("missing local data warning", v)
	}
	resources = projectstate.ResourceImpact{}
	probeErr = errors.New("guest offline")
	if v := review(); len(v.Blockers) != 0 || len(v.Warnings) != 1 || v.Warnings[0] != "unknown" {
		t.Fatal("missing inspection warning", v)
	}
	done, err := f.service.Lifecycle(ctx, "alice", f.root.ID, "", req)
	if err != nil || !done.Complete || removed != 1 || !sessions.remove {
		t.Fatal("checkout or inspection failure blocked deletion", done, err)
	}
}
