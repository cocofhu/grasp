//go:build linux

package gateway

import (
	"os/exec"
	"strings"
	"testing"
)

// Run the real mount guard in a private namespace. No test mount can
// propagate to the caller. Unprivileged builders still run the refusal test.
func TestWorkspaceMountSeal(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "unshare", "--mount", "--propagation", "private", "true").CombinedOutput(); err != nil {
		t.Skipf("mount namespaces unavailable: %s %v", out, err)
	}
	script := `
set -eu
mkdir -p "$1/work space"
root="$1/work space"
source="$1/source"
mkdir "$source"
mount --bind -- "$source" "$source"
mount --bind -- "$root" "$root"
guard() {
    python3 -I workspace_mount.py "$1" "$root" "$2"
}
echo v1 > "$root/draft"
exec 4>>"$root/draft"
if guard seal first; then exit 1; fi
guard thaw first
echo v2 >&4
exec 4>&-
exec 6>>"$source/edit"
if guard seal busy; then exit 7; fi
guard thaw busy
touch "$root/after-failure"
exec 6>&-
exec 5<"$root"
guard seal second
guard seal second
if echo v3 > "$root/draft"; then exit 2; fi
if echo v3 > "/proc/self/fd/5/draft"; then exit 3; fi
if guard thaw first; then exit 4; fi
if touch "$root/new"; then exit 5; fi
if touch "$source/new"; then exit 8; fi
guard thaw second
guard thaw second
touch "$source/new"
echo v4 >>"$root/draft"
test "$(cat "$root/draft")" = "$(printf 'v1\nv2\nv4')"
mkdir "$root/sub"
mount --bind -- "$root/sub" "$root/sub"
if guard seal third; then exit 6; fi
`
	cmd := exec.CommandContext(t.Context(), "unshare", "--mount", "--propagation", "private", "bash", "-c", script, "test", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("workspace mount: %s %v", out, err)
	}
}

func TestWorkspaceMountRejectsOrdinaryDirectory(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-", "seal", t.TempDir(), "test")
	cmd.Stdin = strings.NewReader(workspaceMountScript)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "dedicated mount") {
		t.Fatalf("unsafe mount: %q %v", out, err)
	}
}
