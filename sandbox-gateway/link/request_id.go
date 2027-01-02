package link

import (
	"context"
	"net/http"
)

// RequestIDHeader correlates private requests across a pool hop. It never
// selects an operation, a binding, an owner or an authorization decision.
const RequestIDHeader = "X-Request-ID"

type requestIDKey struct{}

// WithRequestID carries a server-generated or validated correlation ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID returns only the internal diagnostic value.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// SetRequestID copies just the correlation ID to an outgoing control request.
func SetRequestID(req *http.Request) {
	if id := RequestID(req.Context()); id != "" {
		req.Header.Set(RequestIDHeader, id)
	}
}
