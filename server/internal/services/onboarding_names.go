package services

import (
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// OnboardingAgentNames are the Chinese canonical onboarding Agent names: the
// built-in template labels, which the default workflow's agent_profile refs use.
var OnboardingAgentNames = func() []string {
	out := make([]string, 0, len(TeamEngineerTemplates))
	for _, r := range TeamEngineerTemplates {
		out = append(out, r.RoleLabelZH)
	}
	return out
}()

// OnboardingAgentNamesEN are the English canonical names, in the same role order.
var OnboardingAgentNamesEN = []string{"Clarify", "Implement", "TestReview", "Deliver"}

func init() {
	if len(OnboardingAgentNames) != len(TeamEngineerTemplates) || len(OnboardingAgentNamesEN) != len(TeamEngineerTemplates) {
		panic("onboarding canonical names drifted from TeamEngineerTemplates")
	}
}

// IsProtectedOnboardingAgentName reports whether name is a Chinese or English
// canonical onboarding Agent. Identity is the name; there is no lock field.
func IsProtectedOnboardingAgentName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, n := range OnboardingAgentNames {
		if n == name {
			return true
		}
	}
	for _, n := range OnboardingAgentNamesEN {
		if n == name {
			return true
		}
	}
	return false
}

// canonicalOnboardingNames returns the four names for a wizard language.
// Anything but English is Chinese.
func canonicalOnboardingNames(lang string) []string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return OnboardingAgentNamesEN
	}
	return OnboardingAgentNames
}

// BaselineOnboardingSet reports which canonical quartet can be bound.
// Chinese wins when both sets exist. Empty means neither set is complete.
func BaselineOnboardingSet(names []string) string {
	have := map[string]struct{}{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" {
			have[n] = struct{}{}
		}
	}
	if onboardingSetComplete(have, OnboardingAgentNames) {
		return "zh"
	}
	if onboardingSetComplete(have, OnboardingAgentNamesEN) {
		return "en"
	}
	return ""
}

func onboardingSetComplete(have map[string]struct{}, set []string) bool {
	if len(set) == 0 {
		return false
	}
	for _, n := range set {
		if _, ok := have[n]; !ok {
			return false
		}
	}
	return true
}

// onboardingLocale is the wizard-language copy of what onboarding names.
type onboardingLocale struct {
	// Language is the Agent language the wizard's Agents start with.
	Language     lang.Tag
	WorkflowName string
	WorkflowDesc string
	// BaselineDesc describes a workflow created from the default baseline.
	BaselineDesc string
	InputLabel   string
	OutputLabel  string
	// NodePrompts replace the default workflow's Agent node prompts by node
	// id; nil keeps the embedded Chinese prompts.
	NodePrompts map[string]string
	// SoloAgentsMD is the Solo Agent's AGENTS.md. The CLI's own AskQuestion
	// cannot be answered mid-turn; grasp-tool ask_question can.
	SoloAgentsMD string
}

var (
	onboardingLocaleZH = onboardingLocale{
		Language:     lang.ZH,
		WorkflowName: OnboardingWorkflowName,
		WorkflowDesc: "需求澄清 → 实现 → 测试评审 → 提交 MR/PR;测试评审未通过时回到实现。仓库在工作流设置里绑定，运行时可挑选。",
		BaselineDesc: "从默认基线创建。启动运行时可以挑选仓库和分支。",
		InputLabel:   "开始",
		OutputLabel:  "结束",
		SoloAgentsMD: "# Solo\n\n需要用户做选择或确认时，调用 grasp-tool 的 `ask_question` 工具列出选项并标出推荐项，需要用户填写信息时调用 `ask_form`，调用后结束本轮，等用户在界面回答。不要调用编码工具自带的 AskQuestion：Solo 无法在回合中途回答它，调用会直接失败。\n",
	}
	onboardingLocaleEN = onboardingLocale{
		Language:     lang.EN,
		WorkflowName: OnboardingWorkflowNameEN,
		WorkflowDesc: "Clarify → Implement → Test & review → Submit MR/PR; a failed review goes back to Implement. Bind repositories in the workflow settings; pick them when you start a run.",
		BaselineDesc: "Created from the default baseline. Pick repositories and branches when you start a run.",
		InputLabel:   "Start",
		OutputLabel:  "End",
		NodePrompts: map[string]string{
			"clarify":     "Align with me on what to do this time: clarify the requirement and write an implementation plan; for a defect, find its root cause.",
			"implement":   "Implement according to the requirement and plan; once local tests pass, commit and push the working branch. If test review failed, first read test_result and review and fix each finding, reusing the existing working branch.",
			"test_review": "Test the upstream implementation and review its code; record the test results and review conclusions truthfully.",
			"deliver":     "Testing and review have passed. In each changed repository, merge the target branch into the working branch and push the working branch. Create or reuse the MR/PR and record its actual status.",
		},
		SoloAgentsMD: "# Solo\n\nWhen you need the user to choose or confirm something, call the grasp-tool `ask_question` tool with the options and mark the one you recommend; call `ask_form` when you need the user to fill in values. Then end the turn and wait for the user's answer in the UI. Do not call the coding tool's own AskQuestion: Solo cannot answer it mid-turn, so the call fails.\n",
	}
	// onboardingLocales lists every language so re-running onboarding in another
	// language still finds the workflow it published before.
	onboardingLocales = []onboardingLocale{onboardingLocaleZH, onboardingLocaleEN}
)

// onboardingLocaleFor picks the copy for a UI language; anything but English is Chinese.
func onboardingLocaleFor(lang string) onboardingLocale {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return onboardingLocaleEN
	}
	return onboardingLocaleZH
}

// isOnboardingWorkflowName reports whether name is the default workflow in any language.
func isOnboardingWorkflowName(name string) bool {
	for _, l := range onboardingLocales {
		if name == l.WorkflowName {
			return true
		}
	}
	return false
}

// localizeOnboardingWorkflow names the embedded default workflow and its start/end nodes.
func localizeOnboardingWorkflow(env *models.ExportEnvelope, loc onboardingLocale) {
	env.Name = loc.WorkflowName
	env.Description = loc.WorkflowDesc
	localizeOnboardingGraph(&env.Graph, loc)
}

// localizeOnboardingGraph writes the default workflow's start and end labels
// and its Agent node prompts in the locale's language, so its Agents are not
// briefed in another one.
func localizeOnboardingGraph(g *models.Graph, loc onboardingLocale) {
	// A previously saved Agent can predate language settings. The English
	// workflow must still run with the language the wizard just selected.
	if loc.Language == lang.EN {
		g.Language = string(lang.EN)
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		switch n.Type {
		case models.NodeTypeInput:
			n.Label = loc.InputLabel
		case models.NodeTypeOutput:
			n.Label = loc.OutputLabel
		} //exhaustive:ignore This mapping supplies localized labels only for input and output nodes.
		if prompt, ok := loc.NodePrompts[n.ID]; ok && n.Config != nil {
			n.Config["prompt"] = prompt
		}
	}
}
