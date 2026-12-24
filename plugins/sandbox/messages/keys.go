// Package messages owns the sandbox plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
	sandboxcodes "github.com/cocofhu/grasp/plugins/sandbox/api/errcodes"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ErrorsSandboxBridgeNotReady     = catalog.Key("errors.sandbox_bridge_not_ready").WithCode(string(sandboxcodes.SandboxBridgeNotReady))
	ErrorsSandboxDestroyBusy        = catalog.Key("errors.sandbox_destroy_busy").WithCode(string(sandboxcodes.SandboxDestroyBusy))
	ErrorsSandboxLimit              = catalog.Key("errors.sandbox_limit")
	ErrorsSandboxNotFound           = catalog.Key("errors.sandbox_not_found")
	ErrorsSandboxNotReady           = catalog.Key("errors.sandbox_not_ready").WithCode(string(sandboxcodes.SandboxNotReady))
	ErrorsSandboxNotRunning         = catalog.Key("errors.sandbox_not_running")
	ErrorsSandboxRecoveryFailed     = catalog.Key("errors.sandbox_recovery_failed").WithCode(string(sandboxcodes.SandboxRecoveryFailed))
	RuntimeAuthMissing              = catalog.Key("runtime.auth_missing")
	RuntimeAuthMissingDeepseek      = catalog.Key("runtime.auth_missing_deepseek")
	RuntimeAuthMissingKimi          = catalog.Key("runtime.auth_missing_kimi")
	RuntimeAuthMissingOpencode      = catalog.Key("runtime.auth_missing_opencode")
	RuntimeCodexLoginMissing        = catalog.Key("runtime.codex_login_missing")
	RuntimeCodexLoginRejectedDetail = catalog.Key("runtime.codex_login_rejected_detail")
	RuntimeKimiRegionUnknown        = catalog.Key("runtime.kimi_region_unknown")
	RuntimeRepoCredentialUnusable   = catalog.Key("runtime.repo_credential_unusable")
	SshDialFailed                   = catalog.Key("ssh.dial_failed")
	SshGatewayFull                  = catalog.Key("ssh.gateway_full")
	SshSandboxFull                  = catalog.Key("ssh.sandbox_full")
	StatusCleanupPending            = catalog.Key("status.cleanup_pending")
	StatusReclaimIncomplete         = catalog.Key("status.reclaim_incomplete")
	StatusRestartReconciled         = catalog.Key("status.restart_reconciled")
	StatusRestoreIncompleteKept     = catalog.Key("status.restore_incomplete_kept")
	StatusTurnInterrupted           = catalog.Key("status.turn_interrupted")
	StatusTurnRefused               = catalog.Key("status.turn_refused")
	TurnAgentIdle                   = catalog.Key("turn.agent_idle")
	TurnConnectionLost              = catalog.Key("turn.connection_lost")
	TurnCutCause                    = catalog.Key("turn.cut_cause")
	TurnDeadline                    = catalog.Key("turn.deadline")
	TurnExitCode                    = catalog.Key("turn.exit_code")
	TurnExitEvicted                 = catalog.Key("turn.exit_evicted")
	TurnExitOom                     = catalog.Key("turn.exit_oom")
	TurnExitOomLimit                = catalog.Key("turn.exit_oom_limit")
	TurnPausePending                = catalog.Key("turn.pause_pending")
	TurnSandboxSilent               = catalog.Key("turn.sandbox_silent")
	TurnSandboxTimeout              = catalog.Key("turn.sandbox_timeout")
	TurnStopped                     = catalog.Key("turn.stopped")
)
