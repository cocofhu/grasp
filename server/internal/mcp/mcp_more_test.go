package mcp

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// TestResearchTestImplementTools exercises the set_/get_ tools not covered by
// the existing suite (research, test_result, implementation_result), driving
// parseResearch / parseTestResult / parseImplementationResult + structuredGet.
func TestResearchTestImplementTools(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "r"
	tok := grantScope(h, runID)

	h.SetActiveNode(runID, "res", capsWriting(models.SchemaResearch), "")
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_research","arguments":{"summary":"调研","questions":[{"question":"Q1","answer":"A1"}],"findings":[{"title":"F1","detail":"d"}],"recommendation":"用A"}}}`)
	if _, ok := store.Get(runID, ResearchArtifactName); !ok {
		t.Fatal("research.json not written")
	}
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_research","arguments":{}}}`)); isErr {
		t.Fatal("get_research errored")
	}

	h.SetActiveNode(runID, "tst", capsTestReview, "")
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_test_result","arguments":{"summary":"测试","passed":3,"failed":1,"skipped":0,"cases":[{"name":"c1","status":"passed"},{"name":"c2","status":"failed"}]}}}`)
	if _, ok := store.Get(runID, TestResultArtifactName); !ok {
		t.Fatal("test_result.json not written")
	}
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_test_result","arguments":{}}}`)

	h.SetActiveNode(runID, "imp", capsImplement, "")
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"set_implementation_result","arguments":{"summary":"实现","changes":["a.go"],"branch":"feat","tests":"ok"}}}`)
	if _, ok := store.Get(runID, ImplementationResultArtifactName); !ok {
		t.Fatal("implementation_result.json not written")
	}
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"get_implementation_result","arguments":{}}}`)

	// get_* for a missing artifact returns an error result.
	h2 := NewHost(&memStore{})
	t2 := grantScope(h2, "r2")
	if _, isErr := toolText(t, call(t, h2, "r2", t2, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_review","arguments":{}}}`)); !isErr {
		t.Error("get_review on empty store should error")
	}
}

