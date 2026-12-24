package gateway

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestGitCatalogRejectsUnidentifiedSandbox(t *testing.T) {
	execute := func(context.Context, string, int, string, io.Reader) ([]byte, error) {
		t.Fatal("a local checkout must not run the guest account installer")
		return nil, nil
	}
	sb := Sandbox{Executor: execute, WorkspaceDir: t.TempDir()}
	if err := sb.RefreshProjectGit(t.Context(), nil); err == nil {
		t.Fatal("expected an unidentified sandbox error")
	}
}

// Exercise the embedded operations without a network or an account installer.
// The child opens the project root independently to probe the live lock.
func TestGitCatalogExcludesCloneReadersDuringInstall(t *testing.T) {
	defs, _, ok := strings.Cut(worktreeCoreScript, "\ndef run():")
	if !ok {
		t.Fatal("missing guest entry point")
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader("import os\nrequest = dict(root=os.getcwd())\n" + defs + `
probe = """
import fcntl, os, sys
os.fstat(int(sys.argv[1]))
fd = os.open(".", os.O_DIRECTORY)
for mode, allowed in [(fcntl.LOCK_EX, False), (fcntl.LOCK_SH, sys.argv[2]=="clone")]:
    try:
        fcntl.flock(fd, mode | fcntl.LOCK_NB)
    except BlockingIOError:
        assert not allowed
    else:
        assert allowed
        fcntl.flock(fd, fcntl.LOCK_UN)
"""
run = subprocess.run
observed = []
def exercise(args, **kw):
    operation = "clone" if "clone" in args else "install"
    assert operation in args
    fds = kw["pass_fds"]
    run(["python3", "-c", probe, str(fds[0]), operation], pass_fds=fds, check=True)
    observed.append(operation)
    return subprocess.CompletedProcess(args, 0)
subprocess.run = exercise
base_repo = lambda row, repo: repo
clone_base(dict(space="test", url="fixture", commitName="", commitEmail=""), ROOT / "repo")
catalog({})
assert observed == ["clone", "install"]
with catalog_lock(fcntl.LOCK_EX):
    pass
`)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("guest Git lock: %v\n%s", err, output)
	}
}
