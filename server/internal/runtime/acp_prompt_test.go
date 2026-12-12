package runtime

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime/api"
)

// zhText is the default-language entry a request without a language gets.
func zhText(key prompts.Key) string { return prompts.Text(lang.ZH, key, nil) }

func TestBuildAgentPromptAuto(t *testing.T) {
	got := (api.Prompt{
		Language: lang.ZH, Caps: testImplementCaps,
		Targets: []models.HandoffTarget{{NodeID: "test_review", Label: "Next reviewer"}},
		Repos:   []models.SessionRepo{{RepoDirName: "web", RepoURL: "https://h/web.git"}, {RepoDirName: "api", RepoURL: "https://h/api.git"}},
	}).Instructions()
	for _, want := range []string{
		"Next reviewer",
		agentcapabilities.SchemaContract(lang.ZH, models.SchemaImplementationResult),
		zhText(prompts.ContractPlanProgress),
		zhText(prompts.ContractPreview),
		zhText(prompts.ContractOutcome),
		"/root/workspace/web/",
		"/root/workspace/api/",
	} {
		if !strings.Contains(got, strings.TrimSpace(want)) {
			t.Errorf("auto prompt missing %q", want)
		}
	}
	for _, unwanted := range []string{zhText(prompts.ContractClarify), "以下是本次运行输入"} {
		if strings.Contains(got, strings.TrimSpace(unwanted)) {
			t.Errorf("auto prompt must not carry %q", unwanted)
		}
	}
}

func TestBuildAgentPromptClarify(t *testing.T) {
	got := (api.Prompt{
		Language: lang.ZH, Caps: testClarifyCaps,

		Vars: map[string]string{"feature": "邮箱验证码登录", "empty": ""},
	}).Instructions()
	for _, want := range []string{
		"以下是本次运行输入",
		"邮箱验证码登录",
		agentcapabilities.SchemaContract(lang.ZH, models.SchemaClarifiedRequirement),
		agentcapabilities.SchemaContract(lang.ZH, models.SchemaPlan),
		zhText(prompts.ContractClarify),
		zhText(prompts.ContractPreview),
	} {
		if !strings.Contains(got, strings.TrimSpace(want)) {
			t.Errorf("clarify prompt missing %q", want)
		}
	}
	if strings.Contains(got, strings.TrimSpace(zhText(prompts.ContractOutcome))) {
		t.Error("clarify opening prompt must not carry the outcome contract")
	}
}
