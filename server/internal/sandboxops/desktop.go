package sandboxops

import (
	"context"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Desktop carries desktop calls over the resident's existing ACP connection.
type Desktop struct {
	Connect func(context.Context, uint) (host string, port int, password string, err error)
}

func (d Desktop) Status(ctx context.Context, id uint) (sandbox.DesktopStatus, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return sandbox.DesktopStatus{}, err
	}
	return sandbox.GetDesktopStatus(ctx, host, port, password)
}

func (d Desktop) SetControl(ctx context.Context, id uint, holder, client string) (sandbox.DesktopStatus, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return sandbox.DesktopStatus{}, err
	}
	return sandbox.SetDesktopControl(ctx, host, port, password, holder, client)
}

func (d Desktop) SetClipboard(ctx context.Context, id uint, session *sandbox.BridgeSession, text string) (sandbox.DesktopClipboardState, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return sandbox.DesktopClipboardState{}, err
	}
	return session.SetDesktopClipboard(ctx, host, port, password, text)
}

func (d Desktop) ClipboardState(ctx context.Context, id uint, session *sandbox.BridgeSession, after sandbox.DesktopClipboardState) (sandbox.DesktopClipboardState, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return sandbox.DesktopClipboardState{}, err
	}
	return session.GetDesktopClipboardState(ctx, host, port, password, after)
}
