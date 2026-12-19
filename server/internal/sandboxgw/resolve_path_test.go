package sandboxgw

import (
	"testing"
)

func TestSandboxResolvePathAndWorkspace(t *testing.T) {
	s := &Sandbox{WorkspaceDir: "/root/workspace"}
	if got := s.resolvePath("/abs"); got != "/abs" {
		t.Fatalf("abs=%q", got)
	}
	if got := s.resolvePath("rel"); got != "/root/workspace/rel" {
		t.Fatalf("rel=%q", got)
	}
	creds := s.creds()
	if creds.user != "root" {
		t.Fatalf("detached creds user=%q", creds.user)
	}
}

func TestSandboxRequiresSavedWorkspace(t *testing.T) {
	m := NewManager(nil, ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/other"})
	for _, dir := range []string{"", "relative", "/", "/project/../other", "/project/./repo", "/project\x00"} {
		if _, err := m.sandboxFromGW(&GWSandbox{WorkspaceDir: dir}); err == nil {
			t.Fatalf("accepted invalid workspace %q", dir)
		}
	}
}
