package modelrouting

import (
	"fmt"
	"slices"
	"strings"
)

const deepSeekProviderID = "deepseek"

type Evidence struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type Capability struct {
	ToolID            Backend    `json:"toolId"`
	Modes             []string   `json:"modes"`
	Protocols         []string   `json:"protocols"`
	Transport         string     `json:"transport"`
	VersionConstraint string     `json:"versionConstraint"`
	AdapterState      string     `json:"adapterState"`
	Verification      string     `json:"verification"`
	RouteProfiles     []string   `json:"routeProfiles,omitempty"`
	RoleNames         []string   `json:"roleNames,omitempty"`
	Evidence          []Evidence `json:"evidence"`
}

// Capabilities is a conservative allowlist. Documentation, adapter support and
// verification remain separate facts; a catalog entry is not a live API test.
func Capabilities() []Capability {
	return codingToolCapabilities()
}

// PlatformSites lists the sites a platform credential may target, in the
// values the runtime site env keys accept. Nil means the tool has one site.
func PlatformSites(backend string) []string {
	return codingToolPlatformSites(Backend(strings.TrimSpace(backend)))
}

func CapabilityFor(backend string) (Capability, bool) {
	tool := Backend(strings.TrimSpace(backend))
	for _, capability := range Capabilities() {
		if capability.ToolID == tool {
			return capability, true
		}
	}
	return Capability{}, false
}

func ValidateBinding(backend string, binding Binding, connection *Connection) error {
	if err := NormalizeAuxiliaryModels(&binding); err != nil {
		return err
	}
	if binding.ConfigurationID != "" || len(binding.ConfigurationIDs) != 0 || binding.AllConfigurations {
		return fmt.Errorf("concrete bindings cannot reference a model configuration")
	}
	capability, ok := CapabilityFor(backend)
	if !ok {
		return fmt.Errorf("unknown coding tool %q", backend)
	}
	tool := Backend(backend)
	allowed := false
	for _, mode := range capability.Modes {
		if mode == string(binding.Kind) {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("%s does not support %s model bindings", backend, binding.Kind)
	}
	if binding.Kind == BindingPlatform {
		if binding.CredentialID == "" || binding.ConnectionID != "" {
			return fmt.Errorf("platform binding requires only a credential reference")
		}
		if binding.ToolSettings.RouteProfile != "" {
			return fmt.Errorf("platform binding cannot specify a route profile")
		}
		if len(binding.ToolSettings.ModelRoles) != 0 {
			return fmt.Errorf("platform role mappings are not supported")
		}
		if site := binding.ToolSettings.Site; site != "" && !slices.Contains(PlatformSites(backend), site) {
			return fmt.Errorf("unsupported %s site %q", backend, site)
		}
		if len(binding.ToolSettings.ModelEfforts) != 0 {
			if tool != BackendOpenCode {
				return fmt.Errorf("reasoning effort is only available for OpenCode")
			}
			if err := validateOpenCodeEfforts(binding); err != nil {
				return err
			}
		}
		if tool == BackendOpenCode {
			if err := validateOpenCodePlatformModels(binding); err != nil {
				return err
			}
		}
		return nil
	}
	if binding.ConnectionID == "" || binding.CredentialID != "" || binding.ModelID == "" || connection == nil {
		return fmt.Errorf("connection binding requires connectionId and modelId")
	}
	if binding.ToolSettings.Site != "" {
		return fmt.Errorf("a site applies only to platform credentials")
	}
	allowed = false
	for _, protocol := range capability.Protocols {
		if protocol == connection.Protocol {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("%s does not support protocol %s", backend, connection.Protocol)
	}
	scheme := connection.Auth.Scheme
	if connection.Protocol == ProtocolAnthropic {
		if scheme != AuthAPIKey && !(tool == BackendClaudeCode && scheme == AuthBearer) {
			return fmt.Errorf("unsupported authentication for Anthropic Messages")
		}
	} else if scheme != AuthBearer {
		return fmt.Errorf("unsupported authentication for OpenAI protocol")
	}
	if connection.Auth.HeaderName != "" {
		return fmt.Errorf("custom authentication headers are not supported")
	}
	profile := binding.ToolSettings.RouteProfile
	if profile != "" {
		if tool != BackendDeepSeekHarness || profile != "deepseek-native" || connection.ProviderID != deepSeekProviderID || connection.Protocol != ProtocolAnthropic || strings.TrimRight(connection.BaseURL, "/") != "https://api.deepseek.com/anthropic" || scheme != AuthAPIKey {
			return fmt.Errorf("unsupported native model route")
		}
	}
	for role := range binding.ToolSettings.ModelRoles {
		roleAllowed := false
		for _, allowedRole := range capability.RoleNames {
			if role == allowedRole {
				roleAllowed = true
			}
		}
		if !roleAllowed {
			return fmt.Errorf("unsupported model role for %s", backend)
		}
	}
	if main := binding.ToolSettings.ModelRoles["main"]; main != "" && main != binding.ModelID {
		return fmt.Errorf("main role must match modelId")
	}
	if len(binding.ToolSettings.ModelEfforts) != 0 {
		if tool != BackendOpenCode {
			return fmt.Errorf("reasoning effort is only available for OpenCode")
		}
		if err := validateOpenCodeEfforts(binding); err != nil {
			return err
		}
	}
	return nil
}

// validateOpenCodePlatformModels accepts an empty selection, or one official
// family. opencode-go/ is recognized before opencode/ so the longer prefix wins.
func validateOpenCodePlatformModels(binding Binding) error {
	ids := make([]string, 0, 1+len(binding.AuxiliaryModelIDs))
	if id := strings.TrimSpace(binding.ModelID); id != "" {
		ids = append(ids, id)
	}
	for _, id := range binding.AuxiliaryModelIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	family := ""
	for _, id := range ids {
		got, ok := openCodePlatformFamily(id)
		if !ok {
			return fmt.Errorf("OpenCode platform model ID must be opencode/<model> or opencode-go/<model>")
		}
		if family == "" {
			family = got
			continue
		}
		if family != got {
			return fmt.Errorf("OpenCode platform models must belong to one family: all opencode/<model> or all opencode-go/<model>")
		}
	}
	return nil
}

func openCodePlatformFamily(id string) (string, bool) {
	id = strings.TrimSpace(id)
	prefix := ""
	switch {
	case strings.HasPrefix(id, "opencode-go/"):
		prefix = "opencode-go/"
	case strings.HasPrefix(id, "opencode/"):
		prefix = "opencode/"
	default:
		return "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(id, prefix))
	if rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return strings.TrimSuffix(prefix, "/"), true
}

// validateOpenCodeEfforts allows an empty map, a catalog variant, or one custom
// token on a model that this configuration actually selected.
func validateOpenCodeEfforts(binding Binding) error {
	selected := map[string]bool{}
	if id := strings.TrimSpace(binding.ModelID); id != "" {
		selected[id] = true
	}
	for _, id := range binding.AuxiliaryModelIDs {
		if id = strings.TrimSpace(id); id != "" {
			selected[id] = true
		}
	}
	for id, effort := range binding.ToolSettings.ModelEfforts {
		id = strings.TrimSpace(id)
		effort = strings.TrimSpace(effort)
		if !selected[id] || !ValidEffortToken(effort) {
			return fmt.Errorf("reasoning effort must be a catalog variant or one custom variant of a selected OpenCode model")
		}
	}
	return nil
}
