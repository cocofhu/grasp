package app

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/runtime"
)

const (
	// DefaultAgentName is the role-free Agent created for new chats.
	DefaultAgentName = profile.DefaultAgentName
)

// OnboardingRequiredTemplateIDs must all be part of the onboarding team.
var OnboardingRequiredTemplateIDs = []string{"clarify", "implement", "test_review", "deliver"}

// Service configures the built-in team and the default Agent.
type Service struct {
	Skills      agentapi.Provisioning
	SharedAgent agentapi.SharedSettings
	models      *ModelSelection
}

// NewService wires dependencies. Model configurations and credentials are resolved by reference.
func NewService(skills agentapi.Provisioning, shared agentapi.SharedSettings, models *ModelSelection) *Service {
	return &Service{Skills: skills, SharedAgent: shared, models: models}
}

func (s *Service) Bootstrap(req api.OnboardingBootstrapRequest) (api.OnboardingBootstrapResult, error) {
	configuration, err := s.models.requireModelConfigurationSet(req.ModelConfigurationID, req.ModelConfigurationIDs)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	loc := onboardingLocaleFor(req.Language)
	region := strings.TrimSpace(req.Region)
	team, err := s.resolveOnboardingTeam(req.Language, req.Agents)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	templates := make([]agentapi.Agent, 0, len(team))
	for _, m := range team {
		tmpl, err := s.onboardingTemplateAgent(m.Role, loc.Language)
		if err != nil {
			return api.OnboardingBootstrapResult{}, err
		}
		tmpl.Name = m.Name
		selected := configuration
		configurationIDs := req.ModelConfigurationIDs
		if m.ModelConfigurationID != "" {
			configurationIDs = m.ModelConfigurationIDs
			selected, err = s.models.requireModelConfigurationSet(m.ModelConfigurationID, configurationIDs)
			if err != nil {
				return api.OnboardingBootstrapResult{}, err
			}
		}
		tmpl.AcpBackend = selected.Backend
		tmpl.InheritModel = false
		tmpl.ModelBinding = &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: selected.ID, ConfigurationIDs: append([]string(nil), configurationIDs...)}
		tmpl.Layout.ConfigRoot = profile.DefaultConfigRootForBackend(tmpl.AcpBackend)
		if strings.TrimSpace(tmpl.Layout.WorkspaceDir) == "" {
			tmpl.Layout.WorkspaceDir = profile.DefaultWorkspaceDir
		}
		if tmpl.Env == nil {
			tmpl.Env = map[string]string{}
		}
		tmpl.Env = envauth.StripTemplateSecrets(tmpl.Env)
		delete(tmpl.Env, runtime.EnvCodeBuddyRegion)
		delete(tmpl.Env, runtime.EnvTraeRegion)
		applyOnboardingAgentRegion(tmpl.Env, string(selected.Backend), region)
		templates = append(templates, tmpl)
	}

	if err := s.seedSharedMCP(); err != nil {
		return api.OnboardingBootstrapResult{}, err
	}

	agentIDs := make([]string, 0, len(templates))
	for _, tmpl := range templates {
		if _, ok := s.Skills.Get(tmpl.Name); ok {
			// Re-entry keeps the saved Agent. Only missing canonical names are created.
			agentIDs = append(agentIDs, tmpl.Name)
			continue
		}
		if err := s.Skills.Save(tmpl); err != nil {
			return api.OnboardingBootstrapResult{}, fmt.Errorf("save agent %s: %w", tmpl.Name, err)
		}
		agentIDs = append(agentIDs, tmpl.Name)
	}

	defaultAgentLanguageKept, err := ensureDefaultAgent(s.Skills, loc, configuration, req.ModelConfigurationIDs, region)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("configure default Agent: %w", err)
	}

	return api.OnboardingBootstrapResult{
		AgentIDs:                 agentIDs,
		DefaultAgentID:           DefaultAgentName,
		DefaultAgentLanguageKept: defaultAgentLanguageKept,
	}, nil
}

type onboardingTeamMember struct {
	Role                  agentapi.TeamRoleTemplate
	Name                  string
	ModelConfigurationID  string
	ModelConfigurationIDs []string
}

