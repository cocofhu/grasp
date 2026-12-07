package runtime

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/handoff"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

func liveCaps(base *models.AgentCapabilities, writes ...models.ProductWrite) *models.AgentCapabilities {
	c := *base
	c.Tools = append(slices.Clone(base.Tools), models.ToolSetPreview)
	c.Writes = append(slices.Clone(base.Writes), writes...)
	return &c
}

// runtimePromptSnapshot renders every platform text a workflow Agent receives
// from the runtime in language l, so a wording change in any of them shows up
// as a diff. The fixtures stay the same across languages: only platform text
// may differ.
func runtimePromptSnapshot(t *testing.T, l lang.Tag) map[string]string {
	t.Helper()
	memory, idle := sandbox.DefaultMemoryMB(), sandbox.AgentIdleTimeout()
	sandbox.SetDefaultMemoryMB(0)
	sandbox.SetAgentIdleTimeout(0)
	t.Cleanup(func() { sandbox.SetDefaultMemoryMB(memory); sandbox.SetAgentIdleTimeout(idle) })
	p := newACPProvider(mcp.NewHost(newMemStore()), Options{ChatIdleTimeout: 7 * time.Minute}).(*acpProvider)
	sb := &sandbox.Sandbox{MemoryMB: 4096}
	downstream := []models.HandoffTarget{{NodeID: "test", Label: "测试"}, {NodeID: "review", Label: "评审", Outlet: "fail"}}
	out := map[string]string{}

	auto := NodeReq{RunID: "r1", NodeID: "impl", NodeType: "agent", Caps: testImplementCaps, Language: l,
		Config:          map[string]any{"prompt": "USER_GOAL", "timeout": 30},
		Repos:           []models.SessionRepo{{RepoDirName: "web", RepoURL: "https://h/web.git"}, {RepoDirName: "api", RepoURL: "https://h/api.git"}},
		Downstream:      downstream,
		UpstreamHandoff: &models.UpstreamHandoff{NodeID: "plan", Label: "计划", Text: "计划已就绪"}}
	p.stuckNotes.Store(reactKey(auto), "Agent 长时间没有活动")
	out["agent_auto"] = p.buildAgentPrompt(auto, []string{"plan.json", "clarified_requirement.json"}, sb)
	p.stuckNotes.Delete(reactKey(auto))

	clarify := NodeReq{RunID: "r1", NodeID: "clarify", NodeType: "agent", Caps: testClarifyCaps, Language: l,
		Config:          map[string]any{"prompt": "CLARIFY_GOAL"},
		Vars:            map[string]any{"feature": "邮箱验证码登录", "empty": "", "off": false},
		UpstreamHandoff: &models.UpstreamHandoff{NodeID: "intake", Text: "失败原因", Status: "failed", Source: models.HandoffSourcePlatform}}
	out["agent_clarify"] = p.buildAgentPrompt(clarify, nil, sb)
	out["react_open"] = p.buildReactOpenPrompt(NodeReq{Caps: testClarifyCaps, Language: l, Config: map[string]any{"prompt": "G"}}, nil, sb)
	out["react_rehydrate"] = p.buildReactRehydratePrompt(NodeReq{Caps: testClarifyCaps, Language: l, Config: map[string]any{"prompt": "G"}}, nil, handoffFixture(), sb)
	out["react_confirm"] = p.reactConfirmPrefix(NodeReq{Caps: testClarifyCaps, Language: l, Downstream: downstream})
	out["agent_plain"] = p.buildAgentPrompt(NodeReq{NodeType: "agent", Caps: testPlainCaps, Language: l, Config: map[string]any{"prompt": "P"}}, nil, &sandbox.Sandbox{})

	var schemas []string
	for _, s := range []string{models.SchemaClarifiedRequirement, models.SchemaPlan, models.SchemaResearch, models.SchemaRootCause,
		models.SchemaImplementationResult, models.SchemaTestResult, models.SchemaReview, models.SchemaMergeRequest,
		models.SchemaPreflight, models.SchemaPage, "unknown"} {
		schemas = append(schemas, s+":\n"+models.SchemaContract(l, s))
	}
	out["schema_contracts"] = strings.Join(schemas, "\n---\n")

	out["review_extras"] = strings.Join([]string{
		reviewCapabilityExtras(NodeReq{Caps: testImplementCaps, Language: l}),
		reviewCapabilityExtras(NodeReq{Caps: testTestReviewCaps, Language: l}),
		reviewCapabilityExtras(NodeReq{Caps: &models.AgentCapabilities{Interaction: models.InteractionAuto, Review: true}, Language: l}),
		clarifyPreviewExtras(NodeReq{Caps: testClarifyCaps, Language: l}),
	}, "\n---\n")
	live := true
	out["live_extras"] = strings.Join([]string{
		liveVariantPromptExtras(NodeReq{Caps: testClarifyCaps, LiveTurn: &live, Language: l}, ""),
		liveVariantPromptExtras(NodeReq{Caps: testTestReviewCaps, LiveTurn: &live, Language: l}, ""),
		liveVariantPromptExtras(NodeReq{Caps: liveCaps(testImplementCaps), LiveTurn: &live, Language: l}, ""),
	}, "\n---\n")

	out["retries"] = strings.Join([]string{
		prompts.Text(l, prompts.ContractOutcomeRetry, nil),
		prompts.Text(l, prompts.ContractOutcomeRetryHandoff, prompts.Args{"Targets": models.HandoffTargetsText(l, downstream)}),
		models.PlanIncompleteRetryFor(l, []string{"g1 登录", "g2 注册"}),
		models.ClarifiedOpenQuestionsRetryFor(l, []string{"是否支持海外手机号"}),
		models.PreflightRetryFor(l, "缺少数据库地址"),
		models.PreflightRetryFor(l, ""),
		models.StructuredRetryFor(l, "plan.json", "set_plan"),
		models.StuckRetryNoteFor(l, "卡住"),
		prompts.Text(l, prompts.ContractReviewConfirmFinalize, nil),
		models.ReviewCommitWrapUpFor(l, "- web/a.go"),
		models.ReviewCommitWrapUpFor(l, ""),
		requiredProductsLine(l, testClarifyCaps),
		prompts.Text(l, prompts.ContractBrowserUpload, nil),
		prompts.Text(l, prompts.RuntimeRootCauseWorkKindMissing, nil),
		prompts.Text(l, prompts.RuntimeRootCauseReportMissing, nil),
		prompts.Text(l, prompts.RuntimeRootCauseReportUnreadable, nil),
		prompts.Text(l, prompts.RuntimeRootCauseReportInvalid, prompts.Args{"Detail": "缺少 evidence"}),
		prompts.Text(l, prompts.RuntimeRootCauseReportLeftover, prompts.Args{"Detail": "feature"}),
	}, "\n---\n")

	out["sections"] = strings.Join([]string{
		sandboxResourcesText(l, 0),
		timeLimitsText(NodeReq{Config: map[string]any{}, Language: l}, 0),
		timeLimitsText(NodeReq{Config: map[string]any{}, Language: l}, 90*time.Second),
		runInputSeed(NodeReq{Language: l}),
		upstreamHandoffText(l, &models.UpstreamHandoff{NodeID: "n", Text: "完成", Status: "failed"}),
		workflowContextPrompt(l, "BASE", models.ChatContext{}, "你好"),
		reviewFilesFixture(l),
	}, "\n---\n")
	out["handoff"] = renderHandoff(l, handoffFixture())
	var long []handoff.Entry
	for i := 0; i < 14; i++ {
		role := handoff.User
		if i%2 == 1 {
			role = handoff.Agent
		}
		long = append(long, handoff.Entry{Role: role, Text: fmt.Sprintf("第%d条 ", i) + strings.Repeat("长", 120)})
	}
	long[13].Text = strings.Repeat("超", 2000)
	out["handoff_limits"] = handoff.Render(long, handoff.Options{TokenCap: 900, Language: l})
	return out
}

