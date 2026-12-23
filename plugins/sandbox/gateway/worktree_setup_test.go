package gateway

import (
	"context"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
)

func TestRunWorktreeSetupRequiresExplicitOutcome(t *testing.T) {
	sb := &Sandbox{WorkspaceDir: "/workspace"}
	for _, response := range []string{`{"result":{}}`, `{"result":{"failed":null}}`} {
		restore := SetExecHook(func(context.Context, string, int, string, io.Reader) ([]byte, error) {
			return []byte(response), nil
		})
		_, err := sb.RunWorktreeSetup(t.Context(), worktree.Tree{}, "echo init")
		restore()
		if err == nil {
			t.Fatalf("accepted unknown setup outcome %s", response)
		}
	}
}

func TestSetupReleasesLockAfterBashExitsWithBackgroundJob(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("adopting background jobs requires Linux")
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(worktreeSetupScript + `
import ctypes, fcntl, os, signal, subprocess
from pathlib import Path

GIT_ENV = {"PATH": os.environ["PATH"]}
def require(ok):
    assert ok
def base_repo(row):
    return Path.cwd()
def linked(base, row):
    return base

# Adopt the background process so the test can stop and reap it.
PR_SET_CHILD_SUBREAPER = 36
assert ctypes.CDLL(None).prctl(PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0) == 0
first = run_setup(dict(space="child", script="sleep 30 >/dev/null 2>&1 & echo $!; exit 1"))
pid = int(first["log"].splitlines()[0])
try:
    assert first["failed"], first
    retry = run_setup(dict(space="child", script="echo retried"))
    assert not retry["failed"] and retry["log"].strip() == "retried", retry
finally:
    os.kill(pid, signal.SIGKILL)
    _, status = os.waitpid(pid, 0)
    assert os.waitstatus_to_exitcode(status) == -signal.SIGKILL
`)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("setup retry with background job: %v\n%s", err, b)
	}
}

func TestIncludeWriteFailureLeavesNoPartialDestination(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "python3", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(worktreeSetupScript + `
import errno, os, resource
from pathlib import Path
def require(ok, *args):
    assert ok
src, dst = Path("src"), Path("dst")
src.mkdir()
dst.mkdir()
data = b"x" * 16384
(src / ".env").write_bytes(data)
s = os.open(src, os.O_DIRECTORY)
d = os.open(dst, os.O_DIRECTORY)
limit = resource.getrlimit(resource.RLIMIT_FSIZE)
resource.setrlimit(resource.RLIMIT_FSIZE, (4096, limit[1]))
try:
    _copy_includes(s, d, [".env"], False)
    raise AssertionError("expected file size error")
except OSError as exc:
    assert exc.errno == errno.EFBIG, exc
finally:
    resource.setrlimit(resource.RLIMIT_FSIZE, limit)
assert not list(dst.iterdir())
assert _copy_includes(s, d, [".env"], False) == 1
assert (dst / ".env").read_bytes() == data
(dst / ".env").write_bytes(b"edited")
assert _copy_includes(s, d, [".env"], False) == 0
assert (dst / ".env").read_bytes() == b"edited"
assert len(list(dst.iterdir())) == 1
`)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("include retry: %v\n%s", err, b)
	}
}
