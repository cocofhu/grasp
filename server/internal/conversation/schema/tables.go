// Package schema supplies the Conversation tables for a new installation.
package schema

import "github.com/cocofhu/grasp/internal/conversation/internal/store"

func Tables() []any { return store.Tables() }
