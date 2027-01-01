package resident

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

const archiveSpaceID = "de3ef2d3-b21c-436c-80d0-1d365e581a4f"

func (f *stopFixture) installArchiveGuest(t *testing.T) (live, restored, rel string) {
	t.Helper()
	live, restored = filepath.Join(t.TempDir(), "workspace"), filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(filepath.Join(filepath.Dir(live), "source"), 0700); err != nil {
		t.Fatal(err)
	}
	rel = filepath.Join(".grasp-spaces", archiveSpaceID, "draft.txt")
	draft := filepath.Join(live, rel)
	if err := os.MkdirAll(filepath.Dir(draft), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draft, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}
	// The two temp directories stand in for the old and new guests. Run the
	// real archive and worktree validation scripts against those directories.
	t.Cleanup(f.fg.Commands.Set(func(ctx context.Context, command string, stdin io.Reader) ([]byte, error) {
		var cmd *exec.Cmd
		switch {
		case strings.Contains(command, "'bash' '-s' '--'"):
			args := []string{"-s", "--", live}
			if strings.Contains(command, "'--stamp'") {
				args = append(args, "--stamp")
			}
			args = append(args, gateway.WorkspaceArchiveExcludes...)
			cmd = exec.CommandContext(ctx, "bash", args...)
		case strings.Contains(command, "'python3' '-s'"):
			script, err := io.ReadAll(stdin)
			if err != nil {
				return nil, err
			}
			body := string(script)
			if body == projectGitSafety {
				// Never run the deletion probe against the host workspace.
				body = strings.Replace(body, `root="/root/workspace"`, "root="+strconv.Quote(live), 1)
				if body == projectGitSafety {
					return nil, errors.New("missing guest root in deletion probe")
				}
			}
			stdin = strings.NewReader(body)
			cmd = exec.CommandContext(ctx, "python3", "-I", "-")
		case strings.Contains(command, "-xzf"):
			cmd = exec.CommandContext(ctx, "tar", "-C", filepath.Dir(restored), "-xzf", "-")
		default:
			return nil, nil
		}
		cmd.Stdin = stdin
		return cmd.Output()
	}))
	return live, restored, rel
}

func TestEditAfterArchiveKeepsGuestUntilSuccessfulRetry(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	live, restored, rel := f.installArchiveGuest(t)
	draft := filepath.Join(live, rel)
	checks := 0
	f.sbx.SetProjectValidator(func(ctx context.Context, _, _ string, validator worktree.Validator) error {
		trees := []worktree.Tree{{SpaceID: archiveSpaceID}}
		if _, waking := validator.(worktree.Credentials); waking {
			return (&gateway.Sandbox{Executor: f.fg.Commands.Run, WorkspaceDir: restored}).ValidateWorktrees(ctx, trees)
		}
		checks++
		if checks == 2 {
			// A background process overwrites a file with the same number of
			// bytes after the archive has been stored. Git state is unchanged.
			if err := os.WriteFile(draft, []byte("v2"), 0600); err != nil {
				return err
			}
		}
		return (&gateway.Sandbox{Executor: f.fg.Commands.Run, WorkspaceDir: live}).WorktreePreflight().ValidateWorktrees(ctx, trees)
	})
	if err := f.sbx.Stop(t.Context(), id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("expected a changed workspace, got %v", err)
	}
	if f.recovery(t).Status != sandboxstate.SandboxStatusRunning || checks != 2 {
		t.Fatalf("unexpected release after %d preflights", checks)
	}
	f.stop(t)
	f.resume(t)
	actual, err := os.ReadFile(filepath.Join(restored, rel))
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != "v2" {
		t.Fatalf("retry restored %q instead of the late edit", actual)
	}
}

func TestRetryChecksRunningGuestBeforeReleasing(t *testing.T) {
	for _, action := range []string{"sweep", "wake", "stop", "unchanged"} {
		t.Run(action, func(t *testing.T) { checkRetryAgainstRunningGuest(t, action) })
	}
}

