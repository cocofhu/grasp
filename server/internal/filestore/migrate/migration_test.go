package migrate_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/filestore/api"
	"github.com/cocofhu/grasp/internal/filestore/filestoretest"
	"github.com/cocofhu/grasp/internal/filestore/migrate"
	"github.com/cocofhu/grasp/internal/filestore/s3"
	"github.com/cocofhu/grasp/internal/s3store/s3test"
)

const archiveID = "92607a1a-611b-41e9-8c4b-92bff3c148e9"

func TestMigrateStorage(t *testing.T) {
	cfg := s3test.Config(t)
	cfg.Prefix = "migrate/tenant"
	checkMigration(t, cfg)
}

func TestMigrateStorageLive(t *testing.T) {
	endpoint := os.Getenv("GRASP_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("GRASP_TEST_S3_ENDPOINT is not configured")
	}
	cfg := config.StorageS3Config{S3BucketConfig: config.S3BucketConfig{
		Endpoint: endpoint, Bucket: "grasp-files", PathStyle: true, Prefix: "grasp-acceptance/" + uuid.NewString(),
		AccessKeyID: "grasp-test", SecretAccessKey: "grasp-storage-test",
	}}
	checkMigration(t, cfg)
	checkSignedMultipart(t, cfg)
	filestoretest.RunContractTests(t, func(ctx context.Context, _ string) (api.Backend, error) {
		caseCfg := cfg
		caseCfg.Prefix += "/" + uuid.NewString()
		return s3.New(ctx, caseCfg)
	})
}

