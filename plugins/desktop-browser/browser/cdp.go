package browser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sync"

	"github.com/gorilla/websocket"
)

// Chromium checks Host on both requests. This address is never dialed.
const (
	cdpHost            = "127.0.0.1:9222"
	cdpWebSocketScheme = "ws"
)

var browserPath = regexp.MustCompile(`^/devtools/browser/[A-Za-z0-9_-]+$`)

type browserDialer func(context.Context) (net.Conn, error)

func (s *Service) browserDial(launch desktopLaunch) browserDialer {
	return func(ctx context.Context) (net.Conn, error) {
		return s.sbx.OpenBrowser(ctx, launch.name, launch.binding)
	}
}

// Use a single round trip, without environment proxies, redirects or idle
// connections. Only the browser path from discovery survives the response.
func (dial browserDialer) discover(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+cdpHost+"/json/version", nil)
	if err != nil {
		return "", err
	}
	transport := http.Transport{
		DisableKeepAlives: true,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			// A Transport may detach its dial context from the request.
			return dial(ctx)
		},
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var version struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&version) != nil {
		return "", errors.New("invalid CDP discovery response")
	}
	u, err := url.Parse(version.WebSocketURL)
	if err != nil || u.Scheme != cdpWebSocketScheme || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || !browserPath.MatchString(u.EscapedPath()) {
		return "", errors.New("invalid CDP browser path")
	}
	return u.Path, nil
}

func (dial browserDialer) connect(ctx context.Context) (*websocket.Conn, error) {
	path, err := dial.discover(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	// Cancellation must also interrupt an upgrade blocked on the peer.
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	d := websocket.Dialer{NetDialContext: func(context.Context, string, string) (net.Conn, error) {
		return stream, nil
	}}
	ws, _, err := d.DialContext(ctx, cdpWebSocketScheme+"://"+cdpHost+path, nil)
	interrupted := !stop()
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	if interrupted || ctx.Err() != nil {
		_ = ws.Close()
		return nil, ctx.Err()
	}
	return ws, nil
}

// probeTabCreate asks Chromium to allocate a hidden target. A hidden target has
// no tab or window and Chromium disposes it when this CDP connection closes.
func (dial browserDialer) probeTabCreate(ctx context.Context) bool {
	conn, err := dial.connect(ctx)
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := conn.WriteJSON(map[string]any{"id": 1, "method": "Target.createTarget",
		"params": map[string]any{"url": "about:blank", "background": true, "hidden": true}}); err != nil {
		return false
	}
	var reply struct {
		ID     int
		Result struct{ TargetID string }
	}
	return conn.ReadJSON(&reply) == nil && reply.ID == 1 && reply.Result.TargetID != ""
}

// Rod may send concurrent commands. Release the named stream on either
// transport error, including when the desktop currently has no viewer.
type cdpSocket struct {
	*websocket.Conn
	write sync.Mutex
}

func (c *cdpSocket) Send(data []byte) error {
	c.write.Lock()
	defer c.write.Unlock()
	err := c.WriteMessage(websocket.TextMessage, data)
	if err != nil {
		_ = c.Close()
	}
	return err
}

func (c *cdpSocket) Read() ([]byte, error) {
	_, data, err := c.ReadMessage()
	if err != nil {
		_ = c.Close()
	}
	return data, err
}
