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
