// Package profile defines Agent identity, layout and import policies shared by
// the catalog and the callers that validate profile requests.
package profile

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

const (
	DefaultAgentName                 = "Assistant"
	WorkDirName                      = "workspace"
	DefaultConfigRoot                = "/root/.cursor"
	DefaultWorkspaceDir              = "/root/workspace"
	InstallationAgentsBundleMaxBytes = 64 << 20
	AgentZIPMaxRequestBytes          = InstallationAgentsBundleMaxBytes + 1<<20
)

var (
	ErrAgentExists                = errors.New("agent already exists")
	ErrInvalidAgent               = errors.New("invalid agent")
	ErrInvalidAcpBackend          = errors.New("invalid acpBackend")
	ErrInstallationImportMode     = errors.New("invalid import mode")
	ErrInstallationBundleTooLarge = apperr.New(http.StatusBadRequest, agentcodes.BundleTooLarge, "the installation Agent package exceeds the 64 MiB limit", nil)
	ErrAgentConfigTooLarge        = apperr.New(http.StatusRequestEntityTooLarge, agentcodes.AgentConfigTooLarge, "the Agent configuration exceeds the chat startup limits", nil)
	ErrAgentZIPBudget             = apperr.New(http.StatusRequestEntityTooLarge, agentcodes.AgentZIPBudgetExceeded, "the Agent ZIP exceeds the import resource limits", nil)
)

// NormalizeAcpBackend returns the trimmed backend when it is known, else "".
func NormalizeAcpBackend(raw string) clicatalog.Backend {
	return clicatalog.NormalizeBackend(raw)
}

// ParseAcpBackend validates a required acpBackend.
func ParseAcpBackend(raw string) (clicatalog.Backend, error) {
	if b := NormalizeAcpBackend(raw); b != clicatalog.BackendUnset {
		return b, nil
	}
	if strings.TrimSpace(raw) == "" {
		return clicatalog.BackendUnset, fmt.Errorf("%w: acpBackend is required", ErrInvalidAcpBackend)
	}
	return clicatalog.BackendUnset, fmt.Errorf("%w: unknown acpBackend %q", ErrInvalidAcpBackend, strings.TrimSpace(raw))
}

// DefaultConfigRootForBackend returns the protocol default config root.
func DefaultConfigRootForBackend(backend clicatalog.Backend) string {
	if root := clicatalog.DefaultConfigRoot(backend); root != "" {
		return root
	}
	return DefaultConfigRoot
}
