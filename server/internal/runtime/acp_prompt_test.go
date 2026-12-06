package runtime

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// zhText is the default-language entry a request without a language gets.
func zhText(key prompts.Key) string { return prompts.Text(lang.ZH, key, nil) }

func TestBuildAgentPromptAuto(t *testing.T) {
	p := newACPProvider(mcp.NewHost(newMemStore()), Options{}).(*acpProvider)
	got := p.buildAgentPrompt(NodeReq{
		NodeType: "agent", Caps: testImplementCaps,
		Config: map[string]any{"prompt": "USER_GOAL"},
		Repos:  []models.SessionRepo{{RepoDirName: "web", RepoURL: "https://h/web.git"}, {RepoDirName: "api", RepoURL: "https://h/api.git"}},
	}, []string{"plan.json"}, nil)
	for _, want := range []string{
		"USER_GOAL",
		"`plan.json`",
		models.SchemaContract(lang.ZH, models.SchemaImplementationResult),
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
	for _, unwanted := range []string{zhText(prompts.ContractClarify), "以下是本次运行输入", zhText(prompts.ContractPreviewPageControl)} {
		if strings.Contains(got, strings.TrimSpace(unwanted)) {
			t.Errorf("auto prompt must not carry %q", unwanted)
		}
	}
}

func TestBuildAgentPromptClarify(t *testing.T) {
	p := newACPProvider(mcp.NewHost(newMemStore()), Options{}).(*acpProvider)
	got := p.buildAgentPrompt(NodeReq{
		NodeType: "agent", Caps: testClarifyCaps,
		Config: map[string]any{"prompt": "CLARIFY_GOAL"},
		Vars:   map[string]any{"feature": "邮箱验证码登录", "empty": ""},
	}, nil, nil)
	for _, want := range []string{
		"CLARIFY_GOAL",
		"以下是本次运行输入",
		"邮箱验证码登录",
		models.SchemaContract(lang.ZH, models.SchemaClarifiedRequirement),
		models.SchemaContract(lang.ZH, models.SchemaPlan),
		zhText(prompts.ContractClarify),
		zhText(prompts.ContractPreview),
		zhText(prompts.ContractPreviewPageControl),
		zhText(prompts.ContractPreviewLiveIndex),
	} {
		if !strings.Contains(got, strings.TrimSpace(want)) {
			t.Errorf("clarify prompt missing %q", want)
		}
	}
	if strings.Contains(got, strings.TrimSpace(zhText(prompts.ContractOutcome))) {
		t.Error("clarify opening prompt must not carry the outcome contract")
	}
}

func TestBuildAgentPromptBrowserUploadRequiresPreviewAndBrowserMCP(t *testing.T) {
	root := writeAgent(t, "browser", `{"mcp":[{"name":"chrome-devtools","command":"chrome-devtools-mcp"}]}`)
	p := newACPProvider(mcp.NewHost(newMemStore()), Options{ProfilesRoot: root}).(*acpProvider)
	for _, tc := range []struct {
		name, profile string
		caps          *models.AgentCapabilities
		want          bool
	}{
		{"preview with browser", "browser", testImplementCaps, true},
		{"preview without browser", "missing", testImplementCaps, false},
		{"browser without preview", "browser", testPlainCaps, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := NodeReq{Caps: tc.caps, Config: map[string]any{"agent_profile": tc.profile}}
			prompt := p.buildAgentPrompt(req, nil, nil)
			if got := strings.Contains(prompt, strings.TrimSpace(zhText(prompts.ContractBrowserUpload))); got != tc.want {
				t.Errorf("browser upload contract present = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCapabilityContractsEmpty(t *testing.T) {
	if got := capabilityContracts(lang.ZH, nil); got != "" {
		t.Errorf("nil caps contracts = %q", got)
	}
	if got := capabilityContracts(lang.ZH, testPlainCaps); got != "" {
		t.Errorf("plain caps contracts = %q", got)
	}
}

func TestClarifyPreviewExtras(t *testing.T) {
	if got := clarifyPreviewExtras(NodeReq{Caps: testImplementCaps}); got != "" {
		t.Errorf("auto Agent must not get clarify preview extras: %q", got)
	}
	noPreview := &models.AgentCapabilities{Interaction: models.InteractionClarify}
	if got := clarifyPreviewExtras(NodeReq{Caps: noPreview}); got != "" {
		t.Errorf("clarify without set_preview must not get extras: %q", got)
	}
	got := clarifyPreviewExtras(NodeReq{Caps: testClarifyCaps})
	if !strings.Contains(got, "page_state") || !strings.Contains(got, "set_preview") {
		t.Errorf("clarify preview extras incomplete: %q", got)
	}
}

func TestReviewCapabilityExtras(t *testing.T) {
	if got := reviewCapabilityExtras(NodeReq{Caps: testPlainCaps}); got != "" {
		t.Errorf("review off must yield no extras: %q", got)
	}
	design := reviewCapabilityExtras(NodeReq{Caps: testTestReviewCaps})
	if !strings.HasPrefix(design, zhText(prompts.ContractReviewCapabilityDesign)) {
		t.Errorf("non-committing Agent should get the design note: %q", design)
	}
	if !strings.Contains(design, "page_state") {
		t.Errorf("preview-capable Agent should get page control: %q", design)
	}
	commits := &models.AgentCapabilities{Interaction: models.InteractionAuto, Review: true,
		Writes: []models.ProductWrite{{Schema: models.SchemaImplementationResult, Required: true}}}
	dev := reviewCapabilityExtras(NodeReq{Caps: commits})
	if !strings.HasPrefix(dev, zhText(prompts.ContractReviewCapabilityDev)) || strings.Contains(dev, "page_state") {
		t.Errorf("committing Agent without preview: %q", dev)
	}
}
