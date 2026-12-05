package mcp

import "github.com/cocofhu/grasp/internal/prompts"

// text renders a catalog entry in the language of the Agent running runID.
func (h *Host) text(runID string, key prompts.Key, args prompts.Args) string {
	return prompts.Text(h.ActiveLanguage(runID), key, args)
}

// message renders err in the language of the Agent running runID.
func (h *Host) message(runID string, err error) string {
	return prompts.Message(h.ActiveLanguage(runID), err)
}
