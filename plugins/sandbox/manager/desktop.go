package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Desktop carries desktop calls over the resident's existing ACP connection.
type Desktop struct {
	Connect func(context.Context, uint) (host string, port int, password string, err error)
}

func (d Desktop) Status(ctx context.Context, id uint) (gateway.DesktopStatus, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return gateway.DesktopStatus{}, err
	}
	return gateway.GetDesktopStatus(ctx, host, port, password)
}

func (d Desktop) SetControl(ctx context.Context, id uint, holder, client string) (gateway.DesktopStatus, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return gateway.DesktopStatus{}, err
	}
	return gateway.SetDesktopControl(ctx, host, port, password, holder, client)
}

func (d Desktop) SetClipboard(ctx context.Context, id uint, session *gateway.BridgeSession, text string) (gateway.DesktopClipboardState, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return gateway.DesktopClipboardState{}, err
	}
	return session.SetDesktopClipboard(ctx, host, port, password, text)
}

func (d Desktop) ClipboardState(ctx context.Context, id uint, session *gateway.BridgeSession, after gateway.DesktopClipboardState) (gateway.DesktopClipboardState, error) {
	host, port, password, err := d.Connect(ctx, id)
	if err != nil {
		return gateway.DesktopClipboardState{}, err
	}
	return session.GetDesktopClipboardState(ctx, host, port, password, after)
}
