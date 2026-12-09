package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspacechanges"
	changesapi "github.com/cocofhu/grasp/internal/workspacechanges/api"
)

// writeProfileInto materializes <root>/<profile>/agent.json so multiple
// profiles can share a single ProfilesRoot (writeAgent uses a fresh TempDir
// per call and can't).
func writeProfileInto(t *testing.T, root, profile, agentJSON string) {
	t.Helper()
	dir := filepath.Join(root, profile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte(agentJSON), 0o644); err != nil {
		t.Fatal(err)
	}
}

func reqFor(profile string) NodeReq {
	return NodeReq{Config: map[string]any{"agent_profile": profile}}
}

// TestNewProviderRegistryBuildsAllBackends asserts the registry wires one
// provider per known backend, each stamped with its own backend identity.
func TestNewProviderRegistryBuildsAllBackends(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID})
	if reg.Name() != "registry" {
		t.Fatalf("Name = %q, want registry", reg.Name())
	}
	for _, b := range []clicatalog.Backend{clicatalog.BackendCursor, clicatalog.BackendClaudeCode, clicatalog.BackendCodeBuddy, clicatalog.BackendTrae, clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness, clicatalog.BackendKimiCode} {
		p, ok := reg.providers[b]
		if !ok || p == nil {
			t.Fatalf("missing provider for backend %q", b)
		}
		cp, ok := p.(*acpProvider)
		if !ok {
			t.Fatalf("provider %q is %T, want *acpProvider", b, p)
		}
		if cp.backend != b {
			t.Fatalf("provider[%q].backend = %q", b, cp.backend)
		}
	}
}

// TestProviderRegistryRouting covers backendFor / providerFor resolution from a
// agent_profile's agent.json acpBackend field; a missing or unknown backend is
// an error, never a default.
func TestProviderRegistryRouting(t *testing.T) {
	root := t.TempDir()
	writeProfileInto(t, root, "cur", `{"inheritModel":false,"acpBackend":"cursor"}`)
	writeProfileInto(t, root, "cc", `{"inheritModel":false,"acpBackend":"claude_code"}`)
	writeProfileInto(t, root, "cb", `{"inheritModel":false,"acpBackend":"codebuddy"}`)
	writeProfileInto(t, root, "tr", `{"inheritModel":false,"acpBackend":"trae"}`)
	writeProfileInto(t, root, "cx", `{"inheritModel":false,"acpBackend":"codex"}`)
	writeProfileInto(t, root, "dsh", `{"inheritModel":false,"acpBackend":"deepseek_harness"}`)
	writeProfileInto(t, root, "weird", `{"inheritModel":false,"acpBackend":"nope"}`)
	writeProfileInto(t, root, "nobackend", `{"inheritModel":false,"env":{"X":"y"}}`)
	writeProfileInto(t, root, "broken", `{not-json`)

	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID, ProfilesRoot: root})

	cases := []struct {
		profile string
		want    clicatalog.Backend
	}{
		{"cur", clicatalog.BackendCursor},
		{"cc", clicatalog.BackendClaudeCode},
		{"cb", clicatalog.BackendCodeBuddy},
		{"tr", clicatalog.BackendTrae},
		{"cx", clicatalog.BackendCodex},
		{"dsh", clicatalog.BackendDeepSeekHarness},
		{"sub/cc", clicatalog.BackendClaudeCode}, // filepath.Base strips traversal → cc
	}
	for _, tc := range cases {
		req := reqFor(tc.profile)
		got, err := reg.backendFor(req)
		if err != nil || got != tc.want {
			t.Errorf("backendFor(%q) = %q, %v; want %q", tc.profile, got, err, tc.want)
		}
		p, err := reg.providerFor(req)
		if err != nil {
			t.Fatalf("providerFor(%q): %v", tc.profile, err)
		}
		if cp := p.(*acpProvider); cp.backend != tc.want {
			t.Errorf("providerFor(%q).backend = %q, want %q", tc.profile, cp.backend, tc.want)
		}
	}
	for _, profile := range []string{"weird", "nobackend", "broken", "does-not-exist", ""} {
		if b, err := reg.backendFor(reqFor(profile)); err == nil {
			t.Errorf("backendFor(%q) = %q, want error", profile, b)
		}
	}
}

// TestProviderRegistryNoProfilesRoot: without a ProfilesRoot the registry can't
// read agent.json, so routing fails instead of guessing a backend.
func TestProviderRegistryNoProfilesRoot(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID}) // no ProfilesRoot
	if _, err := reg.backendFor(reqFor("anything")); err == nil {
		t.Fatal("no ProfilesRoot must fail routing")
	}
}

