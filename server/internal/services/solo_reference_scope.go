package services

import (
	"context"
	"strings"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
)

// ReferenceScope stands in for a Solo session outside Solo: the sender, the
// Agent, and the repositories that GitHub search covers with their own
// credentials. Workflow launches and run chats build one per request.
func ReferenceScope(user, agentName string, repos []models.SessionRepo) refapi.Scope {
	scope := refapi.Scope{UserID: user, AgentName: strings.TrimSpace(agentName)}
	for _, r := range repos {
		if strings.TrimSpace(r.RepoURL) != "" {
			scope.Repos = append(scope.Repos, r)
		}
	}
	return scope
}

// SearchScopedReferences lists @ candidates in the sender's workspace and
// the scope's GitHub repositories.
func (s *SoloService) SearchScopedReferences(ctx context.Context, scope refapi.Scope, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	return s.references().Search(ctx, scope, q)
}

// PrepareScopedReferences validates @ picks sent with a workflow message, with
// the same rules as a Solo turn. Each result carries the sender in UserID.
func (s *SoloService) PrepareScopedReferences(ctx context.Context, scope refapi.Scope, inputs []ReferenceInput) ([]models.MessageReference, error) {
	refs, err := s.references().Prepare(ctx, scope, inputs)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		refs[i].UserID = scope.UserID
	}
	return refs, nil
}

// PinRunReferences fixes the snapshot of each Solo reference when a workflow
// turn begins and records every reference with its sender, so read_reference
// can authorize later reads of this run.
func (s *SoloService) PinRunReferences(runID, nodeID, userID string, refs []models.MessageReference) []models.MessageReference {
	if len(refs) == 0 {
		return nil
	}
	out := s.references().Pin(context.Background(), refapi.Scope{UserID: userID}, refs)
	if err := runmodule.WriteReferenceRows(s.db, runID, nodeID, userID, out); err != nil {
		for i := range out {
			if (out[i].Kind == models.ReferenceKindSolo || out[i].Kind == models.ReferenceKindArtifact) && out[i].Error == "" {
				out[i].Error = "snapshot_unavailable"
			}
		}
	}
	return out
}

// RenderReferenceBlock is the prompt block for pinned references, the same
// block a Solo turn receives.
func (s *SoloService) RenderReferenceBlock(l lang.Tag, refs []models.MessageReference) string {
	return s.renderReferenceBlock(l, refs)
}