// resolveOnboardingTeam turns the wizard's choices into the Agents to save, in
// template order. Empty choices keep every template under the language's
// canonical names. A submitted team must include all four, and each name must
// match that canonical name.
func (s *Service) resolveOnboardingTeam(lang string, choices []api.OnboardingAgentChoice) ([]onboardingTeamMember, error) {
	canonical := s.canonicalOnboardingNames(lang)
	builtins := s.Skills.Builtins()
	roles := builtins.TeamTemplates()
	if len(choices) == 0 {
		out := make([]onboardingTeamMember, 0, len(roles))
		for i, role := range roles {
			out = append(out, onboardingTeamMember{Role: role, Name: canonical[i]})
		}
		return out, nil
	}
	picked := map[string]api.OnboardingAgentChoice{}
	for _, c := range choices {
		id := strings.TrimSpace(c.TemplateID)
		if _, ok := builtins.TeamRoleByID(id); !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateUnknown, fmt.Sprintf("unknown template %q", id), map[string]any{"template": id})
		}
		if _, dup := picked[id]; dup {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateDuplicate, fmt.Sprintf("duplicate template %q", id), map[string]any{"template": id})
		}
		picked[id] = c
	}
	for _, id := range OnboardingRequiredTemplateIDs {
		if _, ok := picked[id]; !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateRequired, fmt.Sprintf("template %q is required", id), map[string]any{"template": id})
		}
	}
	out := make([]onboardingTeamMember, 0, len(roles))
	seen := map[string]bool{}
	for i, role := range roles {
		c := picked[role.ID]
		name := canonical[i]
		if custom := strings.TrimSpace(c.Name); custom != "" {
			normalized, err := profile.NormalizeAndValidateAgentName(custom)
			if err != nil {
				return nil, err
			}
			if normalized != name {
				return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameFixed, fmt.Sprintf("agent name %q must be %q", normalized, name), map[string]any{"agent": normalized, "expected": name})
			}
			name = normalized
		}
		if seen[name] {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameDuplicate, fmt.Sprintf("duplicate agent name %q", name), map[string]any{"agent": name})
		}
		seen[name] = true
		out = append(out, onboardingTeamMember{Role: role, Name: name, ModelConfigurationID: strings.TrimSpace(c.ModelConfigurationID), ModelConfigurationIDs: append([]string(nil), c.ModelConfigurationIDs...)})
	}
	return out, nil
}

func defaultAgentMCP() []agentapi.MCPServer {
	out := make([]agentapi.MCPServer, 0, len(defaultAgentMCPPresetIDs))
	for _, id := range defaultAgentMCPPresetIDs {
		if m, ok := profile.MCPPresetServer(id); ok {
			out = append(out, m)
		}
	}
	return out
}

// seedSharedMCP gives a new installation's shared Agent the browser MCP, so
// every Agent inherits it. An entry with the same name is left as is.
func (s *Service) seedSharedMCP() error {
	if s.SharedAgent == nil {
		return errors.New("shared agent service unavailable")
	}
	cfg := s.SharedAgent.Get()
	browser, _ := profile.MCPPresetServer(profile.MCPPresetBrowser)
	for _, m := range cfg.MCP {
		if strings.TrimSpace(m.Name) == browser.Name {
			return nil
		}
	}
	cfg.MCP = append(cfg.MCP, browser)
	return s.SharedAgent.Save(cfg)
}

func applyOnboardingAgentRegion(env map[string]string, backend, region string) {
	if env == nil {
		return
	}
	switch profile.NormalizeAcpBackend(backend) {
	case clicatalog.BackendCodeBuddy:
		if region == "" {
			region = "public"
		}
		env[runtime.EnvCodeBuddyRegion] = region
	case clicatalog.BackendTrae:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvTraeRegion] = region
	case clicatalog.BackendKimiCode:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvKimiCodeRegion] = region
	case clicatalog.BackendUnset, clicatalog.BackendCursor, clicatalog.BackendClaudeCode,
		clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness:
		return
	}
}

var defaultAgentMCPPresetIDs = []string{profile.MCPPresetGraspTool, profile.MCPPresetBrowser, profile.MCPPresetDesktop}
