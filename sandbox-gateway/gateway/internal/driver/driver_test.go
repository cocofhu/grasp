package driver_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
)

func TestEarlierCreatesPreserveOperationIdentity(t *testing.T) {
	create := driver.InFlightWrite{Resource: "Secret", ResourceIdentity: driver.ResourceIdentity{CreateID: "create-1"}}
	update := driver.InFlightWrite{Resource: "Secret", ResourceIdentity: driver.ResourceIdentity{UID: "original", ReinstallID: "retry-1"}}
	replace := driver.InFlightWrite{ResourceIdentity: driver.ResourceIdentity{ReinstallID: "retry-2"}}
	inventory := driver.ReplacementInventory{Earlier: []driver.InFlightWrite{create, update, replace}}

	// A conditional update cannot recreate a deleted object. Both outstanding
	// creates must survive recovery, including the implicit Deployment.
	want := []driver.InFlightWrite{create, replace}
	got := inventory.EarlierCreates()
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected outstanding creates: %+v", got)
	}
	got[0].CreateID = "new-operation"
	if !slices.Equal(inventory.Earlier, []driver.InFlightWrite{create, update, replace}) {
		t.Fatal("filtering or updating the retry list mutated the saved inventory")
	}
}

func TestReplacementRejectionRetainsCauseAndLimitsPublicDetail(t *testing.T) {
	cause := errors.New("internal provider detail")
	for _, tc := range []struct {
		code         int32
		reason, want string
	}{
		{0, "", "replacement write rejected for Deployment"},
		{409, "", "replacement write rejected for Deployment (HTTP 409)"},
		{429, "TooManyRequests", "replacement write rejected for Deployment (HTTP 429 TooManyRequests)"},
	} {
		err := &driver.ReplacementRejection{Resource: "Deployment", Code: tc.code, Reason: tc.reason, Cause: cause}
		if err.Error() != tc.want || !errors.Is(err, cause) || !errors.Is(err, driver.ErrReplacementRejected) || errors.Is(err, driver.ErrCreateUncertain) {
			t.Errorf("unexpected rejection for HTTP %d: %v", tc.code, err)
		}
	}
}

func TestUncertainWritesRemainDistinctFromRejectionsAndCleanup(t *testing.T) {
	cause := errors.New("provider response lost")
	pending := &driver.PendingWrite{Resource: "Secret", UID: "original", Cause: cause}
	err := fmt.Errorf("restore: %w", pending)
	if !errors.Is(err, driver.ErrCreateUncertain) || !errors.Is(err, cause) || errors.Is(err, driver.ErrReplacementRejected) {
		t.Fatalf("lost pending write classification: %v", err)
	}
	var write *driver.PendingWrite
	if !errors.As(err, &write) || write.UID != "original" || write.Resource != "Secret" || write.Error() != cause.Error() {
		t.Fatalf("lost pending write details: %v", err)
	}
	for _, released := range []bool{false, true} {
		err := fmt.Errorf("delete: %w", &driver.CleanupPendingError{WorkloadReleased: released})
		var cleanup *driver.CleanupPendingError
		if !errors.As(err, &cleanup) || cleanup.WorkloadReleased != released || errors.Is(err, driver.ErrCreateUncertain) {
			t.Fatalf("lost cleanup progress: %v", err)
		}
	}
}

type targetedDriver struct {
	driver.Driver
	target driver.Target
}

func (d targetedDriver) Target() driver.Target { return d.target }

func TestTargetOfPreservesPoolScope(t *testing.T) {
	if got := driver.TargetOf(nil); got != (driver.Target{}) {
		t.Fatalf("store-only lookup claimed a target: %+v", got)
	}
	plain := fake.New()
	if got := driver.TargetOf(plain); got != (driver.Target{Kind: plain.Name()}) {
		t.Fatalf("unexpected fallback target: %+v", got)
	}
	want := driver.Target{Kind: "kubernetes", Endpoint: "https://cluster.invalid", Namespace: "workspaces"}
	if got := driver.TargetOf(targetedDriver{plain, want}); got != want {
		t.Fatalf("driver target changed: %+v", got)
	}
}

func TestSourceDirFollowsWorkspaceParent(t *testing.T) {
	for workspace, want := range map[string]string{
		"/root/workspace":          "/root/source",
		"/mnt/projects/team/tasks": "/mnt/projects/team/source",
		"/workspace":               "/source",
	} {
		if got := driver.SourceDir(workspace); got != want {
			t.Errorf("SourceDir(%q) = %q, want %q", workspace, got, want)
		}
	}
}
