package e2b

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

func TestSnapshotRunnerIdentity(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	ctx := t.Context()
	original, err := sb.Env()
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	if p.env[link.IdentityFileEnv] != "/run/grasp-e2b/runner" {
		t.Error("Runner has no private identity file")
	}
	p.mu.Unlock()
	for _, keep := range []int{1, 2} {
		svc := service.New(s, st, cfg)
		if err := svc.Stop(ctx, sb.ID, keep); err != nil {
			t.Fatal(err)
		}
		if err := svc.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := svc.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		row, err := st.Get(ctx, sb.ID)
		if err != nil {
			t.Fatal(err)
		}
		env, err := row.Env()
		if err != nil {
			t.Fatal(err)
		}
		h, err := s.Get(ctx, sb.ID)
		if err != nil || h.Name != fmt.Sprintf("guest-%d", keep) || h.Status != driver.StatusRunning {
			t.Fatalf("keep=%d unexpected provider identity or state: %v", keep, err)
		}
		for _, key := range []string{link.RunnerKeyEnv, link.GenerationEnv} {
			if (env[key] == original[key]) != (keep == 1) {
				t.Errorf("keep=%d incorrect launch rotation for %s", keep, key)
			}
		}
		p.mu.Lock()
		if p.created != keep || string(p.files["/run/grasp-e2b/runner"]) != env[link.RunnerKeyEnv]+"\n"+env[link.GenerationEnv] {
			t.Errorf("keep=%d provider guest does not have the committed launch", keep)
		}
		p.mu.Unlock()
	}
}

func runnerSpec(id string) driver.Spec {
	spec := lifecycleSpec(id)
	spec.Env[link.PoolEnv] = "local"
	spec.Env[link.InstanceEnv] = id
	spec.Env[link.RunnerKeyEnv] = rand.Text() + rand.Text()
	spec.Env[link.GenerationEnv] = rand.Text()
	return spec
}

func TestGuestIgnoresContainerWorkspaceHint(t *testing.T) {
	spec := runnerSpec("guest")
	spec.Env[link.TmpfsWorkspaceEnv] = spec.WorkspaceDir
	env, err := launchEnvironment(spec, runnerFor(spec))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := env[link.TmpfsWorkspaceEnv]; ok {
		t.Fatal("container workspace hint would disable VM metrics")
	}
}

func TestVerifyRunnerRequiresLiveUniqueGuest(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	spec := runnerSpec("runner")
	ctx := t.Context()
	h, err := s.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(ctx, spec.ID); err != nil || st != driver.StatusRunning || !s.VerifyRunner(ctx, spec) {
		t.Fatal("initial guest not available", err)
	}
	other := spec
	other.WorkspaceDir = "/other"
	if s.VerifyRunner(ctx, other) || s.VerifyRunner(ctx, runnerSpec(spec.ID)) {
		t.Fatal("wrong workspace or launch admitted")
	}
	p.mu.Lock()
	identity := p.files[runnerFile]
	p.files[runnerFile] = []byte("stale")
	p.mu.Unlock()
	if s.VerifyRunner(ctx, spec) {
		t.Fatal("stale guest identity admitted")
	}
	p.mu.Lock()
	p.files[runnerFile] = identity
	p.getStatus = http.StatusServiceUnavailable
	p.mu.Unlock()
	if s.VerifyRunner(ctx, spec) {
		t.Fatal("cached status admitted the Runner")
	}
	p.mu.Lock()
	p.getStatus = 0
	guest := p.sandboxes[h.Name]
	guest.State = "unknown"
	p.mu.Unlock()
	if s.VerifyRunner(ctx, spec) {
		t.Fatal("unknown guest state admitted")
	}
	p.mu.Lock()
	guest.State = "running"
	duplicate := *guest
	duplicate.ID = "late"
	p.sandboxes[duplicate.ID] = &duplicate
	p.mu.Unlock()
	if s.VerifyRunner(ctx, spec) {
		t.Fatal("more than one writer")
	}
	p.mu.Lock()
	delete(p.sandboxes, duplicate.ID)
	p.resourceMismatch = true
	p.mu.Unlock()
	if s.VerifyRunner(ctx, spec) {
		t.Fatal("provider resource mismatch")
	}
}

func TestSnapshotRequiresFreshRunnerBeforeActivation(t *testing.T) {
	p := newLifecycleProvider(t)
	s := newManualMaintenanceGateway(t, p)
	old := runnerSpec("restore")
	next := runnerSpec(old.ID)
	ctx := t.Context()
	if _, err := s.Create(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := s.PauseSnapshot(ctx, old.ID, 2); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.getStatus = http.StatusServiceUnavailable
	p.mu.Unlock()
	if replace, err := s.SnapshotReplacement(ctx, old.ID); err == nil || replace {
		t.Fatal("unverified source treated as absent")
	}
	p.mu.Lock()
	p.getStatus = 0
	p.uploadStatus = http.StatusServiceUnavailable
	p.mu.Unlock()
	if replace, err := s.SnapshotReplacement(ctx, old.ID); err != nil || !replace {
		t.Fatal("missing replacement", err)
	}
	if s.Start(ctx, old.ID) == nil || s.StartSnapshot(ctx, old) == nil {
		t.Fatal("snapshot recovered without a new launch")
	}
	if s.StartSnapshot(ctx, next) == nil || s.VerifyRunner(ctx, old) || s.VerifyRunner(ctx, next) {
		t.Fatal("unconfirmed identity write opened the replacement")
	}
	p.mu.Lock()
	p.uploadStatus = 0
	p.mu.Unlock()
	if replace, err := s.SnapshotReplacement(ctx, old.ID); err != nil || !replace {
		t.Fatal("pending restore lost on retry", err)
	}
	if err := s.StartSnapshot(ctx, next); err != nil {
		t.Fatal(err)
	}
	if s.VerifyRunner(ctx, old) || !s.VerifyRunner(ctx, next) {
		t.Fatal("wrong admission after restoring the checkpoint")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.created != 2 || len(p.snapshots) != 1 {
		t.Fatal("retry replayed creation or lost the original snapshot")
	}
}

func TestSnapshotRetryAfterIdentityWriteLoss(t *testing.T) {
	p := newLifecycleProvider(t)
	s, st, cfg, sb := liveService(t, p)
	ctx := t.Context()
	svc := service.New(s, st, cfg)
	if err := svc.Stop(ctx, sb.ID, 2); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.uploadStatus = http.StatusServiceUnavailable
	p.mu.Unlock()
	if err := svc.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err == nil {
		t.Fatal("lost Runner identity upload acknowledged")
	}
	if err := svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err := st.Get(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.uploadStatus = 0
	p.mu.Unlock()
	peer := service.New(s, st, cfg)
	if err := peer.StartPrepared(ctx, sb.ID, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := peer.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := st.Get(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.EnvJSON != pending.EnvJSON || row.Status != models.StatusRunning {
		t.Fatal("retry must complete the same launch")
	}
	next := lifecycleSpec(sb.ID)
	next.Env, err = row.Env()
	if err != nil || !s.VerifyRunner(ctx, next) {
		t.Fatal("pending snapshot could not finish the identity write", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.created != 2 || len(p.snapshots) != 1 {
		t.Fatal("retry did not reuse the pending provider guest and original snapshot")
	}
}
