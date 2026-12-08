package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func ArtifactReferenceRevision(l lang.Tag, ref models.MessageReference) (int, error) {
	revision, err := strconv.Atoi(ref.Anchor)
	if ref.Kind != models.ReferenceKindArtifact || ref.Target == "" || ref.UserID == "" || err != nil || revision < 1 {
		return 0, errors.New(prompts.Text(l, prompts.ReferenceArtifactInvalid, nil))
	}
	return revision, nil
}

func (s *ConversationHistoryService) ReadArtifactReference(l lang.Tag, ref models.MessageReference) (mcp.ConversationHistoryPage, error) {
	page := mcp.ConversationHistoryPage{Ref: ref.ID, HistoryVersion: ref.Anchor, Messages: []mcp.ConversationHistoryMessage{}}
	revision, err := ArtifactReferenceRevision(l, ref)
	if err != nil {
		return page, err
	}
	file, err := artifact.APIOf(artifact.NewLegacyService(s.db.For(context.Background()))).OpenFile(context.Background(), api.FileRef{ID: ref.Target, Revision: revision})
	if err != nil {
		return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactMissing, nil))
	}
	defer func() { _ = file.Reader.Close() }()
	page.Artifact = &mcp.ReferenceArtifact{Name: file.Artifact.Name, Kind: file.Artifact.Kind, MIMEType: file.MimeType, Revision: revision,
		Download: artifactReferenceDownload(ref.ID)}
	switch models.ArtifactKind(file.Artifact.Kind) {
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
