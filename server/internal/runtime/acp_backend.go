package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
)

// Region / site env keys written by Agent Studio or set manually.
const (
	EnvCodeBuddyRegion = "GRASP_CODEBUDDY_REGION"
	EnvTraeRegion      = "GRASP_TRAE_REGION"
	EnvKimiCodeRegion  = "GRASP_KIMI_CODE_REGION"

	EnvCodeBuddyInternet = "CODEBUDDY_INTERNET_ENVIRONMENT"
	EnvCodeBuddyBaseURL  = "CODEBUDDY_BASE_URL"
	EnvTraeCLIHost       = "TRAECLI_HOST"
	EnvTraeCLIToken      = "TRAECLI_PERSONAL_ACCESS_TOKEN"

	CodeBuddyStagingEndpoint = "https://staging-codebuddy.tencent.com"
	TraeIntlHost             = "https://www.trae.ai"
)

// CodeBuddySettingsForEnv returns settings.json contents for CodeBuddy when the
// agent targets staging (envRouteMode+endpoint). Nil means no settings file.
// Non-CodeBuddy backends always return nil so stray REGION env cannot pollute
// cursor/claude/trae config homes.
func CodeBuddySettingsForEnv(backend models.AcpBackend, env map[string]string) map[string]any {
	if env[EnvModelConnection] != "" {
		return nil
	}
	if NormalizeBackend(string(backend)) != models.AcpBackendCodeBuddy {
		return nil
	}
	region := codeBuddyRegion(strings.ToLower(strings.TrimSpace(env[EnvCodeBuddyRegion])))
	if region != codeBuddyRegionStaging {
		return nil
	}
	endpoint := strings.TrimSpace(env[EnvCodeBuddyBaseURL])
	if endpoint == "" {
		endpoint = CodeBuddyStagingEndpoint
	}
	return map[string]any{
		"envRouteMode": string(codeBuddyRegionStaging),
		"endpoint":     endpoint,
		"env": map[string]string{
			EnvCodeBuddyInternet: string(codeBuddyRegionPublic),
		},
	}
}

// DefaultConfigRoot returns the protocol default config root for a backend.
func DefaultConfigRoot(b models.AcpBackend) string {
	switch NormalizeBackend(string(b)) {
	case models.AcpBackendClaudeCode:
		return "/root/.claude"
	case models.AcpBackendCodeBuddy:
		return "/root/.codebuddy"
	case models.AcpBackendTrae:
		return "/root/.trae"
	case models.AcpBackendOpenCode:
		return "/root/.config/opencode"
	case models.AcpBackendCodex:
		return "/root/.codex"
	case models.AcpBackendDeepSeekHarness:
		return "/root/.dsh"
	case models.AcpBackendKimiCode:
		return "/root/.kimi-code"
	default:
		return "/root/.cursor"
	}
}

// NormalizeBackend returns the trimmed backend when it is a known product
// backend, or "" when raw is empty or unknown. Use ParseBackend where a missing
// backend must be reported.
func NormalizeBackend(raw string) models.AcpBackend {
	switch b := models.AcpBackend(strings.TrimSpace(raw)); b {
	case models.AcpBackendCursor, models.AcpBackendClaudeCode, models.AcpBackendCodeBuddy, models.AcpBackendTrae, models.AcpBackendOpenCode, models.AcpBackendCodex, models.AcpBackendDeepSeekHarness, models.AcpBackendKimiCode:
		return b
	default:
		return models.AcpBackendUnset
	}
}

// ParseBackend is NormalizeBackend with an error for empty or unknown values;
// acpBackend is required on every Agent.
func ParseBackend(raw string) (models.AcpBackend, error) {
	if strings.TrimSpace(raw) == "" {
		return models.AcpBackendUnset, errors.New("acpBackend is required")
	}
	if b := NormalizeBackend(raw); b != models.AcpBackendUnset {
		return b, nil
	}
	return models.AcpBackendUnset, fmt.Errorf("unknown acpBackend %q", strings.TrimSpace(raw))
}

// ResolveConfigRoot applies backend default when layout configRoot is empty.
func ResolveConfigRoot(backend models.AcpBackend, layoutConfigRoot string) string {
	if r := strings.TrimSpace(layoutConfigRoot); r != "" {
		return r
	}
	return DefaultConfigRoot(backend)
}

