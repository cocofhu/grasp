package app

import (
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"

	"github.com/cocofhu/grasp/internal/lang"
)

// canonicalOnboardingNames returns the four names for a wizard language.
// Anything but English is Chinese.
func canonicalOnboardingNames(language string) []string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "en") {
		return agentcatalog.CanonicalOnboardingNames(lang.EN)
	}
	return agentcatalog.CanonicalOnboardingNames(lang.ZH)
}

// onboardingLocale is the wizard-language copy of what onboarding names.
type onboardingLocale struct {
	// Language is the Agent language the wizard's Agents start with.
	Language lang.Tag
	// SoloAgentsMD is the Solo Agent's AGENTS.md. The CLI's own AskQuestion
	// cannot be answered mid-turn; grasp-tool ask_question can.
	SoloAgentsMD string
}

var (
	onboardingLocaleZH = onboardingLocale{
		Language:     lang.ZH,
		SoloAgentsMD: "# Solo\n\n需要用户做选择或确认时，调用 grasp-tool 的 `ask_question` 工具列出选项并标出推荐项，需要用户填写信息时调用 `ask_form`，调用后结束本轮，等用户在界面回答。不要调用编码工具自带的 AskQuestion：Solo 无法在回合中途回答它，调用会直接失败。\n",
	}
	onboardingLocaleEN = onboardingLocale{
		Language:     lang.EN,
		SoloAgentsMD: "# Solo\n\nWhen you need the user to choose or confirm something, call the grasp-tool `ask_question` tool with the options and mark the one you recommend; call `ask_form` when you need the user to fill in values. Then end the turn and wait for the user's answer in the UI. Do not call the coding tool's own AskQuestion: Solo cannot answer it mid-turn, so the call fails.\n",
	}
	// Recognize unchanged Solo instructions when switching languages.
	onboardingLocales = []onboardingLocale{onboardingLocaleZH, onboardingLocaleEN}
)

// onboardingLocaleFor picks the copy for a UI language; anything but English is Chinese.
func onboardingLocaleFor(lang string) onboardingLocale {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return onboardingLocaleEN
	}
	return onboardingLocaleZH
}
