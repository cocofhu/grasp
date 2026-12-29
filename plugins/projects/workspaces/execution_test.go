package projects_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func grant(t *testing.T, s *projects.Service, actor, projectID, target string, role membership.Role, execute bool) error {
	t.Helper()
	r, err := s.Members(t.Context(), actor, projectID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ChangeMember(t.Context(), actor, projectID, "", membership.Change{
		Revision: r.Revision, Username: target, Role: role, Execution: execute, Remove: role == membership.NoGrant,
	})
	return err
}

func TestProjectExecutionGrantAcrossNodes(t *testing.T) {
	forWorkspaceDatabases(t, checkProjectGrant)
}

func checkProjectGrant(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	a, b := projects.New(db, nil, nil, nil), projects.New(db, nil, nil, nil)
	defer a.Stop()
	defer b.Stop()
	disabled, audited := "", ""
	for _, s := range []*projects.Service{a, b} {
		s.SetMemberHooks(func(ctx context.Context, user string) error {
			if user == disabled {
				return errors.New("disabled")
			}
			return nil
		}, func(_ context.Context, actor, projectID, target, role string) error { audited = role; return nil })
	}
	p, err := a.CreateProject(ctx, "owner", api.ProjectInput{RequestID: uuid.NewString(), Name: "Shared"})
	if err != nil {
		t.Fatal(err)
	}
	change := func(actor, target string, role membership.Role, execution bool, expect bool) {
		t.Helper()
		if err := grant(t, a, actor, p.ID, target, role, execution); (err == nil) != expect {
			t.Fatalf("change by %q for %q (%s, %t) got %v", actor, target, role, execution, err)
		}
	}
	assertAccess := func(actor string, allow bool) {
		t.Helper()
		checkExecutionAccess(t, b, p.ID, actor, allow)
	}
	assertAccess("owner", true)
	assertAccess("outsider", false)
	change("owner", "dev", membership.Developer, false, true)
	change("owner", "admin", membership.Admin, false, true)
	assertAccess("admin", false)
	assertAccess("dev", false)
	change("admin", "dev", membership.Developer, true, false)
	change("owner", "viewer", membership.Viewer, true, false)
	change("owner", "dev", membership.ExecutingAdmin, false, false)
	change("owner", "dev", membership.Developer, true, true)
	if audited != string(membership.ExecutingDeveloper) {
		t.Fatal("execution missing from audit", audited)
	}
	assertAccess("dev", true)
	assertAccess("DEV", false)
	if r, err := b.Members(ctx, "dev", p.ID); err != nil || r.Role != membership.Developer || len(r.Members) != 1 || !r.Members[0].Execution {
		t.Fatal("roster", r, err)
	}
	if list, err := a.List(ctx, "owner"); err != nil || len(list) != 1 || !list[0].Collaborative || list[0].Shared {
		t.Fatal("owner list", list, err)
	}
	loc, err := b.Resolve(ctx, "dev", p.ID, "")
	if err != nil || loc.ProjectOwner != "owner" || !loc.Ready {
		t.Fatal(loc, err)
	}
	publish := func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			work := database.WithTx(ctx, tx)
			if err := b.LockSession(work, "dev", loc); err != nil {
				return err
			}
			enabled, err := b.CollaborationEnabled(work, p.ID)
			if err != nil || !enabled {
				t.Fatal("scope changed", enabled, err)
			}
			return nil
		})
	}
	if err = publish(); err != nil {
		t.Fatal(err)
	}
	disabled = "owner"
	assertAccess("owner", false)
	assertAccess("dev", false)
	status(t, publish(), http.StatusNotFound)
	disabled = "dev"
	assertAccess("dev", false)
	disabled = ""
	change("owner", "dev", membership.Developer, false, true)
	status(t, publish(), http.StatusNotFound)
	assertAccess("dev", false)
	if enabled, err := b.CollaborationEnabled(ctx, p.ID); err != nil || enabled {
		t.Fatal(enabled, err)
	}
	change("owner", "admin", membership.Admin, true, true)
	assertAccess("admin", true)
	change("admin", "dev", membership.Developer, true, false)
	change("admin", "admin", membership.NoGrant, false, true)
	assertAccess("admin", false)
}

