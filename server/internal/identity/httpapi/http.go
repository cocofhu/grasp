package httpapi

import (
	"context"
	"sync"

	"github.com/cocofhu/grasp/internal/identity/api"
)

// HTTP serves account and session requests with the original attempt limiter.
type HTTP struct {
	ports              api.Auth
	attempts           attemptLimiter
	warnedUnresolvedIP sync.Once
}

func NewHTTP(ports api.Auth) *HTTP {
	return &HTTP{ports: ports}
}

func (s *HTTP) IsAdmin(ctx context.Context, username string) bool {
	return s.ports.Sessions.IsAdmin(ctx, username)
}
