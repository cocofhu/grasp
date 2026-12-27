package service

import (
	"context"
	"net"
	"net/http"
	"net/url"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// ServeStream is the only entry allowed to select a remote destination.
func (s *SandboxService) ServeStream(w http.ResponseWriter, r *http.Request, id string) {
	for _, key := range []string{link.PoolHeader, link.OwnerHeader, link.ConnectionHeader} {
		if len(r.Header.Values(key)) != 0 {
			http.Error(w, "unexpected forward", http.StatusBadRequest)
			return
		}
	}
	token := r.Header.Get(link.BindingHeader)
	binding := s.verifiedRunner(r.Context(), id, token, false)
	if s.workCtx.Err() != nil || binding == "" {
		link.StreamError(w, link.ErrOffline)
		return
	}
	link.ServeStream(s.workCtx, w, r, token, func(open link.OpenRequest) (net.Conn, error) {
		if binding != token && open.Service != link.SSH {
			return nil, link.ErrOffline
		}
		route, ok := s.store.RunnerRoutes().Lookup(r.Context(), s.cfg.Pool.ID, id, binding)
		if !ok {
			return nil, link.ErrOffline
		}
		open.Connection = route.Connection
		log.Debug().Str("operation", open.Operation).Str("connection", open.Connection).Bool("forward", route.Origin != "").Msg("Gateway received service request")
		if route.Origin == "" {
			return s.dispatch(r.Context(), binding, token, open)
		}
		tr := s.cfg.PeerTransport
		if tr == nil {
			tr = &http.Transport{DialContext: (&net.Dialer{}).DialContext}
		}
		endpoint := route.Origin + "/api/v1/sandboxes/" + url.PathEscape(id) + link.ForwardSuffix
		return link.DialForward(r.Context(), tr, endpoint, s.cfg.Pool.Secret, token, open, s.cfg.Pool.ID, route.Owner)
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
	token := r.Header.Get(link.BindingHeader)
	binding := s.verifiedRunner(r.Context(), id, token, false)
	if r.Header.Get(link.PoolHeader) != s.cfg.Pool.ID || binding == "" {
		link.StreamError(w, link.ErrRelocate)
		return
	}
	link.ServeStream(s.workCtx, w, r, token, func(open link.OpenRequest) (net.Conn, error) {
		if binding != token && open.Service != link.SSH {
			return nil, link.ErrOffline
		}
		route, ok := s.store.RunnerRoutes().Lookup(r.Context(), s.cfg.Pool.ID, id, binding)
		if !ok || route.Origin != "" || route.Owner != r.Header.Get(link.OwnerHeader) || route.Connection != r.Header.Get(link.ConnectionHeader) {
			return nil, link.ErrRelocate
		}
		open.Connection = route.Connection
		stream, err := s.dispatch(r.Context(), binding, token, open)
		// Unlike local discovery, a forward already names the exact WSS.
		// Its absence before opening the stream invalidates that expectation.
		if err == link.ErrOffline {
			return nil, link.ErrRelocate
		}
		return stream, err
	})
}

func (s *SandboxService) dispatch(ctx context.Context, binding, token string, open link.OpenRequest) (net.Conn, error) {
	log.Debug().Str("operation", open.Operation).Str("connection", open.Connection).Msg("Gateway holder received service request")
	return s.runners.Request(context.WithValue(ctx, runnerOpenToken{}, token), binding, open)
}
