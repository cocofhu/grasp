package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/turnqueue"
)

// turnSteerer is a chat backend that can add input to a sandbox's running
// turn. Backends without it steer by interrupting.
type turnSteerer interface {
	Steer(ctx context.Context, id uint, text string, images []models.PromptImage) (gateway.SteerStatus, error)
}

func (s *Service) steerSandboxTurn(ctx context.Context, sessionID string, id uint, text string, images []models.PromptImage, claim func() bool) turnqueue.SteerResult {
	st, _ := s.chat.(turnSteerer)
	if s.env != nil && s.chat == nil {
		client := s.env.SessionClient(sessionID)
		if client == nil {
			return turnqueue.SteerDeferred
		}
		st = sessionSteerer{client}
	}
	if st == nil || id == 0 {
		return turnqueue.SteerRejected
	}
	if claim != nil && !claim() {
		return turnqueue.SteerDeferred
	}
	return runtime.SteerResult(st.Steer(ctx, id, text, images))
}
