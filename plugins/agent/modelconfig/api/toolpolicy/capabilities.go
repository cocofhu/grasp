// Package toolpolicy validates coding tool bindings and reports the capabilities of a selected route.
package toolpolicy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

const deepSeekProviderID = "deepseek"

type Evidence struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type Capability struct {
	ToolID            clicatalog.Backend `json:"toolId"`
	Modes             []string           `json:"modes"`
	Protocols         []string           `json:"protocols"`
	Transport         string             `json:"transport"`
	VersionConstraint string             `json:"versionConstraint"`
	AdapterState      string             `json:"adapterState"`
	Verification      string             `json:"verification"`
	RouteProfiles     []string           `json:"routeProfiles,omitempty"`
	RoleNames         []string           `json:"roleNames,omitempty"`
	Evidence          []Evidence         `json:"evidence"`
}

// Capabilities is a conservative allowlist. Documentation, adapter support and
// verification remain separate facts; a catalog entry is not a live API test.
func Capabilities() []Capability {
	return codingToolCapabilities()
}

// PlatformSites lists the sites a platform credential may target, in the
// values the runtime site env keys accept. Nil means the tool has one site.
func PlatformSites(backend string) []string {
	return codingToolPlatformSites(clicatalog.Backend(strings.TrimSpace(backend)))
}

func CapabilityFor(backend string) (Capability, bool) {
	tool := clicatalog.Backend(strings.TrimSpace(backend))
	for _, capability := range Capabilities() {
		if capability.ToolID == tool {
			return capability, true
		}
	}
	return Capability{}, false
}

func ValidateBinding(backend string, binding modelrouting.Binding, connection *modelrouting.Connection) error {
	if err := modelrouting.NormalizeAuxiliaryModels(&binding); err != nil {
		return err
	}
	capability, ok := CapabilityFor(backend)
	if !ok {
		return fmt.Errorf("unknown coding tool %q", backend)
	}
	if !slices.Contains(capability.Modes, string(binding.Kind)) {
		return fmt.Errorf("%s does not support %s model bindings", backend, binding.Kind)
	}
	tool := clicatalog.Backend(backend)
	if binding.Kind == modelrouting.BindingPlatform {
		return validatePlatformBinding(tool, binding)
	}
	return validateConnectionBinding(tool, capability, binding, connection)
}

func validatePlatformBinding(tool clicatalog.Backend, binding modelrouting.Binding) error {
	if binding.CredentialID == "" || binding.ConnectionID != "" {
		return fmt.Errorf("platform binding requires only a credential reference")
	}
	if binding.ToolSettings.RouteProfile != "" {
		return fmt.Errorf("platform binding cannot specify a route profile")
	}
	if len(binding.ToolSettings.ModelRoles) != 0 {
		return fmt.Errorf("platform role mappings are not supported")
	}
	if site := binding.ToolSettings.Site; site != "" && !slices.Contains(PlatformSites(string(tool)), site) {
		return fmt.Errorf("unsupported %s site %q", tool, site)
	}
	if err := validateBindingEfforts(tool, binding); err != nil {
		return err
	}
	if tool == clicatalog.BackendOpenCode {
		return validateOpenCodePlatformModels(binding)
	}
	return nil
}

func validateConnectionBinding(tool clicatalog.Backend, capability Capability, binding modelrouting.Binding, connection *modelrouting.Connection) error {
	if binding.ConnectionID == "" || binding.CredentialID != "" || binding.ModelID == "" || connection == nil {
		return fmt.Errorf("connection binding requires connectionId and modelId")
	}
	if binding.ToolSettings.Site != "" {
		return fmt.Errorf("a site applies only to platform credentials")
	}
	if !slices.Contains(capability.Protocols, connection.Protocol) {
		return fmt.Errorf("%s does not support protocol %s", tool, connection.Protocol)
	}
	scheme := connection.Auth.Scheme
	if connection.Protocol == modelrouting.ProtocolAnthropic {
		if scheme != modelrouting.AuthAPIKey && !(tool == clicatalog.BackendClaudeCode && scheme == modelrouting.AuthBearer) {
			return fmt.Errorf("unsupported authentication for Anthropic Messages")
		}
	} else if scheme != modelrouting.AuthBearer {
		return fmt.Errorf("unsupported authentication for OpenAI protocol")
	}
	if connection.Auth.HeaderName != "" {
		return fmt.Errorf("custom authentication headers are not supported")
	}
	profile := binding.ToolSettings.RouteProfile
	if profile != "" {
		if tool != clicatalog.BackendDeepSeekHarness || profile != "deepseek-native" || connection.ProviderID != deepSeekProviderID || connection.Protocol != modelrouting.ProtocolAnthropic || strings.TrimRight(connection.BaseURL, "/") != "https://api.deepseek.com/anthropic" || scheme != modelrouting.AuthAPIKey {
			return fmt.Errorf("unsupported native model route")
		}
	}
	for role := range binding.ToolSettings.ModelRoles {
		if !slices.Contains(capability.RoleNames, role) {
			return fmt.Errorf("unsupported model role for %s", tool)
		}
	}
	if main := binding.ToolSettings.ModelRoles["main"]; main != "" && main != binding.ModelID {
		return fmt.Errorf("main role must match modelId")
	}
	return validateBindingEfforts(tool, binding)
}

func validateBindingEfforts(tool clicatalog.Backend, binding modelrouting.Binding) error {
	if len(binding.ToolSettings.ModelEfforts) == 0 {
		return nil
	}
	if tool != clicatalog.BackendOpenCode {
		return fmt.Errorf("reasoning effort is only available for OpenCode")
	}
	return validateOpenCodeEfforts(binding)
}

// validateOpenCodePlatformModels accepts an empty selection, or one official
// family. opencode-go/ is recognized before opencode/ so the longer prefix wins.
func validateOpenCodePlatformModels(binding modelrouting.Binding) error {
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
func validateOpenCodeEfforts(binding modelrouting.Binding) error {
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