func checkRetryAgainstRunningGuest(t *testing.T, action string) {
	f := newStopFixture(t)
	live, restored, rel := f.installArchiveGuest(t)
	ctx := t.Context()
	id := f.recovery(t).ID
	f.fg.FailStop = true
	if err := f.sbx.Stop(ctx, id); err == nil {
		t.Fatal("expected failed Stop")
	}
	row := f.recovery(t)
	if row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing || len(row.RecoveryPoints) != 1 || row.RecoveryPoints[0].WorkspaceStamp == "" {
		t.Fatal("missing durable release stamp")
	}
	f.fg.FailStop = false
	f.sbx.teardownLive(id)
	want := "v1"
	if action != "unchanged" {
		want = "v2"
		if err := os.WriteFile(filepath.Join(live, rel), []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
	}
	switch action {
	case "wake":
		if _, warm, err := f.sbx.ensureObserved(ctx, f.observedByName(t, row.Name)); err != nil || !warm {
			t.Fatalf("did not keep original guest on wake: warm=%v err=%v", warm, err)
		}
	case "stop":
		if err := f.sbx.Stop(ctx, id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
			t.Fatalf("stale release was not rejected: %v", err)
		}
	default:
		f.sbx.RetryRecoveryCleanup(ctx)
	}
	after := f.recovery(t)
	if after.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseUnset {
		t.Fatalf("release still pending: %s", after.RecoveryPhase)
	}
	if action != "unchanged" {
		if after.Status != sandboxstate.SandboxStatusRunning || f.sbx.Manager().Status(ctx, after.Name) != string(sandboxstate.SandboxObservationRunning) {
			t.Fatal("late edit did not keep original guest")
		}
		f.stop(t)
	} else if after.Status != sandboxstate.SandboxStatusStopped {
		t.Fatal("unchanged guest was not released")
	}
	f.resume(t)
	if got, err := os.ReadFile(filepath.Join(restored, rel)); err != nil || string(got) != want {
		t.Fatalf("restored %q, want %q: %v", got, want, err)
	}
}

func TestRejectedArchivePreservesPreviousRestorePoint(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.SetBackupKeep(1)
	live, restored, rel := f.installArchiveGuest(t)
	f.stop(t)
	row := f.recovery(t)
	good := row.RecoveryPoints[0]
	f.resume(t)
	if data, err := os.ReadFile(filepath.Join(restored, rel)); err != nil || string(data) != "v1" {
		t.Fatalf("first restore: %q %v", data, err)
	}
	checks := 0
	f.sbx.SetProjectValidator(func(_ context.Context, _, _ string, _ worktree.Validator) error {
		checks++
		if checks == 2 {
			return os.WriteFile(filepath.Join(live, rel), []byte("during save"), 0600)
		}
		return nil
	})
	ctx := t.Context()
	if err := f.sbx.Stop(ctx, row.ID); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("expected concurrent edit: %v", err)
	}
	failed := f.recovery(t)
	latest, ok := residentRecord(failed).LatestRecoveryPoint()
	if !ok || latest.Key != good.Key || len(failed.RecoveryPoints) != 2 || !failed.RecoveryPoints[0].Deleting {
		t.Fatalf("published an unverified point: %+v", failed.RecoveryPoints)
	}
	f.sbx.RetryRecoveryCleanup(ctx)
	after := f.recovery(t)
	if len(after.RecoveryPoints) != 1 || after.RecoveryPoints[0].Key != good.Key {
		t.Fatalf("wrong archive survived cleanup: %+v", after.RecoveryPoints)
	}
	if err := f.sbx.verifyRecoveryPoint(ctx, good); err != nil {
		t.Fatal(err)
	}
	if rc, err := f.store.Open(ctx, failed.RecoveryPoints[0].Key); err == nil {
		_ = rc.Close()
		t.Fatal("rejected archive was not cleaned up")
	}
}

func TestReleaseLosesArchiveWithOriginalStillRunning(t *testing.T) {
	f := newStopFixture(t)
	live, restored, rel := f.installArchiveGuest(t)
	ctx := t.Context()
	id := f.recovery(t).ID
	f.fg.FailStop = true
	if err := f.sbx.Stop(ctx, id); err == nil {
		t.Fatal("expected failed Stop")
	}
	f.fg.FailStop = false
	f.sbx.teardownLive(id)
	row := f.recovery(t)
	if err := f.store.Delete(ctx, row.RecoveryPoints[0].Key); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"pending", "stopped"} {
		f.fg.SetStatus(row.Name, status)
		f.sbx.RetryRecoveryCleanup(ctx)
		if r := f.recovery(t); r.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing || r.RecoveryPoints[0].Deleting {
			t.Fatalf("uncertain guest lost its recovery point: %s", status)
		}
	}
	f.fg.SetStatus(row.Name, "running")
	if _, warm, err := f.sbx.ensureObserved(ctx, f.observedByName(t, row.Name)); err != nil || !warm {
		t.Fatalf("failed to return to live guest: warm=%v err=%v", warm, err)
	}
	if r := f.recovery(t); r.RecoveryPhase != "" || !r.RecoveryPoints[0].Deleting {
		t.Fatal("missing archive still published")
	}
	if err := os.WriteFile(filepath.Join(live, rel), []byte("v2"), 0600); err != nil {
		t.Fatal(err)
	}
	f.stop(t)
	f.resume(t)
	if got, err := os.ReadFile(filepath.Join(restored, rel)); err != nil || string(got) != "v2" {
		t.Fatalf("restored %q, %v", got, err)
	}
}

