package message

import (
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
)

const (
	// ContextCommandNew starts a new context in the current conversation.
	ContextCommandNew = "new"
	// ContextCommandCompact schedules compaction of the current context.
	ContextCommandCompact = "compact"
	// ContextRestore rehydrates a session after a file-only sandbox restore.
	// It is an internal reset reason, never a user command.
	ContextRestore = "restore"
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
		b.WriteString(prompts.Text(l, conversationmsg.AnnotationPickTagText, prompts.Args{"Tag": tag, "Text": text}))
	case tag != "":
		b.WriteString(prompts.Text(l, conversationmsg.AnnotationPickTag, prompts.Args{"Tag": tag}))
	case text != "":
		b.WriteString(prompts.Text(l, conversationmsg.AnnotationPickText, prompts.Args{"Text": text}))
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

// RenderAnnotatedPrompt combines the user text with the selected elements.
func RenderAnnotatedPrompt(l lang.Tag, text string, anns []ReactAnnotation) string {
	block := RenderAnnotations(l, anns)
	if block == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return block + "\n" + prompts.Text(l, conversationmsg.AnnotationApplyHint, nil)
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
	b.WriteString(prompts.Text(l, conversationmsg.AnnotationHeader, nil))
	for i, a := range anns {
		n := i + 1
		quote := strings.TrimSpace(a.Quote)
		ref := strings.TrimSpace(a.JSONPath)
		element := ref == ""
		kind := prompts.Text(l, conversationmsg.AnnotationKindField, nil)
		if element {
			ref = strings.TrimSpace(a.Selector)
			kind = prompts.Text(l, conversationmsg.AnnotationKindElement, nil)
		}
		label := strings.TrimSpace(a.Label)
		if label != "" {
			label = "(" + label + ")"
		}
		note := strings.TrimSpace(a.Note)
		if note == "" {
			note = prompts.Text(l, conversationmsg.AnnotationNoteBelow, nil)
		}
		truncated := ""
		if a.Truncated {
			truncated = prompts.Text(l, conversationmsg.AnnotationTruncated, nil)
		}
		if quote != "" && ref == "" {
			b.WriteString(prompts.Text(l, conversationmsg.AnnotationExcerpt, prompts.Args{"N": n, "Quote": quote}) + truncated)
			if label != "" {
				fmt.Fprintf(&b, " %s", label)
			}
			fmt.Fprintf(&b, " → %s\n", note)
			continue
		}
		if ref == "" {
			b.WriteString(prompts.Text(l, conversationmsg.AnnotationUnbound, prompts.Args{"N": n, "Label": label, "Note": note}))
			continue
		}
		if quote != "" {
			b.WriteString(prompts.Text(l, conversationmsg.AnnotationBound, prompts.Args{"N": n, "Kind": kind, "Ref": ref, "Label": label, "Quote": quote}) + truncated)
			fmt.Fprintf(&b, " → %s\n", note)
		} else {
			fmt.Fprintf(&b, "%d. [%s] `%s`%s → %s\n", n, kind, ref, label, note)
		}
		if element {
			if pageURL := strings.TrimSpace(a.URL); pageURL != "" {
				b.WriteString(prompts.Text(l, conversationmsg.AnnotationPageURL, prompts.Args{"URL": pageURL}))
			}
			writePickContext(l, &b, a)
		}
	}
	return b.String()
}
