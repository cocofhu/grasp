package envauth

const (
	EnvModelConnection   = "GRASP_MODEL_CONNECTION"
	EnvModelAPIKey       = "GRASP_MODEL_API_KEY"
	EnvModelCredentialID = "GRASP_MODEL_CREDENTIAL_ID"
	// EnvModelConfigurationID freezes the selected group alongside the launch
	// environment, so parked workflow sessions retain their original identity.
	EnvModelConfigurationID = "GRASP_MODEL_CONFIGURATION_ID"
	// EnvConfiguredModels is the ordered allow-list for interactive switching.
	// Index 0 is the primary model and may be empty when the tool should choose.
	EnvConfiguredModels = "GRASP_CONFIGURED_MODELS"
	// EnvInitialChatModel pins only the first sandbox chat. Empty follows the primary.
	EnvInitialChatModel = "GRASP_INITIAL_CHAT_MODEL"
)

const (
	EnvCodeBuddyRegion = "GRASP_CODEBUDDY_REGION"
	EnvTraeRegion      = "GRASP_TRAE_REGION"
	EnvKimiCodeRegion  = "GRASP_KIMI_CODE_REGION"

	EnvCodeBuddyInternet = "CODEBUDDY_INTERNET_ENVIRONMENT"
	EnvCodeBuddyBaseURL  = "CODEBUDDY_BASE_URL"
	EnvTraeCLIHost       = "TRAECLI_HOST"
)

// EnvACPBridgeReasoningEffort is the variant for this run. OpenCode receives it
// as model#variant. Tools that already negotiate an effort keep their own path.
const EnvACPBridgeReasoningEffort = "ACP_BRIDGE_REASONING_EFFORT"

// EnvACPBridgeServiceTier selects the chat's independent speed tier. The
// value "default" is an explicit standard reset; unset follows the CLI config.
const EnvACPBridgeServiceTier = "ACP_BRIDGE_SERVICE_TIER"

// ClearModelRoutingEnv removes only coding authentication and derived model
// routing. It deliberately leaves repository, SSH, MCP and run coordinates.
func ClearModelRoutingEnv(env map[string]string) {
	for _, key := range ModelRoutingEnvKeys() {
		delete(env, key)
	}
}

// ModelRoutingEnvKeys lists tool authentication and model-derived variables.
// Re-prime callers also clear these after a platform restart, when no previous
// in-memory Spec remains to enumerate the old tool's injected credentials.
func ModelRoutingEnvKeys() []string {
	return []string{
		EnvCursorAPIKey, EnvClaudeAPIKey, EnvCodeBuddyAPIKey,
		EnvTraeAPIKey, EnvOpenCodeAPIKey, EnvCodexAuthFile, EnvDeepSeekAPIKey, EnvKimiCodeAPIKey,
		"CURSOR_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CODEBUDDY_API_KEY",
		"TRAECLI_PERSONAL_ACCESS_TOKEN", "OPENCODE_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY", "DEEPSEEK_API_KEY",
		"ACP_CURSOR_API_KEY", "ACP_CLAUDE_API_KEY", "ACP_CODEBUDDY_API_KEY", "ACP_CODEX_API_KEY", "ACP_DEEPSEEK_API_KEY", "ACP_DEEPSEEK_HARNESS_API_KEY",
		"KIMI_CODE_API_KEY", "ACP_KIMI_CODE_API_KEY",
		EnvModelConnection, EnvModelAPIKey, EnvModelCredentialID, EnvModelConfigurationID, EnvACPBridgeModel, EnvConfiguredModels, EnvInitialChatModel, EnvACPBridgeServiceTier, "GRASP_OPENCODE_PROVIDER", "GRASP_OPENCODE_BASE_URL", "GRASP_OPENCODE_MODEL_VISION",
		"ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL",
		"ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL",
		"CLAUDE_CODE_SUBAGENT_MODEL_FORCE", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_CCR",
		"OPENAI_BASE_URL", "CODEBUDDY_BASE_URL", "CODEBUDDY_MODEL", "CODEBUDDY_SMALL_FAST_MODEL", "CODEBUDDY_BIG_SLOW_MODEL", "CODEBUDDY_CODE_SUBAGENT_MODEL", "CODEBUDDY_SUBAGENT_MODEL",
	}
}

// ModelIndependentEnv copies environment values excluding model routing/auth.
// Model selections use explicit configuration references instead of environment values.
func ModelIndependentEnv(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for key, value := range env {
		out[key] = value
	}
	ClearModelRoutingEnv(out)
	delete(out, EnvACPBridgeReasoningEffort)
	delete(out, EnvACPBridgeServiceTier)
	return out
}

// ApplyInheritedModelEnv makes the default model's CLI site travel with its
// authorization. Local site settings remain stored for switching inheritance off.
func ApplyInheritedModelEnv(env, shared map[string]string) {
	for _, key := range []string{EnvCodeBuddyRegion, EnvTraeRegion, EnvCodeBuddyInternet, EnvCodeBuddyBaseURL, EnvTraeCLIHost} {
		delete(env, key)
		if value, exists := shared[key]; exists {
			env[key] = value
		}
	}
}
