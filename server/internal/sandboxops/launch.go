package sandboxops

import (
	"fmt"
	"os"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

// LaunchAgent contains the resolved Agent configuration for this preparation.
type LaunchAgent struct {
	Backend                  clicatalog.Backend
	ModelBinding             *modelrouting.AgentBinding
	Env                      map[string]string
	CredentialBindings       map[string]*string
	Capabilities             *models.AgentCapabilities
	MCP                      []gateway.MCPServerSpec
	ConfigRoot, WorkspaceDir string
}

type LaunchRequest struct {
	Profile                                            string
	PlatformMCP                                        []gateway.MCPServerSpec
	Agent                                              LaunchAgent
	Language                                           lang.Tag
	InitialChatModel                                   string
	InitialChatReasoningEffort, InitialChatServiceTier *string
	OnEnv                                              func(map[string]string)
}

// PreparedLaunch holds one conversation configuration until its worker accepts it.
type PreparedLaunch struct {
	Spec                            gateway.Spec
	MCP                             []gateway.MCPServerSpec
	Backend                         clicatalog.Backend
	CodexCredentialID, CodexVersion string
}

// Launcher prepares the bundle and binding facts for one session.
type Launcher struct {
	Env                  map[string]string
	CredentialReferences func() map[string]string

	SelectedCredential envauth.SelectedCredentialFunc

	ModelBinding  func(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
	WorkDir       func(profile string) string
	SharedWorkDir func() string
	InstallCodex  func(clicatalog.Backend, string, string, map[string]string) (string, string, error)
}

func (p Launcher) Prepare(in LaunchRequest) (*PreparedLaunch, error) {
	agent := in.Agent
	specs := residentMCP(agent.MCP, agent.Env, p.CredentialReferences, in.PlatformMCP)

	track := newEnvTracker()
	backend, err := runtime.ParseBackend(string(agent.Backend))
	if err != nil {
		return nil, err
	}
	env, err := p.routeEnv(agent, backend, track)
	if err != nil {
		return nil, err
	}

	workDir := p.WorkDir(in.Profile)
	sharedWorkDir := p.SharedWorkDir()
	codexLogin := runtime.CodexLoginFileFromEnv(backend, env)
	env, err = p.boundEnv(agent, backend, env, workDir, sharedWorkDir, track)
	if err != nil {
		return nil, err
	}
	home, err := buildResidentConfigHome(residentConfigHome{
		Backend:       backend,
		WorkDir:       workDir,
		SharedWorkDir: sharedWorkDir,
		MCP:           specs,
		Settings:      runtime.CodeBuddySettingsForEnv(backend, env),
	})
	if err != nil {
		return nil, fmt.Errorf("build agent configuration: %w", err)
	}
	codexCredentialID, codexVersion, err := p.InstallCodex(backend, home, codexLogin, env)
	if err != nil {
		_ = os.RemoveAll(home)
		return nil, err
	}

	env["AGENT_PROVIDER"] = string(backend)
	configRoot := agent.ConfigRoot
	if backend == clicatalog.BackendCodex && strings.TrimSpace(configRoot) == "" {
		configRoot = runtime.CodexConfigRoot
	}
	env["CONFIG_ROOT"] = configRoot
	if backend == clicatalog.BackendCodex {
		env["CODEX_HOME"] = configRoot
	}
	applyInitialChatSettings(env, in)
	track.mark(env, envauth.EnvSourceSystem)
	if in.OnEnv != nil {
		in.OnEnv(track.sources)
	}

	spec := gateway.Spec{
		Env:          env,
		ConfigHome:   home,
		ConfigRoot:   configRoot,
		WorkspaceDir: agent.WorkspaceDir,
		Language:     in.Language,
	}

	return &PreparedLaunch{
		Spec: spec, MCP: specs, Backend: backend,
		CodexCredentialID: codexCredentialID, CodexVersion: codexVersion,
	}, nil
}

// routeEnv builds the sandbox environment from the platform and Agent values,
// credential bindings and the resolved model binding.
func (p Launcher) routeEnv(agent LaunchAgent, backend clicatalog.Backend, track *envTracker) (map[string]string, error) {
	agentEnv := envauth.StripSecretEnvKeys(agent.Env)
	env := map[string]string{}
	for k, v := range p.Env {
		if envauth.IsSecretEnvKey(k) {
			log.Warn().Str("key", k).Msg("dropped secret key from platform sandbox.env; configure it in installation credentials")
			continue
		}
		env[k] = v
	}
	track.mark(env, envauth.EnvSourcePlatform)
	for k, v := range agentEnv {
		if strings.Contains(v, "GRASP_ARTIFACT") {
			continue
		}
		env[k] = v
	}
	track.mark(env, envauth.EnvSourceAgent)
	for k, v := range runtime.MergeEnvIntoTemplateVars(nil, agentEnv) {
		env[k] = v
	}
	track.mark(env, envauth.EnvSourceSystem)
	creds := map[string]string{}
	runtime.ApplyCredentialBindings(env, creds, agent.CredentialBindings, p.SelectedCredential)
	runtime.StripGitAuthorizationEnv(env, creds)
	track.mark(env, envauth.EnvSourceCredential)
	if err := runtime.ApplyModelBinding(env, string(backend), agent.ModelBinding, p.ModelBinding); err != nil {
		return nil, err
	}
	return env, nil
}

// boundEnv merges the tool authorization and preview settings into env.
func (p Launcher) boundEnv(agent LaunchAgent, backend clicatalog.Backend, env map[string]string, workDir, sharedWorkDir string, track *envTracker) (map[string]string, error) {
	merged, err := runtime.PrepareBoundAuth(backend, env, workDir, sharedWorkDir)
	if err != nil {
		return nil, err
	}
	track.mark(merged, envauth.EnvSourceCredential)
	runtime.ApplyPreviewEnv(merged, agent.Capabilities)
	track.mark(merged, envauth.EnvSourceSystem)
	return merged, nil
}

func applyInitialChatSettings(env map[string]string, in LaunchRequest) {
	if initial := strings.TrimSpace(in.InitialChatModel); initial != "" {
		env[runtime.EnvInitialChatModel] = initial
	}
	if in.InitialChatReasoningEffort != nil {
		if effort := strings.TrimSpace(*in.InitialChatReasoningEffort); effort != "" {
			env[runtime.EnvACPBridgeReasoningEffort] = effort
		} else {
			delete(env, runtime.EnvACPBridgeReasoningEffort)
		}
	}
	if in.InitialChatServiceTier != nil {
		env[runtime.EnvACPBridgeServiceTier] = runtime.ServiceTierEnv(*in.InitialChatServiceTier)
	}
}
