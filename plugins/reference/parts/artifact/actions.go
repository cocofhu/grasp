package artifact

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
	"github.com/cocofhu/grasp/plugins/reference/parts/artifact/source"
)

// artifactExcerptBytes bounds the start of a text artifact included in a reference read.
const artifactExcerptBytes = 8 << 10

type artifactCandidate struct {
	Kind     chatref.ReferenceKind `json:"kind"`
	Target   string                `json:"target"`
	Title    string                `json:"title"`
	FileKind string                `json:"fileKind"`
	Source   string                `json:"source,omitempty"`
}

// artifactActions implements artifact references on top of the artifact module.
func artifactActions(artifacts attachments.ReferenceAccess) api.Actions {
	return api.Actions{
		SearchPage: func(ctx context.Context, scope chatref.ReferenceScope, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
			return searchArtifacts(ctx, artifacts, scope.UserID, q)
		},
		PrepareReference: func(ctx context.Context, scope chatref.ReferenceScope, in chatref.ReferenceInput) (chatref.Reference, error) {
			return prepareArtifact(ctx, artifacts, scope.UserID, in.Target, in.Revision)
		},
		ReadPage: func(ctx context.Context, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
			return readArtifact(ctx, artifacts, req)
		},
		PinReference: func(ctx context.Context, scope chatref.ReferenceScope, ref chatref.Reference) chatref.Reference {
			if _, err := artifacts.ArtifactReferenceRecord(ctx, scope.UserID, ref.Target); errors.Is(err, attachments.ErrReferenceNotFound) {
				ref.Error = chatref.ReferenceErrorDeleted
			}
			return ref
		},
	}
}

func searchArtifacts(ctx context.Context, artifacts attachments.ReferenceReader, userID string, q chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
	page, err := artifacts.SearchArtifactReferences(ctx, userID, q.Query, q.Page)
	if err != nil {
		return chatref.SearchResult{}, err
	}
	items := make([]artifactCandidate, 0, len(page.Items))
	for _, a := range page.Items {
		items = append(items, artifactCandidate{Kind: chatref.ReferenceKindArtifact, Target: a.ID, Title: a.Name, FileKind: a.Kind,
			Source: cmp.Or(a.SessionTitle, a.SessionID)})
	}
	return chatref.SearchResult{Lane: string(chatref.SearchLaneArtifact), Items: items, Total: &page.Total, NextPage: page.NextPage,
		Source: string(gitref.ReferenceSearchSourceSearch)}, nil
}

// prepareArtifact pins the requested revision, or the current one when revision is 0.
func prepareArtifact(ctx context.Context, artifacts attachments.ReferenceReader, userID, id string, revision int) (chatref.Reference, error) {
	if revision < 0 {
		return chatref.Reference{}, apperr.New(http.StatusBadRequest, referencecodes.ReferenceRevisionInvalid,
			fmt.Sprintf("invalid artifact revision %d", revision), map[string]any{"revision": revision})
	}
	a, err := artifacts.ArtifactReferenceRecord(ctx, userID, id)
	if errors.Is(err, attachments.ErrReferenceNotFound) {
		return chatref.Reference{}, apperr.New(http.StatusNotFound, referencecodes.ReferenceArtifactNotFound, "referenced artifact not found", nil)
	}
	if err != nil {
		return chatref.Reference{}, err
	}
	current := max(a.Revision, 1)
	if revision > 0 && revision != current {
		exists, err := artifacts.HasArtifactRevision(ctx, a.ID, revision)
		if err != nil {
			return chatref.Reference{}, err
		}
		if !exists {
			return chatref.Reference{}, apperr.New(http.StatusNotFound, referencecodes.ReferenceRevisionNotFound,
				fmt.Sprintf("referenced artifact revision v%d not found", revision), map[string]any{"revision": revision})
		}
		current = revision
	}
	return chatref.Reference{Kind: chatref.ReferenceKindArtifact, Target: a.ID, Title: a.Name, Anchor: strconv.Itoa(current)}, nil
}

