package gateway

import (
	"os/exec"
	"strings"
	"testing"
)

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
