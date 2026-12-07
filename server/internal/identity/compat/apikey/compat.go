// Package apikey binds existing middleware callers during relocation.
package apikey

import implementation "github.com/cocofhu/grasp/internal/auth/apikey"

const ContextKey = implementation.ContextKey

var (
	Middleware = implementation.Middleware
	WorkflowID = implementation.WorkflowID
)
