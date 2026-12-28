package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type fakeArtifacts struct {
	records   map[string]attachments.Artifact
	revisions map[string]bool
	files     map[string]attachments.File
}

func (f fakeArtifacts) SearchArtifactReferences(_ context.Context, _, query string, page int) (attachments.ReferencePage, error) {
	return attachments.ReferencePage{Items: []attachments.Artifact{
		{ID: "a1", Name: query, Kind: "markdown", SessionTitle: "Run title", SessionID: "run-1"},
		{ID: "a2", Name: "plain", Kind: "image", SessionID: "run-2"},
	}, Total: 2, NextPage: page + 1}, nil
}

func (f fakeArtifacts) ArtifactReferenceRecord(_ context.Context, _, id string) (attachments.Artifact, error) {
	if a, ok := f.records[id]; ok {
		return a, nil
	}
	return attachments.Artifact{}, fmt.Errorf("%w: record not found", attachments.ErrReferenceNotFound)
}

func (f fakeArtifacts) HasArtifactRevision(_ context.Context, id string, revision int) (bool, error) {
	return f.revisions[fmt.Sprintf("%s@%d", id, revision)], nil
}

func (f fakeArtifacts) OpenFile(_ context.Context, ref attachments.FileRef) (attachments.File, error) {
	file, ok := f.files[fmt.Sprintf("%s@%d", ref.ID, ref.Revision)]
	if !ok {
		return attachments.File{}, errors.New("missing file")
	}
	return file, nil
}

type readSeekCloser struct{ *strings.Reader }

func (readSeekCloser) Close() error { return nil }

func artifactFixture() fakeArtifacts {
	return fakeArtifacts{
		records:   map[string]attachments.Artifact{"img": {ID: "img", Name: "Chart", Revision: 1}, "a1": {ID: "a1", Name: "Report", Revision: 3}, "new": {ID: "new", Name: "Draft"}},
		revisions: map[string]bool{"a1@2": true},
		files: map[string]attachments.File{
			"a1@2":  {Artifact: attachments.Artifact{Name: "Report", Kind: "markdown"}, MimeType: "text/markdown", Reader: readSeekCloser{strings.NewReader(strings.Repeat("x", artifactExcerptBytes+5))}},
			"img@1": {Artifact: attachments.Artifact{Name: "Chart", Kind: "image"}, MimeType: "image/png", Reader: readSeekCloser{strings.NewReader("png")}},
		},
	}
}

