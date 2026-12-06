package structured

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// PreflightArtifactName is the reserved env-checklist product for preflight nodes.
const PreflightArtifactName = "preflight.json"

type preflightField struct {
	Name         string `json:"name"`
	Label        string `json:"label,omitempty"`
	Value        string `json:"value"`
	Verified     bool   `json:"verified,omitempty"`
	Verification string `json:"verification,omitempty"`
	Source       string `json:"source,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

type preflightDoc struct {
	Summary    string           `json:"summary"`
	Confirmed  bool             `json:"confirmed"`
	Fields     []preflightField `json:"fields,omitempty"`
	Unresolved flexStrings      `json:"unresolved,omitempty"`
}

func normPreflightVerification(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return "", true
	case string(preflightProofSourceSandboxProbe), string(preflightProofSourceUserAttested), string(preflightProofSourceMixed):
		return strings.ToLower(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func normPreflightSource(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return "", true
	case string(preflightInteractionForm), string(preflightInteractionChoice), string(preflightInteractionChat):
		return strings.ToLower(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

// ParsePreflight validates set_preflight args into a confirmed env checklist.
// summary must be non-empty; confirmed must be true; unresolved must be empty;
// fields may be empty (no-gap). Each field requires non-empty name+value
// (plaintext). Duplicate names: last wins.
func ParsePreflight(args map[string]any) (preflightDoc, error) {
	var doc preflightDoc
	if err := decodeArgs(args, &doc); err != nil {
		return doc, prompts.NewError(prompts.ProductPreflightParse, prompts.Args{"Err": err})
	}
	doc.Summary = strings.TrimSpace(doc.Summary)
	if doc.Summary == "" {
		return doc, prompts.NewError(prompts.ProductSummaryRequired, nil)
	}
	if !doc.Confirmed {
		return doc, prompts.NewError(prompts.ProductConfirmedRequired, nil)
	}
	for _, u := range doc.Unresolved {
		if strings.TrimSpace(u) != "" {
			return doc, prompts.NewError(prompts.ProductUnresolvedNotEmpty, nil)
		}
	}
	doc.Unresolved = nil

	byName := map[string]preflightField{}
	order := make([]string, 0, len(doc.Fields))
	for i, f := range doc.Fields {
		name := strings.TrimSpace(f.Name)
		value := strings.TrimSpace(f.Value)
		if name == "" || value == "" {
			return doc, prompts.NewError(prompts.ProductPreflightFieldRequired, prompts.Args{"Index": i})
		}
		ver, ok := normPreflightVerification(f.Verification)
		if !ok {
			return doc, prompts.NewError(prompts.ProductPreflightVerificationInvalid, prompts.Args{"Index": i})
		}
		src, ok := normPreflightSource(f.Source)
		if !ok {
			return doc, prompts.NewError(prompts.ProductPreflightSourceInvalid, prompts.Args{"Index": i})
		}
		nf := preflightField{
			Name:         name,
			Label:        strings.TrimSpace(f.Label),
			Value:        value,
			Verified:     f.Verified,
			Verification: ver,
			Source:       src,
			Notes:        strings.TrimSpace(f.Notes),
		}
		if _, exists := byName[name]; !exists {
			order = append(order, name)
		}
		byName[name] = nf
	}
	out := make([]preflightField, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	doc.Fields = out
	return doc, nil
}

// PreflightIncomplete reports why a stored preflight.json is not ready to
// finish: missing/unparseable, confirmed≠true, or unresolved nonempty.
// Nil means the checklist is complete (including no-gap empty fields).
func PreflightIncomplete(content string) error {
	var doc preflightDoc
	if json.Unmarshal([]byte(content), &doc) != nil {
		return prompts.NewError(prompts.ProductPreflightUnparsable, nil)
	}
	if strings.TrimSpace(doc.Summary) == "" {
		return prompts.NewError(prompts.ProductSummaryRequired, nil)
	}
	if !doc.Confirmed {
		return prompts.NewError(prompts.ProductConfirmedRequired, nil)
	}
	for _, u := range doc.Unresolved {
		if strings.TrimSpace(u) != "" {
			return prompts.NewError(prompts.ProductUnresolvedLeft, nil)
		}
	}
	for i, f := range doc.Fields {
		if strings.TrimSpace(f.Name) == "" || strings.TrimSpace(f.Value) == "" {
			return prompts.NewError(prompts.ProductPreflightFieldIncomplete, prompts.Args{"Index": i})
		}
	}
	return nil
}

// RenderPreflightMarkdown renders preflight.json. Raw content on parse error.
func RenderPreflightMarkdown(l lang.Tag, content string) string {
	var doc preflightDoc
	if json.Unmarshal([]byte(content), &doc) != nil || strings.TrimSpace(doc.Summary) == "" {
		return content
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.MarkdownPreflight, nil))
	b.WriteString(doc.Summary + "\n")
	if doc.Confirmed {
		b.WriteString(prompts.Text(l, prompts.MarkdownPreflightConfirmed, nil))
	} else {
		b.WriteString(prompts.Text(l, prompts.MarkdownPreflightUnconfirmed, nil))
	}
	if len(doc.Fields) > 0 {
		b.WriteString(prompts.Text(l, prompts.MarkdownPreflightFields, nil))
		for _, f := range doc.Fields {
			label := f.Label
			if label == "" {
				label = f.Name
			}
			b.WriteString(fmt.Sprintf("- **%s** (`%s`): %s", label, f.Name, f.Value))
			if f.Verification != "" {
				b.WriteString(" · " + f.Verification)
			}
			if f.Source != "" {
				b.WriteString(" · " + f.Source)
			}
			if f.Notes != "" {
				b.WriteString(" — " + f.Notes)
			}
			b.WriteString("\n")
		}
	}
	writeBulletSection(&b, prompts.Text(l, prompts.MarkdownUnresolved, nil), doc.Unresolved)
	return strings.TrimRight(b.String(), "\n")
}
