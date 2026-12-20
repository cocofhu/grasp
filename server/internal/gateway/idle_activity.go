package gateway

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/cocofhu/grasp/link"
)

// RuntimeActivity includes all executing or queued turns. Project runtimes
// also count terminal commands and detached services in their workspaces.
// Failure is deliberately unknown (an error), never evidence of inactivity.
func (s *Sandbox) RuntimeActivity(ctx context.Context) (bool, error) {
	if s.mgr == nil || s.mgr.gw == nil || s.mgr.gw.services == nil {
		return false, link.ErrOffline
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, _, err := s.mgr.gw.resolveID(s.ID)
	if err != nil {
		return false, err
	}
	return client.services.Activity(ctx, s.runtimeBinding)
}

func (g *GatewayClient) Activity(ctx context.Context, binding string) (bool, error) {
	stream, err := g.guests.Request(ctx, binding, link.Target{Service: link.Activity})
	if err != nil {
		return false, err
	}
	defer func() { _ = stream.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	var state [1]byte
	if _, err = io.ReadFull(stream, state[:]); err != nil {
		return false, err
	}
	if state[0] > 1 {
		return false, errors.New("invalid runtime activity")
	}
	return state[0] == 1, nil
}
