package app

import (
	"errors"
	"fmt"
	"strings"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	"github.com/cocofhu/grasp/internal/envauth"
)

const (
	// DefaultAgentName is the role-free Agent created for new chats.
	DefaultAgentName = profile.DefaultAgentName
)

// Service configures the default Assistant.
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
	if err := s.seedSharedMCP(); err != nil {
		return api.OnboardingBootstrapResult{}, err
	}

	defaultAgentLanguageKept, err := ensureDefaultAgent(s.Skills, loc, configuration, req.ModelConfigurationIDs, region)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("configure default Agent: %w", err)
	}

	return api.OnboardingBootstrapResult{
		DefaultAgentID:           DefaultAgentName,
		DefaultAgentLanguageKept: defaultAgentLanguageKept,
	}, nil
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
		env[envauth.EnvCodeBuddyRegion] = region
	case clicatalog.BackendTrae:
		if region == "" {
			region = "intl"
		}
		env[envauth.EnvTraeRegion] = region
	case clicatalog.BackendKimiCode:
		if region == "" {
			region = "intl"
		}
		env[envauth.EnvKimiCodeRegion] = region
	case clicatalog.BackendUnset, clicatalog.BackendCursor, clicatalog.BackendClaudeCode,
		clicatalog.BackendOpenCode, clicatalog.BackendCodex, clicatalog.BackendDeepSeekHarness:
		return
	}
}

var defaultAgentMCPPresetIDs = []string{profile.MCPPresetGraspTool, profile.MCPPresetBrowser, profile.MCPPresetDesktop}
