package mcp_test

import (
	"context"
	"errors"
	"testing"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

type deliveryCall struct {
	ctx                      context.Context
	session, source, caption string
	name                     string
	revision                 int
}

type recordingArtifactDelivery struct {
	call deliveryCall
	file artifactapi.Attachment
	err  error
}

func (d *recordingArtifactDelivery) Import(ctx context.Context, session, path, name string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, session: session, source: path, name: name}
	return d.file, d.err
}

func (d *recordingArtifactDelivery) SendFile(ctx context.Context, session, path, name, caption string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, session: session, source: path, name: name, caption: caption}
	return d.file, d.err
}

func (d *recordingArtifactDelivery) SendExisting(ctx context.Context, session, id string, revision int, caption string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, session: session, source: id, revision: revision, caption: caption}
	return d.file, d.err
}

func TestMCPArtifactFileAdapterContract(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const (
		session = "test-session"
		path    = "workspace/report.txt"
		name    = "report.txt"
		id      = "artifact-id"
	)
	deliveryErr := errors.New("artifact delivery failed")
	delivery := &recordingArtifactDelivery{file: artifactapi.Attachment{
		ArtifactID: id, Revision: 3, Name: name, Kind: string(models.ArtifactKindText), MimeType: "text/plain", SizeBytes: 25, Caption: "report",
	}}
	files := mcp.NewArtifactFiles(delivery, conversation.MessageAttachment)
	wantFile := models.ArtifactAttachment{
		ArtifactID: id, Revision: 3, Name: name, Kind: models.ArtifactKindText, MimeType: "text/plain", SizeBytes: 25, Caption: "report",
	}
	imported, err := files.Import(ctx, session, path, name)
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, session: session, source: path, name: name}, imported, wantFile, err, nil)
	delivery.err = deliveryErr
	sent, err := files.SendFile(ctx, session, path, name, "local")
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, session: session, source: path, name: name, caption: "local"}, sent, wantFile, err, deliveryErr)
	delivery.err = nil
	existing, err := files.SendExisting(ctx, session, id, 3, "existing")
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, session: session, source: id, revision: 3, caption: "existing"}, existing, wantFile, err, nil)
}

func assertDeliveryCall(t *testing.T, delivery *recordingArtifactDelivery, wantCall deliveryCall, got, want models.ArtifactAttachment, gotErr, wantErr error) {
	t.Helper()
	if delivery.call != wantCall || got != want || !errors.Is(gotErr, wantErr) {
		t.Fatalf("delivery result: call %#v, attachment %#v, error %v, want %#v, %#v, %v", delivery.call, got, gotErr, wantCall, want, wantErr)
	}
}
