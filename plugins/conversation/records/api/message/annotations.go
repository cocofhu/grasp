package message

import (
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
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

// PreviewPick is the input accepted by the normal and embedded turn endpoints.
type PreviewPick struct {
	Selector  string `json:"selector,omitempty"`
	URL       string `json:"url,omitempty"`
	Label     string `json:"label,omitempty"`
	TagName   string `json:"tagName,omitempty"`
	Text      string `json:"text,omitempty"`
	OuterHTML string `json:"outerHTML,omitempty"`
}

// ReactAnnotation is stored in messages and pending turns. Field paths, quotes
// and notes are retained for older rows when reading or resuming a session.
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

func writePickContext(l i18n.Tag, b *strings.Builder, a ReactAnnotation) {
	tag := strings.TrimSpace(a.TagName)
	text := clipRunes(strings.Join(strings.Fields(a.Text), " "), annotationTextMaxRunes)
	switch {
	case tag != "" && text != "":
		b.WriteString(i18n.Text(l, conversationmsg.AnnotationPickTagText, i18n.Args{"Tag": tag, "Text": text}))
	case tag != "":
		b.WriteString(i18n.Text(l, conversationmsg.AnnotationPickTag, i18n.Args{"Tag": tag}))
	case text != "":
		b.WriteString(i18n.Text(l, conversationmsg.AnnotationPickText, i18n.Args{"Text": text}))
	}
	if html := strings.TrimSpace(a.OuterHTML); html != "" {
		html = clipRunes(strings.Join(strings.Fields(html), " "), annotationHTMLMaxRunes)
		fmt.Fprintf(b, "   HTML: %s\n", html)
	}
}

// NormalizePreviewPicks keeps only bounded DOM-pick fields from a preview chat.
func NormalizePreviewPicks(picks []PreviewPick, limit int) []ReactAnnotation {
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
func RenderAnnotatedPrompt(l i18n.Tag, text string, anns []ReactAnnotation) string {
	block := RenderAnnotations(l, anns)
	if block == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return block + "\n" + i18n.Text(l, conversationmsg.AnnotationApplyHint, nil)
	}
	return block + "\n" + text
}

// RenderAnnotations renders review annotations into a structured prompt block
// the agent can act on precisely, or "" when there are none.
func RenderAnnotations(l i18n.Tag, anns []ReactAnnotation) string {
	if len(anns) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(i18n.Text(l, conversationmsg.AnnotationHeader, nil))
	for i, a := range anns {
		n := i + 1
		quote := strings.TrimSpace(a.Quote)
		ref := strings.TrimSpace(a.JSONPath)
		element := ref == ""
		kind := i18n.Text(l, conversationmsg.AnnotationKindField, nil)
		if element {
			ref = strings.TrimSpace(a.Selector)
			kind = i18n.Text(l, conversationmsg.AnnotationKindElement, nil)
		}
		label := strings.TrimSpace(a.Label)
		if label != "" {
			label = "(" + label + ")"
		}
		note := strings.TrimSpace(a.Note)
		if note == "" {
			note = i18n.Text(l, conversationmsg.AnnotationNoteBelow, nil)
		}
		truncated := ""
		if a.Truncated {
			truncated = i18n.Text(l, conversationmsg.AnnotationTruncated, nil)
		}
		if quote != "" && ref == "" {
			b.WriteString(i18n.Text(l, conversationmsg.AnnotationExcerpt, i18n.Args{"N": n, "Quote": quote}) + truncated)
			if label != "" {
				fmt.Fprintf(&b, " %s", label)
			}
			fmt.Fprintf(&b, " → %s\n", note)
			continue
		}
		if ref == "" {
			b.WriteString(i18n.Text(l, conversationmsg.AnnotationUnbound, i18n.Args{"N": n, "Label": label, "Note": note}))
			continue
		}
		if quote != "" {
			b.WriteString(i18n.Text(l, conversationmsg.AnnotationBound, i18n.Args{"N": n, "Kind": kind, "Ref": ref, "Label": label, "Quote": quote}) + truncated)
			fmt.Fprintf(&b, " → %s\n", note)
		} else {
			fmt.Fprintf(&b, "%d. [%s] `%s`%s → %s\n", n, kind, ref, label, note)
		}
		if element {
			if pageURL := strings.TrimSpace(a.URL); pageURL != "" {
				b.WriteString(i18n.Text(l, conversationmsg.AnnotationPageURL, i18n.Args{"URL": pageURL}))
			}
			writePickContext(l, &b, a)
		}
	}
	return b.String()
}
