package resident

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
)

func doctorFixture(t *testing.T) (*Service, *sandboxtest.FakeGateway) {
	t.Helper()
	cfg := storageconfig.DatabaseConfig{Driver: storageconfig.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	state := &dockerState{}
	svc := newSandboxService(t, db, state)
	return svc, state.fg
}

func TestDoctorHandoff(t *testing.T) {
	svc, fg := doctorFixture(t)
	ctx := t.Context()
	// The production project registry does not contain diagnostic IDs.
	svc.SetProjectActive(func(context.Context, string, string) bool { return false })
	for _, id := range []string{"archived", doctorPrefix + "untrusted"} {
		if _, err := svc.ProjectSandbox(ctx, id, id, nil); !errors.Is(err, errSandboxNotReady) {
			t.Fatalf("regular allocation for %q did not enforce the project barrier: %v", id, err)
		}
		if _, err := svc.ProjectSandboxInPool(ctx, id, id, nil, "pool"); !errors.Is(err, errSandboxNotReady) {
			t.Fatalf("pool allocation for %q did not enforce the project barrier: %v", id, err)
		}
	}
	name, err := svc.createDoctorSandbox(ctx, 5*time.Second)
	if err != nil || name == "" || !fg.Has(name) {
		t.Fatalf("expected a live diagnostic guest, got %q, %v", name, err)
	}
	if err := svc.DestroyDoctorSandbox(ctx, name); err != nil {
		t.Fatal(err)
	}
	assertNoDoctorGuest(t, svc)
}

func TestDoctorRejected(t *testing.T) {
	svc, fg := doctorFixture(t)
	fg.FailCreate = true
	if name, err := svc.createDoctorSandbox(t.Context(), 5*time.Second); name != "" || err == nil {
		t.Fatalf("rejected launch returned %q, %v", name, err)
	}
	assertNoDoctorGuest(t, svc)
}

func TestDoctorDisconnected(t *testing.T) {
	svc, _ := doctorFixture(t)
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc.conversationBridgeReady = func(context.Context, *gateway.Sandbox) error {
		cancel()
		return nil
	}
	if name, err := svc.createDoctorSandbox(request, 5*time.Second); name != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("disconnected request returned %q, %v", name, err)
	}
	assertNoDoctorGuest(t, svc)
}

func assertNoDoctorGuest(t *testing.T, svc *Service) {
	t.Helper()
	waitFor(t, "diagnostic reservation and guest to be released", func() bool {
		rows, err := sandboxrecords.NewRecords(svc.db).StartupResidents()
		inventory := svc.mgr.ManagedInventory(t.Context())
		guests, listErr := inventory.Guests, inventory.Err()
		return err == nil && len(rows) == 0 && listErr == nil && len(guests) == 0
	})
}

func TestDoctorTimeout(t *testing.T) {
	t.Run("late success", func(t *testing.T) { checkDoctorTimeout(t, nil) })
	t.Run("late rejection", func(t *testing.T) { checkDoctorTimeout(t, errors.New("bridge rejected")) })
}

func checkDoctorTimeout(t *testing.T, bridgeErr error) {
	t.Helper()
	svc, fg := doctorFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	user := sandboxrecord.Resident{Name: sandboxtest.LocalID("user"), ProjectOwner: "alice", ProjectID: "shop", Status: sandboxstate.SandboxStatusRunning}
	if err := svc.createSandboxRow(&user); err != nil {
		t.Fatal(err)
	}
	fg.Seed(user.Name)
	if err := svc.DestroyDoctorSandbox(ctx, user.Name); err == nil {
		t.Fatal("ordinary project unprotected")
	}

	// Hold the authenticated bridge after the Gateway has accepted the guest.
	accepted := make(chan string, 1)
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	svc.conversationBridgeReady = func(_ context.Context, guest *gateway.Sandbox) error {
		accepted <- guest.ID
		<-resume
		return bridgeErr
	}
	name, err := svc.createDoctorSandbox(ctx, 100*time.Millisecond)
	if name != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed out launch returned %q, %v", name, err)
	}
	var guest string
	select {
	case guest = <-accepted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	records := sandboxrecords.NewRecords(svc.db)
	observed, err := svc.mgr.Gateway().Inspect(ctx, guest)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := records.ByName(observed.Labels[gateway.CorrelationNameKey()])
	if err != nil || pending.StartState != sandboxstate.SandboxStartAllocating || pending.CleanupPending {
		t.Fatalf("timing out took over reconciliation: %v", err)
	}
	if err := svc.DestroyDoctorSandbox(ctx, pending.Name); err == nil {
		t.Fatal("accepted removal by unconfirmed reservation name")
	}
	if usage, err := svc.Capacity(); err != nil || usage.Used != 2 || !fg.Has(guest) {
		t.Fatalf("unconfirmed guest released: %+v, %v", usage, err)
	}
	release()
	waitFor(t, "unclaimed diagnostic guest and reservation to disappear", func() bool {
		present, err := records.HasResident(pending.ID)
		return err == nil && !present && !fg.Has(guest)
	})
	live, err := svc.Get(user.ID)
	if err != nil || live.Status != sandboxstate.SandboxStatusRunning || live.Name != user.Name || !fg.Has(user.Name) {
		t.Fatalf("cleanup affected another project: %v", err)
	}
}

func TestDoctorCleanupPreservesRetry(t *testing.T) {
	svc, fg := doctorFixture(t)
	fg.FailCreate = true
	ctx := t.Context()
	const project = doctorPrefix + "retry"
	records := sandboxrecords.NewRecords(svc.db)
	failed := func() *sandboxrecord.Resident {
		t.Helper()
		start, err := svc.ProjectSandbox(ctx, project, project, nil)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "reconciler to confirm release", func() bool {
			row, err := records.Get(start.ID)
			return err == nil && row.StartState == sandboxstate.SandboxStartReleased
		})
		return start
	}
	first, retry := failed(), failed()
	if first.ID != retry.ID || first.Token == retry.Token || first.Name == retry.Name {
		t.Fatal("expected a new reservation on the same resident")
	}
	// A retry may win before the observer reads the row, or after the read
	// and before it attempts to forget the previous failure.
	if done, err := svc.releaseDoctorStart(ctx, first); !done || err != nil {
		t.Fatalf("old observation remained active: %v", err)
	}
	if err := records.DeleteReleasedStart(ctx, first); err != nil {
		t.Fatal(err)
	}
	if live, err := records.Get(retry.ID); err != nil || live.Token != retry.Token {
		t.Fatalf("stale cleanup removed the replacement: %v", err)
	}
}
