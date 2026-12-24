// Package credentialtest supplies fixtures for testing persisted credentials.
package credentialtest

import "github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"

// Record is the persisted credential shape used by cross-module fixtures.
type Record = store.Credential
