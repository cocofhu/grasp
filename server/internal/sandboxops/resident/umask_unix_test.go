//go:build unix

package resident

import (
	"syscall"
	"testing"
)

// pinUmask makes recorded file modes independent of the developer's umask.
// Callers must not run in parallel: the umask is process-wide.
func pinUmask(t *testing.T) {
	t.Helper()
	previous := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(previous) })
}
