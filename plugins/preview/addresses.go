package preview

import (
	"context"
	"net/url"
	"strings"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/preview/internal/address"
	"github.com/cocofhu/grasp/plugins/preview/internal/origin"
)

// addressesFor selects the policy of the current allocation.
func (s *Service) addressesFor(sandboxName string) addresses {
	return s.opts.Policy.Addresses(s.previewConnection(sandboxName))
}

// Addresses returns only the registration and display operations for this Runner.
func (p *Policy) Addresses(connID string, known bool) addresses {
	return addresses{strategy: p.forConnection(connID, known)}
}

type addresses struct {
	strategy address.Exposer
}

// Bind stores the complete proxy URL as the single source of the app entry.
// A change of entry on the same port keeps the origin and its browser state.
func (a addresses) Bind(ctx context.Context, rec *previewtypes.PreviewPort, previous previewtypes.PreviewPort, path string) (entry string, degraded bool, err error) {
	entry, err = address.Entry(path)
	if err != nil {
		return "", false, err
	}
	target := address.Target{Mount: address.Mount(rec.SessionID, rec.Port), Entry: entry}
	rec.ProxyURL = pathProvider().URL(ctx, address.Binding{Strategy: address.None}, target)
	// Shared registrations require membership checks on the platform origin.
	if message.IsProjectChat(rec.SessionID) {
		rec.ExposeStrategy, rec.ExposeKey = address.StrategyNone, ""
		return entry, false, nil
	}
	if previous.SessionID == rec.SessionID && previous.SandboxName == rec.SandboxName && previous.Port == rec.Port &&
		previous.ExposeStrategy == a.strategy.Name() && origin.ValidKey(previous.ExposeKey) {
		rec.ExposeStrategy, rec.ExposeKey = previous.ExposeStrategy, previous.ExposeKey
		return entry, false, nil
	}
	binding, err := a.strategy.Bind(ctx)
	if err != nil {
		log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(rec.SessionID)).Str("sandbox_ref", apperr.DiagnosticRef(rec.SandboxName)).
			Str("strategy", a.strategy.Name()).Msg("preview bind failed, using path proxy")
		binding = address.Binding{Strategy: address.None}
		degraded = true
	}
	rec.ExposeStrategy, rec.ExposeKey = string(binding.Strategy), binding.Key
	return entry, degraded, nil
}

// DirectURL resolves the same entry against the currently configured origin.
// A stale, missing or mismatched binding never produces a standalone URL.
func (a addresses) DirectURL(ctx context.Context, rec previewtypes.PreviewPort) string {
	if _, ok := a.strategy.(address.Inbound); !ok || message.IsProjectChat(rec.SessionID) || rec.ExposeStrategy != a.strategy.Name() {
		return ""
	}
	target, ok := address.Unmount(rec.ProxyURL, rec.SessionID, rec.Port)
	if !ok {
		return ""
	}
	b := address.Binding{Strategy: address.Name(rec.ExposeStrategy), Key: rec.ExposeKey}
	return a.strategy.URL(ctx, b, target)
}

// StripPreviewMount strips only the registered mount. Preserve the escaped
// representation so an encoded slash remains distinct from a path separator.
func (s *Service) StripPreviewMount(u *url.URL, sessionID string, port int) (string, bool) {
	target, ok := address.Unmount(u.EscapedPath(), sessionID, port)
	if !ok {
		return "", false
	}
	path, err := url.PathUnescape(target.Entry)
	if err != nil {
		return "", false
	}
	u.Path, u.RawPath = path, target.Entry
	return target.Mount + "/", true
}

// MatchHost keeps invalid and retired ticket hosts away from platform routes.
func (s *Service) MatchHost(ctx context.Context, authority string) (string, bool) {
	p := s.opts.Policy
	if p != nil {
		for _, in := range p.inbounds {
			if key, claimed := in.MatchHost(ctx, authority); claimed {
				return key, true
			}
		}
	}
	return "", p.retiredTicketHost(authority)
}

// PreviewOrigin checks the host against the registration's own Runner. Two
// Pools can share a canonical origin, but never a ticket on a different base.
func (s *Service) PreviewOrigin(ctx context.Context, authority string, rec previewtypes.PreviewPort) string {
	exp := s.opts.Policy.forConnection(s.previewConnection(rec.SandboxName))
	in, ok := exp.(address.Inbound)
	if !ok || message.IsProjectChat(rec.SessionID) || rec.ExposeStrategy != exp.Name() {
		return ""
	}
	key, claimed := in.MatchHost(ctx, authority)
	if !claimed || key == "" || key != rec.ExposeKey {
		return ""
	}
	return strings.TrimSuffix(exp.URL(ctx, address.Binding{Strategy: address.Name(rec.ExposeStrategy), Key: key}, address.Target{Entry: "/"}), "/")
}
