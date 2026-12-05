package models

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSchemaContracts(t *testing.T) {
	for _, l := range lang.Supported {
		for _, s := range []string{SchemaClarifiedRequirement, SchemaPlan, SchemaResearch, SchemaRootCause,
			SchemaImplementationResult, SchemaTestResult, SchemaReview, SchemaMergeRequest, SchemaPreflight, SchemaPage} {
			if strings.TrimSpace(SchemaContract(l, s)) == "" {
				t.Errorf("%s: schema %s has no contract", l, s)
			}
		}
		if SchemaContract(l, "nope") != "" {
			t.Errorf("%s: unknown schema must have no contract", l)
		}
	}
}

// A failing verdict marked failed fails the run instead of taking the fail outlet.
func TestOutcomeContractSeparatesVerdictFromFailure(t *testing.T) {
	wants := map[lang.Tag][]string{
		lang.ZH: {"判定结论", "仍以 `success` 标记", "fail 出口"},
		lang.EN: {"are verdicts", "still mark `success`", "fail outlet"},
	}
	for l, ws := range wants {
		got := prompts.Text(l, prompts.ContractOutcome, nil)
		for _, want := range ws {
			if !strings.Contains(got, want) {
				t.Errorf("%s outcome contract missing %q", l, want)
			}
		}
	}
}

// The injector serves one app at a time and only HTML gets the pick script;
// PREVIEW_PORT from inside the sandbox bypasses the injector.
func TestPreviewContractSteersPortUse(t *testing.T) {
	wants := map[lang.Tag][]string{
		lang.ZH: {
			"set_preview(port=实际端口)",
			"每个沙箱只保留一个活动预览",
			"只登记用户当前要看的前端页面",
			"非页面服务不要登记",
			"会被拒绝",
			"http://127.0.0.1:<应用实际端口>/",
			"不要访问 `$PREVIEW_PORT`",
			"(setsid nohup <命令>",
			"平台不会替你重启服务",
		},
		lang.EN: {
			"set_preview(port=<actual port>)",
			"Each sandbox keeps one active preview",
			"Register only the front-end page the user wants to see now",
			"Do not register back-end APIs",
			"are rejected",
			"http://127.0.0.1:<actual app port>/",
			"not `$PREVIEW_PORT`",
			"(setsid nohup <command>",
			"it does not restart services for you",
		},
	}
	for l, ws := range wants {
		got := prompts.Text(l, prompts.ContractPreview, nil)
		for _, want := range ws {
			if !strings.Contains(got, want) {
				t.Errorf("%s preview contract missing %q", l, want)
			}
		}
	}
}

func TestPromptTemplates(t *testing.T) {
	for _, l := range lang.Supported {
		if got := PlanIncompleteRetryFor(l, []string{"a", "b"}); !strings.Contains(got, "- a\n- b") {
			t.Errorf("%s PlanIncompleteRetryFor=%q", l, got)
		}
		if got := ClarifiedOpenQuestionsRetryFor(l, []string{"q"}); !strings.Contains(got, "- q") {
			t.Errorf("%s ClarifiedOpenQuestionsRetryFor=%q", l, got)
		}
		if got := PreflightRetryFor(l, ""); !strings.Contains(got, "preflight.json") {
			t.Errorf("%s PreflightRetryFor default=%q", l, got)
		}
		if got := PreflightRetryFor(l, "no token"); !strings.Contains(got, "no token") {
			t.Errorf("%s PreflightRetryFor=%q", l, got)
		}
		if got := StructuredRetryFor(l, "r.json", "set_research"); !strings.Contains(got, "r.json") || !strings.Contains(got, "set_research") {
			t.Errorf("%s StructuredRetryFor=%q", l, got)
		}
		if got := ReviewCommitWrapUpFor(l, "a.go"); !strings.Contains(got, "a.go") {
			t.Errorf("%s ReviewCommitWrapUpFor=%q", l, got)
		}
		if got := StuckRetryNoteFor(l, "idle 15m"); !strings.Contains(got, "idle 15m") {
			t.Errorf("%s StuckRetryNoteFor=%q", l, got)
		}
	}
	if got := PreflightRetryFor(lang.ZH, ""); !strings.Contains(got, "preflight.json 未就绪") {
		t.Errorf("PreflightRetryFor default=%q", got)
	}
	if got := ReviewCommitWrapUpFor(lang.ZH, ""); !strings.Contains(got, "未能列出文件") {
		t.Errorf("ReviewCommitWrapUpFor default=%q", got)
	}
	if got := ReviewCommitWrapUpFor(lang.EN, ""); !strings.Contains(got, "could not be listed") {
		t.Errorf("ReviewCommitWrapUpFor en default=%q", got)
	}
}

func TestHandoffTargetsText(t *testing.T) {
	targets := []HandoffTarget{{NodeID: "n2", Label: "Review"}, {NodeID: "n3", Outlet: "fail"}}
	if got, want := HandoffTargetsText(lang.ZH, targets), "「Review」(n2)、「n3」(n3) 经 fail 出口"; got != want {
		t.Errorf("zh = %q, want %q", got, want)
	}
	if got, want := HandoffTargetsText(lang.EN, targets), `"Review" (n2), "n3" (n3) via the fail outlet`; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}
