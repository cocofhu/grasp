package config

import (
	"context"

	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	identity "github.com/cocofhu/grasp/plugins/identity/settings"
	preview "github.com/cocofhu/grasp/plugins/preview/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
	storage "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Bootstrap projects deployment settings onto each plugin's own input types.
// A plugin tag restricts injection to that plugin. The aggregate snapshot and
// its decoder stay in the host. Optional plugins use registry.Env.DecodeConfig.
type Bootstrap struct {
	Context  context.Context
	Storage  *storage.Config         `plugin:"storage"`
	Identity func() *identity.Config `plugin:"identity"`
	Agent    agent.Config            `plugin:"agent"`

	Sandbox        sandbox.Config        `plugin:"sandbox"`
	Preview        preview.PolicyOptions `plugin:"preview"`
	TrustedProxies []string              `plugin:"http" cap:"server.trusted-proxies"`
	FrameAncestors []string              `plugin:"web" cap:"server.frame-ancestors"`
}

func NewBootstrap(ctx context.Context, cfg *Config) Bootstrap {
	ancestors, _ := cfg.Server.FrameAncestorOrigins()
	return Bootstrap{
		Context:  ctx,
		Storage:  &storage.Config{Database: cfg.Database, Storage: cfg.Storage, SandboxBackup: cfg.SandboxBackup},
		Identity: cfg.identitySettings,
		Agent: agent.Config{
			OpenCodeCatalogURL:  cfg.Sandbox.OpenCodeCatalogURL,
			GitHubOAuthClientID: cfg.GitHubOAuthClientID,
			CodexLogin:          cfg.CodexLogin,
		},

		Sandbox: sandbox.Config{
			Sandbox: cfg.Sandbox, BackupKeep: cfg.SandboxBackup.Keep,
			MCPAdvertise: func() string { return cfg.Server.MCPAdvertise },
		},
		Preview:        cfg.PreviewOptions(),
		TrustedProxies: cfg.Server.TrustedProxyRanges(),
		FrameAncestors: ancestors,
	}
}

func (c *Config) identitySettings() *identity.Config {
	return &identity.Config{
		Auth:           c.Auth,
		IdleTTLMinutes: c.Sandbox.IdleTTLMinutes, MaxSandboxes: c.Sandbox.MaxSandboxes,
		MemoryMB: c.Sandbox.MemoryMB, ChatIdleTimeoutSeconds: c.Sandbox.ChatIdleTimeoutSeconds,
	}
}
