package artifact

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
	"github.com/cocofhu/grasp/internal/conversationwire"
	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/parts/artifact/source"
)

// artifactExcerptBytes bounds the start of a text artifact included in a reference read.
const artifactExcerptBytes = 8 << 10

type artifactCandidate struct {
	Kind     conversationwire.ReferenceKind `json:"kind"`
	Target   string                         `json:"target"`
	Title    string                         `json:"title"`
	FileKind string                         `json:"fileKind"`
	Source   string                         `json:"source,omitempty"`
}

// artifactActions implements artifact references on top of the artifact module.
func artifactActions(artifacts artifactapi.ReferenceAccess) api.Actions {
	return api.Actions{
		SearchPage: func(ctx context.Context, scope conversationwire.ReferenceScope, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
			return searchArtifacts(ctx, artifacts, scope.UserID, q)
		},
		PrepareReference: func(ctx context.Context, scope conversationwire.ReferenceScope, in conversationwire.ReferenceInput) (conversationwire.Reference, error) {
			return prepareArtifact(ctx, artifacts, scope.UserID, in.Target, in.Revision)
		},
		ReadPage: func(ctx context.Context, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
			return readArtifact(ctx, artifacts, req)
		},
		PinReference: func(ctx context.Context, scope conversationwire.ReferenceScope, ref conversationwire.Reference) conversationwire.Reference {
			if _, err := artifacts.ArtifactReferenceRecord(ctx, scope.UserID, ref.Target); errors.Is(err, artifactapi.ErrReferenceNotFound) {
				ref.Error = conversationwire.ReferenceErrorDeleted
			}
			return ref
		},
	}
}

func searchArtifacts(ctx context.Context, artifacts artifactapi.ReferenceReader, userID string, q conversationwire.ReferenceSearchQuery) (conversationwire.SearchResult, error) {
	page, err := artifacts.SearchArtifactReferences(ctx, userID, q.Query, q.Page)
	if err != nil {
		return conversationwire.SearchResult{}, err
	}
	items := make([]artifactCandidate, 0, len(page.Items))
	for _, a := range page.Items {
		items = append(items, artifactCandidate{Kind: conversationwire.ArtifactReference, Target: a.ID, Title: a.Name, FileKind: a.Kind,
			Source: cmp.Or(a.SessionTitle, a.SessionID)})
	}
	return conversationwire.SearchResult{Lane: string(conversationwire.ArtifactLane), Items: items, Total: &page.Total, NextPage: page.NextPage,
		Source: string(conversationwire.ReferenceSearchSourceSearch)}, nil
}

// prepareArtifact pins the requested revision, or the current one when revision is 0.
func prepareArtifact(ctx context.Context, artifacts artifactapi.ReferenceReader, userID, id string, revision int) (conversationwire.Reference, error) {
	if revision < 0 {
		return conversationwire.Reference{}, apperr.New(http.StatusBadRequest, apperr.ReferenceRevisionInvalid,
			fmt.Sprintf("invalid artifact revision %d", revision), map[string]any{"revision": revision})
	}
	a, err := artifacts.ArtifactReferenceRecord(ctx, userID, id)
	if errors.Is(err, artifactapi.ErrReferenceNotFound) {
		return conversationwire.Reference{}, apperr.New(http.StatusNotFound, apperr.ReferenceArtifactNotFound, "referenced artifact not found", nil)
	}
	if err != nil {
		return conversationwire.Reference{}, err
	}
	current := max(a.Revision, 1)
	if revision > 0 && revision != current {
		exists, err := artifacts.HasArtifactRevision(ctx, a.ID, revision)
		if err != nil {
			return conversationwire.Reference{}, err
		}
		if !exists {
			return conversationwire.Reference{}, apperr.New(http.StatusNotFound, apperr.ReferenceRevisionNotFound,
				fmt.Sprintf("referenced artifact revision v%d not found", revision), map[string]any{"revision": revision})
		}
		current = revision
	}
	return conversationwire.Reference{Kind: conversationwire.ArtifactReference, Target: a.ID, Title: a.Name, Anchor: strconv.Itoa(current)}, nil
}

func readArtifact(ctx context.Context, artifacts artifactapi.ReferenceAccess, req conversationwire.ReferenceReadRequest) (conversationwire.ConversationHistoryPage, error) {
	l, ref := req.Page.Language, req.Reference
	page := conversationwire.ConversationHistoryPage{Ref: ref.ID, HistoryVersion: ref.Anchor, Messages: []conversationwire.ConversationHistoryMessage{}}
	revision, err := conversationwire.ArtifactRevision(l, ref)
	if err != nil {
		return page, err
	}
	if _, err := artifacts.ArtifactReferenceRecord(ctx, ref.UserID, ref.Target); err != nil {
		return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactMissing, nil))
	}
	file, err := artifacts.OpenFile(ctx, artifactapi.FileRef{ID: ref.Target, Revision: revision})
	if err != nil {
		return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactMissing, nil))
	}
	defer func() { _ = file.Reader.Close() }()
	page.Artifact = &conversationwire.ReferenceArtifact{Name: file.Artifact.Name, Kind: file.Artifact.Kind, MIMEType: file.MimeType,
		Revision: revision, Download: artifactDownload(ref.ID)}
	if conversationwire.InlinesArtifactExcerpt(file.Artifact.Kind) {
		data, err := io.ReadAll(io.LimitReader(file.Reader, artifactExcerptBytes+1))
		if err != nil {
			return page, errors.New(prompts.Text(l, prompts.ReferenceArtifactUnreadable, nil))
		}
		page.Artifact.Truncated = len(data) > artifactExcerptBytes
		page.Artifact.Content = strings.ToValidUTF8(string(data[:min(len(data), artifactExcerptBytes)]), "�")
	}
	return page, nil
}

func artifactDownload(refID string) string {
	// Read the session endpoint from the environment or the tool configuration.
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

func Install(h *registry.Host) ([]api.Contribution, error) {
	artifacts, ok := artifactapi.References.Get(h)
	if !ok || artifacts == nil {
		return nil, errors.New("missing artifact reader")
	}
	return []api.Contribution{{Kind: conversationwire.ArtifactReference, Entry: source.New(artifactActions(artifacts))}}, nil
}