func TestEditAtReleaseBoundaryKeepsOriginal(t *testing.T) {
	for _, at := range []string{"before releasing", "provider stop"} {
		t.Run(at, func(t *testing.T) {
			f := newStopFixture(t)
			live, restored, rel := f.installArchiveGuest(t)
			draft := filepath.Join(live, rel)
			written := make(chan error, 1)
			write := sync.OnceFunc(func() { written <- os.WriteFile(draft, []byte("v2"), 0600) })
			if at == "before releasing" {
				// After the last comparison but before release is authorized.
				if err := f.db.Callback().Update().Before("gorm:update").Register("test:last-edit", func(tx *gorm.DB) {
					if update, ok := tx.Statement.Dest.(*sandboxschema.Sandbox); ok && update.RecoveryPhase == sandboxstate.SandboxRecoveryPhaseReleasing {
						write()
					}
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				// The provider has received Stop but the workspace is still live.
				f.fg.OnStop = write
			}
			confirmed := false
			f.fg.OnConfirmStop = func() { confirmed = true }
			err := f.sbx.Stop(t.Context(), f.recovery(t).ID)
			select {
			case err := <-written:
				if err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("writer not triggered")
			}
			row := f.recovery(t)
			if !errors.Is(err, sandboxapi.ErrWorkspaceBusy) || confirmed || row.Status != sandboxstate.SandboxStatusRunning || row.RecoveryPhase != "" || !row.RecoveryPoints[0].Deleting {
				t.Fatalf("released a modified workspace: confirmed=%v status=%s phase=%s err=%v", confirmed, row.Status, row.RecoveryPhase, err)
			}
			f.stop(t)
			f.resume(t)
			if got, err := os.ReadFile(filepath.Join(restored, rel)); !confirmed || err != nil || string(got) != "v2" {
				t.Fatalf("retry restored %q, confirmed=%v err=%v", got, confirmed, err)
			}
		})
	}
}

func TestMissingFileStopCapabilityWithdrawsNewRelease(t *testing.T) {
	f := newStopFixture(t)
	f.fg.NoFileStop = true
	stops := 0
	f.fg.OnStop = func() { stops++ }
	id := f.recovery(t).ID
	if err := f.sbx.Stop(t.Context(), id); !errors.Is(err, gateway.ErrFileStopUnsupported) {
		t.Fatalf("expected capability error: %v", err)
	}
	if row := f.recovery(t); stops != 0 || row.Status != sandboxstate.SandboxStatusRunning || row.RecoveryPhase != "" || len(row.RecoveryPoints) != 1 || !row.RecoveryPoints[0].Deleting {
		t.Fatalf("unexpected release: stops=%d phase=%s", stops, row.RecoveryPhase)
	}
	f.fg.NoFileStop = false
	f.stop(t)
}

func TestMissingFileStopCapabilityPreservesReleaseOnRetry(t *testing.T) {
	f := newStopFixture(t)
	f.fg.FailStop = true
	if err := f.sbx.Stop(t.Context(), f.recovery(t).ID); err == nil {
		t.Fatal("expected preparation failure")
	}
	f.fg.FailStop = false
	f.fg.NoFileStop = true
	f.sbx.RetryRecoveryCleanup(t.Context())
	row := f.recovery(t)
	if row.RecoveryPhase != sandboxstate.SandboxRecoveryPhaseReleasing || len(row.RecoveryPoints) != 1 || row.RecoveryPoints[0].Deleting {
		t.Fatalf("retry lost pending release: %+v", row.RecoveryPhase)
	}
	f.fg.NoFileStop = false
	f.sbx.RetryRecoveryCleanup(t.Context())
	if row := f.recovery(t); row.Status != sandboxstate.SandboxStatusStopped {
		t.Fatalf("pending release not resumed: %s", row.Status)
	}
}

func TestOversizedBackupKeepsRetainedFilesAvailable(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	live, restored, _ := f.installArchiveGuest(t)
	rel := filepath.Join(".grasp-spaces", ".retained", archiveSpaceID, "repo", "late-edit")
	draft := filepath.Join(live, rel)
	if err := os.MkdirAll(filepath.Dir(draft), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draft, []byte("only copy"), 0600); err != nil {
		t.Fatal(err)
	}
	small, err := databasetest.NewBucket(t.TempDir(), 1)
	if err != nil {
		t.Fatal(err)
	}
	f.sbx.SetBackupStore(small)
	err = f.sbx.Stop(t.Context(), id)
	var coded *apperr.Error
	if !errors.Is(err, objectstore.ErrTooLarge) || !errors.As(err, &coded) || coded.Code != sandboxcodes.SandboxBackupTooLarge {
		t.Fatalf("unexpected stop error: %v", err)
	}
	if f.recovery(t).Status != sandboxstate.SandboxStatusRunning {
		t.Fatal("released a workspace without a usable backup")
	}
	f.sbx.SetBackupStore(f.store)
	f.stop(t)
	f.resume(t)
	if got, err := os.ReadFile(filepath.Join(restored, rel)); err != nil || string(got) != "only copy" {
		t.Fatalf("late edit after restore: %q %v", got, err)
	}
}
