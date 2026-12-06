package structured

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// MergeRequestArtifactName is the delivery product: one MR/PR per changed repo.
const MergeRequestArtifactName = "merge_request.json"

// Merge request providers.
const (
	MRProviderGitHub = "github"
	MRProviderGitLab = "gitlab"
	MRProviderOther  = "other"
)

// Merge request states.
const (
	MRStateCreated     = "created"
	MRStateReused      = "reused"
	MRStateMerged      = "merged"
	MRStateUnsupported = "unsupported"
)

type mergeRequestItem struct {
	Repo         string `json:"repo"`
	SourceBranch string `json:"sourceBranch"`
	TargetBranch string `json:"targetBranch"`
	URL          string `json:"url,omitempty"`
	Provider     string `json:"provider"`
	State        string `json:"state"`
	Note         string `json:"note,omitempty"`
}

type mergeRequestDoc struct {
	Summary string             `json:"summary"`
	Items   []mergeRequestItem `json:"items"`
}

// ParseMergeRequest validates and normalizes a merge_request.json payload.
func ParseMergeRequest(args map[string]any) (mergeRequestDoc, error) {
	var doc mergeRequestDoc
	if err := decodeArgs(args, &doc); err != nil {
		return doc, prompts.NewError(prompts.ProductMergeRequestParse, prompts.Args{"Err": err})
	}
	doc.Summary = strings.TrimSpace(doc.Summary)
	if doc.Summary == "" {
		return doc, prompts.NewError(prompts.ProductSummaryRequired, nil)
	}
	if len(doc.Items) == 0 {
		return doc, prompts.NewError(prompts.ProductMergeRequestItemsRequired, nil)
	}
	items := make([]mergeRequestItem, 0, len(doc.Items))
	for i, it := range doc.Items {
		path := fmt.Sprintf("items[%d]", i)
		it.Repo = strings.TrimSpace(it.Repo)
		it.SourceBranch = strings.TrimSpace(it.SourceBranch)
		it.TargetBranch = strings.TrimSpace(it.TargetBranch)
		it.URL = strings.TrimSpace(it.URL)
		it.Provider = strings.ToLower(strings.TrimSpace(it.Provider))
		it.State = strings.ToLower(strings.TrimSpace(it.State))
		it.Note = strings.TrimSpace(it.Note)
		for _, field := range []struct{ name, val string }{
			{"repo", it.Repo},
			{"sourceBranch", it.SourceBranch},
			{"targetBranch", it.TargetBranch},
		} {
			if field.val == "" {
				return doc, prompts.NewError(prompts.ProductMergeRequestFieldRequired, prompts.Args{"Path": path, "Field": field.name})
			}
		}
		switch it.Provider {
		case "":
			it.Provider = MRProviderOther
		case MRProviderGitHub, MRProviderGitLab, MRProviderOther:
		default:
			return doc, prompts.NewError(prompts.ProductMergeRequestProviderInvalid, prompts.Args{"Path": path})
		}
		switch it.State {
		case MRStateCreated, MRStateReused, MRStateMerged, MRStateUnsupported:
		default:
			return doc, prompts.NewError(prompts.ProductMergeRequestStateInvalid, prompts.Args{"Path": path})
		}
		if it.State != MRStateUnsupported && it.URL == "" {
			return doc, prompts.NewError(prompts.ProductMergeRequestURLRequired, prompts.Args{"Path": path})
		}
		items = append(items, it)
	}
	doc.Items = items
	return doc, nil
}

var mrStateLabels = map[string]prompts.Key{
	MRStateCreated:     prompts.MarkdownMRCreated,
	MRStateReused:      prompts.MarkdownMRReused,
	MRStateMerged:      prompts.MarkdownMRMerged,
	MRStateUnsupported: prompts.MarkdownMRUnsupported,
}

// RenderMergeRequestMarkdown renders merge_request.json. Raw content on parse error.
func RenderMergeRequestMarkdown(l lang.Tag, content string) string {
	var doc mergeRequestDoc
	if json.Unmarshal([]byte(content), &doc) != nil || strings.TrimSpace(doc.Summary) == "" {
		return content
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(doc.Summary) + "\n")
	if len(doc.Items) > 0 {
		b.WriteString(prompts.Text(l, prompts.MarkdownMergeRequests, nil))
		for _, it := range doc.Items {
			state := it.State
			if key, ok := mrStateLabels[it.State]; ok {
				state = prompts.Text(l, key, nil)
			}
			fmt.Fprintf(&b, "- **%s** `%s` → `%s` · %s", it.Repo, it.SourceBranch, it.TargetBranch, state)
			if it.URL != "" {
				fmt.Fprintf(&b, " · [%s](%s)", mrLinkLabel(l, it.Provider), it.URL)
			}
			if it.Note != "" {
				b.WriteString(" — " + it.Note)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func mrLinkLabel(l lang.Tag, provider string) string {
	switch provider {
	case MRProviderGitHub:
		return "PR"
	case MRProviderGitLab:
		return "MR"
	default:
		return prompts.Text(l, prompts.MarkdownLink, nil)
	}
}