// authSpec maps the workspace credential key of a backend onto the env var its
// in-container CLI reads.
type authSpec struct {
	credKey string // workspace credential env key (envauth preset)
	cliKey  string // env var the bridge CLI reads
}

func authSpecFor(b models.AcpBackend) authSpec {
	switch b {
	case models.AcpBackendClaudeCode:
		return authSpec{credKey: envauth.EnvClaudeAPIKey, cliKey: "ANTHROPIC_API_KEY"}
	case models.AcpBackendCodeBuddy:
		return authSpec{credKey: envauth.EnvCodeBuddyAPIKey, cliKey: "CODEBUDDY_API_KEY"}
	case models.AcpBackendTrae:
		return authSpec{credKey: envauth.EnvTraeAPIKey, cliKey: EnvTraeCLIToken}
	case models.AcpBackendOpenCode:
		return authSpec{credKey: envauth.EnvOpenCodeAPIKey, cliKey: "OPENCODE_API_KEY"}
	case models.AcpBackendDeepSeekHarness:
		return authSpec{credKey: envauth.EnvDeepSeekAPIKey, cliKey: "DEEPSEEK_API_KEY"}
	case models.AcpBackendKimiCode:
		return authSpec{credKey: envauth.EnvKimiCodeAPIKey, cliKey: "KIMI_CODE_API_KEY"}
	case models.AcpBackendCodex:
		// Slot identity only. The login file is not copied onto a CLI env var.
		return authSpec{credKey: envauth.EnvCodexAuthFile, cliKey: ""}
	default:
		return authSpec{credKey: envauth.EnvCursorAPIKey, cliKey: "CURSOR_API_KEY"}
	}
}

// SettingsFileExists reports whether settings.json is present at the root of the
// given workspace. Auth gate treats file presence as sufficient; content
// is not validated or rewritten by the gate.
func SettingsFileExists(workDirSrc string) bool {
	if workDirSrc == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(workDirSrc, "settings.json"))
	return err == nil
}

func OpenCodeConfigFileExists(workDirSrc string) bool {
	if workDirSrc == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(workDirSrc, "opencode.json"))
	return err == nil
}

// AuthConfigFileExists reports whether a backend-specific auth config file is
// present (settings.json for all backends, plus opencode.json for OpenCode).
func AuthConfigFileExists(workDirSrc string, backend models.AcpBackend) bool {
	// DeepSeek Harness authenticates with the selected API key. It does not
	// consume settings.json, so that unrelated file cannot satisfy its gate.
	if NormalizeBackend(string(backend)) == models.AcpBackendDeepSeekHarness || NormalizeBackend(string(backend)) == models.AcpBackendKimiCode {
		return false
	}
	if SettingsFileExists(workDirSrc) {
		return true
	}
	if NormalizeBackend(string(backend)) == models.AcpBackendOpenCode {
		return OpenCodeConfigFileExists(workDirSrc)
	}
	return false
}

// ResolveAuthWorkDir is ResolveSettingsWorkDir with backend-aware config files.
func ResolveAuthWorkDir(agentWorkDir, sharedWorkDir string, backend models.AcpBackend) string {
	if AuthConfigFileExists(agentWorkDir, backend) {
		return agentWorkDir
	}
	if sharedWorkDir != "" && AuthConfigFileExists(sharedWorkDir, backend) {
		return sharedWorkDir
	}
	if agentWorkDir != "" {
		return agentWorkDir
	}
	return sharedWorkDir
}

