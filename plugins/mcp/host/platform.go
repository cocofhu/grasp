package mcp

import (
	"context"
	"errors"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

// PlatformSource resolves only the presented turn. The Host never retrieves
// a stored bearer and never substitutes a newer grant for a delayed call.
type PlatformSource func(context.Context, string, string) (context.Context, *grantsapi.AgentCapabilities, error)

func (h *Host) BindPlatform(source PlatformSource) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if source == nil || h.platform != nil {
		return errors.New("invalid or duplicate platform authorization source")
	}
	h.platform = source
	return nil
}

type permission struct {
	ctx        context.Context
	caps       *grantsapi.AgentCapabilities
	restricted bool
	platform   bool
}

// The installed diagnostic tool namespaces have their own restricted grants.
// A denial by the owner is final. No conversation grant is cached in the Host.
func (h *Host) access(ctx context.Context, id, token string, tools bool) (permission, string) {
	scope := h.resolveScope(id)
	if scope.owned {
		if isRunner(ctx) {
			return permission{}, scopeUnknown
		}
		if why := scope.check(token); why != "" {
			return permission{}, why
		}
		if !tools {
			return permission{ctx: ctx, restricted: scope.restricted}, ""
		}
		// Project discovery requires a verified turn, even if a local
		// namespace happens to have the same ID and grant name.
		caps := h.ActiveCaps(id).WithoutHandoffTargets()
		return permission{ctx: ctx, caps: caps, restricted: scope.restricted}, ""
	}
	h.mu.RLock()
	verify := h.platform
	h.mu.RUnlock()
	if verify == nil {
		return permission{}, scopeUnknown
	}
	bound, caps, err := verify(ctx, id, token)
	if err != nil || bound == nil || caps == nil {
		return permission{}, tokenMismatch
	}
	if isRunner(ctx) {
		caps = runnerCapabilities(caps)
	}
	return permission{ctx: bound, caps: caps, platform: true}, ""
}

func (h *Host) RequireTool(ctx context.Context, id, token, name string) error {
	p, reason := h.access(ctx, id, token, true)
	if reason != "" || !p.caps.HasTool(name) {
		return ErrUnauthorized
	}
	return nil
}

type runnerKey struct{}

// RunnerContext selects the turn-only transport before any namespace lookup.
// No request header can opt into a diagnostic or browser namespace.
func RunnerContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, runnerKey{}, true)
}

func isRunner(ctx context.Context) bool {
	return ctx.Value(runnerKey{}) == true
}

// The same ceiling applies at local discovery, refresh and invocation.
// Interaction, Chat and control operations do not use the Runner listener.
func runnerCapabilities(caps *grantsapi.AgentCapabilities) *grantsapi.AgentCapabilities {
	out := &grantsapi.AgentCapabilities{}
	for _, name := range caps.Tools {
		switch name {
		case grantsapi.ToolListHandoffTargets, string(toolNameGetHistory), string(toolNameReadReference),
			grantsapi.ToolPinArtifact, string(toolNameListArtifacts), string(toolNameReadArtifact),
			string(toolNameWriteArtifact), string(toolNameUploadImageArtifact),
			string(toolNameUploadFileArtifact), string(toolNameSendArtifact), string(toolNameSendFile):
			out.Tools = append(out.Tools, name)
		}
	}
	return out
}
