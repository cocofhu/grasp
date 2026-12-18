package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
)

const (
	booleanTextTrue = "true"
)

// runTool dispatches a single built-in MCP tool call and returns its result
// text plus an error flag (callTool wraps this into a JSON-RPC response and
// records the trace). Splitting dispatch from transport keeps every tool's
// in/out observable in one place.
func (h *Host) runTool(runID, token, name string, args map[string]any) (string, bool) {
	tool, ok := h.tools.Lookup(toolapi.ToolName(name))
	if !ok {
		return "unknown tool: " + name, true
	}
	if !h.authorize(runID, token) || !h.nodeToolAllowed(runID, name) {
		return h.toolDeniedMsg(runID, name), true
	}
	return tool.Call(context.Background(), toolapi.Invocation{RunID: runID, Token: token, Arguments: args})
}

// nodeToolAllowed gates a tool by the active Agent's capabilities.
func (h *Host) nodeToolAllowed(runID, tool string) bool {
	return toolAllowed(h.ActiveCaps(runID), tool)
}

// parseQuestions coerces the loosely-typed ask_question arguments into
// structured ReactQuestions. Missing ids are filled positionally so the UI can
// key/answer them; options accept either {id,label} objects or bare strings.
func parseQuestions(v any) []models.ReactQuestion {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]models.ReactQuestion, 0, len(raw))
	for qi, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		prompt := asString(m["prompt"])
		if prompt == "" {
			prompt = asString(m["text"])
		}
		if prompt == "" {
			continue
		}
		q := models.ReactQuestion{
			ID:            firstNonEmpty(asString(m["id"]), "q"+strconv.Itoa(qi+1)),
			Prompt:        prompt,
			AllowMultiple: asBool(m["allowMultiple"]),
		}
		if opts, ok := m["options"].([]any); ok {
			recommendedSeen := false
			for oi, o := range opts {
				var opt models.ReactOption
				switch ov := o.(type) {
				case string:
					opt = models.ReactOption{Label: ov}
				case map[string]any:
					opt = models.ReactOption{
						ID:          asString(ov["id"]),
						Label:       firstNonEmpty(asString(ov["label"]), asString(ov["value"])),
						Recommended: asBool(ov["recommended"]),
						DemoHtml:    asString(ov["demoHtml"]),
					}
				default:
					continue
				}
				if opt.Label == "" {
					continue
				}
				if opt.ID == "" {
					opt.ID = "o" + strconv.Itoa(oi+1)
				}
				// Single-select: at most one recommended (keep the first, clear
				// the rest). Multi-select: keep every recommended mark so auto
				// can select the full recommended set.
				if opt.Recommended && !q.AllowMultiple {
					if recommendedSeen {
						opt.Recommended = false
					} else {
						recommendedSeen = true
					}
				}
				q.Options = append(q.Options, opt)
			}
		}
		out = append(out, q)
	}
	return out
}

// parseForms coerces ask_form arguments into ReactForm(s). Accepts either
// top-level fields[] (one form) or forms[] of {title?, fields[]}. Type is
// text|url only (default text). Each field requires name+label.
func parseForms(args map[string]any) []models.ReactForm {
	if args == nil {
		return nil
	}
	if raw, ok := args["forms"].([]any); ok && len(raw) > 0 {
		out := make([]models.ReactForm, 0, len(raw))
		for _, item := range raw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			f := models.ReactForm{Title: strings.TrimSpace(asString(m["title"]))}
			f.Fields = parseFormFields(m["fields"])
			if len(f.Fields) == 0 {
				continue
			}
			out = append(out, f)
		}
		return out
	}
	fields := parseFormFields(args["fields"])
	if len(fields) == 0 {
		return nil
	}
	return []models.ReactForm{{
		Title:  strings.TrimSpace(asString(args["title"])),
		Fields: fields,
	}}
}

func parseFormFields(v any) []models.ReactFormField {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]models.ReactFormField, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(asString(m["name"]))
		label := strings.TrimSpace(asString(m["label"]))
		if name == "" || label == "" {
			continue
		}
		typ := models.FormFieldType(strings.ToLower(strings.TrimSpace(asString(m["type"]))))
		switch typ {
		case models.FormFieldTypeUnset, models.FormFieldTypeText:
			typ = models.FormFieldTypeText
		case models.FormFieldTypeURL:
			// ok
		default:
			continue // reject password and other types
		}
		why := strings.TrimSpace(asString(m["why"]))
		if why == "" {
			why = strings.TrimSpace(asString(m["reason"]))
		}
		out = append(out, models.ReactFormField{
			Name:        name,
			Label:       label,
			Type:        typ,
			Placeholder: strings.TrimSpace(asString(m["placeholder"])),
			Value:       asString(m["value"]),
			Required:    asBool(m["required"]),
			Why:         why,
		})
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func asBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == booleanTextTrue || b == "1"
	default:
		return false
	}
}

// asInt coerces a loosely-typed JSON number/string into an int (0 on failure).
func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	default:
		return 0
	}
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