// File access reports hidden metadata through the reference contract and a
// missing stored version through the file service's public status.
func artifactReadError(l i18n.Tag, err error) error {
	var public *apperr.Error
	if errors.Is(err, attachments.ErrReferenceNotFound) || errors.Is(err, attachments.ErrNotFound) ||
		(errors.As(err, &public) && (public.Status == http.StatusNotFound || public.Status == http.StatusForbidden)) {
		return errors.New(i18n.Text(l, referencemsg.ReferenceArtifactMissing, nil))
	}
	return errors.New(i18n.Text(l, referencemsg.ReferenceArtifactUnreadable, nil))
}

var errInvalidArtifact = fmt.Errorf("invalid artifact reference: %w", attachments.ErrReferenceNotFound)

// pinnedFile checks current visibility, but never substitutes the current
// revision for the one chosen when the reference was prepared.
func pinnedFile(ctx context.Context, artifacts attachments.ReferenceReader, ref chatref.Reference) (attachments.FileRef, error) {
	revision, err := strconv.Atoi(ref.Anchor)
	if ref.Kind != chatref.ReferenceKindArtifact || ref.Target == "" || ref.UserID == "" || err != nil || revision < 1 {
		return attachments.FileRef{}, errInvalidArtifact
	}
	if _, err := artifacts.ArtifactReferenceRecord(ctx, ref.UserID, ref.Target); err != nil {
		return attachments.FileRef{}, err
	}
	return attachments.FileRef{ID: ref.Target, Revision: revision}, nil
}

func inlinesExcerpt(kind string) bool {
	switch attachments.ArtifactKind(kind) {
	case attachments.ArtifactKindText, attachments.ArtifactKindMarkdown, attachments.ArtifactKindJSON, attachments.ArtifactKindYAML, attachments.ArtifactKindHTML:
		return true
	} //exhaustive:ignore Only these text formats supply an inline excerpt.
	return false
}

func readArtifact(ctx context.Context, artifacts attachments.ReferenceAccess, req chatref.ReferenceReadRequest) (message.ConversationHistoryPage, error) {
	l, ref := req.Page.Language, req.Reference
	page := message.ConversationHistoryPage{Ref: ref.ID, HistoryVersion: ref.Anchor, Messages: []message.ConversationHistoryMessage{}}
	pin, err := pinnedFile(ctx, artifacts, ref)
	if errors.Is(err, errInvalidArtifact) {
		return page, errors.New(i18n.Text(l, referencemsg.ReferenceArtifactInvalid, nil))
	}
	if err != nil {
		return page, artifactReadError(l, err)
	}
	file, err := artifacts.OpenFile(ctx, pin)
	if err != nil {
		return page, artifactReadError(l, err)
	}
	defer func() { _ = file.Reader.Close() }()
	page.Artifact = &message.ReferenceArtifact{Name: file.Artifact.Name, Kind: file.Artifact.Kind, MIMEType: file.MimeType,
		Revision: pin.Revision, Download: artifactDownload(ref.ID)}
	if inlinesExcerpt(file.Artifact.Kind) {
		data, err := io.ReadAll(io.LimitReader(file.Reader, artifactExcerptBytes+1))
		if err != nil {
			return page, errors.New(i18n.Text(l, referencemsg.ReferenceArtifactUnreadable, nil))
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

//go:embed locales
var files embed.FS

var readHelp = i18n.MustLoad(files).Key("read_help")

type Inputs struct{ Artifacts attachments.ReferenceAccess }

func Install(in Inputs) ([]api.Contribution, error) {
	artifacts := in.Artifacts
	if artifacts == nil {
		return nil, errors.New("missing artifact reader")
	}
	entry := source.New(artifactActions(artifacts))
	entry.File = func(ctx context.Context, ref chatref.Reference) (attachments.FileRef, error) {
		return pinnedFile(ctx, artifacts, ref)
	}
	return []api.Contribution{{Help: readHelp, Kind: chatref.ReferenceKindArtifact, Entry: entry}}, nil
}