func checkExecutionAccess(t *testing.T, peer *projects.Service, projectID, actor string, allow bool) {
	t.Helper()
	ctx := t.Context()
	owner, err := peer.ExecutionOwner(ctx, actor, projectID)
	if allow && (err != nil || owner != "owner") || !allow && (err == nil || owner != "") {
		t.Fatalf("execution for %q returned %q, %v", actor, owner, err)
	}
	if actor != "owner" {
		owners, err := peer.SharedExecutionProjects(ctx, actor)
		if err != nil || (owners[projectID] == "owner") != allow {
			t.Fatal("shared project lookup", actor, owners, err)
		}
		list, err := peer.List(ctx, actor)
		if err != nil || allow && (len(list) != 1 || list[0].ID != projectID || !list[0].Execution || !list[0].Shared || !list[0].Collaborative) || !allow && len(list) != 0 {
			t.Fatal("execution picker", actor, list, err)
		}
	}
}

func TestProjectExecutionWorkspaceGuards(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t, "web")
	f.service.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
	_, err := f.service.ConfigureSetup(ctx, "alice", f.root.ID, api.SetupConfig{RepositoryID: "web", Script: new("echo init")})
	if err != nil {
		t.Fatal(err)
	}
	if err = grant(t, f.service, "alice", f.root.ID, "member", membership.Developer, true); err != nil {
		t.Fatal(err)
	}
	p, err := f.service.List(ctx, "member")
	if err != nil || len(p) != 1 || p[0].SetupScripts != nil || len(p[0].Spaces) != 1 || p[0].Spaces[0].Repos[0].Setup != nil {
		t.Fatal(p, err)
	}
	_, err = f.service.ConfigureSetup(ctx, "member", f.root.ID, api.SetupConfig{RepositoryID: "web", Script: new("echo update")})
	status(t, err, http.StatusNotFound)
	_, err = f.service.CreateSpace(ctx, "member", f.root.ID, api.SpaceInput{RequestID: uuid.NewString(), Name: "new", Repos: []api.Pick{{RepositoryID: "extra"}}})
	status(t, err, http.StatusBadRequest)
	sp, err := f.service.CreateSpace(ctx, "member", f.root.ID, api.SpaceInput{RequestID: uuid.NewString(), Name: "shared", Repos: []api.Pick{{RepositoryID: "web"}}})
	if err != nil || !sp.Ready || len(sp.Repos) != 1 || sp.Repos[0].Setup != nil {
		t.Fatal(sp, err)
	}
	if loc, err := f.service.Resolve(ctx, "member", f.root.ID, sp.ID); err != nil || !loc.Ready || loc.ProjectOwner != "alice" {
		t.Fatal(loc, err)
	}
	_, err = f.service.DeleteSpace(ctx, "member", f.root.ID, sp.ID, api.DeleteInput{})
	status(t, err, http.StatusNotFound)
}

