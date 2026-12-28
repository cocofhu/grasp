package e2b

import (
	"context"
	"errors"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

const runnerFile = bootstrapRoot + "/runner"

func runnerFor(spec driver.Spec) link.Agent {
	return link.Agent{
		Pool: spec.Env[link.PoolEnv], Instance: spec.Env[link.InstanceEnv],
		Key: spec.Env[link.RunnerKeyEnv], Generation: spec.Env[link.GenerationEnv],
	}
}

func runnerIdentity(a link.Agent) string {
	return a.Key + "\n" + a.Generation
}

// Read the journal under the provider guard, then release it for remote I/O.
// VerifyRunner checks the revision again after observing the actual guest.
func (s *Shared) VerifyRunner(ctx context.Context, spec driver.Spec) bool {
	var snapshot *Driver
	err := s.with(ctx, spec.ID, func(_ context.Context, d *Driver) error {
		snapshot = d
		return nil
	})
	return err == nil && snapshot.VerifyRunner(ctx, spec)
}

func (d *Driver) VerifyRunner(ctx context.Context, spec driver.Spec) bool {
	e, err := d.lockEntry(spec.ID)
	if err != nil {
		return false
	}
	defer e.mu.Unlock()
	r, a := &e.record, runnerFor(spec)
	if !d.matchesWorkspace(r, spec) || r.Phase != "running" || r.Restore != nil || r.PausePending ||
		r.CaptureName != "" || r.IncompleteCreate || a.Binding() != r.RunnerBinding {
		return false
	}
	live, err := d.client.Get(ctx, r.Provider.ID)
	if err != nil || !d.matchesMachine(r, live) || live.TemplateID != r.Provider.TemplateID ||
		live.Metadata[restoreLabel] != r.Provider.Metadata[restoreLabel] ||
		live.Metadata[reinstallLabel] != r.Provider.Metadata[reinstallLabel] || !d.matchesInventory(ctx, r.ID, live.ID) {
		return false
	}
	content, err := d.client.bootstrapFile(ctx, &r.Provider, "runner")
	if err != nil || content != runnerIdentity(a) {
		return false
	}
	_, rev, err := d.opts.Cluster.Read(ctx, "e2b/"+spec.ID)
	return err == nil && rev == r.revision
}

func (d *Driver) matchesWorkspace(r *record, spec driver.Spec) bool {
	profile, err := d.opts.profile(spec)
	return err == nil && profile == r.Profile && r.RunnerBinding != "" && spec.Env[link.InstanceEnv] == r.ID &&
		r.WorkspaceDir != "" && spec.WorkspaceDir == r.WorkspaceDir
}

func (d *Driver) knownGuest(r *record, guest *Sandbox) bool {
	return guest != nil && d.owns(guest, r.ID) && (r.RunnerBinding == "" ||
		guest.State == "running" || guest.State == "paused" || guest.State == "stopped")
}

func (d *Driver) matchesMachine(r *record, guest *Sandbox) bool {
	return d.knownGuest(r, guest) && (r.RunnerBinding == "" || guest.State == "running") &&
		guest.CPUCount == int(r.Profile.CPUCores) && guest.MemoryMB == r.Profile.MemoryMB
}

func (d *Driver) matchesInventory(ctx context.Context, id, providerID string) bool {
	all, err := d.client.List(ctx, map[string]string{ownerLabel: d.opts.OwnerID, idLabel: id, driverLabel: "e2b"})
	if providerID == "" {
		return err == nil && len(all) == 0
	}
	return err == nil && len(all) == 1 && all[0].ID == providerID && all[0].State == "running"
}

func (s *Shared) SnapshotReplacement(ctx context.Context, id string) (bool, error) {
	var replace bool
	err := s.with(ctx, id, func(ctx context.Context, d *Driver) error {
		e, err := d.lookup(id)
		if err != nil {
			return err
		}
		replace, err = d.replacement(ctx, &e.record)
		return err
	})
	return replace, err
}

// A native pause retains its guest. A memory checkpoint can replace the
// source only after the provider confirms that the source no longer exists.
func (d *Driver) replacement(ctx context.Context, r *record) (bool, error) {
	point := latestRecoveryPoint(r)
	if point == nil && r.Restore == nil {
		return false, nil
	}
	if point == nil || point.SourceID != r.Provider.ID || (r.Phase != "paused" && r.Phase != "releasing") ||
		(r.Restore != nil && r.Restore.SourceID != point.SourceID) {
		return false, errors.New("inconsistent E2B snapshot source")
	}
	_, err := d.client.Get(ctx, point.SourceID)
	if errors.Is(err, ErrNotFound) {
		if (r.Restore == nil || !r.Restore.Dispatched) && !d.matchesInventory(ctx, r.ID, "") {
			return false, errors.New("E2B guest inventory does not confirm release")
		}
		return true, nil
	}
	if err == nil {
		err = errors.New("E2B snapshot source still present")
	}
	return false, err
}

// RetryNativeResume is called only on an explicit retry of a retained start.
// A new create or a different Runner generation cannot authorize Connect.
func (s *Shared) RetryNativeResume(ctx context.Context, spec driver.Spec) (bool, error) {
	retried := false
	err := s.with(ctx, spec.ID, func(ctx context.Context, d *Driver) error {
		e := d.entries[spec.ID]
		if e == nil || !e.record.ConnectPending {
			return nil
		}
		r := &e.record
		if r.Phase != "paused" || r.Restore != nil || r.LatestSnapshotID != "" ||
			!d.matchesWorkspace(r, spec) || runnerFor(spec).Binding() != r.RunnerBinding {
			return errors.New("E2B pending resume does not match the retained launch")
		}
		retried = true
		return d.Start(ctx, spec.ID)
	})
	return retried, err
}

func (s *Shared) StartSnapshot(ctx context.Context, spec driver.Spec) error {
	return s.with(ctx, spec.ID, func(ctx context.Context, d *Driver) error {
		e, err := d.lookup(spec.ID)
		if err != nil {
			return err
		}
		replace, err := d.replacement(ctx, &e.record)
		if err != nil {
			return err
		}
		a := runnerFor(spec)
		if !replace || !d.matchesWorkspace(&e.record, spec) || a.Binding() == "" || a.Binding() == e.record.RunnerBinding {
			return errors.New("E2B snapshot restore requires a fresh launch for the original workspace")
		}
		return d.start(ctx, spec.ID, a)
	})
}
