// Package apikey binds existing middleware callers during relocation.
package apikey

import implementation "github.com/cocofhu/grasp/internal/identity/httpapi/apikey"

const ContextKey = implementation.ContextKey

var (
	Middleware = implementation.Middleware
	WorkflowID = implementation.WorkflowID
)
