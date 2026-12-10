// Package schema supplies the credential table for server migrations.
package schema

import "github.com/cocofhu/grasp/internal/credential/internal/store"

func Tables() []any { return []any{&store.Credential{}} }
