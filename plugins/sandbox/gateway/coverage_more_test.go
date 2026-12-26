package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestBundleIDFromURLAndBuildInject(t *testing.T) {
	if got := bundleIDFromURL(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
	if got := bundleIDFromURL("https://h/sandbox-inject/abc.tgz"); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := bundleIDFromURL("no-slash"); got != "" {
		t.Fatalf("no slash: %q", got)
	}

	m := NewManager(nil, ManagerOptions{InstallationID: testInstallationID})
	if _, err := m.inputs.publish(t.Context(), "fixture", t.TempDir(), "/cfg", nil, nil); err == nil {
		t.Fatal("missing store")
	}
	m.inputs.store = testBundles(t, "fixture")
	m.inputs.advertise = func() string { return "http://127.0.0.1:8080" }
	inj, err := m.inputs.publish(t.Context(), "fixture", t.TempDir(), "/root/.cursor", nil, nil)
	if err != nil || len(inj.parts) != 2 || inj.headers == "" {
		t.Fatalf("inject: %+v %v", inj, err)
	}
}

func TestCreateRejectsIncompleteInputs(t *testing.T) {
	gw, fake := newInlineGW(t)
	m := NewManager(gw, ManagerOptions{InstallationID: testInstallationID})
	_, err := m.Create(context.Background(), Spec{Name: "missing-store", ConfigHome: t.TempDir(), Env: map[string]string{BridgePasswordEnv: testBridgePassword}})
	if err == nil || fake.lastCreate != nil {
		t.Fatalf("created sandbox after missing inputs: %v", err)
	}
}

func bundleIDFromURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	i := strings.LastIndex(u, "/")
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(u[i+1:], ".tgz")
}

func TestManagerAttachDestroyStatusBranches(t *testing.T) {
	gw, fg := newInlineGW(t)
	fg.seed("att-1", "running")
	fg.mu.Lock()
	if rec := fg.recs["att-1"]; rec != nil {
		rec["endpoints"] = map[string]string{"session": "10.0.0.9:1"}
	}
	fg.mu.Unlock()
	m := NewManager(gw, ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/ws"})
	ctx := context.Background()

	sb, err := m.Attach(ctx, localID("att-1"))
	if err != nil || sb == nil || sb.ID == "" {
		t.Fatalf("Attach: %+v %v", sb, err)
	}
	names, err := m.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(names, localID("att-1")) {
		t.Fatalf("List missing att-1: %v", names)
	}
	sts, err := m.ListStatuses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sts[localID("att-1")] == "" {
		t.Fatalf("ListStatuses missing att-1: %v", sts)
	}

	if err := m.DestroyByName(ctx, localID("att-1")); err != nil {
		t.Fatal(err)
	}
	_ = m.DestroyByName(ctx, "")
	_ = m.DestroyByName(ctx, "   ")

	mNil := NewManager(nil, ManagerOptions{InstallationID: testInstallationID})
	if _, err := mNil.Attach(ctx, "x"); err == nil {
		t.Fatal("nil gw Attach")
	}
	if st := mNil.Status(ctx, "x"); st != "not_found" {
		t.Fatalf("nil status: %s", st)
	}
	if st := m.Status(ctx, ""); st != "not_found" {
		t.Fatalf("empty id status: %s", st)
	}
}

func TestConfigHomePresentWithoutHelpers(t *testing.T) {
	m := NewManager(nil, ManagerOptions{InstallationID: testInstallationID})
	if !m.configHomePresent(context.Background(), nil, "/cfg") {
		t.Fatal("without syncConfigHome should short-circuit true")
	}
	var nilM *Manager
	if !nilM.configHomePresent(context.Background(), nil, "/cfg") {
		t.Fatal("nil manager")
	}
}

func TestSandboxFromGWAndCreds(t *testing.T) {
	m := NewManager(nil, ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/ws", SSHUser: "u"})
	gw := &GWSandbox{
		ID: "id1", Status: "running",
		Endpoints: map[string]string{"session": "1.2.3.4:9", "ssh": "1.2.3.4:22"},
	}
	gw.WorkspaceDir = "/custom"
	sb, err := m.sandboxFromGW(gw)
	if err != nil || sb == nil || sb.ID != "id1" || sb.WorkspaceDir != "/custom" || sb.MemoryMB != 0 {
		t.Fatal("sandbox handle mismatch")
	}
	gw.Resources = &GWResources{CPUCores: 2, MemoryMB: 3072, DiskGi: 20}
	if got, err := m.sandboxFromGW(gw); err != nil || got.MemoryMB != 3072 {
		t.Fatalf("gateway-resolved memory not recorded: %v", err)
	}
	c := m.creds("h", 22)
	if c.user != "u" || c.password != "" || c.host != "h" || c.port != 22 {
		t.Fatalf("user=%s host=%s port=%d passwordSet=%t", c.user, c.host, c.port, c.password != "")
	}
	sb.Password = "sandbox-token-value"
	withToken := sb.creds()
	if withToken.password != "sandbox-token-value" || withToken.user != "u" {
		t.Fatal("data-plane password was not the sandbox token")
	}
}
