package resident

import (
	"context"

	"github.com/cocofhu/grasp/internal/shutdown"
)

// Sweeper owns recurring recovery cleanup and idle sandbox reconciliation.
type Sweeper struct {
	service *Service
	loop    shutdown.Loop
}

func NewSweeper(service *Service) *Sweeper { return &Sweeper{service: service} }

func (s *Sweeper) Start(ctx context.Context) { s.loop.Start(ctx, s.service.RunSweeper) }

func (s *Sweeper) Stop() { s.loop.Stop() }
