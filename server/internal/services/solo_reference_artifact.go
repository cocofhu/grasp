package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"gorm.io/gorm"
)

const artifactReferencePageSize = 20

type artifactReferenceItem struct {
	Kind     models.ReferenceKind `json:"kind"`
	Target   string               `json:"target"`
	Title    string               `json:"title"`
	FileKind models.ArtifactKind  `json:"fileKind"`
	Source   string               `json:"source,omitempty"`
}

func (s *SoloService) searchArtifactReferences(ctx context.Context, q ReferenceSearchQuery) (ReferenceSearchResult, error) {
	// Use the same visible products and search fields as the workspace Artifacts page.
	base := NewArtifactService(s.db).AllQuery(ArtifactFilter{Q: q.Query}).WithContext(ctx)
	var count int64
	if err := base.Count(&count).Error; err != nil {
		return ReferenceSearchResult{}, err
	}
	items := []artifactReferenceItem{}
	total := int(count)
	page := max(q.Page, 1)
	res := ReferenceSearchResult{Lane: "artifact", Items: items, Total: &total, Source: string(referenceSearchSourceSearch)}
	if total == 0 || page > (total-1)/artifactReferencePageSize+1 {
		return res, nil
	}
	offset := (page - 1) * artifactReferencePageSize
	var rows []models.Artifact
	if err := base.Order("artifacts.updated_at DESC, artifacts.id DESC").Offset(offset).Limit(artifactReferencePageSize).Scan(&rows).Error; err != nil {
		return ReferenceSearchResult{}, err
	}
	if total-offset > artifactReferencePageSize {
		res.NextPage = page + 1
	}
	for _, a := range rows {
		items = append(items, artifactReferenceItem{Kind: models.ReferenceKindArtifact, Target: a.ID, Title: a.Name, FileKind: a.Kind,
			Source: cmp.Or(a.RunTitle, a.WorkflowName, a.RunID)})
	}
	res.Items = items
	return res, nil
}

func (s *SoloService) artifactReferenceRecord(ctx context.Context, id string) (models.Artifact, error) {
	var a models.Artifact
	err := ExcludeHiddenArtifacts(s.db.WithContext(ctx).Select("id", "name", "revision"), "name").Take(&a, "id = ?", id).Error
	return a, err
}

// prepareArtifactReference pins the requested revision, or the current one
// when revision is 0.
func (s *SoloService) prepareArtifactReference(ctx context.Context, id string, revision int) (models.MessageReference, error) {
	if revision < 0 {
		return models.MessageReference{}, soloErrParams(http.StatusBadRequest, apperr.ReferenceRevisionInvalid,
			"invalid artifact revision %d", map[string]any{"revision": revision}, revision)
	}
	a, err := s.artifactReferenceRecord(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.MessageReference{}, soloErr(http.StatusNotFound, apperr.ReferenceArtifactNotFound, "referenced artifact not found")
	}
	if err != nil {
		return models.MessageReference{}, err
	}
	current := max(a.Revision, 1)
	if revision > 0 && revision != current {
		var count int64
		if err := s.db.WithContext(ctx).Model(&models.ArtifactVersion{}).Where("artifact_id = ? AND revision = ?", a.ID, revision).Count(&count).Error; err != nil {
			return models.MessageReference{}, err
		}
		if count == 0 {
			return models.MessageReference{}, soloErrParams(http.StatusNotFound, apperr.ReferenceRevisionNotFound,
				"referenced artifact revision v%d not found", map[string]any{"revision": revision}, revision)
		}
		current = revision
	}
	return models.MessageReference{Kind: models.ReferenceKindArtifact, Target: a.ID, Title: a.Name, Anchor: strconv.Itoa(current)}, nil
}

func renderArtifactReference(l lang.Tag, ref models.MessageReference) string {
	entry := prompts.Args{"ID": ref.ID, "Title": ref.Title}
	if ref.Error == models.ReferenceErrorDeleted {
		return prompts.Text(l, prompts.ReferenceArtifactDeleted, entry)
	}
	if ref.Error != "" {
		return prompts.Text(l, prompts.ReferenceArtifactUnavailable, entry)
	}
	entry["Revision"], entry["Tool"] = ref.Anchor, referenceReadTool(ref.ID)
	return prompts.Text(l, prompts.ReferenceArtifactEntry, entry)
}

func artifactReferenceRevision(l lang.Tag, ref models.MessageReference) (int, error) {
	revision, err := strconv.Atoi(ref.Anchor)
	if ref.Kind != models.ReferenceKindArtifact || ref.Target == "" || ref.UserID == "" || err != nil || revision < 1 {
		return 0, errors.New(prompts.Text(l, prompts.ReferenceArtifactInvalid, nil))
	}
	return revision, nil
}

func (s *ConversationHistoryService) readArtifactReference(l lang.Tag, ref models.MessageReference) (mcp.ConversationHistoryPage, error) {
	page := mcp.ConversationHistoryPage{Ref: ref.ID, HistoryVersion: ref.Anchor, Messages: []mcp.ConversationHistoryMessage{}}
	revision, err := artifactReferenceRevision(l, ref)
	if err != nil {
		return page, err
	}
	file, err := NewArtifactService(s.db).OpenFile(context.Background(), ref.Target, revision)
	if err != nil {
		return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactMissing, nil))
	}
	defer func() { _ = file.Reader.Close() }()
	page.Artifact = &mcp.ReferenceArtifact{Name: file.Artifact.Name, Kind: string(file.Artifact.Kind), MIMEType: file.MimeType, Revision: revision,
		Download: artifactReferenceDownload(ref.ID)}
	switch file.Artifact.Kind {
	case models.ArtifactKindText, models.ArtifactKindMarkdown, models.ArtifactKindJSON, models.ArtifactKindYAML, models.ArtifactKindHTML:
		const excerptBytes = 8 << 10
		data, err := io.ReadAll(io.LimitReader(file.Reader, excerptBytes+1))
		if err != nil {
			return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactUnreadable, nil))
		}
		page.Artifact.Truncated = len(data) > excerptBytes
		page.Artifact.Content = strings.ToValidUTF8(string(data[:min(len(data), excerptBytes)]), "�")
	} //exhaustive:ignore Only these text formats supply an inline excerpt.
	return page, nil
}

func artifactReferenceDownload(refID string) string {
	// Solo configures grasp-tool in mcp.json even when it does not set the
	// workflow environment variables. Use either source without printing credentials.
	return fmt.Sprintf(`python3 - <<'PY'
import json, os, shutil, tempfile, urllib.request
from pathlib import Path

base = os.environ.get("GRASP_ARTIFACT_URL")
token = os.environ.get("GRASP_ARTIFACT_TOKEN")
if base and token:
    headers = {"Authorization": "Bearer " + token}
else:
    config = Path(os.environ.get("CONFIG_ROOT") or "/root/.cursor") / "mcp.json"
    server = json.loads(config.read_text())["mcpServers"]["grasp-tool"]
    base, headers = server["url"], server["headers"]
request = urllib.request.Request(base.rstrip("/") + %q, headers=headers)
with urllib.request.urlopen(request, timeout=60) as response:
    with tempfile.NamedTemporaryFile(prefix="grasp-reference-", delete=False) as file:
        shutil.copyfileobj(response, file)
        print(file.name)
PY`, "/references/"+url.PathEscape(refID))
}
