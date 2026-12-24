package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

const (
	booleanTextTrue = "true"
)

// runTool enforces session grants before dispatching the built-in tool.
func (h *Host) runTool(ctx context.Context, sessionID, token, name string, args map[string]any) (string, bool) {
	tool, ok := h.tools.Lookup(toolapi.ToolName(name))
	if !ok {
		return "unknown tool: " + name, true
	}
	if !h.authorize(sessionID, token) || !h.sessionToolAllowed(sessionID, name) {
		return h.toolDeniedMsg(sessionID, name), true
	}
	if err := ctx.Err(); err != nil {
		return err.Error(), true
	}
	return tool.Call(ctx, toolapi.Invocation{SessionID: sessionID, Token: token, Arguments: args})
}

// sessionToolAllowed gates a tool by the active Agent's capabilities.
func (h *Host) sessionToolAllowed(sessionID, tool string) bool {
	return toolAllowed(h.ActiveCaps(sessionID), tool)
}

// parseQuestions coerces the loosely-typed ask_question arguments into
// structured ReactQuestions. Missing ids are filled positionally so the UI can
// key/answer them; options accept either {id,label} objects or bare strings.
func parseQuestions(v any) []message.ReactQuestion {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]message.ReactQuestion, 0, len(raw))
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
		q := message.ReactQuestion{
			ID:            firstNonEmpty(asString(m["id"]), "q"+strconv.Itoa(qi+1)),
			Prompt:        prompt,
			AllowMultiple: asBool(m["allowMultiple"]),
		}
		if opts, ok := m["options"].([]any); ok {
			appendQuestionOptions(&q, opts)
		}
		out = append(out, q)
	}
	return out
}

func appendQuestionOptions(q *message.ReactQuestion, opts []any) {
	recommendedSeen := false
	for oi, o := range opts {
		var opt message.ReactOption
		switch ov := o.(type) {
		case string:
			opt = message.ReactOption{Label: ov}
		case map[string]any:
			opt = message.ReactOption{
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

// parseForms coerces ask_form arguments into ReactForm(s). Accepts either
// top-level fields[] (one form) or forms[] of {title?, fields[]}. Type is
// text|url only (default text). Each field requires name+label.
func parseForms(args map[string]any) []message.ReactForm {
	if args == nil {
		return nil
	}
	if raw, ok := args["forms"].([]any); ok && len(raw) > 0 {
		out := make([]message.ReactForm, 0, len(raw))
		for _, item := range raw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			f := message.ReactForm{Title: strings.TrimSpace(asString(m["title"]))}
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
	return []message.ReactForm{{
		Title:  strings.TrimSpace(asString(args["title"])),
		Fields: fields,
	}}
}

func parseFormFields(v any) []message.ReactFormField {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]message.ReactFormField, 0, len(raw))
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
		typ := message.FormFieldType(strings.ToLower(strings.TrimSpace(asString(m["type"]))))
		switch typ {
		case message.FormFieldTypeUnset, message.FormFieldTypeText:
			typ = message.FormFieldTypeText
		case message.FormFieldTypeURL:
			// ok
		default:
			continue // reject password and other types
		}
		why := strings.TrimSpace(asString(m["why"]))
		if why == "" {
			why = strings.TrimSpace(asString(m["reason"]))
		}
		out = append(out, message.ReactFormField{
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

// UseNumber has already checked JSON syntax. Shift the decimal point only
// when the result is an exact integer. Never round through float64 or
// allocate a buffer proportional to an untrusted exponent.
func exactJSONInt(n json.Number) (int, error) {
	raw := n.String()
	if !strings.ContainsAny(raw, ".eE") {
		return strconv.Atoi(raw)
	}

	mantissa, exponent := raw, "0"
	if i := strings.IndexAny(raw, "eE"); i >= 0 {
		mantissa, exponent = raw[:i], raw[i+1:]
	}
	unsigned, negative := strings.CutPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(unsigned, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, nil
	}

	// At the minimum exponent the last nonzero digit is in the units
	// position. Bound further shifts by the width of a signed integer.
	significant := strings.TrimRight(digits, "0")
	minExponent := len(fraction) - (len(digits) - len(significant))
	const maxDigits = len("9223372036854775807")
	exp, err := strconv.Atoi(exponent)
	if err != nil || exp < minExponent || exp > minExponent+maxDigits-len(significant) {
		return 0, strconv.ErrRange
	}
	digits = significant + strings.Repeat("0", exp-minExponent)
	if negative {
		digits = "-" + digits
	}
	return strconv.Atoi(digits)
}

// Only an omitted argument selects the default. The wire decoder uses
// json.Number so a fractional value cannot be rounded into a valid limit.
func historyLimit(args map[string]any) (int, bool) {
	value, present := args[string(historyArgLimit)]
	if !present {
		return 20, true
	}
	var limit int
	switch n := value.(type) {
	case json.Number:
		i, err := exactJSONInt(n)
		if err != nil {
			return 0, false
		}
		limit = i
	case float64:
		if n < 1 || n > 50 || float64(int(n)) != n {
			return 0, false
		}
		limit = int(n)
	case int:
		limit = n
	default:
		return 0, false
	}
	return limit, limit >= 1 && limit <= 50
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
