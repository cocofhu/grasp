package api

import "context"

// ModelHandoffWriter records the context handoff for the session on a resident.
type ModelHandoffWriter interface {
	MarkModelHandoff(ctx context.Context, threadID string, sandboxID uint) error
	SaveAgentHandoff(ctx context.Context, threadID string, sandboxID uint, previousAgent, nextAgent, language string) error
}
