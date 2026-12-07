// Package keys keeps existing key service constructors available during relocation.
package keys

import implementation "github.com/cocofhu/grasp/internal/identity/internal/keys"

type (
	APIKeyService = implementation.APIKeyService
	SSHKeyService = implementation.SSHKeyService
)

var (
	NewAPIKeyService = implementation.NewAPIKeyService
	NewSSHKeyService = implementation.NewSSHKeyService
)
