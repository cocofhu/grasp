package gateway

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

// DialTurn bypasses the shared session listener. Its accept loop cannot
// associate the next TCP connection with a particular queue item.
func (g *GatewayClient) DialTurn(ctx context.Context, s *Sandbox, operation string) (conn net.Conn, err error) {
	started := time.Now()
	defer func() { recordDial(ctx, link.Turn, operation, started, err) }()
	client, native, err := g.resolveID(s.ID)
	if err != nil {
		return nil, err
	}
	tr, ok := client.http.Transport.(*http.Transport)
	if !ok {
		return nil, link.ErrOffline
	}
	return link.DialTurn(ctx, tr, client.controlURL+sandboxPath(native)+link.StreamSuffix, client.apiKey, s.runtimeBinding, operation)
}

func WithCompaction(ctx context.Context, generation uint64) context.Context {
	return acp.WithCompaction(ctx, generation)
}

func IsCompaction(ctx context.Context) bool { return acp.IsCompaction(ctx) }

func WithWorkerGeneration(ctx context.Context, generation string) context.Context {
	return acp.WithWorkerGeneration(ctx, generation)
}

// WithTurnOrigin preserves the selected Chat and sandbox launch across owners.
func WithTurnOrigin(ctx context.Context, chat, binding, worker string) context.Context {
	return acp.WithTurnOrigin(ctx, chat, binding, worker)
}

func TurnOperation(id string) string { return link.TurnOperation(id) }

func WithPlatformToken(ctx context.Context, token acp.PlatformToken) context.Context {
	return acp.WithPlatformToken(ctx, token)
}

func WithPlatformEndpoint(ctx context.Context, endpoint string) context.Context {
	return acp.WithPlatformEndpoint(ctx, endpoint)
}
