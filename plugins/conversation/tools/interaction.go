package tools

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/api/interaction"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
)

func (in Inputs) askQuestion(ctx context.Context, call toolapi.Invocation) (string, bool) {
	questions := parseQuestions(call.Arguments["questions"])
	if len(questions) == 0 {
		return i18n.Text(i18n.EN, conversationmsg.ToolAskQuestionInvalid, nil), true
	}
	if in.StoreInteraction == nil {
		return "ask_question failed: conversation unavailable", true
	}
	if err := in.StoreInteraction(ctx, call.SessionID, call.Token, questions, nil); err != nil {
		return "ask_question failed: " + err.Error(), true
	}
	return i18n.Text(i18n.EN, conversationmsg.ToolAskQuestionOk, i18n.Args{"Count": len(questions)}), false
}

func (in Inputs) askForm(ctx context.Context, call toolapi.Invocation) (string, bool) {
	forms := parseForms(call.Arguments)
	if len(forms) == 0 {
		return i18n.Text(i18n.EN, conversationmsg.ToolAskFormInvalid, nil), true
	}
	if in.StoreInteraction == nil {
		return "ask_form failed: conversation unavailable", true
	}
	if err := in.StoreInteraction(ctx, call.SessionID, call.Token, nil, forms); err != nil {
		return "ask_form failed: " + err.Error(), true
	}
	fields := 0
	for _, form := range forms {
		fields += len(form.Fields)
	}
	return i18n.Text(i18n.EN, conversationmsg.ToolAskFormOk, i18n.Args{"Fields": fields}), false
}

// Reserve explicit IDs, including those after an omitted ID. Only missing
// IDs may be reassigned. Each question has its own option namespace.
func fillIDs[T any](items []T, prefix string, key func(*T) *string) bool {
	used := make(map[string]bool, len(items))
	for i := range items {
		id := *key(&items[i])
		if id != "" {
			if used[id] {
				return false
			}
			used[id] = true
		}
	}
	next := 1
	for i := range items {
		id := key(&items[i])
		if *id != "" {
			continue
		}
		next = max(next, i+1)
		for {
			candidate := prefix + strconv.Itoa(next)
			next++
			if !used[candidate] {
				*id = candidate
				break
			}
		}
	}
	return true
}

// parseQuestions coerces the loosely-typed ask_question arguments into
// structured ReactQuestions. Missing ids are filled positionally so the UI can
// key/answer them; options accept either {id,label} objects or bare strings.
func parseQuestions(v any) []interaction.ReactQuestion {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]interaction.ReactQuestion, 0, len(raw))
	for _, item := range raw {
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
		q := interaction.ReactQuestion{
			ID:            asString(m["id"]),
			Prompt:        prompt,
			AllowMultiple: asBool(m["allowMultiple"]),
		}
		if opts, supplied := m["options"]; supplied && !parseQuestionOptions(&q, opts) {
			return nil
		}
		out = append(out, q)
	}
	if !fillIDs(out, "q", func(q *interaction.ReactQuestion) *string { return &q.ID }) {
		return nil
	}
	return out
}

// An explicitly supplied list must be usable in full. Dropping a malformed
// choice would change what the user can answer.
func parseQuestionOptions(q *interaction.ReactQuestion, raw any) bool {
	opts, ok := raw.([]any)
	if !ok || len(opts) == 0 {
		return false
	}
	recommendedSeen := false
	for _, o := range opts {
		var opt interaction.ReactOption
		switch ov := o.(type) {
		case string:
			opt = interaction.ReactOption{Label: ov}
		case map[string]any:
			label, _ := ov["label"].(string)
			value, _ := ov["value"].(string)
			opt = interaction.ReactOption{
				ID:          asString(ov["id"]),
				Label:       firstNonEmpty(label, value),
				Recommended: asBool(ov["recommended"]),
				DemoHtml:    asString(ov["demoHtml"]),
			}
		default:
			return false
		}
		if strings.TrimSpace(opt.Label) == "" {
			return false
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
	return fillIDs(q.Options, "o", func(o *interaction.ReactOption) *string { return &o.ID })
}

// parseForms coerces ask_form arguments into ReactForm(s). Accepts either
// top-level fields[] (one form) or forms[] of {title?, fields[]}. Type is
// text|url only (default text). Each field requires name+label.
func parseForms(args map[string]any) []interaction.ReactForm {
	if args == nil {
		return nil
	}
	if raw, ok := args["forms"].([]any); ok && len(raw) > 0 {
		out := make([]interaction.ReactForm, 0, len(raw))
		for _, item := range raw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			f := interaction.ReactForm{Title: strings.TrimSpace(asString(m["title"]))}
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
	return []interaction.ReactForm{{
		Title:  strings.TrimSpace(asString(args["title"])),
		Fields: fields,
	}}
}

func parseFormFields(v any) []interaction.ReactFormField {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]interaction.ReactFormField, 0, len(raw))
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
		typ := interaction.FormFieldType(strings.ToLower(strings.TrimSpace(asString(m["type"]))))
		switch typ {
		case interaction.FormFieldTypeUnset, interaction.FormFieldTypeText:
			typ = interaction.FormFieldTypeText
		case interaction.FormFieldTypeURL:
			// ok
		default:
			continue // reject password and other types
		}
		why := strings.TrimSpace(asString(m["why"]))
		if why == "" {
			why = strings.TrimSpace(asString(m["reason"]))
		}
		out = append(out, interaction.ReactFormField{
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
		const jsonTrue, numericTrue = "true", "1"
		return b == jsonTrue || b == numericTrue
	default:
		return false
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
