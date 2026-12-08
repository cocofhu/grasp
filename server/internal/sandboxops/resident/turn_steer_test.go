package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/soloflow"
)

type statusSteerer struct{ status sandbox.SteerStatus }

func (f statusSteerer) Steer(context.Context, uint, string, []models.PromptImage) (sandbox.SteerStatus, error) {
	return f.status, nil
}

func TestSteerSandboxTurn(t *testing.T) {
	ctx := context.Background()
	if got := soloflow.SteerSandboxTurn(ctx, struct{}{}, 1, "x", nil); got != chatsession.SteerRejected {
		t.Fatalf("backend without steer = %v", got)
	}
	steerer := statusSteerer{status: sandbox.SteerNoTurn}
	if got := soloflow.SteerSandboxTurn(ctx, steerer, 0, "x", nil); got != chatsession.SteerRejected {
		t.Fatalf("no sandbox = %v", got)
	}
	if got := soloflow.SteerSandboxTurn(ctx, steerer, 1, "x", nil); got != chatsession.SteerDeferred {
		t.Fatalf("no turn = %v", got)
	}
	svc := &SandboxService{live: map[uint]*liveSandbox{}}
	if st, err := svc.Steer(ctx, 1, "x", nil); st != sandbox.SteerNoTurn || err != nil {
		t.Fatalf("no live sandbox = %q %v", st, err)
	}
	svc.live[1] = &liveSandbox{switching: true}
	if st, _ := svc.Steer(ctx, 1, "x", nil); st != sandbox.SteerNoTurn {
		t.Fatalf("switching sandbox = %q", st)
	}
}

func TestSwitchingSandboxSkipsItsACPClient(t *testing.T) {
	const sandboxID = 23
	svc := &SandboxService{live: map[uint]*liveSandbox{
		sandboxID: {acp: &sandbox.ACPClient{}, switching: true},
	}}
	if svc.SupportsSteer(sandboxID) {
		t.Fatal("switching sandbox reported steer capability")
	}
	status, err := svc.Steer(t.Context(), sandboxID, "fixture", nil)
	if status != sandbox.SteerNoTurn || err != nil {
		t.Fatalf("switching sandbox = %q, %v", status, err)
	}
}
