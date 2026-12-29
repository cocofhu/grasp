package resident

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// DesktopStatus proxies the sandbox desktop status.
func (s *Service) DesktopStatus(ctx context.Context, id uint) (gateway.DesktopStatus, error) {
	return s.desktop().Status(ctx, id)
}

// SetDesktopControl takes or returns control of the desktop for one viewer.
func (s *Service) SetDesktopControl(ctx context.Context, id uint, holder, client string) (gateway.DesktopStatus, error) {
	// Exclude the release writer while a controller gives the user input.
	// Once acknowledged, the Runner's activity probe protects the live
	// control lease. Viewing, screenshots and returning control stay passive.
	const userControl = "user"
	if holder == userControl {
		row, err := s.Get(id)
		if err != nil {
			return gateway.DesktopStatus{}, err
		}
		reader, err := s.acquireProjectReader(ctx, id, row.Name)
		if err != nil {
			return gateway.DesktopStatus{}, err
		}
		defer reader.release()
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(reader.lifetime, cancel)
		defer stop()
		return s.desktop().SetControl(ctx, id, holder, client)
	}
	return s.desktop().SetControl(ctx, id, holder, client)
}

// SetDesktopClipboard sends text on the existing sandbox session channel.
func (s *Service) SetDesktopClipboard(ctx context.Context, id uint, session *gateway.BridgeSession, text string) (gateway.DesktopClipboardState, error) {
	return s.desktop().SetClipboard(ctx, id, session, text)
}

// DesktopClipboardState reads ownership metadata on the sandbox session channel.
func (s *Service) DesktopClipboardState(ctx context.Context, id uint, session *gateway.BridgeSession, after gateway.DesktopClipboardState) (gateway.DesktopClipboardState, error) {
	return s.desktop().ClipboardState(ctx, id, session, after)
}

func (s *Service) desktop() sandboxops.Desktop {
	return sandboxops.Desktop{Connect: s.acpConnection}
}