func checkMigration(t *testing.T, s3Config config.StorageS3Config) {
	t.Helper()
	ctx := t.Context()
	cfg := config.StorageConfig{Driver: config.StorageS3, BlobsRoot: t.TempDir(), S3: s3Config}
	localBlobs, err := blob.NewLocalFS(cfg.BlobsRoot)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := localBlobs.Put(ctx, strings.NewReader("attachment"), blob.Meta{Name: "说明.txt", MimeType: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	localPayloads, err := filestore.New(filepath.Join(cfg.BlobsRoot, "payloads"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(localPayloads.Close)
	shared := put(t, localPayloads, ctx, "payload")
	archivedCtx, err := localPayloads.PrepareWorkspaceArchive(ctx, archiveID)
	if err != nil {
		t.Fatal(err)
	}
	archived := put(t, localPayloads, archivedCtx, "archived payload")
	if _, err := filestore.NewFromConfig(cfg); err == nil {
		t.Fatal("S3 provider opened before migration was verified")
	}
	if outcome, err := migrate.Copy(ctx, cfg, false, false); err != nil || outcome.Copied != 4 || outcome.Verified != 0 {
		t.Fatalf("migrate to S3: %+v, %v", outcome, err)
	}
	if outcome, err := migrate.Copy(ctx, cfg, false, false); err != nil || outcome.Copied != 0 || outcome.Verified != 4 {
		t.Fatalf("resume to S3: %+v, %v", outcome, err)
	}
	remoteBlobs, err := blob.NewS3(cfg.S3)
	if err != nil {
		t.Fatal(err)
	}
	checkBlob(t, remoteBlobs, ref, "attachment", "说明.txt")
	remotePayloads, err := filestore.NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remotePayloads.Close)
	checkPayload(t, remotePayloads, shared, "payload")
	checkPayload(t, remotePayloads, archived, "archived payload")
	remoteOnly := put(t, remotePayloads, ctx, "written after switching")
	remoteBlob, err := remoteBlobs.Put(ctx, strings.NewReader("new blob"), blob.Meta{Name: "new.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if outcome, err := migrate.Copy(ctx, cfg, true, false); err != nil || outcome.Copied != 3 || outcome.Verified != 4 {
		t.Fatalf("rollback to local: %+v, %v", outcome, err)
	}
	checkPayload(t, localPayloads, remoteOnly, "written after switching")
	checkBlob(t, localBlobs, remoteBlob, "new blob", "new.txt")
	if err := remotePayloads.RemoveWorkspaceArchive(ctx, archiveID); err != nil {
		t.Fatal(err)
	}
	if _, err := remotePayloads.Open(ctx, archived); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("removed archive payload open: %v", err)
	}
	checkPayload(t, remotePayloads, shared, "payload")
}

func put(t *testing.T, s *filestore.Store, ctx context.Context, text string) string {
	t.Helper()
	ref, size, err := s.Put(ctx, strings.NewReader(text), filestore.Text)
	if err != nil || size != int64(len(text)) {
		t.Fatalf("put %q: %s %d %v", text, ref, size, err)
	}
	return ref
}

func checkPayload(t *testing.T, s *filestore.Store, ref, want string) {
	t.Helper()
	got, err := s.Read(t.Context(), ref)
	if err != nil || string(got) != want {
		t.Fatalf("read payload %q: %q, %v", ref, got, err)
	}
}

func checkBlob(t *testing.T, s blob.Store, ref blob.Ref, want, name string) {
	t.Helper()
	rd, meta, err := s.Open(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rd.Close() }()
	got, err := io.ReadAll(rd)
	if err != nil || string(got) != want || meta.Name != name {
		t.Fatalf("read attachment %q: %+v %q, %v", ref, meta, got, err)
	}
}

func checkSignedMultipart(t *testing.T, cfg config.StorageS3Config) {
	t.Helper()
	public, err := url.Parse(cfg.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	public.Host = "localhost:" + public.Port()
	cfg.PublicEndpoint, cfg.SignedDownloads = public.String(), true
	backend, err := s3.New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close(context.Background()) })
	payload := bytes.Repeat([]byte("abcdefghijk"), 900000)
	key, size, err := backend.Put(t.Context(), bytes.NewReader(payload), int64(len(payload)))
	if err != nil || size != int64(len(payload)) {
		t.Fatalf("multipart upload: %d, %v", size, err)
	}
	signer, ok := backend.(api.Presigner)
	if !ok {
		t.Fatal("S3 provider does not support signed GET")
	}
	options := filestore.DownloadOptions("report.html", "text/html", false)
	signed, err := signer.PresignGet(t.Context(), key.ArchiveID, key.Digest, options)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, signed, nil)
	if err != nil || request.URL.Host != public.Host || request.URL.Query().Get("X-Amz-Expires") != "300" {
		t.Fatal("signed GET did not use configured public host and lifetime")
	}
	request.Header.Set("Range", "bytes=37-41")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal("signed range request failed")
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(response.Body, 16))
	if err != nil || response.StatusCode != http.StatusPartialContent || !bytes.Equal(body, payload[37:42]) {
		t.Fatalf("signed range returned HTTP %d and %q", response.StatusCode, body)
	}
	if got := response.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Fatalf("signed download disposition %q", got)
	}
	if got := response.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("signed download content type %q", got)
	}
	options.Sandbox = true
	if sandboxURL, err := signer.PresignGet(t.Context(), key.ArchiveID, key.Digest, options); err != nil || sandboxURL != "" {
		t.Fatal("sandbox signatures must respect the sandbox-direct setting")
	}
}

func TestCorruptLocalPayloadCannotEnableS3(t *testing.T) {
	c := config.StorageConfig{Driver: config.StorageS3, BlobsRoot: t.TempDir(), S3: s3test.Config(t)}
	dir := filepath.Join(c.BlobsRoot, "payloads")
	s, err := filestore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ref := put(t, s, t.Context(), "original bytes")
	_, digest, _ := filestore.Parse(ref)
	if err := os.WriteFile(filepath.Join(dir, "sha256", digest[:2], digest), []byte("corrupted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Copy(t.Context(), c, false, false); err == nil {
		t.Fatal("migration accepted bytes that did not match their content hash")
	}
	if s, err := filestore.NewFromConfig(c); err == nil {
		s.Close()
		t.Fatal("migration completion mark was published after failure")
	}
}
