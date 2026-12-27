package service

import (
	"context"
	"maps"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

// A persisted running row and a valid launch ticket outlive the provider
// observation that produced them. Neither proves that this is still the writer.
func TestRunnerRequiresLiveWorkspace(t *testing.T) {
	s, d, _ := testService(t)
	ctx := t.Context()
	row, err := s.Create(ctx, CreateRequest{WorkspaceDir: "/saved/project"})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, row.ID)
	saved := *d.LastCreate()
	a := runnerIdentity(saved.Env)
	if err := d.Stop(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if s.currentRunner(ctx, row.ID, a.Binding()) {
		t.Error("admitted a stopped device")
	}
	if err := d.Destroy(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if s.currentRunner(ctx, row.ID, a.Binding()) {
		t.Error("admitted a missing device")
	}
	for _, tc := range []struct {
		name   string
		change func(*driver.Spec)
	}{
		{"other allocation", func(spec *driver.Spec) { spec.Env[link.RunnerKeyEnv] = link.Issue(s.cfg.Pool.Secret, a.Pool, row.ID) }},
		{"other workspace", func(spec *driver.Spec) { spec.WorkspaceDir = "/different" }},
	} {
		live := saved
		live.Env = maps.Clone(saved.Env)
		tc.change(&live)
		if _, err := d.Create(ctx, live); err != nil {
			t.Fatal(err)
		}
		if s.currentRunner(ctx, row.ID, a.Binding()) {
			t.Errorf("admitted %s under a reused sandbox ID", tc.name)
		}
	}
	if _, err := d.Create(ctx, saved); err != nil || !s.currentRunner(ctx, row.ID, a.Binding()) {
		t.Fatal("legitimate reconnect rejected", err)
	}
}

func runnerProject(t *testing.T) (*SandboxService, *fake.Driver, *models.Sandbox, driver.Spec) {
	t.Helper()
	d := fake.New()
	s := New(d, nil, Config{Pool: fixturePool()})
	row := &models.Sandbox{ID: "project", Image: "local", Status: models.StatusRunning}
	spec := driver.Spec{
		ID: row.ID, Image: row.Image, WorkspaceDir: "/project",
		Env:    map[string]string{"GRASP_PROJECT_RUNTIME": "1"},
		Labels: map[string]string{"grasp.gateway.id": s.cfg.Pool.ID},
	}
	if err := s.cfg.Pool.attach(row.ID, spec.Env, spec.Labels); err != nil {
		t.Fatal(err)
	}
	row.SetLabels(spec.Labels)
	row.SetEnv(spec.Env)
	if err := saveSpec(row, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	return s, d, row, spec
}

// The persisted launch, provider and connection owner advance independently.
// Retain each admission callback just as an already open Session does.
func TestRunnerAdmissionLifecycle(t *testing.T) {
	ctx := t.Context()
	s, d, row, spec := runnerProject(t)
	owner := "original"
	register := func(conn string) func(context.Context) bool {
		return s.runnerAdmission(row.ID, binding(spec.Env), func(_ context.Context, id string) (*models.Sandbox, error) {
			if id != row.ID {
				t.Fatal("unexpected sandbox lookup")
			}
			return row, nil
		}, func(context.Context) bool { return owner == conn })
	}
	old := register(owner)
	if !old(ctx) {
		t.Fatal("initial project unavailable")
	}
	if err := d.Stop(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if old(ctx) {
		t.Fatal("admitted paused device before state commit")
	}
	row.Status = models.StatusStopped
	if err := d.Start(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if old(ctx) {
		t.Fatal("provider readiness overrode persisted pause")
	}
	row.Status = models.StatusCreating
	spec.Env = maps.Clone(spec.Env)
	if err := s.prepareSnapshot(row, &spec); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	replacement := d.LastCreate()
	if old(ctx) {
		t.Fatal("old connection admitted during recovery")
	}
	row.Status = models.StatusRunning
	if old(ctx) {
		t.Fatal("old connection admitted before new registration")
	}
	owner = "replacement"
	next := register(owner)
	if next(ctx) || next(context.WithValue(ctx, runnerOpenToken{}, runnerAccess{binding(spec.Env), runnerStream})) {
		t.Fatal("registration exposed an unconfirmed workspace")
	}
	checkWriterHandoff(t, row, &spec, next)
	if !next(ctx) || old(ctx) {
		t.Fatal("confirmed workspace has wrong owner")
	}
	owner = "reconnected"
	reconnected := register(owner)
	if next(ctx) || !reconnected(ctx) {
		t.Fatal("same launch must admit only its current connection")
	}
	if _, _, reinstalled := d.LastReinstall(); reinstalled || d.LastCreate() != replacement {
		t.Fatal("reconnect replaced the live workload")
	}
}

func checkWriterHandoff(t *testing.T, row *models.Sandbox, spec *driver.Spec, admit func(context.Context) bool) {
	t.Helper()
	ctx := t.Context()
	exchange := func(revision, writer string) string {
		t.Helper()
		grant, err := exchangeWorkspaceWriter(spec, revision, writer)
		if err != nil {
			t.Fatal(err)
		}
		if err := saveSpec(row, *spec); err != nil {
			t.Fatal(err)
		}
		return grant
	}
	first := exchange(spec.RestoreRevision, "")
	previous := context.WithValue(ctx, runnerOpenToken{}, runnerAccess{first, runnerStream})
	if !admit(previous) || admit(ctx) {
		t.Fatal("private writer did not have exclusive access")
	}
	revision := workspaceRevision(first)
	second := exchange(revision, "")
	successor := context.WithValue(ctx, runnerOpenToken{}, runnerAccess{second, runnerStream})
	if admit(previous) || !admit(successor) || admit(ctx) {
		t.Fatal("workspace handoff did not exclude prior and public writers")
	}
	_, staleClaim := exchangeWorkspaceWriter(spec, revision, "")
	_, staleCommit := exchangeWorkspaceWriter(spec, "", first)
	if staleClaim == nil || staleCommit == nil {
		t.Fatal("stale writer could reclaim or confirm")
	}
	exchange("", second)
	if _, err := exchangeWorkspaceWriter(spec, "", second); admit(successor) || err == nil {
		t.Fatal("confirmation did not consume the writer")
	}
}

func TestRunnerAdmissionRechecksLaunch(t *testing.T) {
	s, d, row, spec := runnerProject(t)
	ctx := t.Context()
	launch := binding(spec.Env)
	current := true
	var afterRead func()
	admit := s.runnerAdmission(row.ID, launch, func(context.Context, string) (*models.Sandbox, error) {
		snapshot := *row
		if afterRead != nil {
			afterRead()
			afterRead = nil
		}
		return &snapshot, nil
	}, func(context.Context) bool { return current })

	afterRead = func() { current = false }
	if admit(ctx) {
		t.Fatal("missed reconnect during admission")
	}
	current = true
	afterRead = func() { row.UpdatedAt = row.UpdatedAt.Add(time.Second) }
	if admit(ctx) {
		t.Fatal("missed lifecycle change during verification")
	}
	row.WorkloadReleased = true
	if admit(ctx) {
		t.Fatal("admitted released workload")
	}
	row.WorkloadReleased = false
	// A retained restart can change only the launch, even while the route
	// still names the original connection and the workspace remains public.
	env := maps.Clone(spec.Env)
	env[link.GenerationEnv] = "next-boot"
	row.SetEnv(env)
	if admit(ctx) || admit(context.WithValue(ctx, runnerOpenToken{}, runnerAccess{launch, runnerStream})) {
		t.Fatal("reused an old entry after a generation change")
	}
	row.SetEnv(spec.Env)
	spec.WorkspaceDir = "/other"
	if _, err := d.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if admit(ctx) {
		t.Fatal("running device with a different workspace admitted")
	}
}
