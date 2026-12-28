package acp

import (
	"context"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/link"
)

type platformKey struct{}
type endpointKey struct{}

// PlatformToken discloses its value only when opening the private Turn stream.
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
	token, _ := ctx.Value(platformKey{}).(PlatformToken)
	endpoint, _ := ctx.Value(endpointKey{}).(string)
	if token != nil && endpoint != "" {
		headers.Set("X-Grasp-Platform-Endpoint", endpoint)
		headers.Set("X-Grasp-Platform-Authorization", "Bearer "+token.ForRunner())
	}
}
