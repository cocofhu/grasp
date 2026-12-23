package config

import (
	"context"

	execution "github.com/cocofhu/grasp/plugins/agent-loop/settings"
	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	identity "github.com/cocofhu/grasp/plugins/identity/settings"
	preview "github.com/cocofhu/grasp/plugins/preview-expose/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
	storage "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Bootstrap projects deployment settings onto each plugin's own input types.
// A plugin tag restricts injection to that plugin. The aggregate snapshot and
// its decoder stay in the host. Optional plugins use registry.Env.DecodeConfig.
type Bootstrap struct {
	Context         context.Context
	Storage         *storage.Config         `plugin:"storage"`
	Identity        func() *identity.Config `plugin:"identity"`
	Agent           agent.Config            `plugin:"agent"`
	ConcurrentTurns int                     `plugin:"conversation" cap:"engine.max-concurrent-turns"`
	Sandbox         sandbox.Config          `plugin:"sandbox"`
	Browser         execution.BrowserConfig `plugin:"agent-loop"`
	CodexLogin      agent.CodexLoginConfig  `plugin:"agent-loop"`
	Preview         *preview.PolicyOptions  `plugin:"preview-expose"`
	TrustedProxies  []string                `plugin:"http" cap:"server.trusted-proxies"`
	FrameAncestors  []string                `plugin:"web" cap:"server.frame-ancestors"`
}

func NewBootstrap(ctx context.Context, cfg *Config) Bootstrap {
	if cfg == nil {
		cfg = &Config{}
	}
	current := func() *Config {
		if live := GetConfig(); live != nil {
			return live
		}
		return cfg
	}
	previewOptions := cfg.PreviewOptions()
	ancestors, _ := cfg.Server.FrameAncestorOrigins()
	return Bootstrap{
		Context:  ctx,
		Storage:  &storage.Config{Database: cfg.Database, Storage: cfg.Storage, SandboxBackup: cfg.SandboxBackup},
		Identity: func() *identity.Config { return current().identitySettings() },
		Agent: agent.Config{
			ProfilesRoot:        cfg.Engine.ProfilesRoot,
			SharedAgentRoot:     cfg.Engine.SharedAgentRoot(),
			OpenCodeCatalogURL:  cfg.Sandbox.OpenCodeCatalogURL,
			GitHubOAuthClientID: func() string { return current().GitHubOAuthClientID() },
			CodexAuthBaseURL:    cfg.CodexAuthBaseURL(),
		},
		ConcurrentTurns: cfg.Engine.MaxConcurrentTurns,
		Sandbox: sandbox.Config{
			Sandbox: cfg.Sandbox, BackupKeep: cfg.SandboxBackup.Keep, SecretsKeyFile: cfg.SecretsKeyFile(),
			MCPAdvertise: func() string { return ResolveMCPAdvertise(cfg.Server.MCPAdvertise) },
		},
		Browser: cfg.Browser, CodexLogin: cfg.CodexLogin,
		Preview:        &previewOptions,
		TrustedProxies: cfg.Server.TrustedProxyRanges(),
		FrameAncestors: ancestors,
	}
}

func (c *Config) identitySettings() *identity.Config {
	return &identity.Config{
		Auth: c.Auth, AdminsOnly: c.SSHGateway.AdminsOnly,
		IdleTTLMinutes: c.Sandbox.IdleTTLMinutes, MaxSandboxes: c.Sandbox.MaxSandboxes,
		MemoryMB: c.Sandbox.MemoryMB, ChatIdleTimeoutSeconds: c.Sandbox.ChatIdleTimeoutSeconds,
	}
}
