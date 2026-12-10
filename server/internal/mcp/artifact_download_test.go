package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/mcptest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/s3store"
	"github.com/cocofhu/grasp/internal/s3store/s3test"
)

func TestMCPArtifactDownloadUsesSandboxStoragePolicy(t *testing.T) {
	cfg := s3test.Config(t)
	cfg.SandboxDirect = true
	client, err := s3store.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.MarkStorageReady(t.Context()); err != nil {
		t.Fatal(err)
	}
	store, err := filestore.NewFromConfig(config.StorageConfig{Driver: config.StorageS3, S3: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	ref, _, err := store.Put(t.Context(), strings.NewReader("%PDF-1.4\nreport"), filestore.Binary)
	if err != nil {
		t.Fatal(err)
	}
	record := api.Artifact{ID: "report-id", Name: "folder/report.pdf", Revision: 2, Kind: string(models.ArtifactKindPDF)}
	service := &downloadService{record: record, open: func(ctx context.Context) (io.ReadSeekCloser, error) {
		return store.Open(ctx, ref)
	}}
	host := mcp.NewHost(mcp.NewArtifactStore(service))
	const runID = "scope-one"
	token := mcptest.Grant(host, runID)
	host.SetActiveNode(runID, "writer", nil, "")
	t.Cleanup(func() { mcptest.End(host, runID) })
	if _, err := host.ResolveRunArtifactDownload(runID, "other", record.Name); !errors.Is(err, mcp.ErrUnauthorized) {
		t.Fatal("run with a different token was authorized")
	}
	if _, err := host.ResolveRunArtifactDownload(runID, token, "other.pdf"); err == nil {
		t.Fatal("unrelated artifact was authorized")
	}
	if got, err := host.ResolveRunArtifactDownload(runID, token, record.Name); err != nil || got.ID != record.ID {
		t.Fatal("an authorized record did not resolve")
	}
	signed := readDownload(t, host, runID, token, record.Name)
	if signed.Host == "" || signed.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("S3 sandbox download was not signed")
	}
	if service.opened != (api.FileRef{ID: record.ID, Revision: record.Revision}) {
		t.Fatal("signing used a different revision")
	}

	service.open = func(context.Context) (io.ReadSeekCloser, error) {
		return memoryDownload{bytes.NewReader(nil)}, nil
	}
	fallback := readDownload(t, host, runID, token, record.Name)
	if fallback.Path != "/mcp/runs/scope-one/artifact" || fallback.Query().Get("name") != record.Name ||
		fallback.Query().Get("revision") != "2" || fallback.Query().Get("id") != record.ID {
		t.Fatal("proxy download did not retain the authorized artifact and revision")
	}
	service.open = func(context.Context) (io.ReadSeekCloser, error) { return nil, errors.New("offline") }
	if got := readDownload(t, host, runID, token, record.Name); got.String() != fallback.String() {
		t.Fatal("unavailable signer changed the proxy download")
	}
}

func readDownload(t *testing.T, host *mcp.Host, runID, token, name string) *url.URL {
	t.Helper()
	text, err := host.ReadArtifact(runID, token, name)
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Download string }
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatal(err)
	}
	found, err := url.Parse(body.Download)
	if err != nil {
		t.Fatal("invalid download URL")
	}
	return found
}

type memoryDownload struct{ *bytes.Reader }

func (memoryDownload) Close() error { return nil }

type downloadService struct {
	api.Service
	record api.Artifact
	open   func(context.Context) (io.ReadSeekCloser, error)
	opened api.FileRef
}

func (s *downloadService) GetRecord(_ context.Context, runID, name string) (api.Artifact, bool) {
	return s.record, runID == "scope-one" && name == s.record.Name
}

func (s *downloadService) OpenFile(ctx context.Context, ref api.FileRef) (api.File, error) {
	s.opened = ref
	file, err := s.open(ctx)
	return api.File{Artifact: s.record, Reader: file, MimeType: "application/pdf"}, err
}

func (s *downloadService) List(_ context.Context, runID string) []api.Info {
	if runID == "scope-one" {
		return []api.Info{{Name: s.record.Name, Node: "writer"}}
	}
	return nil
}
