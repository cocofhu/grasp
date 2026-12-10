package resident

import (
	"context"
	"strings"
	"testing"

	projectapi "github.com/cocofhu/grasp/internal/project/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
)

func TestSoloLanguageStaysPinnedAfterAgentEdit(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	solo, sbx, _, db, host := newSoloFixtureWithHost(t, port, 3)
	agent, _ := sbx.skills.Get("agentA")
	agent.Language = "en"
	if err := sbx.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	view, err := solo.Create(ctx, "alice", solosession.SoloCreateInput{AgentName: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	sandboxRow, err := sbx.Get(view.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if view.AgentLanguage != "en" || host.ActiveLanguage(sandboxRow.RunID) != "en" {
		t.Fatalf("session language = %q, MCP language = %q", view.AgentLanguage, host.ActiveLanguage(sandboxRow.RunID))
	}
	waitFor(t, "initial Solo client", func() bool {
		sbx.mu.Lock()
		defer sbx.mu.Unlock()
		live := sbx.live[view.SandboxID]
		if live == nil || live.acp == nil {
			return false
		}
		sandboxtest.AssertSoloEnglishClient(t, live.acp)
		return true
	})
	agent.Language = ""
	if err := sbx.skills.Save(agent); err != nil {
		t.Fatal(err)
	}
	fresh, err := solo.Create(ctx, "alice", solosession.SoloCreateInput{AgentName: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.AgentLanguage != "zh-CN" {
		t.Fatalf("new session language = %q, want zh-CN", fresh.AgentLanguage)
	}
	var stored models.SoloSession
	if err := db.First(&stored, "id = ?", view.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.AgentLanguage != "en" || host.ActiveLanguage(sandboxRow.RunID) != "en" {
		t.Fatalf("session language changed after edit: stored = %q, MCP = %q", stored.AgentLanguage, host.ActiveLanguage(sandboxRow.RunID))
	}
}

func TestSoloSessionLifecycle(t *testing.T) {
	bound := make(chan struct{})
	acp, port := fakeACPServerWithConnectGate(t, bound)
	defer acp.Close()
	solo, sbx, fg, db := newSoloFixture(t, port, 3)
	ctx := context.Background()
	agent, _ := sbx.skills.Get("agentA")
	agent.Capabilities = &models.AgentCapabilities{Interaction: models.InteractionAuto, Tools: []string{models.ToolSetPreview}}
	if err := sbx.skills.Save(agent); err != nil {
		t.Fatal(err)
	}

	p, err := solo.Projects().Create(projectapi.Input{
		Name: "app", RepoURL: "https://github.com/acme/app.git", DefaultBranch: "main",
	}, "alice")
	if err != nil {
		t.Fatal(err)
	}

	v, err := solo.Create(ctx, "alice", solosession.SoloCreateInput{AgentName: "agentA", Repos: []solosession.SoloRepoChoice{{ProjectID: p.ID}}, Text: "hello there"})
	// Create saves the sandbox ID that the ready callback uses to find the session.
	close(bound)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if v.Title != "hello there" {
		t.Fatalf("created view: %+v", v.SoloSession)
	}
	if len(v.Repos) != 1 || v.Repos[0].Name != "app" || v.Repos[0].Branch != "main" || v.Repos[0].RepoDirName != "app" {
		t.Fatalf("single repo snapshot: %+v", v.Repos)
	}
	id := v.ID

	assertSoloInitialReply(t, solo, id)

	row, _ := solo.Require(id, "alice")
	if row.Status != models.SoloStatusRunning {
		t.Fatalf("status: %s (%s)", row.Status, row.Error)
	}
	var sb models.Sandbox
	db.First(&sb, row.SandboxID)
	if sb.Purpose != models.SandboxPurposeSolo || sb.DestroyAt != nil {
		t.Fatalf("resident sandbox: purpose=%s destroyAt=%v", sb.Purpose, sb.DestroyAt)
	}
	sbx.sweepOnce(ctx)
	if err := db.First(&models.Sandbox{}, sb.ID).Error; err != nil {
		t.Fatalf("sweeper removed resident sandbox: %v", err)
	}
	sbx.CleanupIdle(ctx)
	if err := db.First(&models.Sandbox{}, sb.ID).Error; err != nil {
		t.Fatalf("cleanup removed resident sandbox: %v", err)
	}

	assertSoloResidentEnvironment(t, solo, id, fg.LastCreateEnv())

	if _, err := solo.Require(id, "bob"); err == nil {
		t.Fatal("other users must not see the session")
	}
	if err := solo.Delete(ctx, id, "alice"); err == nil {
		t.Fatal("deleting a running session should fail")
	}

	if _, err := solo.Close(ctx, id, "alice"); err != nil {
		t.Fatalf("close: %v", err)
	}
	row, _ = solo.Require(id, "alice")
	if row.Status != models.SoloStatusClosed || row.ClosedAt == nil {
		t.Fatalf("closed row: %+v", row)
	}
	if err := db.First(&models.Sandbox{}, sb.ID).Error; err == nil {
		t.Fatal("close should destroy the sandbox")
	}
	if _, err := solo.SendWithReferences(id, "alice", "again", nil, nil); err == nil {
		t.Fatal("send on closed session should fail")
	}

	if _, err := solo.Restart(ctx, id, "alice"); err != nil {
		t.Fatalf("restart: %v", err)
	}
	waitFor(t, "restart running", func() bool {
		r, _ := solo.Require(id, "alice")
		return r.Status == models.SoloStatusRunning
	})
	row, _ = solo.Require(id, "alice")
	if row.Restarts != 1 || !row.NeedsPreamble {
		t.Fatalf("restart flags: restarts=%d preamble=%v", row.Restarts, row.NeedsPreamble)
	}
	chat := newRestoreChat(false)
	solo.SetChatterForTest(chat)
	if _, err := solo.SendWithReferences(id, "alice", "continue after restart", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "restarted turn completed", func() bool {
		current, err := solo.Get(ctx, id, "alice")
		return err == nil && len(chat.Seen()) == 1 && !current.Busy
	})
	if pre := chat.Seen()[0]; !strings.Contains(pre, "hello there") {
		t.Fatalf("preamble missing history: %q", pre)
	}

	// Destroying the sandbox outside Close flags the session.
	if err := sbx.Destroy(ctx, row.SandboxID); err != nil {
		t.Fatal(err)
	}
	row, _ = solo.Require(id, "alice")
	if row.Status != models.SoloStatusError {
		t.Fatalf("external destroy should mark error, got %s", row.Status)
	}
	if err := solo.Delete(ctx, id, "alice"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	var left int64
	db.Model(&models.SoloMessage{}).Where("session_id = ?", id).Count(&left)
	if left != 0 {
		t.Fatalf("messages left after delete: %d", left)
	}
}

func assertSoloInitialReply(t *testing.T, solo *solosession.SoloService, id string) {
	t.Helper()
	var msgs []models.SoloMessage
	waitFor(t, "assistant reply", func() bool {
		msgs, _ = solo.Messages(id, "alice")
		for _, m := range msgs {
			if m.Role == "assistant" {
				return true
			}
		}
		return false
	})
	var reply models.SoloMessage
	for _, m := range msgs {
		if m.Role == "assistant" {
			reply = m
		}
	}
	if reply.Content != "hi" || reply.Status != "ok" || len(reply.Events) == 0 {
		t.Fatalf("reply: %+v", reply)
	}
	if msgs[0].Role != "user" || msgs[0].Content != "hello there" {
		t.Fatalf("user message: %+v", msgs[0])
	}
}

func assertSoloResidentEnvironment(t *testing.T, solo *solosession.SoloService, id string, env map[string]string) {
	t.Helper()
	if env["PREVIEW_DIRECT"] != "1" || env["PREVIEW_AUTO_INJECT"] != "1" {
		t.Fatal("preview-capable Solo sandbox was created without preview configuration")
	}
	if env["GIT_REPOS"] != "app|https://github.com/acme/app.git|main" {
		t.Fatalf("GIT_REPOS = %q", env["GIT_REPOS"])
	}
	if env["APP_ENV"] != "" || env["AGENT_FLAG"] != "1" || env["GITHUB_TOKEN"] != "" {
		t.Fatalf("env layering: APP_ENV=%q AGENT_FLAG=%q GITHUB_TOKEN=%q", env["APP_ENV"], env["AGENT_FLAG"], env["GITHUB_TOKEN"])
	}
	entries, err := solo.Env(id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	src := map[string]envauth.EnvSource{}
	for _, e := range entries {
		src[e.Key] = e.Source
	}
	if src["APP_ENV"] != "" || src["AGENT_FLAG"] != envauth.EnvSourceAgent || src["GITHUB_TOKEN"] != "" || src["GIT_REPOS"] != envauth.EnvSourceSystem {
		t.Fatalf("env sources: %+v", src)
	}
}
