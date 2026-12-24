package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestSandboxReclaimKeepsOriginalGuestWhenReleasePointIsMissing(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	row := &sandboxschema.Sandbox{
		Name:   sandboxtest.LocalID("grasp-sb-release-missing"),
		Status: sandboxstate.SandboxStatusSaving, RecoveryKind: sandboxstate.SandboxRecoveryKindFiles,
		RecoveryPhase: sandboxstate.SandboxRecoveryPhaseReleasing,
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ds.setStatus(row.Name, "running")
	ctx := context.Background()
	if err := s.Reclaim(ctx, row.ID); err == nil || err.Error() != "release recovery point is missing" {
		t.Fatalf("reclaim error = %v", err)
	}
	if got := s.Manager().Status(ctx, row.Name); got != string(sandboxstate.SandboxObservationRunning) {
		t.Fatalf("original guest status = %q", got)
	}
	var saved sandboxschema.Sandbox
	if err := db.First(&saved, row.ID).Error; err != nil || saved.Status != sandboxstate.SandboxStatusSaving || saved.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing {
		t.Fatalf("release intent changed: status=%q phase=%q err=%v", saved.Status, saved.RecoveryPhase, err)
	}
}
