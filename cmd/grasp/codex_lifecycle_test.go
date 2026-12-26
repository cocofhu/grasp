package main

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gorm.io/gorm"

	pluginAgent "github.com/cocofhu/grasp/plugins/agent"
	"github.com/cocofhu/grasp/plugins/agent/codexlogin/codexlogintest"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
)

// Count scans as well as requests. A second worker could see the first one's
// rotated token and make no request of its own.
func countLoginScans(t *testing.T, db *gorm.DB) *atomic.Int32 {
	t.Helper()
	var scans atomic.Int32
	if err := db.Callback().Query().After("gorm:query").Register("test:codex_scans", func(tx *gorm.DB) {
		// Only the renewal query filters by both enabled and the Codex key.
		if _, ok := tx.Statement.Dest.(*[]credentialtest.Record); ok &&
			slices.Contains(tx.Statement.Vars, any(true)) && slices.Contains(tx.Statement.Vars, any(envauth.EnvCodexAuthFile)) {
			scans.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return &scans
}

func signInCodexDevice(t *testing.T, flow device.CodexDeviceFlow) string {
	t.Helper()
	start, err := flow.Start(t.Context(), "alice", "Codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if early, err := flow.Poll(t.Context(), "alice", start.SessionID); err != nil || early.Status != device.CodexDevicePending {
		t.Fatal("early device poll did not stay pending")
	}
	time.Sleep(time.Duration(start.Interval) * time.Second)
	result, err := flow.Poll(t.Context(), "alice", start.SessionID)
	if err != nil || result.Status != device.CodexDeviceSuccess || result.Credential == nil {
		t.Fatalf("device login failed: %v, status %v", err, result.Status)
	}
	return result.Credential.ID
}

func TestCompiledCodexLoginLifecycle(t *testing.T) {
	credentialtest.SetKey(t)
	endpoint := codexlogintest.NewTokenEndpoint(t)
	cfg := compiledServiceConfig(t)
	cfg.CodexLogin.AuthBaseURL = endpoint.URL
	// The fixture issues ten-day logins. They become due 30 seconds
	// after issuance, between the startup scan and the first tick.
	cfg.CodexLogin.RefreshLead = "239h59m30s"
	cfg.CodexLogin.CheckInterval = "1m"
	components, release := openConfiguredServices(t, cfg)
	scans := countLoginScans(t, components.Storage.DB)
	core, err := startInstallationServices(t.Context(), cfg, components)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.Agent.Connect(pluginAgent.Bindings{Notifier: core.Sandbox.Logins}); err == nil {
		t.Fatal("registered a second login notifier")
	}
	synctest.Test(t, func(t *testing.T) {
		closeServices := func() {
			if err := core.close(t.Context()); err != nil {
				t.Error(err)
			}
			if err := release(t.Context()); err != nil {
				t.Error(err)
			}
		}
		defer closeServices()
		issued := time.Now()
		endpoint.Set(func(r *codexlogintest.TokenReply) { r.Now = func() time.Time { return issued } })
		id := signInCodexDevice(t, core.Agent.CodexDevice)
		synctest.Wait()
		initial := credentialtest.CodexAccess(0, issued.Add(240*time.Hour))
		project, file := startCodexProject(t, core, id, initial, scans)
		defer project.close()
		synctest.Wait()
		if scans.Load() != 1 || endpoint.Calls() != 0 {
			t.Fatalf("startup scans=%d refreshes=%d", scans.Load(), endpoint.Calls())
		}
		core.Agent.Logins.Start(t.Context())
		time.Sleep(time.Minute)
		synctest.Wait()
		if scans.Load() != 2 || endpoint.Calls() != 1 || !endpoint.UsedRefreshToken(0, "rt-0") {
			t.Fatalf("after tick scans=%d refreshes=%d", scans.Load(), endpoint.Calls())
		}
		checkCodexRotation(t, core.Agent, id, file)
		project.close()
		closeServices()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if scans.Load() != 2 || endpoint.Calls() != 1 {
			t.Fatalf("after shutdown scans=%d refreshes=%d", scans.Load(), endpoint.Calls())
		}
	})
}

func startCodexProject(t *testing.T, core *installationServices, id, access string, scans *atomic.Int32) (*projectServices, *codexlogintest.SandboxFile) {
	t.Helper()
	file := codexlogintest.NewSandboxFile("")
	reconciled := false
	core.Sandbox.Reconcile = func(ctx context.Context, _ *resident.Service) {
		synctest.Wait()
		rows, err := core.Agent.Credentials.List()
		if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].CodexLogin == nil {
			t.Fatal("missing credential hooks during reconciliation")
		}
		if scans.Load() != 0 {
			t.Fatal("polling started before reconciliation finished")
		}
		body, version, err := core.Sandbox.Logins.Prepare(ctx, id, "")
		if err != nil {
			t.Fatal(err)
		}
		codexlogintest.AssertSandboxCopy(t, body, access)
		core.Sandbox.Logins.Register(id, "chat:test", file, "/root/.codex/auth.json", version)
		reconciled = true
	}
	project, err := startProjectServices(t.Context(), t.Context(), core, nil, "codex-test")
	if err != nil {
		t.Fatal(err)
	}
	if !reconciled {
		t.Fatal("project did not reconcile running instances")
	}
	return project, file
}

func checkCodexRotation(t *testing.T, out pluginAgent.Outputs, id string, file *codexlogintest.SandboxFile) {
	t.Helper()
	stored, err := out.Credentials.ReadCodexLogin(id)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := codexoauth.ParseAuthFile(stored.Body)
	if err != nil || stored.Revision != 2 || auth.RefreshToken() != "rt-1" {
		t.Fatal("the rotated device login was not saved exactly once")
	}
	body, writes := file.Contents()
	if writes != 1 {
		t.Fatalf("instance writes=%d, want 1", writes)
	}
	codexlogintest.AssertSandboxCopy(t, body, auth.AccessToken())
}
