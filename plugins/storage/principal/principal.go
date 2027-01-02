// Package principal carries the authenticated username across service boundaries.
package principal

import "context"

type contextKey struct{}

func Bind(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, contextKey{}, username)
}

func From(ctx context.Context) (string, bool) {
	username, ok := ctx.Value(contextKey{}).(string)
	return username, ok
}
