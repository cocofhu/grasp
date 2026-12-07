package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/reference"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

func referenceScopeOf(row *models.SoloSession) refapi.Scope {
	if row == nil {
		return refapi.Scope{}
	}
	return refapi.Scope{SessionID: row.ID, UserID: row.UserID, AgentName: row.AgentName, Repos: row.Repos}
}

func (s *SoloService) references() *reference.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return newReferenceModule(s, nil)
}

func (s *ConversationHistoryService) references() *reference.Module {
	if s.referenceSources != nil {
		return s.referenceSources
	}
	return newReferenceModule(nil, s)
}

func newReferenceModule(solo *SoloService, history *ConversationHistoryService) *reference.Module {
	return reference.New(reference.Bindings{
		Solo: refapi.Actions{
			SearchPage: func(_ context.Context, scope refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
				return solo.searchSoloReferences(scope, q)
			},
			PrepareReference: func(_ context.Context, scope refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
				return solo.prepareSoloReference(scope, in.Target)
			},
			ReadPage: history.readAttachedSolo,
			DisplayReference: func(_ context.Context, req refapi.DisplayRequest) refapi.Display {
				return refapi.Display{Text: solo.renderSoloReference(req.Language, req.Reference)}
			},
			PinReference: solo.pinSoloReference,
		},
		Issue:      solo.githubReferenceActions(models.ReferenceKindGitHubIssue, false),
		Pull:       solo.githubReferenceActions(models.ReferenceKindGitHubPR, false),
		Discussion: solo.githubReferenceActions(models.ReferenceKindGitHubDiscussion, true),
		Artifact: refapi.Actions{
			SearchPage: func(ctx context.Context, _ refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
				return solo.searchArtifactReferences(ctx, q)
			},
			PrepareReference: func(ctx context.Context, _ refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
				return solo.prepareArtifactReference(ctx, in.Target, in.Revision)
			},
			ReadPage: func(_ context.Context, req refapi.ReadRequest) (conversationwire.ConversationHistoryPage, error) {
				return history.readArtifactReference(req.Page.Language, req.Reference)
			},
			PinReference: solo.pinArtifactReference,
		},
	})
}

func (s *SoloService) githubReferenceActions(kind models.ReferenceKind, discussion bool) refapi.Actions {
	return refapi.Actions{
		SearchPage: func(ctx context.Context, scope refapi.Scope, q refapi.SearchQuery) (conversationwire.SearchResult, error) {
			return s.searchGitHubReferences(ctx, scope, q, discussion), nil
		},
		PrepareReference: func(ctx context.Context, scope refapi.Scope, in refapi.ReferenceInput) (conversationwire.Reference, error) {
			return s.prepareGitHubReference(ctx, scope, kind, in.Target, discussion)
		},
		ReadPage: func(_ context.Context, req refapi.ReadRequest) (conversationwire.ConversationHistoryPage, error) {
			return emptyReferencePage(), &mcp.ReferenceHintError{Hint: githubReferenceHint(req.Page.Language, req.Reference)}
		},
		DisplayReference: func(_ context.Context, req refapi.DisplayRequest) refapi.Display {
			ref, l := req.Reference, req.Language
			if req.Index {
				return refapi.Display{Text: prompts.Text(l, prompts.ReferenceIndexGitHub,
					prompts.Args{"Target": ref.Target, "URL": ref.URL, "Commands": githubReferenceCommands(l, ref)})}
			}
			return refapi.Display{Text: renderGitHubReference(l, ref)}
		},
	}
}