func handoffFixture() []models.ReactMessage {
	return []models.ReactMessage{
		{Role: "human", Text: "做一个登录页", Images: []models.PromptImage{{Name: "mock.png"}, {}},
			Annotations: []models.ReactAnnotation{{Label: "按钮", Note: "改成蓝色"}, {Note: "只有备注"}}},
		{Role: "agent", Text: "需要确认", Questions: []models.ReactQuestion{{Prompt: "用哪种登录方式", Options: []models.ReactOption{{Label: "邮箱"}, {Label: "手机"}}}},
			Forms: []models.ReactForm{{Title: "账号", Fields: []models.ReactFormField{{Label: "用户名", Value: "alice"}, {Label: "密码"}}}}},
		{Role: "human", Text: "邮箱"},
	}
}

// reviewFilesFixture renders the dirty-file lists the review wrap-up prompt embeds.
func reviewFilesFixture(l lang.Tag) string {
	files := make([]sandbox.ChangedFile, reviewDirtyFileCap+1)
	for i := range files {
		files[i] = sandbox.ChangedFile{Path: fmt.Sprintf("f%02d.go", i)}
	}
	multi := &sandbox.Changes{VCS: "multi", Repos: []sandbox.RepoChanges{
		{Name: "web", Path: "/root/workspace/web", Changes: sandbox.Changes{Dirty: true, ChangedFiles: files}},
		{Name: "api", Path: "/root/workspace/api", Changes: sandbox.Changes{Dirty: true}},
	}}
	return formatDirtyFiles(l, multi) + "\n===\n" + formatDirtyFiles(l, &sandbox.Changes{Dirty: true})
}

func TestRuntimePromptsMatchGolden(t *testing.T) {
	for _, l := range lang.Supported {
		for name, got := range runtimePromptSnapshot(t, l) {
			checkGolden(t, filepath.Join("testdata", "prompts", string(l), name+".txt"), got)
		}
	}
}

func checkGolden(t *testing.T, path, got string) {
	t.Helper()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n%s", path, got)
	}
}
