// Package schema declares the credential table for a fresh installation.
package schema

import "github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"

func Tables() []any { return []any{&store.Credential{}, &store.CredentialKey{}, &store.DeviceLogin{}} }
