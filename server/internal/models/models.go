package models

import (
	"fmt"
	"math"
	"strings"

	_ "github.com/cocofhu/grasp/internal/filestore" // registers file-backed payload serializers
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// EnvEntry is one session-scoped sandbox OS environment variable (key/value + secret flag).
// Secret only affects API/UI read masking; the DB stores plaintext for runtime injection.
type EnvEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// TokenUsage is per-turn LLM token accounting (input/output/cache).
// A nil *TokenUsage means "not reported" (UI shows —); a non-nil value — even
// when every counter is 0 — means the provider explicitly reported usage.
type TokenUsage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// LedgerRecorded marks live usage already submitted per ACP operation.
	// It is process-local: persisted totals keep their existing JSON shape.
	LedgerRecorded bool `json:"-"`
}

// Total returns input+output+cacheRead+cacheWrite.
func (u TokenUsage) Total() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Valid rejects invalid measurements rather than turning them into apparent
// zero usage or allowing negative/overflowed counters to corrupt totals.
func (u TokenUsage) Valid() bool {
	var sum int64
	for _, value := range []int64{u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens} {
		if value < 0 || value > math.MaxInt64-sum {
			return false
		}
		sum += value
	}
	return true
}

// AddTokenUsage returns dst+src component-wise. nil sources are ignored; the
// first non-nil source establishes presence (including an all-zero report).
func AddTokenUsage(dst, src *TokenUsage) *TokenUsage {
	if src == nil {
		return dst
	}
	if dst == nil {
		cp := *src
		return &cp
	}
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheWriteTokens += src.CacheWriteTokens
	dst.LedgerRecorded = dst.LedgerRecorded && src.LedgerRecorded
	return dst
}

