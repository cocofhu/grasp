// Package fake provides an in-memory Driver for gateway unit tests.
package fake

import (
	"context"
	"fmt"
	"sync"
	"time"

	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// Driver is a thread-safe in-memory Driver. Create/Reinstall record Specs so
// tests can assert the environment and Config.
type Driver struct {
	mu sync.Mutex

	sandboxes map[string]*entry

	// Guarded by mu: Create/Reinstall run on service goroutines, so tests
	// read them through LastCreate / LastReinstall.
	lastCreate        *driver.Spec
	lastReinstall     *driver.Spec
	reinstallPreserve *bool
}

// LastCreate returns the Spec of the most recent Create, or nil.
func (d *Driver) LastCreate() *driver.Spec {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastCreate
}

// LastReinstall returns the Spec and preserveData flag of the most recent
// Reinstall, or nil, false, false when Reinstall has not run.
func (d *Driver) LastReinstall() (spec *driver.Spec, preserveData, called bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lastReinstall == nil {
		return nil, false, false
	}
	return d.lastReinstall, d.reinstallPreserve != nil && *d.reinstallPreserve, true
}

type entry struct {
	spec      driver.Spec
	status    driver.Status
	createdAt time.Time
	logs      string
	exit      *driver.ExitInfo
}

// New returns an empty fake Driver.
func New() *Driver {
	return &Driver{sandboxes: map[string]*entry{}}
}

func (d *Driver) Name() string { return "fake" }

func (d *Driver) Create(_ context.Context, spec driver.Spec) (*driver.Handle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cp := spec
	d.lastCreate = &cp
	d.sandboxes[spec.ID] = &entry{spec: spec, status: driver.StatusRunning, createdAt: time.Now()}
	return &driver.Handle{
		ID:        spec.ID,
		Name:      "fake-" + spec.ID,
		Status:    driver.StatusRunning,
		CreatedAt: time.Now(),
	}, nil
}

func (d *Driver) Start(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return fmt.Errorf("not found")
	}
	e.status = driver.StatusRunning
	return nil
}

func (d *Driver) Stop(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return fmt.Errorf("not found")
	}
	e.status = driver.StatusStopped
	return nil
}

func (d *Driver) Destroy(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.sandboxes, id)
	return nil
}

func (d *Driver) ReinstallID(_ context.Context, id string) (string, error) {
	spec, _ := d.SpecOf(id)
	return spec.ReinstallID, nil
}

func (d *Driver) Reinstall(_ context.Context, spec driver.Spec, preserveData bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cp := spec
	d.lastReinstall = &cp
	p := preserveData
	d.reinstallPreserve = &p
	d.sandboxes[spec.ID] = &entry{spec: spec, status: driver.StatusRunning}
	return nil
}

func (d *Driver) Get(_ context.Context, id string) (*driver.Handle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return &driver.Handle{ID: id, Name: "fake-" + id, Status: e.status}, nil
}

func (d *Driver) List(_ context.Context) ([]*driver.Handle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]*driver.Handle, 0, len(d.sandboxes))
	for id, e := range d.sandboxes {
		out = append(out, &driver.Handle{
			ID: id, Name: "fake-" + id, Status: e.status, CreatedAt: e.createdAt,
		})
	}
	return out, nil
}

// SeedOrphan inserts a workload without going through Create (for orphan-GC tests).
func (d *Driver) SeedOrphan(id string, createdAt time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sandboxes[id] = &entry{
		spec:      driver.Spec{ID: id},
		status:    driver.StatusRunning,
		createdAt: createdAt,
	}
}

func (d *Driver) VerifyRunner(_ context.Context, spec driver.Spec) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.sandboxes[spec.ID]
	return e != nil && e.status == driver.StatusRunning && e.spec.WorkspaceDir == spec.WorkspaceDir &&
		e.spec.Env[link.RunnerKeyEnv] == spec.Env[link.RunnerKeyEnv]
}

func (d *Driver) Status(_ context.Context, id string) (driver.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return driver.StatusNotFound, nil
	}
	return e.status, nil
}

// SetLogs sets canned PID1 logs for a seeded/created sandbox (unit tests).
func (d *Driver) SetLogs(id, content string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e, ok := d.sandboxes[id]; ok {
		e.logs = content
	}
}

// Logs returns canned container logs for tests (empty when unset).
func (d *Driver) Logs(_ context.Context, id string, _ int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return "", fmt.Errorf("not found")
	}
	return e.logs, nil
}

// SetExit sets the canned last exit for a sandbox (unit tests).
func (d *Driver) SetExit(id string, e *driver.ExitInfo) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if s, ok := d.sandboxes[id]; ok {
		s.exit = e
	}
}

// LastExit returns the canned last exit (nil when unset).
func (d *Driver) LastExit(_ context.Context, id string) (*driver.ExitInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return nil, fmt.Errorf("not found")
	}
	return e.exit, nil
}

// SpecOf returns the last stored Spec for id (for assertions).
func (d *Driver) SpecOf(id string) (driver.Spec, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.sandboxes[id]
	if !ok {
		return driver.Spec{}, false
	}
	return e.spec, true
}
