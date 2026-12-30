package acp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

type platformKey struct{}
type endpointKey struct{}

// PlatformToken discloses its value only to the Runner on a private Turn stream.
type PlatformToken interface{ ForRunner() string }

func WithPlatformToken(ctx context.Context, token PlatformToken) context.Context {
	return context.WithValue(ctx, platformKey{}, token)
}

func WithPlatformEndpoint(ctx context.Context, endpoint string) context.Context {
	return context.WithValue(ctx, endpointKey{}, endpoint)
}

func platformHeaders(ctx context.Context, uri string, headers http.Header) {
	if !strings.HasPrefix(uri, link.TurnStartPath+"?") {
		return
	}
	endpoint, authorization := platformGrant(ctx)
	if endpoint != "" {
		headers.Set("X-Grasp-Platform-Endpoint", endpoint)
		headers.Set("X-Grasp-Platform-Authorization", authorization)
	}
}

func platformGrant(ctx context.Context) (string, string) {
	token, _ := ctx.Value(platformKey{}).(PlatformToken)
	endpoint, _ := ctx.Value(endpointKey{}).(string)
	if token == nil || endpoint == "" {
		return "", ""
	}
	return endpoint, "Bearer " + token.ForRunner()
}

// sendNextTurn binds fresh authority to just this command. Never replay
// an uncertain write on another connection. Observe the original ID.
func (c *ACPClient) sendNextTurn(ctx context.Context, msg map[string]any) error {
	command, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	endpoint, authorization := platformGrant(ctx)
	frame, err := json.Marshal(link.NextTurn{Command: command, Endpoint: endpoint, Authorization: authorization})
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil || !c.connected || !c.reuseAccepted.Load() || ctx.Err() != nil {
		return ErrResumePending
	}
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()
	return c.conn.WriteMessage(websocket.BinaryMessage, frame)
}
