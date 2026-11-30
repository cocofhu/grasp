package service

import "backend/internal/provider"

// NoteToolsGeneration records the MCP tool-list generation the platform sent
// with a connect or chat frame. A session opened before any announcement
// adopts the first one instead of being replaced for it.
func (b *Bridge) NoteToolsGeneration(gen int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.toolsGen = gen
	if b.sessToolsGen < 0 {
		b.sessToolsGen = gen
	}
}

func loadsToolsAtStart(sess provider.Session) bool {
	l, ok := sess.(provider.StartupToolLoader)
	return ok && l.LoadsToolsAtStart()
}
