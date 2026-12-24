// Package mcptest provides an in-memory artifact MCP namespace owner for tests
// that need a token without a real session or sandbox.
package mcptest

import (
	"sync"

	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type scopes struct {
	mu     sync.Mutex
	tokens map[string]string
}

var byHost sync.Map // *mcp.Host -> *scopes

func scopesFor(h *mcp.Host) *scopes {
	if v, ok := byHost.Load(h); ok {
		return v.(*scopes)
	}
	v, loaded := byHost.LoadOrStore(h, &scopes{tokens: map[string]string{}})
	s := v.(*scopes)
	if !loaded {
		h.AddScopeSource(s.resolve)
	}
	return s
}

func (s *scopes) resolve(sessionID string) (string, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, ok := s.tokens[sessionID]
	return tok, ok, ok
}

// Grant makes sessionID a live namespace on h and returns a fresh token.
func Grant(h *mcp.Host, sessionID string) string {
	s := scopesFor(h)
	tok := mcp.NewToken()
	s.mu.Lock()
	s.tokens[sessionID] = tok
	s.mu.Unlock()
	return tok
}

// End ends sessionID's namespace on h and releases the host's state for it.
func End(h *mcp.Host, sessionID string) {
	s := scopesFor(h)
	s.mu.Lock()
	delete(s.tokens, sessionID)
	s.mu.Unlock()
	h.ReleaseSession(sessionID, "test")
}

// NewHost installs the selected catalog on a transport with an optional store.
func NewHost(store toolregistry.ArtifactStore) *mcp.Host {
	h := mcp.NewTransport()
	if store != nil {
		h.BindArtifactStore(store)
	}
	if err := h.InstallTools(h.ToolInputs()); err != nil {
		panic(err)
	}
	return h
}
