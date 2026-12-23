package config

import (
	"time"

	execution "github.com/cocofhu/grasp/plugins/agent-loop/settings"
	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	identity "github.com/cocofhu/grasp/plugins/identity/settings"
	preview "github.com/cocofhu/grasp/plugins/preview-expose/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
	storage "github.com/cocofhu/grasp/plugins/storage/settings"
)

// The deployment file keeps its top-level sections. Each mandatory plugin
// defines its own types, defaults, environment keys and validation rules.
// Optional plugins use DecodePlugin without a compiled-in dependency here.
type DatabaseConfig = storage.DatabaseConfig
type DatabaseDriver = storage.DatabaseDriver
type StorageConfig = storage.StorageConfig
type S3Config = storage.S3Config
type SandboxBackupConfig = storage.SandboxBackupConfig
type CodexLoginConfig = agent.CodexLoginConfig
type GitHubConfig = agent.GitHubConfig
type SecurityConfig = agent.SecurityConfig
type BrowserConfig = execution.BrowserConfig
type EngineConfig = execution.EngineConfig
type SandboxConfig = sandbox.SandboxConfig
type SSHGatewayConfig = sandbox.SSHGatewayConfig
type RunnerConfig = sandbox.RunnerConfig
type AuthConfig = identity.AuthConfig
type PreviewConfig = preview.PreviewConfig
type PreviewExposeConfig = preview.PreviewExposeConfig
type PreviewSubdomainConfig = preview.PreviewSubdomainConfig

const (
	DefaultMaxOpenConns         = storage.DefaultMaxOpenConns
	DatabaseDriverSQLite        = storage.DatabaseDriverSQLite
	DatabaseDriverMySQL         = storage.DatabaseDriverMySQL
	DatabaseDriverPostgres      = storage.DatabaseDriverPostgres
	DatabaseDriverUnset         = storage.DatabaseDriverUnset
	DefaultSandboxRuntimeBundle = sandbox.DefaultSandboxRuntimeBundle
)

// Delegate existing snapshot accessors to the owning section.
func (c *Config) CodexRefreshLead() time.Duration   { return c.CodexLogin.CodexRefreshLead() }
func (c *Config) CodexCheckInterval() time.Duration { return c.CodexLogin.CodexCheckInterval() }
func (c *Config) CodexAuthBaseURL() string          { return c.CodexLogin.CodexAuthBaseURL() }
func (c *Config) TabIdleTTL() time.Duration         { return c.Browser.TabIdleTTL() }
func (c *Config) ContainerIdleTTL() time.Duration   { return c.Browser.ContainerIdleTTL() }
func (c *Config) DesktopIdleTTL() time.Duration     { return c.Browser.DesktopIdleTTL() }
func (c *Config) SandboxRuntimeBundle() string      { return c.Sandbox.SandboxRuntimeBundle() }
func (c *Config) SandboxMemoryTrim() (time.Duration, time.Duration, int) {
	return c.Sandbox.SandboxMemoryTrim()
}
func (c *Config) ChatIdleTimeout() time.Duration      { return c.Sandbox.ChatIdleTimeout() }
func (c *Config) SandboxCreateTimeout() time.Duration { return c.Sandbox.SandboxCreateTimeout() }