func TestTeamProjectLifecycle(t *testing.T) {
	ctx := t.Context()
	db := projectDB(t)
	s := projects.New(db, nil, nil, nil)
	defer s.Stop()
	s.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
	p, err := s.CreateProject(ctx, "owner", api.ProjectInput{RequestID: uuid.NewString(), Name: "Team"})
	if err != nil {
		t.Fatal(err)
	}
	sessions := &sessionRemoval{chats: []api.RemovalSession{{ID: "project-chat", SpaceID: p.DefaultSpaceID}}}
	s.SetWorkspaceSessions(sessions)
	attempts := 0
	s.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
		return projectstate.ResourceImpact{}, nil
	}, func(ctx context.Context, owner, id string, action projectstate.LifecycleAction) error {
		if _, err := s.ExecutionOwner(ctx, "admin", id); err == nil {
			t.Fatal("member admitted during cleanup")
		}
		attempts++
		return nil
	}, func(context.Context, string, []string, bool) error { return nil })
	if err := grant(t, s, "owner", p.ID, "admin", membership.Admin, true); err != nil {
		t.Fatal(err)
	}
	request := func(action projectstate.LifecycleAction) projectstate.LifecycleRequest {
		t.Helper()
		in := projectstate.LifecycleRequest{Action: action, Name: p.Name}
		if _, err := s.Lifecycle(ctx, "admin", p.ID, "", in); err == nil {
			t.Fatal("admin cannot authorize lifecycle changes")
		}
		v, err := s.Lifecycle(ctx, "owner", p.ID, "", in)
		if err != nil || len(v.Blockers) != 0 || v.Members != 2 || v.Sessions != 1 {
			t.Fatal(v, err)
		}
		in.Confirmation, in.Expires = v.Confirmation, v.Expires
		return in
	}
	run := func(in projectstate.LifecycleRequest, ok bool) {
		t.Helper()
		v, err := s.Lifecycle(ctx, "owner", p.ID, "", in)
		if (err == nil) != ok || v.Complete != ok {
			t.Fatal(v, err)
		}
	}
	run(request(projectstate.ArchiveProject), true)
	if _, err := s.ExecutionOwner(ctx, "admin", p.ID); err == nil {
		t.Fatal("access after archive")
	}
	run(request(projectstate.RestoreProject), true)
	if _, err := s.ExecutionOwner(ctx, "admin", p.ID); err != nil {
		t.Fatal(err)
	}
	stale := request(projectstate.DeleteProject)
	if err := grant(t, s, "owner", p.ID, "admin", membership.Developer, true); err != nil {
		t.Fatal(err)
	}
	run(stale, false)
	stale = request(projectstate.DeleteProject)
	sessions.foreign = 1
	run(stale, false)
	sessions.foreign = 0
	if attempts != 2 {
		t.Fatal("invalid confirmation started cleanup")
	}
	valid := request(projectstate.DeleteProject)
	run(valid, true)
	run(valid, true)
	if attempts != 3 || !sessions.remove {
		t.Fatal(attempts, sessions.remove)
	}
	if _, err := s.ExecutionOwner(ctx, "admin", p.ID); err == nil {
		t.Fatal("access after deletion")
	}
}

