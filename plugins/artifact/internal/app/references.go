package app

import (
	"context"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

const artifactReferencePageSize = 20

func (s *ArtifactService) SearchArtifactReferences(ctx context.Context, userID, query string, page int) (attachments.ReferencePage, error) {
	base := s.allQuery(ctx, ArtifactFilter{UserID: userID, Q: query}).WithContext(ctx)
	var count int64
	if err := base.Count(&count).Error; err != nil {
		return attachments.ReferencePage{}, err
	}
	page = max(page, 1)
	result := attachments.ReferencePage{Total: int(count)}
	if result.Total == 0 || page > (result.Total-1)/artifactReferencePageSize+1 {
		return result, nil
	}
	offset := (page - 1) * artifactReferencePageSize
	var rows []artifactschema.Artifact
	if err := base.Order("artifacts.updated_at DESC, artifacts.id DESC").Offset(offset).Limit(artifactReferencePageSize).Scan(&rows).Error; err != nil {
		return attachments.ReferencePage{}, err
	}
	if result.Total-offset > artifactReferencePageSize {
		result.NextPage = page + 1
	}
	result.Items = make([]attachments.Artifact, len(rows))
	for i, row := range rows {
		result.Items[i] = ToArtifact(row)
	}
	return result, nil
}

func (s *ArtifactService) ArtifactReferenceRecord(ctx context.Context, userID, id string) (attachments.Artifact, error) {
	var row artifactschema.Artifact
	err := s.allQuery(ctx, ArtifactFilter{UserID: userID}).WithContext(ctx).Select("artifacts.id, artifacts.name,artifacts.revision").Where("artifacts.id = ?", id).Take(&row).Error
	return ToArtifact(row), err
}

func (s *ArtifactService) HasArtifactRevision(ctx context.Context, id string, revision int) (bool, error) {
	var count int64
	err := s.db.For(ctx).WithContext(ctx).Model(&artifactschema.ArtifactVersion{}).Where("artifact_id = ? AND revision = ?", id, revision).Count(&count).Error
	return count != 0, err
}
