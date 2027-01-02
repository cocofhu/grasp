package config

import (
	"errors"
	"time"

	agent "github.com/cocofhu/grasp/plugins/agent/settings"
	identity "github.com/cocofhu/grasp/plugins/identity/settings"
	preview "github.com/cocofhu/grasp/plugins/preview/settings"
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
type SandboxConfig = sandbox.SandboxConfig
type PoolConfig = sandbox.PoolConfig
type AuthConfig = identity.AuthConfig
type PreviewConfig = preview.PreviewConfig

const (
	DefaultMaxOpenConns         = storage.DefaultMaxOpenConns
	DatabaseDriverMySQL         = storage.DatabaseDriverMySQL
	DatabaseDriverPostgres      = storage.DatabaseDriverPostgres
	DatabaseDriverUnset         = storage.DatabaseDriverUnset
	DefaultSandboxRuntimeBundle = sandbox.DefaultSandboxRuntimeBundle
)

// LoadFailureReason excludes raw YAML, environment values and wrapper text.
func LoadFailureReason(err error) string {
	var removed *sandbox.RemovedSettingError
	if errors.As(err, &removed) && removed != nil {
		return removed.Error()
	}
	return "invalid_configuration"
}

// Delegate existing snapshot accessors to the owning section.
func (c *Config) SandboxRuntimeBundle() string { return c.Sandbox.SandboxRuntimeBundle() }
func (c *Config) SandboxMemoryTrim() (time.Duration, time.Duration, int) {
	return c.Sandbox.SandboxMemoryTrim()
}
func (c *Config) ChatIdleTimeout() time.Duration      { return c.Sandbox.ChatIdleTimeout() }
func (c *Config) SandboxCreateTimeout() time.Duration { return c.Sandbox.SandboxCreateTimeout() }
