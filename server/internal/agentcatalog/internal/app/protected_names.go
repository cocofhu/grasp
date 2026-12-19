package app

import (
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
)

// onboardingAgentNames are the Chinese canonical onboarding Agent names: the
// same labels used by the team selector and Agent Studio.
var onboardingAgentNames = func() []string {
	out := make([]string, 0, len(TeamEngineerTemplates))
	for _, r := range TeamEngineerTemplates {
		out = append(out, r.RoleLabelZH)
	}
	return out
}()

// onboardingAgentNamesEN are the English canonical names, in the same role order.
var onboardingAgentNamesEN = []string{"Clarify", "Implement", "TestReview", "Deliver"}

func init() {
	if len(onboardingAgentNames) != len(TeamEngineerTemplates) || len(onboardingAgentNamesEN) != len(TeamEngineerTemplates) {
		panic("onboarding canonical names drifted from TeamEngineerTemplates")
	}
}

// IsProtectedOnboardingAgentName reports whether name is a Chinese or English
// canonical onboarding Agent. Identity is the name; there is no lock field.
func (builtins) IsProtectedOnboardingAgentName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for _, n := range onboardingAgentNames {
		if n == name {
			return true
		}
	}
	for _, n := range onboardingAgentNamesEN {
		if n == name {
			return true
		}
	}
	return false
}

// CanonicalOnboardingNames returns the built-in roles in onboarding order.
func (builtins) CanonicalOnboardingNames(language lang.Tag) []string {
	if language == lang.EN {
		return slices.Clone(onboardingAgentNamesEN)
	}
	return slices.Clone(onboardingAgentNames)
}
