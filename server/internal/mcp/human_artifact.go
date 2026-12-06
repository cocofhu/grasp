package mcp

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/structured"
	"github.com/cocofhu/grasp/internal/models"
	gatenode "github.com/cocofhu/grasp/internal/models/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
)

// HumanArtifactNormalized is the result of validating human-edited content
// with the same Parse* path as set_* (without ActiveNodeType gating).
type HumanArtifactNormalized struct {
	Name    string
	Kind    models.ArtifactKind
	Content string // normalized JSON or original text/html
	OutKey  string // e.g. research / page
	JSONKey string // e.g. research_json; empty for page.html / freeform
	render  func(lang.Tag, string) string
}

// Rendered is the node-output text in language l: markdown for structured
// products, the content itself otherwise.
func (n HumanArtifactNormalized) Rendered(l lang.Tag) string {
	if n.render == nil {
		return n.Content
	}
	return n.render(l, n.Content)
}

var errHumanArtifactEmpty = prompts.NewError(prompts.McpHumanArtifactEmpty, nil)

// ValidateHumanArtifactContent parses and normalizes content for a named
// artifact. Structured reserved names use Parse*; markdown/html/text get
// basic non-empty checks. Returns a readable error when validation fails.
func ValidateHumanArtifactContent(name, content string) (HumanArtifactNormalized, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return HumanArtifactNormalized{}, prompts.NewError(prompts.McpHumanArtifactNameRequired, nil)
	}
	if strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return HumanArtifactNormalized{}, prompts.NewError(prompts.McpHumanArtifactNameInvalid, nil)
	}
	kind := gatenode.InferArtifactKind(name)
	out := HumanArtifactNormalized{Name: name, Kind: kind, Content: content, OutKey: gatenode.ArtifactToOutputKey[name]}

	if gatenode.IsReadonlyArtifactKind(kind) {
		return out, prompts.NewError(prompts.McpHumanArtifactReadonly, prompts.Args{"Name": name})
	}

	switch name {
	case structured.ClarifiedRequirementArtifactName:
		doc, err := structured.ParseClarifiedRequirement(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderClarifiedRequirementMarkdown
		out.JSONKey = "clarified_requirement_json"
		return out, nil
	case ResearchArtifactName:
		doc, err := structured.ParseResearch(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderResearchMarkdown
		out.JSONKey = "research_json"
		return out, nil
	case RootCauseArtifactName:
		doc, err := structured.ParseRootCause(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderRootCauseMarkdown
		out.JSONKey = "root_cause_json"
		return out, nil
	case TestResultArtifactName:
		doc, err := structured.ParseTestResult(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderTestResultMarkdown
		out.JSONKey = "test_result_json"
		return out, nil
	case ReviewArtifactName:
		doc, err := structured.ParseReview(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderReviewMarkdown
		out.JSONKey = "review_json"
		return out, nil
	case ImplementationResultArtifactName:
		doc, err := structured.ParseImplementationResult(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderImplementationResultMarkdown
		out.JSONKey = "implementation_result_json"
		return out, nil
	case MergeRequestArtifactName:
		doc, err := structured.ParseMergeRequest(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderMergeRequestMarkdown
		out.JSONKey = "merge_request_json"
		return out, nil
	case PreflightArtifactName:
		doc, err := structured.ParsePreflight(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = structured.RenderPreflightMarkdown
		out.JSONKey = "preflight_json"
		return out, nil
	case PlanArtifactName:
		doc, err := parsePlan(jsonToArgs(content))
		if err != nil {
			return out, err
		}
		b, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return out, err
		}
		out.Content = string(b)
		out.render = RenderPlanMarkdown
		out.JSONKey = "plan_json"
		out.OutKey = "plan"
		return out, nil
	case "page.html":
		if strings.TrimSpace(content) == "" {
			return out, prompts.NewError(prompts.McpHumanArtifactPageEmpty, nil)
		}
		out.Content = content
		out.OutKey = "page"
		out.Kind = models.ArtifactKindHTML
		return out, nil
	default:
		switch kind {
		case models.ArtifactKindJSON:
			var m any
			if err := json.Unmarshal([]byte(content), &m); err != nil {
				return out, prompts.NewError(prompts.McpHumanArtifactJSONInvalid, prompts.Args{"Detail": err})
			}
			b, err := json.MarshalIndent(m, "", "  ")
			if err != nil {
				return out, err
			}
			out.Content = string(b)
			return out, nil
		case models.ArtifactKindHTML, models.ArtifactKindMarkdown, models.ArtifactKindText:
			if strings.TrimSpace(content) == "" {
				return out, errHumanArtifactEmpty
			}
			out.Content = content
			return out, nil
		default:
			if strings.TrimSpace(content) == "" {
				return out, errHumanArtifactEmpty
			}
			out.Content = content
			return out, nil
		}
	}
}

func jsonToArgs(content string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(content), &m); err != nil {
		// Parse* will surface a clearer error via decodeArgs when empty.
		return map[string]any{}
	}
	return m
}