func TestMemberCandidateChecksStayReadOnly(t *testing.T) {
	ctx := t.Context()
	s := projects.New(projectDB(t), nil, nil, nil)
	defer s.Stop()
	available := true
	var audits int
	s.SetMemberHooks(func(_ context.Context, user string) error {
		switch user {
		case "owner", "admin", "viewer":
			return nil
		case "candidate":
			if available {
				return nil
			}
		}
		return errors.New("unavailable")
	}, func(context.Context, string, string, string, string) error {
		audits++
		return nil
	})
	p, err := s.CreateProject(ctx, "owner", api.ProjectInput{RequestID: uuid.NewString(), Name: "Team"})
	if err != nil {
		t.Fatal(err)
	}
	if err = grant(t, s, "owner", p.ID, "admin", membership.Admin, false); err != nil {
		t.Fatal(err)
	}
	if err = grant(t, s, "owner", p.ID, "viewer", membership.Viewer, false); err != nil {
		t.Fatal(err)
	}
	before, err := s.Members(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	check := func(actor, username string, expected bool) {
		t.Helper()
		response, err := s.ChangeMember(ctx, actor, p.ID, "", membership.Change{Revision: before.Revision, Username: username, CheckOnly: true})
		if err != nil || len(response) != 1 || response["ok"] != expected {
			t.Fatalf("lookup %q as %q: %v, %v", username, actor, response, err)
		}
	}
	for _, actor := range []string{"owner", "admin"} {
		check(actor, "unknown", false)
		check(actor, "admin", false)
		check(actor, "candidate", true)
		check(actor, "candidate", true)
	}
	in := membership.Change{Revision: before.Revision, Username: "candidate", CheckOnly: true}
	for _, actor := range []string{"viewer", "candidate"} {
		_, err = s.ChangeMember(ctx, actor, p.ID, "", in)
		status(t, err, http.StatusNotFound)
	}
	in.Role = membership.Viewer
	_, err = s.ChangeMember(ctx, "admin", p.ID, "", in)
	status(t, err, http.StatusBadRequest)
	available = false
	check("admin", "candidate", false)
	in.CheckOnly = false
	_, err = s.ChangeMember(ctx, "admin", p.ID, "", in)
	status(t, err, http.StatusBadRequest)
	after, err := s.Members(ctx, "owner", p.ID)
	if err != nil || before.Revision != after.Revision || len(after.Members) != 3 || audits != 2 {
		t.Fatalf("read-only lookup changed roster or grants: %+v, audits=%d err=%v", after, audits, err)
	}
}

func TestTeamDeletionRecoversAcrossNodes(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	task := f.create(api.SpaceInput{Name: "Task"})
	copySpace := f.create(api.SpaceInput{Name: "Independent", SourceSpaceID: task.ID, Isolated: true})
	peer := projects.New(f.db, nil, nil, nil)
	defer peer.Stop()
	sessions := &sessionRemoval{busy: copySpace.ID, chats: []api.RemovalSession{{ID: "shared", SpaceID: copySpace.ID, Title: "private title"}}}
	ownerDisabled := false
	previewErr := errors.New("preview cleanup is pending")
	var events []api.AccessEvent
	for _, node := range []*projects.Service{f.service, peer} {
		node.SetMemberHooks(func(_ context.Context, actor string) error {
			if actor == "alice" && ownerDisabled {
				return errors.New("disabled")
			}
			return nil
		}, func(context.Context, string, string, string, string) error { return nil })
		node.SetWorkspaceSessions(sessions)
		node.SetAccessAudit(func(_ context.Context, event api.AccessEvent) error {
			events = append(events, event)
			return nil
		})
		node.SetLifecycle(func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error) {
			return projectstate.ResourceImpact{}, nil
		}, func(context.Context, string, string, projectstate.LifecycleAction) error { return nil },
			func(_ context.Context, project string, ids []string, remove bool) error {
				if project != f.root.ID || len(ids) != 1 || ids[0] != "shared" || !remove {
					t.Fatalf("wrong preview cleanup scope: %s, %v, remove=%t", project, ids, remove)
				}
				return previewErr
			})
	}
	if err := grant(t, f.service, "alice", f.root.ID, "dev", membership.Developer, true); err != nil {
		t.Fatal(err)
	}
	in := projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name}
	submit := func(s *projects.Service) (projectstate.LifecycleView, error) {
		return s.Lifecycle(ctx, "alice", f.root.ID, "", in)
	}
	review, err := submit(peer)
	if err != nil || review.Spaces != 3 || review.IsolatedSpaces != 1 || review.Sessions != 1 || len(review.Blockers) != 1 || review.Blockers[0] != "sessions" {
		t.Fatal(review, err)
	}
	sessions.busy = ""
	// Working trees store checkout deadlines in seconds, while catalog
	// leases use milliseconds. An active checkout must block deletion.
	for _, offset := range []time.Duration{time.Minute, -time.Minute} {
		if err := f.db.Model(&store.TaskSpace{}).Where("id = ?", copySpace.ID).UpdateColumn("checkout_until", time.Now().Add(offset).Unix()).Error; err != nil {
			t.Fatal(err)
		}
		v, err := submit(peer)
		if err != nil || (v.BusySpaces == 1) != (offset > 0) || (len(v.Blockers) > 0) != (offset > 0) {
			t.Fatalf("checkout offset=%s review=%+v err=%v", offset, v, err)
		}
	}
	review, err = submit(peer)
	if err != nil || len(review.Blockers) != 0 {
		t.Fatal(review, err)
	}
	in.Confirmation, in.Expires = review.Confirmation, review.Expires
	ownerDisabled = true
	_, err = submit(f.service)
	status(t, err, http.StatusNotFound)
	ownerDisabled = false
	failed, err := submit(f.service)
	if err != nil || !failed.Pending || !failed.Failed || failed.Complete || failed.Operation == "" || sessions.remove {
		t.Fatal(failed, err)
	}
	if _, err = peer.ExecutionOwner(ctx, "dev", f.root.ID); err == nil {
		t.Fatal("retained access to a project pending cleanup")
	}
	in = projectstate.LifecycleRequest{Action: projectstate.DeleteProject, Name: f.root.Name, Resume: failed.Operation}
	previewErr = nil
	sessions.fail = true
	retried, err := submit(peer)
	if err != nil || !retried.Pending || !retried.Failed || retried.Complete || retried.Operation != failed.Operation {
		t.Fatal(retried, err)
	}
	sessions.fail = false
	done, err := submit(f.service)
	if err != nil || !done.Complete || done.Name != "" || done.Operation != failed.Operation || !sessions.remove {
		t.Fatal(done, err)
	}
	replayed, err := submit(peer)
	if err != nil || !replayed.Complete || replayed.Operation != failed.Operation || replayed.Name != "" || replayed.Sessions != 0 || replayed.Members != 0 {
		t.Fatal(replayed, err)
	}
	checkDeletionAudit(t, events, f.root.ID, failed.Operation)
}

