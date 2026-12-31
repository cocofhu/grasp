package provider

import (
	"context"
	"encoding/json"
)

// PlatformTool is the public part of a Runner tool. The catalog describes
// discovery only. It never carries the endpoint or authorizes execution.
type PlatformTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// PlatformCall belongs to one prompt, including its steers. It returns an
// MCP result, or nil if this prompt no longer has a live Runner binding.
type PlatformCall func(name string, arguments json.RawMessage) json.RawMessage

type platformKey struct{}

func WithPlatformCall(ctx context.Context, call PlatformCall) context.Context {
	return context.WithValue(ctx, platformKey{}, call)
}

func PromptTools(ctx context.Context) PlatformCall {
	call, _ := ctx.Value(platformKey{}).(PlatformCall)
	return call
}
