package resident

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/worktree"
)

func TestEditAfterArchiveKeepsGuestUntilSuccessfulRetry(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	const space = "de3ef2d3-b21c-436c-80d0-1d365e581a4f"
	live, restored := t.TempDir(), t.TempDir()
	rel := filepath.Join(".grasp-spaces", space, "draft.txt")
	draft := filepath.Join(live, rel)
	if err := os.MkdirAll(filepath.Dir(draft), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(draft, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}
	// The two temp directories stand in for the old and new guests. Run the
	// real archive and worktree validation scripts against those directories.
	t.Cleanup(gateway.SetExecHook(func(ctx context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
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
			cmd = exec.CommandContext(ctx, "python3", "-I", "-")
		case strings.Contains(command, "-xzf"):
			cmd = exec.CommandContext(ctx, "tar", "-C", restored, "-xzf", "-")
		default:
			return nil, nil
		}
		cmd.Stdin = stdin
		return cmd.Output()
	}))
	checks := 0
	f.sbx.SetProjectValidator(func(ctx context.Context, _, _ string, validator worktree.Validator) error {
		trees := []worktree.Tree{{SpaceID: space}}
		if _, waking := validator.(worktree.Credentials); waking {
			return (&gateway.Sandbox{WorkspaceDir: restored}).ValidateWorktrees(ctx, trees)
		}
		checks++
		if checks == 2 {
			// A background process overwrites a file with the same number of
			// bytes after the archive has been stored. Git state is unchanged.
			if err := os.WriteFile(draft, []byte("v2"), 0600); err != nil {
				return err
			}
		}
		return (&gateway.Sandbox{WorkspaceDir: live}).WorktreePreflight().ValidateWorktrees(ctx, trees)
	})
	if err := f.sbx.Stop(t.Context(), id); !errors.Is(err, sandboxapi.ErrWorkspaceBusy) {
		t.Fatalf("expected a changed workspace, got %v", err)
	}
	if f.recovery(t).Status != models.SandboxStatusRunning || checks != 2 {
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
