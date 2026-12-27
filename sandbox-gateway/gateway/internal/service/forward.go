package service

import (
	"context"
	"net"
	"net/http"
	"net/url"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// RunnerOnline reports an advisory snapshot. Every open resolves the
// route again. A remote lease can outlive a crashed holder until its TTL.
func (s *SandboxService) RunnerOnline(ctx context.Context, id, binding string) bool {
	route, ok := s.store.RunnerRoutes().Lookup(ctx, s.cfg.Pool.ID, id, binding)
	return s.workCtx.Err() == nil && ok && (route.Origin != "" || s.runners.Generation(ctx, binding) == route.Connection)
}

// ServeStream is the only entry allowed to select a remote destination.
func (s *SandboxService) ServeStream(w http.ResponseWriter, r *http.Request, id string) {
	for _, key := range []string{link.PoolHeader, link.OwnerHeader, link.ConnectionHeader} {
		if len(r.Header.Values(key)) != 0 {
			http.Error(w, "unexpected forward", http.StatusBadRequest)
			return
		}
	}
	binding := r.Header.Get(link.BindingHeader)
	if s.workCtx.Err() != nil || !s.currentRunner(r.Context(), id, binding) {
		link.StreamError(w, link.ErrOffline)
		return
	}
	link.ServeStream(s.workCtx, w, r, binding, func(open link.OpenRequest) (net.Conn, error) {
		route, ok := s.store.RunnerRoutes().Lookup(r.Context(), s.cfg.Pool.ID, id, binding)
		if !ok {
			return nil, link.ErrOffline
		}
		open.Connection = route.Connection
		log.Debug().Str("operation", open.Operation).Str("connection", open.Connection).Bool("forward", route.Origin != "").Msg("Gateway received service request")
		if route.Origin == "" {
			return s.dispatch(r.Context(), binding, open)
		}
		tr := s.cfg.PeerTransport
		if tr == nil {
			tr = &http.Transport{DialContext: (&net.Dialer{}).DialContext}
		}
		endpoint := route.Origin + "/api/v1/sandboxes/" + url.PathEscape(id) + link.ForwardSuffix
		return link.DialForward(r.Context(), tr, endpoint, s.cfg.Pool.Secret, binding, open, s.cfg.Pool.ID, route.Owner)
	})
}

// ServeForward is terminal. A different local connection, a moved lease or
// an obsolete launch cannot be followed, even if we know the new owner.
func (s *SandboxService) ServeForward(w http.ResponseWriter, r *http.Request, id string) {
	for _, key := range []string{link.PoolHeader, link.OwnerHeader, link.ConnectionHeader} {
		if len(r.Header.Values(key)) != 1 || r.Header.Get(key) == "" {
			http.Error(w, "missing expectation", http.StatusBadRequest)
			return
		}
	}
	binding := r.Header.Get(link.BindingHeader)
	if r.Header.Get(link.PoolHeader) != s.cfg.Pool.ID || !s.currentRunner(r.Context(), id, binding) {
		link.StreamError(w, link.ErrRelocate)
		return
	}
	link.ServeStream(s.workCtx, w, r, binding, func(open link.OpenRequest) (net.Conn, error) {
		route, ok := s.store.RunnerRoutes().Lookup(r.Context(), s.cfg.Pool.ID, id, binding)
		if !ok || route.Origin != "" || route.Owner != r.Header.Get(link.OwnerHeader) || route.Connection != r.Header.Get(link.ConnectionHeader) {
			return nil, link.ErrRelocate
		}
		open.Connection = route.Connection
		stream, err := s.dispatch(r.Context(), binding, open)
		// Unlike local discovery, a forward already names the exact WSS.
		// Its absence before opening the stream invalidates that expectation.
		if err == link.ErrOffline {
			return nil, link.ErrRelocate
		}
		return stream, err
	})
}

func (s *SandboxService) dispatch(ctx context.Context, binding string, open link.OpenRequest) (net.Conn, error) {
	log.Debug().Str("operation", open.Operation).Str("connection", open.Connection).Msg("Gateway holder received service request")
	return s.runners.Request(ctx, binding, open)
}
