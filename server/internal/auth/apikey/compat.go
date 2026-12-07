package apikey

import implementation "github.com/cocofhu/grasp/internal/identity/compat/apikey"

const ContextKey = implementation.ContextKey

var (
	Middleware = implementation.Middleware
	WorkflowID = implementation.WorkflowID
)
