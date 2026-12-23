// Package tenant carries the installation and verified actor across request,
// transaction and service boundaries. Neither value comes from a client header.
package tenant

import (
	"context"
	"errors"
)

var ErrMismatch = errors.New("tenant boundary mismatch")

type Principal struct{ TenantID, Subject, SessionID string }
type contextKey struct{}

func Bind(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, contextKey{}, p)
}

func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}

func Check(ctx context.Context, id string) error {
	if p, bound := From(ctx); bound && (p.TenantID == "" || p.Subject == "" || p.TenantID != id) {
		return ErrMismatch
	}
	return nil
}