func checkDeletionAudit(t *testing.T, events []api.AccessEvent, projectID, operation string) {
	t.Helper()
	wantSteps := []string{"project.lifecycle", "project.lifecycle.delete.start", "project.lifecycle.delete.finish", "project.lifecycle.delete.resume", "project.lifecycle.delete.finish", "project.lifecycle.delete.resume", "project.lifecycle.delete.finish"}
	if len(events) != len(wantSteps) {
		t.Fatalf("audit steps=%+v", events)
	}
	for i, event := range events {
		if event.Action != wantSteps[i] || event.ProjectID != projectID || event.Actor != "alice" || i > 0 && event.Operation != operation || event.Failed != (i == 0 || i == 2 || i == 4) {
			t.Fatalf("audit step %d=%+v", i, event)
		}
	}
}

func TestProjectAccessAuditGuardsWrites(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t, "web")
	s := f.service
	s.SetMemberHooks(func(context.Context, string) error { return nil }, func(context.Context, string, string, string, string) error { return nil })
	if err := grant(t, s, "alice", f.root.ID, "dev", membership.Developer, false); err != nil {
		t.Fatal(err)
	}
	var last api.AccessEvent
	offline := false
	s.SetAccessAudit(func(_ context.Context, e api.AccessEvent) error {
		last = e
		if offline {
			return errors.New("unavailable")
		}
		return nil
	})
	if err := grant(t, s, "dev", f.root.ID, "dev", membership.Admin, true); err == nil {
		t.Fatal("self promotion")
	}
	if last != (api.AccessEvent{Actor: "dev", ProjectID: f.root.ID, Action: "project.member.change", Failed: true}) {
		t.Fatal(last)
	}
	offline = true
	setup := api.SetupConfig{RepositoryID: "web", Script: new("echo setup")}
	if _, err := s.ConfigureSetup(ctx, "alice", f.root.ID, setup); err == nil {
		t.Fatal("setup change missing audit")
	}
	list, err := s.List(ctx, "alice")
	if err != nil || len(list) != 1 || len(list[0].SetupScripts) != 0 {
		t.Fatal(list, err)
	}
	offline = false
	if _, err := s.ConfigureSetup(ctx, "alice", f.root.ID, setup); err != nil || last != (api.AccessEvent{Actor: "alice", ProjectID: f.root.ID, Action: "project.setup.change"}) {
		t.Fatal(last, err)
	}
}
