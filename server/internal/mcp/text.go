package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// text renders a catalog entry in the language of the Agent running runID.
func (h *Host) text(runID string, key prompts.Key, args prompts.Args) string {
	return prompts.Text(h.ActiveLanguage(runID), key, args)
}

// message renders err in the language of the Agent running runID.
func (h *Host) message(runID string, err error) string {
	return prompts.Message(h.ActiveLanguage(runID), err)
}

func trunc(l lang.Tag, s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + prompts.Text(l, prompts.McpTruncated, prompts.Args{"Runes": len(r)})
}

// truncJSON marshals v to compact JSON then truncates it.
func truncJSON(l lang.Tag, v any, max int) string {
	b, err := json.Marshal(v)
	if err != nil {
		return trunc(l, fmt.Sprint(v), max)
	}
	return trunc(l, string(b), max)
}
