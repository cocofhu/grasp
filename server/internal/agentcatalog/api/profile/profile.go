// Package profile defines Agent identity, layout and import policies shared by
// the catalog and the callers that validate profile requests.
package profile

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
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
	ErrInvalidAgent               = errors.New("invalid agent")
	ErrInvalidAcpBackend          = errors.New("invalid acpBackend")
	ErrInstallationImportMode     = errors.New("invalid import mode")
	ErrProtectedOnboardingAgent   = apperr.New(http.StatusConflict, apperr.AgentProtected, "built-in Agents cannot be deleted or renamed", nil)
	ErrInstallationBundleTooLarge = apperr.New(http.StatusBadRequest, apperr.BundleTooLarge, "the installation Agent package exceeds the 64 MiB limit", nil)
	ErrAgentZIPBudget             = apperr.New(http.StatusRequestEntityTooLarge, apperr.AgentZIPBudgetExceeded, "the Agent ZIP exceeds the import resource limits", nil)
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