// TestProviderRegistryProviderForMissingBackend: an unregistered backend is an
// error rather than a silent reroute.
func TestProviderRegistryProviderForMissingBackend(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID})
	delete(reg.providers, clicatalog.BackendTrae)
	root := t.TempDir()
	writeProfileInto(t, root, "tr", `{"inheritModel":false,"acpBackend":"trae"}`)
	reg.profilesRoot = root
	if _, err := reg.providerFor(reqFor("tr")); err == nil {
		t.Fatal("missing backend provider must error")
	}
}

// TestProviderRegistrySinkPropagation asserts SetEventSink / SetSandboxRegistry
// fan out to every wrapped provider.
func TestProviderRegistrySinkPropagation(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID})
	reg.SetEventSink(func(string, string, []models.AcpEvent, bool) {})
	regStore := &countingRegistry{}
	reg.SetSandboxRegistry(regStore)
	for b, p := range reg.providers {
		cp := p.(*acpProvider)
		if cp.emit == nil {
			t.Errorf("provider %q missing event sink", b)
		}
		if cp.registry != regStore {
			t.Errorf("provider %q missing sandbox registry", b)
		}
	}
}

// TestProviderRegistryLiveEventsNoLive verifies the fan-out read helpers report
// ok=false when no wrapped provider has a matching live node.
func TestProviderRegistryLiveEventsNoLive(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID})
	if _, ok, err := reg.LiveNodeEvents(context.Background(), "r", "n"); ok || err != nil {
		t.Errorf("LiveNodeEvents should be ok=false err=nil with no live nodes, got ok=%v err=%v", ok, err)
	}
	if _, _, _, ok, err := reg.LiveNodeEventsPage(context.Background(), "r", "n", "", 10); ok || err != nil {
		t.Errorf("LiveNodeEventsPage should be ok=false err=nil with no live nodes, got ok=%v err=%v", ok, err)
	}
}

// TestProviderRegistryReviewProviderForwarding: production Engine type-asserts
// the top-level provider to ReviewProvider; the registry must implement and
// fan out HasLiveSession/RetireSession, and route ReviseInPlace by profile.
func TestProviderRegistryReviewProviderForwarding(t *testing.T) {
	host := mcp.NewHost(newMemStore())
	reg := NewProviderRegistry(host, Options{InstallationID: testInstallationID})
	var _ ReviewProvider = reg

	if reg.HasLiveSession("r", "n") {
		t.Fatal("HasLiveSession should be false with no parked sessions")
	}
	// RetireSession is an idempotent no-op when nothing is parked.
	reg.RetireSession("r", "n")

	// Without a live session ReviseInPlace rehydrates (and fails without Docker);
	// we only assert the call is forwarded and returns a non-panic turn.
	turn := reg.ReviseInPlace(context.Background(), NodeReq{RunID: "r", NodeID: "n"}, nil, "edit", nil)
	if turn.Done {
		t.Fatal("ReviseInPlace must never mark Done")
	}
	if turn.Err == nil && turn.Msg == "" {
		t.Fatal("expected a revise turn message or error when no session exists")
	}

	wrap := reg.CheckGit(context.Background(), NodeReq{RunID: "r", NodeID: "n"})
	if wrap.Done {
		t.Fatal("CheckGit must not mark Done")
	}

	// Without a parked session the handoff check is a best-effort no-op: the
	// engine still judges the node from what it already has.
	ho := reg.EnsureHandoff(context.Background(), NodeReq{RunID: "r", NodeID: "n"})
	if ho.Done || ho.Msg != "" || ho.Err != nil {
		t.Fatalf("EnsureHandoff without a session must be an empty turn, got %+v", ho)
	}
}

func TestProviderRegistrySetWorkspaceChangesReachesEveryBackend(t *testing.T) {
	reg := NewProviderRegistry(mcp.NewHost(newMemStore()), Options{InstallationID: testInstallationID})
	bound := workspacechanges.BindCapture(func(*sandbox.Sandbox) changesapi.Capture { return nil })
	reg.SetWorkspaceChanges(bound)
	for backend, p := range reg.providers {
		if p.(*acpProvider).opts.WorkspaceChanges == nil {
			t.Fatalf("provider %q has no workspace capture after SetWorkspaceChanges", backend)
		}
	}
	reg.SetWorkspaceChanges(nil)
	for backend, p := range reg.providers {
		if p.(*acpProvider).opts.WorkspaceChanges != nil {
			t.Fatalf("provider %q still captures after clearing", backend)
		}
	}
}
