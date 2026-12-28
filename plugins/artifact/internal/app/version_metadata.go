package app

import (
	"context"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func (s *ArtifactService) versionMetadata(ctx context.Context, ref attachments.FileRef) (artifactschema.Artifact, error) {
	if ref.ID == "" || ref.Revision < 1 {
		return artifactschema.Artifact{}, attachments.ErrNotFound
	}
	versions, err := s.versionBatch(ctx, []attachments.FileRef{ref})
	if err != nil {
		return artifactschema.Artifact{}, err
	}
	a, ok := versions[ref]
	if !ok {
		return artifactschema.Artifact{}, attachments.ErrNotFound
	}
	return a, nil
}

// versionBatch reads heads before archives, without loading payloads. An
// overwrite can only move a requested head into history, never the reverse.
func (s *ArtifactService) versionBatch(ctx context.Context, refs []attachments.FileRef) (map[attachments.FileRef]artifactschema.Artifact, error) {
	db := s.db.For(ctx).WithContext(ctx)
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	var rows []artifactschema.Artifact
	if err := db.Omit("Content", "SessionTitle").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	heads := make(map[string]artifactschema.Artifact, len(rows))
	for _, row := range rows {
		heads[row.ID] = row
	}
	out := make(map[attachments.FileRef]artifactschema.Artifact, len(refs))
	var keys [][]any
	for _, ref := range refs {
		head, ok := heads[ref.ID]
		if !ok || ref.Revision < 1 || ref.Revision > head.Revision {
			continue
		}
		if ref.Revision == head.Revision {
			out[ref] = head
		} else {
			keys = append(keys, []any{ref.ID, ref.Revision})
		}
	}
	if len(keys) == 0 {
		return out, nil
	}
	var history []artifactschema.ArtifactVersion
	if err := db.Omit("Content").Where("(artifact_id, revision) IN ?", keys).Find(&history).Error; err != nil {
		return nil, err
	}
	for _, v := range history {
		a, ok := heads[v.ArtifactID]
		if !ok || a.SessionID != v.SessionID {
			continue
		}
		a.Revision, a.Kind, a.SizeBytes, a.MimeType, a.SHA256 = v.Revision, v.Kind, v.SizeBytes, v.MimeType, v.SHA256
		a.UpdatedAt, a.TurnID, a.CreatorChatID = v.CreatedAt, v.TurnID, v.CreatorChatID
		out[attachments.FileRef{ID: a.ID, Revision: v.Revision}] = a
	}
	return out, nil
}
