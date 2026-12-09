package mcp_test

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

type deliveryCall struct {
	ctx                        context.Context
	run, node, source, caption string
	name                       string
	revision                   int
}

type recordingArtifactDelivery struct {
	call deliveryCall
	file artifactapi.Attachment
	err  error
}

func (d *recordingArtifactDelivery) Import(ctx context.Context, run, node, path, name string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, run: run, node: node, source: path, name: name}
	return d.file, d.err
}

func (d *recordingArtifactDelivery) SendFile(ctx context.Context, run, node, path, name, caption string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, run: run, node: node, source: path, name: name, caption: caption}
	return d.file, d.err
}

func (d *recordingArtifactDelivery) SendExisting(ctx context.Context, run, node, id string, revision int, caption string) (artifactapi.Attachment, error) {
	d.call = deliveryCall{ctx: ctx, run: run, node: node, source: id, revision: revision, caption: caption}
	return d.file, d.err
}

func TestMCPArtifactFileAdapterContract(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const (
		run  = "test-run"
		node = "test-node"
		path = "workspace/report.txt"
		name = "report.txt"
		id   = "artifact-id"
	)
	deliveryErr := errors.New("artifact delivery failed")
	delivery := &recordingArtifactDelivery{file: artifactapi.Attachment{
		ArtifactID: id, Revision: 3, Name: name, Kind: string(models.ArtifactKindText), MimeType: "text/plain", SizeBytes: 25, Caption: "report",
	}}
	files := mcp.NewArtifactFiles(delivery, artifact.LegacyAttachment)
	wantFile := models.ArtifactAttachment{
		ArtifactID: id, Revision: 3, Name: name, Kind: models.ArtifactKindText, MimeType: "text/plain", SizeBytes: 25, Caption: "report",
	}
	imported, err := files.Import(ctx, run, node, path, name)
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, run: run, node: node, source: path, name: name}, imported, wantFile, err, nil)
	delivery.err = deliveryErr
	sent, err := files.SendFile(ctx, run, node, path, name, "local")
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, run: run, node: node, source: path, name: name, caption: "local"}, sent, wantFile, err, deliveryErr)
	delivery.err = nil
	existing, err := files.SendExisting(ctx, run, node, id, 3, "existing")
	assertDeliveryCall(t, delivery, deliveryCall{ctx: ctx, run: run, node: node, source: id, revision: 3, caption: "existing"}, existing, wantFile, err, nil)
}

func assertDeliveryCall(t *testing.T, delivery *recordingArtifactDelivery, wantCall deliveryCall, got, want models.ArtifactAttachment, gotErr, wantErr error) {
	t.Helper()
	if delivery.call != wantCall || got != want || !errors.Is(gotErr, wantErr) {
		t.Fatalf("delivery result: call %#v, attachment %#v, error %v, want %#v, %#v, %v", delivery.call, got, gotErr, wantCall, want, wantErr)
	}
}