// PrepareAuthEnv merges auth keys from workspace settings.json.env into env
// (explicit env wins, including empty overrides), then normalizes via mergeAuthEnv.
// Optional sharedWorkDir is the workspace-shared Agent workspace (extend layer);
// when the Agent directory has no settings.json, the shared root is used instead.
// When settings.json exists in either layer, the auth gate passes without requiring
// Env keys; content is left to the backend/CLI.
func PrepareAuthEnv(backend models.AcpBackend, env map[string]string, workDirSrc string, sharedWorkDir ...string) (map[string]string, error) {
	base := ""
	if len(sharedWorkDir) > 0 {
		base = sharedWorkDir[0]
	}
	settingsDir := ResolveAuthWorkDir(workDirSrc, base, backend)
	settingsAuth := ReadSettingsAuthEnv(settingsDir, backend)
	merged := mergeSettingsAuthIntoEnv(env, settingsAuth)
	requireAuth := !AuthConfigFileExists(settingsDir, backend)
	// Codex auth is the login file, not settings.json. A config file must not
	// skip the missing-file failure that happens before the CLI starts.
	if NormalizeBackend(string(backend)) == models.AcpBackendCodex {
		requireAuth = true
	}
	out, err := mergeAuthEnv(backend, merged, requireAuth)
	if err != nil {
		return out, err
	}
	spec := authSpecFor(backend)
	if strings.TrimSpace(out[spec.cliKey]) == "" && !requireAuth {
		hint := "settings.json"
		if AuthConfigFileExists(settingsDir, backend) {
			if OpenCodeConfigFileExists(settingsDir) {
				hint = "opencode.json"
			}
		}
		log.Warn().
			Str("backend", string(backend)).
			Str("cred_key", spec.credKey).
			Str("cli_key", spec.cliKey).
			Str("auth_dir", settingsDir).
			Str("gate_file", hint).
			Msg("auth keys empty; gate skipped because a backend config file exists")
	}
	return out, nil
}

// ReadSettingsAuthEnv reads the backend CLI auth key from settings.json under
// workDirSrc. Missing file, invalid JSON, or absent key return nil (not an error).
func ReadSettingsAuthEnv(workDirSrc string, backend models.AcpBackend) map[string]string {
	if workDirSrc == "" {
		return nil
	}
	path := filepath.Join(workDirSrc, "settings.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil
	}
	settingsEnv := settingsEnvFromDoc(doc)
	if len(settingsEnv) == 0 {
		return nil
	}
	cliKey := authSpecFor(backend).cliKey
	if v := settingsEnv[cliKey]; strings.TrimSpace(v) != "" {
		return map[string]string{cliKey: v}
	}
	return nil
}

func settingsEnvFromDoc(doc map[string]any) map[string]string {
	raw, ok := doc["env"]
	if !ok {
		return nil
	}
	switch m := raw.(type) {
	case map[string]any:
		out := make(map[string]string, len(m))
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
		return out
	case map[string]string:
		return m
	default:
		return nil
	}
}