func TestSearchKeepsTheCandidateWireShape(t *testing.T) {
	result, err := artifactActions(artifactFixture()).Search(t.Context(), chatref.ReferenceScope{}, chatref.ReferenceSearchQuery{Query: "Report", Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"lane":"artifact","items":[` +
		`{"kind":"artifact","target":"a1","title":"Report","fileKind":"markdown","source":"Run title"},` +
		`{"kind":"artifact","target":"a2","title":"plain","fileKind":"image","source":"run-2"}],` +
		`"total":2,"nextPage":2,"source":"search"}`
	if string(got) != want {
		t.Fatalf("search result:\n%s\nwant:\n%s", got, want)
	}
}

func TestPrepareValidatesAndPinsRevisions(t *testing.T) {
	actions := artifactActions(artifactFixture())
	prepare := func(target string, revision int) (chatref.Reference, error) {
		return actions.Prepare(t.Context(), chatref.ReferenceScope{}, chatref.ReferenceInput{Target: target, Revision: revision})
	}
	for _, tt := range []struct {
		target   string
		revision int
		status   int
		code     apperr.Code
	}{
		{"a1", -1, http.StatusBadRequest, referencecodes.ReferenceRevisionInvalid},
		{"gone", 0, http.StatusNotFound, referencecodes.ReferenceArtifactNotFound},
		{"a1", 9, http.StatusNotFound, referencecodes.ReferenceRevisionNotFound},
	} {
		_, err := prepare(tt.target, tt.revision)
		var coded *apperr.Error
		if !errors.As(err, &coded) || coded.Status != tt.status || coded.Code != tt.code {
			t.Errorf("prepare(%s, %d) error = %v", tt.target, tt.revision, err)
		}
	}
	for _, tt := range []struct {
		target   string
		revision int
		anchor   string
	}{{"a1", 0, "3"}, {"a1", 3, "3"}, {"a1", 2, "2"}, {"new", 0, "1"}} {
		ref, err := prepare(tt.target, tt.revision)
		if err != nil || ref.Kind != chatref.ReferenceKindArtifact || ref.Target != tt.target || ref.Anchor != tt.anchor {
			t.Errorf("prepare(%s, %d) = %+v, %v; want anchor %s", tt.target, tt.revision, ref, err, tt.anchor)
		}
	}
}

func TestPinMarksDeletedArtifacts(t *testing.T) {
	actions := artifactActions(artifactFixture())
	if ref := actions.Pin(t.Context(), chatref.ReferenceScope{}, chatref.Reference{Target: "gone"}); ref.Error != chatref.ReferenceErrorDeleted {
		t.Fatalf("missing artifact pinned as %+v", ref)
	}
	if ref := actions.Pin(t.Context(), chatref.ReferenceScope{}, chatref.Reference{Target: "a1"}); ref.Error != "" {
		t.Fatalf("existing artifact pinned as %+v", ref)
	}
}

func TestReadInlinesTextExcerptsOnly(t *testing.T) {
	actions := artifactActions(artifactFixture())
	read := func(target, anchor string) (message.ConversationHistoryPage, error) {
		return actions.Read(t.Context(), chatref.ReferenceReadRequest{
			Reference: chatref.Reference{ID: "ref-1", Kind: chatref.ReferenceKindArtifact, Target: target, UserID: "alice", Anchor: anchor},
			Page:      message.ConversationHistoryRequest{Language: i18n.EN},
		})
	}
	page, err := read("a1", "2")
	if err != nil || page.Artifact == nil || !page.Artifact.Truncated || len(page.Artifact.Content) != artifactExcerptBytes ||
		page.Artifact.Revision != 2 || page.Ref != "ref-1" || page.Messages == nil || !strings.Contains(page.Artifact.Download, `get_artifact({"ref":"ref-1"})`) {
		t.Fatalf("text read = %+v, %v", page.Artifact, err)
	}
	page, err = read("img", "1")
	if err != nil || page.Artifact.Content != "" || page.Artifact.Truncated || page.Artifact.MIMEType != "image/png" {
		t.Fatalf("image read = %+v, %v", page.Artifact, err)
	}
	if _, err := read("a1", "0"); err == nil {
		t.Fatal("an invalid revision must fail")
	}
	if _, err := read("missing", "1"); err == nil {
		t.Fatal("a missing file must fail")
	}
}

type failingArtifactRead struct {
	fakeArtifacts
	recordErr, fileErr error
}

func (f failingArtifactRead) ArtifactReferenceRecord(ctx context.Context, userID, id string) (attachments.Artifact, error) {
	if f.recordErr != nil {
		return attachments.Artifact{}, f.recordErr
	}
	return f.fakeArtifacts.ArtifactReferenceRecord(ctx, userID, id)
}

func (f failingArtifactRead) OpenFile(context.Context, attachments.FileRef) (attachments.File, error) {
	return attachments.File{}, f.fileErr
}

func TestReadArtifactDistinguishesMissingFromReadFailure(t *testing.T) {
	req := chatref.ReferenceReadRequest{
		Reference: chatref.Reference{ID: "ref", Kind: chatref.ReferenceKindArtifact, Target: "a1", UserID: "alice", Anchor: "2"},
		Page:      message.ConversationHistoryRequest{Language: i18n.EN},
	}
	lookupFailure := errors.New("private storage detail")
	missing := apperr.New(http.StatusNotFound, referencecodes.ReferenceRevisionNotFound, "missing version", nil)
	for _, tc := range []struct {
		recordErr, fileErr error
		want               i18n.Key
	}{
		{attachments.ErrReferenceNotFound, nil, referencemsg.ReferenceArtifactMissing},
		{nil, missing, referencemsg.ReferenceArtifactMissing},
		{lookupFailure, nil, referencemsg.ReferenceArtifactUnreadable},
		{nil, lookupFailure, referencemsg.ReferenceArtifactUnreadable},
	} {
		reader := failingArtifactRead{artifactFixture(), tc.recordErr, tc.fileErr}
		page, err := readArtifact(t.Context(), reader, req)
		if err == nil || err.Error() != i18n.Text(i18n.EN, tc.want, nil) || page.Artifact != nil {
			t.Errorf("record %v, file %v: got artifact %+v, err %v", tc.recordErr, tc.fileErr, page.Artifact, err)
		}
	}
}
