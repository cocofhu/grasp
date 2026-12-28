package gateway

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/cocofhu/grasp/link"
)

// GuestActivity separates Chat work and live user control from detached
// services. Only a native snapshot can preserve a running background process.
type GuestActivity struct {
	Model       bool
	Background  bool
	Interaction bool
}

// RuntimeActivity includes any process that can still modify a file backup.
func (s *Sandbox) RuntimeActivity(ctx context.Context) (bool, error) {
	state, err := s.ProbeActivity(ctx)
	return state.Model || state.Interaction || state.Background, err
}

func (s *Sandbox) ProbeActivity(ctx context.Context) (GuestActivity, error) {
	if s.mgr == nil || s.mgr.gw == nil || s.mgr.gw.services == nil {
		return GuestActivity{}, link.ErrOffline
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client, native, err := s.mgr.gw.resolveID(s.ID)
	if err != nil {
		return GuestActivity{}, err
	}
	return client.services.Activity(ctx, native, s.runtimeBinding)
}

func (g *GatewayClient) Activity(ctx context.Context, native, binding string) (GuestActivity, error) {
	stream, err := g.openService(ctx, native, binding, link.Target{Service: link.Activity})
	if err != nil {
		return GuestActivity{}, err
	}
	defer func() { _ = stream.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	return readActivity(stream)
}

func readActivity(stream io.Reader) (GuestActivity, error) {
	var state [1]byte
	if _, err := io.ReadFull(stream, state[:]); err != nil {
		return GuestActivity{}, err
	}
	switch state[0] {
	case link.ActivityIdle:
		return GuestActivity{}, nil
	case link.ActivityModel:
		return GuestActivity{Model: true}, nil
	case link.ActivityBackground:
		return GuestActivity{Background: true}, nil
	case link.ActivityInteraction:
		return GuestActivity{Interaction: true}, nil
	default:
		return GuestActivity{}, errors.New("cannot determine runtime activity")
	}
}
