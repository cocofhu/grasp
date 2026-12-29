package httpapi

import (
	"context"
	"sync"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
)

// HTTP serves account and session requests with the original attempt limiter.
type HTTP struct {
	ports              api.Auth
	attempts           attemptLimiter
	warnedUnresolvedIP sync.Once
	tickers            lifecycle.Tickers
}

func NewHTTP(ports api.Auth) *HTTP {
	return &HTTP{ports: ports}
}

// Start opens the scope for upgraded session checks.
func (s *HTTP) Start() { s.tickers.Start() }

// Stop ends upgraded session checks at server exit.
func (s *HTTP) Stop() { s.tickers.Stop() }

func (s *HTTP) IsAdmin(ctx context.Context, username string) bool {
	return s.ports.Sessions.IsAdmin(ctx, username)
}

// ActiveSession rechecks a server-side login for a scoped browser grant.
func (s *HTTP) ActiveSession(ctx context.Context, id string) (*api.Session, error) {
	return s.ports.Sessions.ActiveSession(ctx, id)
}
