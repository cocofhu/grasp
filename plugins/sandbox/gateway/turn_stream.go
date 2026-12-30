package gateway

import (
	"context"
	"encoding/json"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

// WithTurnStream binds the worker cursor and its publication barrier to one execution.
func WithTurnStream(ctx context.Context, after int, prefix []json.RawMessage, publish func(json.RawMessage, int) (json.RawMessage, bool)) context.Context {
	return acp.WithTurnStream(ctx, after, prefix, publish)
}

// WithTurnReady observes an accepted, controllable operation on start or resume.
func WithTurnReady(ctx context.Context, ready func(bool)) context.Context {
	return acp.WithTurnReady(ctx, ready)
}

// FinalPosition locates the original completion in the saved turn archive.
func FinalPosition(turnID string, events []json.RawMessage) int {
	return acp.FinalPosition(turnID, events)
}
