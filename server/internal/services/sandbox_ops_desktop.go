package services

import (
	"context"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// DesktopStatus proxies the sandbox desktop status.
func (s *SandboxService) DesktopStatus(ctx context.Context, id uint) (sandbox.DesktopStatus, error) {
	return s.desktop().Status(ctx, id)
}

// SetDesktopControl takes or returns control of the desktop for one viewer.
func (s *SandboxService) SetDesktopControl(ctx context.Context, id uint, holder, client string) (sandbox.DesktopStatus, error) {
	return s.desktop().SetControl(ctx, id, holder, client)
}

// SetDesktopClipboard sends text on the existing sandbox session channel.
func (s *SandboxService) SetDesktopClipboard(ctx context.Context, id uint, session *sandbox.BridgeSession, text string) (sandbox.DesktopClipboardState, error) {
	return s.desktop().SetClipboard(ctx, id, session, text)
}

// DesktopClipboardState reads ownership metadata on the sandbox session channel.
func (s *SandboxService) DesktopClipboardState(ctx context.Context, id uint, session *sandbox.BridgeSession, after sandbox.DesktopClipboardState) (sandbox.DesktopClipboardState, error) {
	return s.desktop().ClipboardState(ctx, id, session, after)
}

func (s *SandboxService) desktop() sandboxops.Desktop {
	return sandboxops.Desktop{Connect: s.acpConnection}
}
