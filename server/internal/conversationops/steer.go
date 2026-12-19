package conversationops

import (
	"context"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// turnSteerer is a chat backend that can add input to a sandbox's running
// turn. Backends without it steer by interrupting.
type turnSteerer interface {
	Steer(ctx context.Context, id uint, text string, images []models.PromptImage) (sandbox.SteerStatus, error)
}

// SteerSandboxTurn delivers text into the sandbox's running turn and maps the
// bridge's answer onto the chatsession contract.
func SteerSandboxTurn(ctx context.Context, backend any, id uint, text string, images []models.PromptImage) chatsession.SteerResult {
	return steerSandboxTurn(ctx, backend, id, text, images, nil)
}

func steerSandboxTurn(ctx context.Context, backend any, id uint, text string, images []models.PromptImage, claim func() bool) chatsession.SteerResult {
	st, ok := backend.(turnSteerer)
	if !ok || id == 0 {
		return chatsession.SteerRejected
	}
	if claim != nil && !claim() {
		return chatsession.SteerDeferred
	}
	return runtime.SteerResult(st.Steer(ctx, id, text, images))
}