func TestRootCauseTools(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "r-rc"
	tok := grantScope(h, runID)

	h.SetActiveNode(runID, "g", capsClarifyRootCause, "")
	// Non-bug clarified blocks set_root_cause.
	crArgs := MinimalValidClarifiedRequirementJSON
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_clarified_requirement","arguments":`+crArgs+`}}`)
	rcArgs := `{
		"title":"登录按钮无响应","summary":"点击无请求","symptom":"无反应","expected":"发起请求",
		"actual":"无请求","reproduction":["打开页","点击"],"impact":"无法登录",
		"root_cause":"按钮未绑定 click 处理器导致点击被忽略",
		"evidence":[{"title":"监听缺失","detail":"模板无 @click"}],
		"diagrams":[{"kind":"flowchart","title":"失败路径","source":"flowchart TD\n  A-->B"}]
	}`
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_root_cause","arguments":`+rcArgs+`}}`)); !isErr {
		t.Fatal("set_root_cause should reject when work_kind=feature")
	}

	bugCR := strings.Replace(crArgs, `"work_kind": "feature"`, `"work_kind": "bug"`, 1)
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_clarified_requirement","arguments":`+bugCR+`}}`)
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_root_cause","arguments":`+rcArgs+`}}`)); isErr {
		t.Fatal("set_root_cause should succeed for bug")
	}
	if _, ok := store.Get(runID, RootCauseArtifactName); !ok {
		t.Fatal("root_cause.json not written")
	}
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_root_cause","arguments":{}}}`)); isErr {
		t.Fatal("get_root_cause errored")
	}

	h.SetActiveNode(runID, "r", capsClarify, "")
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"set_root_cause","arguments":`+rcArgs+`}}`)); !isErr {
		t.Fatal("set_root_cause requires the root_cause product")
	}
}

// TestCallToolErrorBranches exercises the guard/error branches of callTool that
// the happy-path tests don't reach: auth, node-type gating, empty/invalid args,
// and the update_plan_status state machine.
func TestCallToolErrorBranches(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "r"
	tok := grantScope(h, runID)

	assertErr := func(body string) {
		t.Helper()
		if _, isErr := toolText(t, call(t, h, runID, tok, body)); !isErr {
			t.Fatalf("expected error result for %s", body)
		}
	}
	tc := func(id int, name, argsJSON string) string {
		return `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	}

	// write_artifact without a name.
	assertErr(tc(1, "write_artifact", `{"content":"x"}`))
	// unknown tool.
	assertErr(tc(2, "does_not_exist", `{}`))

	// ask_question with a wrong token (tool-level authorize fails).
	if _, isErr := toolText(t, call(t, h, runID, "wrong-token", tc(3, "ask_question", `{"questions":[{"prompt":"q"}]}`))); !isErr {
		t.Fatal("ask_question with bad token should error")
	}
	// ask_question on a non-react node.
	h.SetActiveNode(runID, "n", capsPlain, "")
	assertErr(tc(4, "ask_question", `{"questions":[{"prompt":"q"}]}`))
	// ask_question on a react node but with empty questions.
	h.SetActiveNode(runID, "n", capsClarify, "")
	assertErr(tc(5, "ask_question", `{"questions":[]}`))

	// set_plan on a non-plan node.
	h.SetActiveNode(runID, "n", capsPlain, "")
	assertErr(tc(6, "set_plan", `{"goals":[{"id":"g1","title":"G"}]}`))

	// update_plan_status before a plan exists (any node type).
	assertErr(tc(7, "update_plan_status", `{"id":"g1","status":"done"}`))
	// implement node from here on.
	h.SetActiveNode(runID, "n", capsImplement, "")
	// missing id.
	assertErr(tc(8, "update_plan_status", `{"status":"done"}`))
	// invalid status.
	assertErr(tc(9, "update_plan_status", `{"id":"g1","status":"bogus"}`))
	// no plan yet.
	assertErr(tc(10, "update_plan_status", `{"id":"g1","status":"done"}`))
	// get_plan with no plan.
	assertErr(tc(11, "get_plan", `{}`))

	// Write a plan (as a plan node) then update a non-existent item id.
	h.SetActiveNode(runID, "p", capsWriting(models.SchemaPlan), "")
	call(t, h, runID, tok, tc(12, "set_plan", `{"goals":[{"id":"g1","title":"目标","subgoals":[{"id":"s1","title":"子"}]}]}`))
	h.SetActiveNode(runID, "n", capsImplement, "")
	assertErr(tc(13, "update_plan_status", `{"id":"nope","status":"done"}`))
	// A valid update succeeds (subgoal ids are normalized to g<goal>.<sub>).
	if _, isErr := toolText(t, call(t, h, runID, tok, tc(14, "update_plan_status", `{"id":"g1.1","status":"done"}`))); isErr {
		t.Fatal("valid update_plan_status should succeed")
	}
	infos, err := h.ListArtifacts(runID, tok)
	if err != nil {
		t.Fatalf("list after update_plan_status: %v", err)
	}
	keptWriter := false
	for _, info := range infos {
		if info.Name != PlanArtifactName {
			continue
		}
		keptWriter = true
		if info.Node != "p" {
			t.Fatalf("update_plan_status must keep plan.json writer %q, got %q", "p", info.Node)
		}
	}
	if !keptWriter {
		t.Fatal("plan.json missing after update_plan_status")
	}
	// Plan progress needs the update_plan_status grant.
	h.SetActiveNode(runID, "n", capsPlain, "")
	if _, isErr := toolText(t, call(t, h, runID, tok, tc(16, "update_plan_status", `{"id":"g1.1","status":"done"}`))); !isErr {
		t.Fatal("update_plan_status without the grant should fail")
	}
	h.SetActiveNode(runID, "n", capsImplement, "")
	if _, isErr := toolText(t, call(t, h, runID, tok, tc(17, "update_plan_status", `{"id":"g1.1","status":"done"}`))); isErr {
		t.Fatal("update_plan_status with the grant should succeed")
	}

	// structuredSet auth failure (wrong token) and wrong-node gating.
	h.SetActiveNode(runID, "n", capsWriting(models.SchemaResearch), "")
	if _, isErr := toolText(t, call(t, h, runID, "wrong-token", tc(20, "set_research", `{"summary":"s","findings":[{"title":"f"}]}`))); !isErr {
		t.Fatal("set_research bad token should error")
	}
	h.SetActiveNode(runID, "n", capsPlain, "") // wrong node type for set_research
	assertErr(tc(21, "set_research", `{"summary":"s","findings":[{"title":"f"}]}`))
	// structuredSet parse error (empty summary) on the correct node.
	h.SetActiveNode(runID, "n", capsWriting(models.SchemaResearch), "")
	assertErr(tc(22, "set_research", `{}`))
	// structuredGet auth failure.
	if _, isErr := toolText(t, call(t, h, runID, "wrong-token", tc(23, "get_research", `{}`))); !isErr {
		t.Fatal("get_research bad token should error")
	}

	// parseQuestions accepts bare-string and object options, fills ids, and
	// skips prompt-less entries.
	qs := parseQuestions([]any{
		map[string]any{"text": "问题一", "options": []any{"A", map[string]any{"id": "b", "label": "B"}}},
		map[string]any{"id": "x", "prompt": "问题二", "allowMultiple": true},
		map[string]any{"foo": "bar"}, // no prompt -> skipped
		"not-an-object",              // skipped
	})
	if len(qs) != 2 || qs[0].ID != "q1" || qs[1].ID != "x" || !qs[1].AllowMultiple {
		t.Fatalf("parseQuestions = %+v", qs)
	}
	if parseQuestions("not-a-list") != nil {
		t.Error("parseQuestions non-list -> nil")
	}

	// Single-select: at most one recommended kept (first wins).
	rq := parseQuestions([]any{
		map[string]any{"prompt": "选一个", "options": []any{
			map[string]any{"label": "A"},
			map[string]any{"label": "B", "recommended": true},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(rq) != 1 || len(rq[0].Options) != 3 {
		t.Fatalf("recommended parse shape = %+v", rq)
	}
	if rq[0].Options[0].Recommended || !rq[0].Options[1].Recommended || rq[0].Options[2].Recommended {
		t.Fatalf("expected only the first recommended kept for single-select, got %+v", rq[0].Options)
	}

	// Multi-select: keep every recommended mark.
	mq := parseQuestions([]any{
		map[string]any{"prompt": "多选", "allowMultiple": true, "options": []any{
			map[string]any{"label": "A", "recommended": true},
			map[string]any{"label": "B"},
			map[string]any{"label": "C", "recommended": true},
		}},
	})
	if len(mq) != 1 || len(mq[0].Options) != 3 || !mq[0].AllowMultiple {
		t.Fatalf("multi recommended parse shape = %+v", mq)
	}
	if !mq[0].Options[0].Recommended || mq[0].Options[1].Recommended || !mq[0].Options[2].Recommended {
		t.Fatalf("expected all recommended kept for multi-select, got %+v", mq[0].Options)
	}

	// demoHtml is parsed and preserved; empty values are ignored.
	dh := parseQuestions([]any{
		map[string]any{"prompt": "UI?", "options": []any{
			map[string]any{"label": "A", "demoHtml": "<!doctype html><html></html>", "recommended": true},
			map[string]any{"label": "B", "demoHtml": ""},
			"纯文字",
		}},
	})
	if len(dh) != 1 || len(dh[0].Options) != 3 {
		t.Fatalf("demoHtml parse shape = %+v", dh)
	}
	if dh[0].Options[0].DemoHtml != "<!doctype html><html></html>" || !dh[0].Options[0].Recommended {
		t.Fatalf("demoHtml + recommended = %+v", dh[0].Options[0])
	}
	if dh[0].Options[1].DemoHtml != "" || dh[0].Options[2].DemoHtml != "" {
		t.Fatalf("empty demoHtml should be ignored, got %+v", dh[0].Options[1:])
	}

	// ServeRPC transport branches: parse error, unknown method, notification.
	if status, _ := h.ServeRPC(runID, tok, []byte(`not json`)); status != 400 {
		t.Errorf("parse error status = %d", status)
	}
	if _, resp := h.ServeRPC(runID, tok, []byte(`{"jsonrpc":"2.0","id":1,"method":"no_such_method"}`)); !strings.Contains(string(resp), "method not found") {
		t.Error("unknown method should report method not found")
	}
	if status, _ := h.ServeRPC(runID, tok, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); status != 202 {
		t.Errorf("notification status = %d", status)
	}
}

func itoa(i int) string {
	return strconv.Itoa(i)
}

// TestSetTestResultValidatesScreenshotArtifacts verifies the CLI-upload flow: a
// screenshot already in the store (as artifact-upload would leave it) is
// referenced by name in set_test_result, and the stored test_result.json keeps
// the artifact ref (no inline data). Missing artifact refs reject the whole write.
func TestSetTestResultValidatesScreenshotArtifacts(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "r"
	tok := grantScope(h, runID)
	h.SetActiveNode(runID, "tst", capsTestReview, "")

	// Seed via upload_image_artifact (artifact-upload CLI path); write_artifact
	// must not be used for images (see TestWriteArtifactKindValidation).
	if _, err := h.UploadImageArtifact(runID, tok, "tst", "shot-1.png", pngB64()); err != nil {
		t.Fatalf("seed screenshot: %v", err)
	}

	// Missing artifact must fail the entire write.
	failResp := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_test_result","arguments":{"summary":"s","cases":[{"name":"c1","status":"passed"}],"screenshots":[{"artifact":"shot-1.png","caption":"home"},{"artifact":"missing.png"}]}}}`)
	failResult := failResp["result"].(map[string]any)
	if failResult["isError"] != true {
		t.Fatalf("missing artifact should error, got: %v", failResp)
	}
	failText := failResult["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(failText, "missing.png") {
		t.Fatalf("error should name missing artifact, got: %s", failText)
	}
	if _, ok := store.Get(runID, TestResultArtifactName); ok {
		t.Fatal("test_result.json should not be written when validation fails")
	}

	// All artifacts present: stored JSON keeps artifact ref and metadata.
	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_test_result","arguments":{"summary":"s","cases":[{"name":"c1","status":"passed"}],"screenshots":[{"artifact":"shot-1.png","caption":"home","mimeType":"image/png"}]}}}`)

	content, ok := store.Get(runID, TestResultArtifactName)
	if !ok {
		t.Fatal("test_result.json not written")
	}
	var doc struct {
		Screenshots []struct {
			Artifact string `json:"artifact"`
			MimeType string `json:"mimeType"`
			Caption  string `json:"caption"`
		} `json:"screenshots"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatalf("unmarshal stored test_result: %v (%s)", err, content)
	}
	if len(doc.Screenshots) != 1 {
		t.Fatalf("screenshots = %d, want 1: %+v", len(doc.Screenshots), doc.Screenshots)
	}
	s := doc.Screenshots[0]
	if s.Artifact != "shot-1.png" || s.Caption != "home" || s.MimeType != "image/png" {
		t.Errorf("want artifact-only with metadata preserved, got: %+v", s)
	}
}

func TestHostAuthorizeBranches(t *testing.T) {
	h := NewHost(&memStore{})
	tok := grantScope(h, "r")

	// Wrong token is rejected everywhere.
	if _, err := h.WriteArtifact("r", "bad", "n", "f.md", "x", "markdown"); err != ErrUnauthorized {
		t.Errorf("write unauth = %v", err)
	}
	if _, err := h.ReadArtifact("r", "bad", "f.md"); err != ErrUnauthorized {
		t.Errorf("read unauth = %v", err)
	}
	if _, err := h.ListArtifacts("r", "bad"); err != ErrUnauthorized {
		t.Errorf("list unauth = %v", err)
	}
	if _, err := h.PlanIncomplete("r", "bad"); err != ErrUnauthorized {
		t.Errorf("plan unauth = %v", err)
	}

	// Correct token: read of a missing artifact -> not found.
	if _, err := h.ReadArtifact("r", tok, "missing.md"); err == nil {
		t.Error("read missing should error")
	}
	// PlanIncomplete with no plan -> error.
	if _, err := h.PlanIncomplete("r", tok); err == nil {
		t.Error("no plan should error")
	}
	// Write then list.
	if _, err := h.WriteArtifact("r", tok, "n", "f.md", "hi", "markdown"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if infos, err := h.ListArtifacts("r", tok); err != nil || len(infos) != 1 {
		t.Fatalf("list = %v %v", infos, err)
	}

	// Once the scope ends the token no longer authorizes.
	endScope(h, "r")
	if _, err := h.ReadArtifact("r", tok, "f.md"); err != ErrUnauthorized {
		t.Errorf("read after scope end = %v", err)
	}
}

func TestParsePlanEdgeCases(t *testing.T) {
	// Empty goals.
	if _, err := parsePlan(map[string]any{}); err == nil {
		t.Error("empty goals should error")
	}
	// Goal missing title.
	if _, err := parsePlan(map[string]any{"goals": []any{map[string]any{"detail": "d"}}}); err == nil {
		t.Error("goal without title should error")
	}
	// Subgoal missing title.
	if _, err := parsePlan(map[string]any{"goals": []any{map[string]any{"title": "G", "subgoals": []any{map[string]any{"detail": "d"}}}}}); err == nil {
		t.Error("subgoal without title should error")
	}
	// Third level not allowed.
	deep := map[string]any{"goals": []any{map[string]any{"title": "G", "subgoals": []any{
		map[string]any{"title": "S", "subgoals": []any{map[string]any{"title": "too deep"}}},
	}}}}
	if _, err := parsePlan(deep); err == nil {
		t.Error("three-level plan should error")
	}
	// Valid two-level plan normalizes ids.
	doc, err := parsePlan(map[string]any{"title": "P", "goals": []any{
		map[string]any{"title": "G1", "subgoals": []any{map[string]any{"title": "S1"}, map[string]any{"title": "S2"}}},
	}})
	if err != nil {
		t.Fatalf("valid plan: %v", err)
	}
	if doc.Goals[0].ID != "g1" || doc.Goals[0].Subgoals[1].ID != "g1.2" {
		t.Errorf("plan ids = %+v", doc.Goals)
	}
}

// TestRenderMarkdownAll calls every structured Render* (engine-facing) function
// with representative JSON so their formatting branches are covered.
func TestRenderMarkdownAll(t *testing.T) {
	checks := []struct {
		name   string
		render func(lang.Tag, string) string
		json   string
		want   string
	}{
		{"clarified", RenderClarifiedRequirementMarkdown,
			`{"title":"T","summary":"s","background":"bg","goals":["g"],"in_scope":["in"],"out_of_scope":["out"],"functional_requirements":[{"id":"f1","title":"登录","detail":"d","priority":"must","acceptance_criteria":["ok"]}],"assumptions":["a"],"dependencies":["d"],"constraints":["c1"],"open_questions":["q1"]}`, "登录"},
		{"research", RenderResearchMarkdown,
			`{"summary":"s","questions":[{"question":"q1","answer":"a1"}],"findings":[{"title":"F","detail":"d"}],"recommendation":"r"}`, "F"},
		{"test", RenderTestResultMarkdown,
			`{"summary":"s","passed":2,"failed":1,"skipped":0,"cases":[{"name":"c1","status":"passed"},{"name":"c2","status":"failed","detail":"boom"}]}`, "c2"},
		{"review", RenderReviewMarkdown,
			`{"summary":"s","verdict":"request_changes","findings":[{"title":"crit","severity":"critical","detail":"d","suggestion":"fix"}]}`, "crit"},
		{"impl", RenderImplementationResultMarkdown,
			`{"summary":"done","changes":["a.go","b.go"],"branch":"feat","tests":"ok","follow_ups":["later"]}`, "done"},
		{"plan", RenderPlanMarkdown,
			`{"title":"计划","goals":[{"id":"g1","title":"G1","status":"in_progress","subgoals":[{"id":"g1.1","title":"S1","status":"done"}]},{"id":"g2","title":"G2","status":"pending"}]}`, "G1"},
	}
	for _, c := range checks {
		got := c.render(lang.ZH, c.json)
		if strings.TrimSpace(got) == "" {
			t.Errorf("%s: empty markdown", c.name)
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: markdown missing %q:\n%s", c.name, c.want, got)
		}
		// Malformed JSON must not panic.
		_ = c.render(lang.ZH, "{not json")

		en := c.render(lang.EN, c.json)
		if !strings.Contains(en, c.want) || strings.Contains(en, "####") && hanOutsideFixture(en, c.json) {
			t.Errorf("%s: English markdown carries Chinese platform text:\n%s", c.name, en)
		}
	}
}

// hanOutsideFixture reports Han characters in md that the fixture json did
// not supply.
func hanOutsideFixture(md, fixture string) bool {
	for _, r := range md {
		if unicode.Is(unicode.Han, r) && !strings.ContainsRune(fixture, r) {
			return true
		}
	}
	return false
}

// TestScopeSourceDecidesAuthorization: authorization is read from the owning
// ScopeSource on every call, so a token follows its owner's state without
// anyone registering or revoking it.
func TestScopeSourceDecidesAuthorization(t *testing.T) {
	h := NewHost(&memStore{})
	if h.AuthorizeRun("run", "tok") {
		t.Fatal("without a scope source no token may authorize")
	}
	live := true
	h.AddScopeSource(func(runID string) (string, bool, bool) {
		if runID != "run" {
			return "", false, false
		}
		return "tok", live, true
	})
	// A later source never overrides the owner that claimed the namespace.
	h.AddScopeSource(func(string) (string, bool, bool) { return "other", true, true })

	for _, tc := range []struct {
		runID, token, want string
	}{
		{"run", "tok", ""},
		{"run", "wrong", tokenMismatch},
		{"run", "", tokenMismatch},
		{"unowned", "other", ""},
	} {
		if got := h.checkScope(tc.runID, tc.token); got != tc.want {
			t.Errorf("checkScope(%q, %q) = %q, want %q", tc.runID, tc.token, got, tc.want)
		}
	}
	live = false
	if got := h.checkScope("run", "tok"); got != scopeEnded {
		t.Errorf("ended owner: %q, want %q", got, scopeEnded)
	}
	live = true
	if got := NewHost(&memStore{}).checkScope("run", "tok"); got != scopeUnknown {
		t.Errorf("no owner: %q, want %q", got, scopeUnknown)
	}
}

// TestReleaseRunRefusedWhileScopeLive: releasing a namespace whose owner is
// still live must not drop the executing node's state.
func TestReleaseRunRefusedWhileScopeLive(t *testing.T) {
	h := NewHost(&memStore{})
	live := true
	h.AddScopeSource(func(runID string) (string, bool, bool) { return "tok", live, runID == "run" })
	h.SetActiveNode("run", "impl", capsImplement, "")
	sid := h.newToolSession("run")

	h.ReleaseRun("run", "test")
	if h.ActiveNode("run") != "impl" || !h.hasToolSession("run", sid) {
		t.Fatal("release of a live scope dropped its state")
	}
	live = false
	h.ReleaseRun("run", "test")
	if h.ActiveNode("run") != "mcp" || h.hasToolSession("run", sid) {
		t.Fatal("release of an ended scope must drop its state")
	}
}

// TestActiveNodeSourceFallback covers the capability gate fallback: when the
// in-memory SetActiveNode registration is gone (server restart / a replica that
// never executed the node), ActiveNode/ActiveCaps resolve from the persisted
// source so node-scoped tools (e.g. set_preview) re-gate correctly.
func TestActiveNodeSourceFallback(t *testing.T) {
	h := NewHost(&memStore{})

	if got := h.ActiveCaps("run"); got != nil {
		t.Fatalf("ActiveCaps without state = %+v, want nil", got)
	}
	if got := h.ActiveNode("run"); got != "mcp" {
		t.Fatalf("ActiveNode without state = %q, want \"mcp\"", got)
	}

	calls := 0
	h.SetActiveNodeSource(func(runID string) (string, *models.AgentCapabilities, lang.Tag, bool) {
		if runID != "run" {
			return "", nil, "", false
		}
		calls++
		return "preview_auz1", capsPreview, lang.EN, true
	})

	if got := h.ActiveCaps("run"); !got.CanPreview() {
		t.Fatalf("ActiveCaps via fallback = %+v, want preview caps", got)
	}
	if got := h.ActiveNode("run"); got != "preview_auz1" {
		t.Fatalf("ActiveNode via fallback = %q, want preview_auz1", got)
	}
	if got := h.ActiveLanguage("run"); got != lang.EN {
		t.Fatalf("ActiveLanguage via fallback = %q, want %q", got, lang.EN)
	}
	if calls != 1 {
		t.Fatalf("source consulted %d times, want 1 (result should be cached)", calls)
	}

	h.SetActiveNode("run", "impl", capsImplement, "")
	if got := h.ActiveLanguage("run"); got != lang.ZH {
		t.Fatalf("ActiveLanguage after SetActiveNode = %q, want %q", got, lang.ZH)
	}
	if got := h.ActiveCaps("run"); !got.CommitsCode() {
		t.Fatalf("ActiveCaps after SetActiveNode = %+v, want implement caps", got)
	}
	if calls != 1 {
		t.Fatalf("source consulted %d times after in-memory set, want 1", calls)
	}

	if got := h.ActiveCaps("other"); got != nil {
		t.Fatalf("ActiveCaps for unknown run = %+v, want nil", got)
	}
}

func TestHostLifecycleAndAuth(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	tok := grantScope(h, "run")

	if !h.AuthorizeRun("run", tok) {
		t.Error("AuthorizeRun should accept the issued token")
	}
	if h.AuthorizeRun("run", "wrong") {
		t.Error("AuthorizeRun must reject a wrong token")
	}

	// Write then read.
	if _, err := h.WriteArtifact("run", tok, "n", "a.md", "body", ""); err != nil {
		t.Fatalf("WriteArtifact: %v", err)
	}
	if c, err := h.ReadArtifact("run", tok, "a.md"); err != nil || c != "body" {
		t.Fatalf("ReadArtifact = %q, %v", c, err)
	}
	if _, err := h.ReadArtifact("run", tok, "missing.md"); err == nil {
		t.Error("ReadArtifact missing should error")
	}
	if infos, err := h.ListArtifacts("run", tok); err != nil || len(infos) != 1 {
		t.Fatalf("ListArtifacts = %v, %v", infos, err)
	}

	// PlanIncomplete: no plan -> error; bad json -> error.
	if _, err := h.PlanIncomplete("run", tok); err == nil {
		t.Error("PlanIncomplete with no plan should error")
	}
	h.WriteArtifact("run", tok, "n", PlanArtifactName, "{bad", "json")
	if _, err := h.PlanIncomplete("run", tok); err == nil {
		t.Error("PlanIncomplete with bad json should error")
	}

	endScope(h, "run")
	if h.AuthorizeRun("run", tok) {
		t.Error("token must stop authorizing once its scope ends")
	}

	// Unauthorized host methods.
	if _, err := h.WriteArtifact("run", "bad", "n", "x", "y", ""); err != ErrUnauthorized {
		t.Errorf("WriteArtifact bad token = %v", err)
	}
	if _, err := h.ListArtifacts("run", "bad"); err != ErrUnauthorized {
		t.Errorf("ListArtifacts bad token = %v", err)
	}
}

func TestServeRPCEdges(t *testing.T) {
	h := NewHost(&memStore{})
	tok := grantScope(h, "r")

	// Parse error -> 400.
	if status, _ := h.ServeRPC("r", tok, []byte(`{not json`)); status != 400 {
		t.Errorf("parse error status = %d, want 400", status)
	}
	// ping.
	if status, _ := h.ServeRPC("r", tok, []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); status != 200 {
		t.Error("ping should be 200")
	}
	// Unknown method with id -> JSON-RPC error.
	call := func(body string) map[string]any { return callRaw(t, h, "r", tok, body) }
	resp := call(`{"jsonrpc":"2.0","id":2,"method":"bogus"}`)
	if resp["error"] == nil {
		t.Error("unknown method should return a JSON-RPC error")
	}
	// Unknown notification (no id) -> 202.
	if status, body := h.ServeRPC("r", tok, []byte(`{"jsonrpc":"2.0","method":"bogus/notify"}`)); status != 202 || body != nil {
		t.Errorf("unknown notification = %d/%s", status, body)
	}
	// initialize echoes the client protocol version.
	init := call(`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-01-01"}}`)
	if init["result"].(map[string]any)["protocolVersion"] != "2025-01-01" {
		t.Error("initialize should echo the client protocolVersion")
	}
	// unknown tool name.
	if _, isErr := toolText(t, call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)); !isErr {
		t.Error("unknown tool should be an error result")
	}
	// write_artifact missing name.
	if _, isErr := toolText(t, call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"write_artifact","arguments":{"content":"x"}}}`)); !isErr {
		t.Error("write_artifact without name should error")
	}
}

// TestApplyPlanStatusParentGoal covers updating a big goal that has subgoals by
// its own id (g1) — the case that previously returned "未找到计划项" and left the
// leaf items pending, wrongly failing implement nodes. done on the parent must
// cascade to its subgoals (satisfying the leaf-only completion contract) while
// in_progress on the parent must not regress already-done subgoals.
func TestApplyPlanStatusParentGoal(t *testing.T) {
	newDoc := func() planDoc {
		return planDoc{Goals: []planGoal{{
			ID: "g1", Title: "目标一", Status: planStatusPending,
			Subgoals: []planSub{
				{ID: "g1.1", Title: "安装依赖", Status: planStatusPending},
				{ID: "g1.2", Title: "写代码", Status: planStatusPending},
			},
		}}}
	}

	// done on the parent id cascades to every subgoal and completes the plan.
	doc := newDoc()
	if !applyPlanStatus(&doc, "g1", planStatusDone) {
		t.Fatal("update_plan_status(g1, done) should match the parent goal")
	}
	for _, s := range doc.Goals[0].Subgoals {
		if s.Status != planStatusDone {
			t.Fatalf("subgoal %s not cascaded to done: %s", s.ID, s.Status)
		}
	}
	if doc.Goals[0].Status != planStatusDone {
		t.Fatalf("parent goal should roll up to done, got %s", doc.Goals[0].Status)
	}
	if inc := planIncomplete(doc); len(inc) != 0 {
		t.Fatalf("plan should be complete, still incomplete: %v", inc)
	}

	// in_progress on the parent shows progress without regressing a done subgoal.
	doc = newDoc()
	applyPlanStatus(&doc, "g1.1", planStatusDone)
	if !applyPlanStatus(&doc, "g1", planStatusInProgress) {
		t.Fatal("update_plan_status(g1, in_progress) should match the parent goal")
	}
	if doc.Goals[0].Status != planStatusInProgress {
		t.Fatalf("parent goal status = %s, want in_progress", doc.Goals[0].Status)
	}
	if doc.Goals[0].Subgoals[0].Status != planStatusDone {
		t.Fatal("already-done subgoal must not be regressed by a parent in_progress update")
	}

	// A truly unknown id still reports no match.
	doc = newDoc()
	if applyPlanStatus(&doc, "nope", planStatusDone) {
		t.Fatal("update_plan_status(nope, done) should not match anything")
	}
}

// callRaw is like the existing call helper but does not fail on a JSON-RPC
// error response (so error branches can be asserted).
func callRaw(t *testing.T, h *Host, runID, token, body string) map[string]any {
	t.Helper()
	_, resp := h.ServeRPC(runID, token, []byte(body))
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatalf("bad json: %v (%s)", err, resp)
	}
	return out
}