// CloneTokenUsage returns a shallow copy, or nil when src is nil.
func CloneTokenUsage(src *TokenUsage) *TokenUsage {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

const (
	// ContextCommandNew starts a new context in the current conversation.
	ContextCommandNew = "new"
	// ContextCommandCompact schedules compaction of the current context.
	ContextCommandCompact = "compact"
)

// ReactAnnotation is one precise reference a user attached to a chat turn.
// JSONPath (structured product field), Selector (visual DOM element), and/or
// Quote (paragraph excerpt from a text selection) may be set; Note carries the
// human's instruction for that spot. Truncated marks soft-capped quotes.
// URL is the page location.href at DOM pick time (SPA navigations).
// TagName / Text / OuterHTML describe a picked DOM element so the agent can
// tell repeated components apart; they are clipped when rendered.
type ReactAnnotation struct {
	JSONPath  string `json:"jsonPath,omitempty"`
	Selector  string `json:"selector,omitempty"`
	URL       string `json:"url,omitempty"`
	Label     string `json:"label,omitempty"`
	Note      string `json:"note,omitempty"`
	Quote     string `json:"quote,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	TagName   string `json:"tagName,omitempty"`
	Text      string `json:"text,omitempty"`
	OuterHTML string `json:"outerHTML,omitempty"`
}

// Match web PICK_TEXT_MAX / PICK_HTML_MAX; clients are not trusted to clip.
const (
	annotationTextMaxRunes = 120
	annotationHTMLMaxRunes = 1024
)

func clipRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func writePickContext(l lang.Tag, b *strings.Builder, a ReactAnnotation) {
	tag := strings.TrimSpace(a.TagName)
	text := clipRunes(strings.Join(strings.Fields(a.Text), " "), annotationTextMaxRunes)
	switch {
	case tag != "" && text != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickTagText, prompts.Args{"Tag": tag, "Text": text}))
	case tag != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickTag, prompts.Args{"Tag": tag}))
	case text != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickText, prompts.Args{"Text": text}))
	}
	if html := strings.TrimSpace(a.OuterHTML); html != "" {
		html = clipRunes(strings.Join(strings.Fields(html), " "), annotationHTMLMaxRunes)
		fmt.Fprintf(b, "   HTML: %s\n", html)
	}
}

// NormalizePreviewPicks keeps only bounded DOM-pick fields from a preview chat.
func NormalizePreviewPicks(picks []ReactAnnotation, limit int) []ReactAnnotation {
	var out []ReactAnnotation
	for _, pick := range picks {
		selector := strings.TrimSpace(pick.Selector)
		if selector == "" {
			continue
		}
		out = append(out, ReactAnnotation{
			Selector:  clipRunes(selector, 1024),
			URL:       clipRunes(strings.TrimSpace(pick.URL), 2048),
			Label:     clipRunes(strings.TrimSpace(pick.Label), 1024),
			TagName:   clipRunes(strings.TrimSpace(pick.TagName), 32),
			Text:      clipRunes(strings.Join(strings.Fields(pick.Text), " "), annotationTextMaxRunes),
			OuterHTML: clipRunes(strings.TrimSpace(pick.OuterHTML), annotationHTMLMaxRunes),
		})
		if len(out) == limit {
			break
		}
	}
	return out
}

// RenderAnnotatedPrompt combines the display text and the Agent's pick
// context, in the Agent's language l.
func RenderAnnotatedPrompt(l lang.Tag, text string, anns []ReactAnnotation) string {
	block := RenderAnnotations(l, anns)
	if block == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return block + "\n" + prompts.Text(l, prompts.AnnotationApplyHint, nil)
	}
	return block + "\n" + text
}

// RenderAnnotations renders review annotations into a structured prompt block
// the agent can act on precisely, or "" when there are none.
func RenderAnnotations(l lang.Tag, anns []ReactAnnotation) string {
	if len(anns) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.AnnotationHeader, nil))
	for i, a := range anns {
		n := i + 1
		quote := strings.TrimSpace(a.Quote)
		ref := strings.TrimSpace(a.JSONPath)
		element := ref == ""
		kind := prompts.Text(l, prompts.AnnotationKindField, nil)
		if element {
			ref = strings.TrimSpace(a.Selector)
			kind = prompts.Text(l, prompts.AnnotationKindElement, nil)
		}
		label := strings.TrimSpace(a.Label)
		if label != "" {
			label = "(" + label + ")"
		}
		note := strings.TrimSpace(a.Note)
		if note == "" {
			note = prompts.Text(l, prompts.AnnotationNoteBelow, nil)
		}
		truncated := ""
		if a.Truncated {
			truncated = prompts.Text(l, prompts.AnnotationTruncated, nil)
		}
		if quote != "" && ref == "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationExcerpt, prompts.Args{"N": n, "Quote": quote}) + truncated)
			if label != "" {
				fmt.Fprintf(&b, " %s", label)
			}
			fmt.Fprintf(&b, " → %s\n", note)
			continue
		}
		if ref == "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationUnbound, prompts.Args{"N": n, "Label": label, "Note": note}))
			continue
		}
		if quote != "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationBound, prompts.Args{"N": n, "Kind": kind, "Ref": ref, "Label": label, "Quote": quote}) + truncated)
			fmt.Fprintf(&b, " → %s\n", note)
		} else {
			fmt.Fprintf(&b, "%d. [%s] `%s`%s → %s\n", n, kind, ref, label, note)
		}
		if element {
			if pageURL := strings.TrimSpace(a.URL); pageURL != "" {
				b.WriteString(prompts.Text(l, prompts.AnnotationPageURL, prompts.Args{"URL": pageURL}))
			}
			writePickContext(l, &b, a)
		}
	}
	return b.String()
}

// ReactQuestion is one structured question the agent raised during
// clarification, rendered by the UI as a single/multi choice card.
type ReactQuestion struct {
	ID            string        `json:"id"`
	Prompt        string        `json:"prompt"`
	Options       []ReactOption `json:"options"`
	AllowMultiple bool          `json:"allowMultiple,omitempty"`
}

// ReactForm is one plaintext form the agent raised via ask_form (preflight).
type ReactForm struct {
	Title  string           `json:"title,omitempty"`
	Fields []ReactFormField `json:"fields"`
}

// ReactFormField is one input in a ReactForm. Type is text|url only (default text);
// passwords are ordinary plaintext — no password type / secret flag.
type ReactFormField struct {
	Name        string        `json:"name"`
	Label       string        `json:"label"`
	Type        FormFieldType `json:"type,omitempty"` // text|url
	Placeholder string        `json:"placeholder,omitempty"`
	Value       string        `json:"value,omitempty"`
	Required    bool          `json:"required,omitempty"`
	// Why is the hover reason (plan gap explanation); agents may send "why" or "reason".
	Why string `json:"why,omitempty"`
}

// ReactOption is one selectable answer of a ReactQuestion.
type ReactOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Recommended marks an Agent suggestion. Single-choice questions can
	// recommend one answer, and multiple-choice questions can recommend several.
	Recommended bool `json:"recommended,omitempty"`
	// DemoHtml is an optional self-contained HTML document (<!doctype html>…) for
	// UI/layout visual decisions. Rendered in the clarify card iframe preview.
	DemoHtml string `json:"demoHtml,omitempty"`
}

// Choice-summary prefixes emitted by the clarify UI (zh-CN + en) and
// FormatChoiceReply. Used to recognize a structured "我的选择" human turn.
const (
	ChoiceReplyPrefixZH = "我的选择:"
	ChoiceReplyPrefixEN = "My choices:"
)

// Skip-envelope first lines (zh-CN + en). Composer send while ask_question is
// unanswered wraps human.text as three lines: skip label / user-reply label /
// original body. Must not be treated as IsChoiceReply.
const (
	SkipReplyPrefixZH = "回答已跳过"
	SkipReplyPrefixEN = "Answers skipped"
)

// IsChoiceReply reports whether text is a structured choice-card summary
// (not free-text). Prefix match is exact at the start — same as the UI.
func IsChoiceReply(text string) bool {
	return strings.HasPrefix(text, ChoiceReplyPrefixZH) || strings.HasPrefix(text, ChoiceReplyPrefixEN)
}

// PromptImage is a chat attachment. New persistence uses Ref (blob:{id})
// with bytes in BlobStore; Data is base64 only on inbound requests and when
// hydrating for ACP wire format. Name is optional; when empty the Bridge falls
// back to attachment-N.ext.
type PromptImage struct {
	Data      string `json:"data,omitempty"`      // base64 (no data: prefix); cleared before DB write
	Ref       string `json:"ref,omitempty"`       // blob:{id} after externalization
	MimeType  string `json:"mimeType"`            // e.g. image/png or application/pdf
	Name      string `json:"name,omitempty"`      // original filename when known
	SizeBytes int64  `json:"sizeBytes,omitempty"` // decoded byte length when known
	// History is wire-only: an earlier turn's attachment re-sent so the
	// sandbox has it on disk again. Never set on persisted rows.
	History bool `json:"history,omitempty"`
}

// SteerItem is a mid-turn user input and the metadata of its delivered images.
type SteerItem struct {
	Text        string        `json:"text"`
	Attachments []PromptImage `json:"attachments,omitempty"`
}
