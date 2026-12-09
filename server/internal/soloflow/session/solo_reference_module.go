package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func (s *SoloService) references() refapi.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return refapi.Bind(nil, refapi.Bindings{})
}

// UseReferences sets the reference service shared with conversation history.
func (s *SoloService) UseReferences(m refapi.Module) { s.referenceSources = m }

// ReferenceBindings supplies the search, prepare, display and pin operations
// that Solo owns for each reference kind.
func (s *SoloService) ReferenceBindings() refapi.Bindings {
	return refapi.Bindings{
		Solo: refapi.Actions{
			SearchPage: func(_ context.Context, scope refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
				return s.searchSoloReferences(scope, q)
			},
			PrepareReference: func(_ context.Context, scope refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
				return s.prepareSoloReference(scope, in.Target)
			},
			DisplayReference: func(_ context.Context, req refapi.DisplayRequest) refapi.Display {
				return refapi.Display{Text: s.renderSoloReference(req.Language, req.Reference)}
			},
			PinReference: s.pinSoloReference,
		},
		Issue:      s.githubReferenceActions(models.ReferenceKindGitHubIssue),
		Pull:       s.githubReferenceActions(models.ReferenceKindGitHubPR),
		Discussion: s.githubReferenceActions(models.ReferenceKindGitHubDiscussion),
		Artifact: refapi.Actions{
			SearchPage: func(ctx context.Context, _ refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
				return s.searchArtifactReferences(ctx, q)
			},
			PrepareReference: func(ctx context.Context, _ refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
				return s.prepareArtifactReference(ctx, in.Target, in.Revision)
			},
			PinReference: s.pinArtifactReference,
		},
	}
}

func (s *SoloService) githubReferenceActions(kind models.ReferenceKind) refapi.Actions {
	discussion := refapi.GitHubPresentationFor(kind).Discussion
	return refapi.Actions{
		SearchPage: func(ctx context.Context, scope refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
			return s.searchGitHubReferences(ctx, scope, q, discussion), nil
		},
		PrepareReference: func(ctx context.Context, scope refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
			return s.prepareGitHubReference(ctx, scope, kind, in.Target, discussion)
		},
		DisplayReference: func(_ context.Context, req refapi.DisplayRequest) refapi.Display {
			ref, l := req.Reference, req.Language
			if req.Index {
				return refapi.Display{Text: prompts.Text(l, prompts.ReferenceIndexGitHub,
					prompts.Args{"Target": ref.Target, "URL": ref.URL, "Commands": refapi.GitHubCommands(l, ref)})}
			}
			return refapi.Display{Text: renderGitHubReference(l, ref)}
		},
	}
}