// mergeSettingsAuthIntoEnv overlays settings auth keys only where env lacks the key.
func mergeSettingsAuthIntoEnv(env, settingsAuth map[string]string) map[string]string {
	if len(settingsAuth) == 0 {
		return env
	}
	out := map[string]string{}
	for k, v := range env {
		out[k] = v
	}
	for k, v := range settingsAuth {
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return out
}

// mergeAuthEnv copies the workspace credential key onto the CLI key read by the
// sandbox bridge. When requireAuth is false (workspace settings.json
// exists), missing keys do not error; region normalization still applies.
func mergeAuthEnv(backend models.AcpBackend, env map[string]string, requireAuth bool) (map[string]string, error) {
	spec := authSpecFor(backend)
	out := map[string]string{}
	for k, v := range env {
		out[k] = v
	}
	if NormalizeBackend(string(backend)) == models.AcpBackendCodex {
		return mergeCodexAuthEnv(out, requireAuth)
	}
	val := strings.TrimSpace(out[spec.credKey])
	if val == "" {
		if requireAuth {
			missing := prompts.RuntimeAuthMissing
			switch backend {
			case models.AcpBackendDeepSeekHarness:
				missing = prompts.RuntimeAuthMissingDeepseek
			case models.AcpBackendKimiCode:
				missing = prompts.RuntimeAuthMissingKimi
			case models.AcpBackendOpenCode:
				missing = prompts.RuntimeAuthMissingOpencode
			}
			return out, prompts.NewError(missing, prompts.Args{"Key": spec.credKey})
		}
		if err := mergeRegionEnv(backend, out); err != nil {
			return nil, err
		}
		return out, nil
	}
	out[spec.cliKey] = val
	if err := mergeRegionEnv(backend, out); err != nil {
		return nil, err
	}
	return out, nil
}

// mergeRegionEnv normalizes intl/CN (and CodeBuddy staging) site settings into
// the env vars each CLI actually reads. Explicit official vars win over region aliases.
func mergeRegionEnv(backend models.AcpBackend, env map[string]string) error {
	switch backend {
	case models.AcpBackendCodeBuddy:
		mergeCodeBuddyRegion(env)
	case models.AcpBackendTrae:
		mergeTraeRegion(env)
	case models.AcpBackendKimiCode:
		return mergeKimiCodeRegion(env)
	}
	return nil
}

func mergeKimiCodeRegion(env map[string]string) error {
	switch kimiCodeRegion(strings.ToLower(strings.TrimSpace(env[EnvKimiCodeRegion]))) {
	case kimiRegionCN, kimiRegionChina, kimiRegionDomestic, kimiRegionInternal:
		env[EnvKimiCodeRegion] = string(kimiRegionCN)
	case kimiRegionUnset, kimiRegionIntl, kimiRegionInternational, kimiRegionPublic, kimiRegionGlobal, kimiRegionAI:
		env[EnvKimiCodeRegion] = string(kimiRegionIntl)
	default:
		return prompts.NewError(prompts.RuntimeKimiRegionUnknown, nil)
	}
	return nil
}

func mergeCodeBuddyRegion(env map[string]string) {
	region := strings.ToLower(strings.TrimSpace(firstNonEmpty(
		env[EnvCodeBuddyRegion],
		env[EnvCodeBuddyInternet],
	)))
	explicitInternet := strings.TrimSpace(env[EnvCodeBuddyInternet]) != ""
	explicitBase := strings.TrimSpace(env[EnvCodeBuddyBaseURL]) != ""

	switch codeBuddyRegion(region) {
	case codeBuddyRegionUnset, codeBuddyRegionPublic, codeBuddyRegionIntl, codeBuddyRegionInternational:
		if !explicitInternet {
			env[EnvCodeBuddyInternet] = string(codeBuddyRegionPublic)
		}
	case codeBuddyRegionInternal, codeBuddyRegionCN, codeBuddyRegionChina:
		if !explicitInternet {
			env[EnvCodeBuddyInternet] = string(codeBuddyRegionInternal)
		}
	case codeBuddyRegionIOA:
		if !explicitInternet {
			env[EnvCodeBuddyInternet] = string(codeBuddyRegionIOA)
		}
	case codeBuddyRegionStaging:
		// Staging needs settings.json envRouteMode+endpoint (BASE_URL alone
		// hits the wrong chat path). Mark via region; config-home writer applies it.
		if !explicitInternet {
			env[EnvCodeBuddyInternet] = string(codeBuddyRegionPublic)
		}
		_ = explicitBase // keep any user BASE_URL; do not invent one for staging
		env[EnvCodeBuddyRegion] = string(codeBuddyRegionStaging)
	default:
		// Unknown region alias: leave as-is; if it looks like an official
		// INTERNET_ENVIRONMENT value already present, keep it.
		if !explicitInternet && region != "" {
			env[EnvCodeBuddyInternet] = region
		}
	}
}

func mergeTraeRegion(env map[string]string) {
	region := strings.ToLower(strings.TrimSpace(firstNonEmpty(
		env[EnvTraeRegion],
	)))
	explicitHost := strings.TrimSpace(env[EnvTraeCLIHost]) != ""
	switch traeRegion(region) {
	case traeRegionIntl, traeRegionInternational, traeRegionPublic, traeRegionAI:
		if !explicitHost {
			env[EnvTraeCLIHost] = TraeIntlHost
		}
	case traeRegionUnset, traeRegionCN, traeRegionChina, traeRegionInternal:
		// CN is the default for the sandbox Trae install (docs.trae.cn); do not
		// force TRAECLI_HOST so enterprise custom domains remain unsettable.
	default:
		// Unknown: no host mutation.
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// AgentRuntimeLabel is the capabilities.agent.runtime string for logging.
func AgentRuntimeLabel(b models.AcpBackend) string {
	switch b {
	case models.AcpBackendClaudeCode:
		return "claude-stream-json"
	case models.AcpBackendCodeBuddy:
		return "codebuddy-stream-json"
	case models.AcpBackendTrae:
		return "trae-acp"
	case models.AcpBackendOpenCode:
		return "opencode-serve"
	case models.AcpBackendCodex:
		return "codex-app-server"
	case models.AcpBackendDeepSeekHarness:
		return "dsh-acp"
	case models.AcpBackendKimiCode:
		return "kimi-code-acp"
	default:
		return "cursor-sdk"
	}
}
