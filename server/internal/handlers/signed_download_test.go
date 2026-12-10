package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/s3store"
	"github.com/cocofhu/grasp/internal/s3store/s3test"
)

func TestS3DownloadRedirectsOnlyAfterAuthorization(t *testing.T) {
	h, media := newS3DownloadHarness(t)

	for _, tc := range []struct {
		name    string
		path    string
		mode    string
		ok      bool
		status  int
		content string
	}{
		{"public blob", "/api/blobs/" + media.ID(), "", false, 401, ""},
		{"signed audio", "/api/blobs/" + media.ID(), "", true, 302, ""},
		{"same-origin fetch", "/api/blobs/" + media.ID(), "cors", true, 200, "sample audio"},
		{"public file", "/api/artifacts/pdf/download", "", false, 401, ""},
		{"signed PDF download", "/api/artifacts/pdf/download", "", true, 302, ""},
		{"isolated PDF preview", "/api/artifacts/pdf/raw", "", true, 200, s3DownloadPDF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.ok {
				req.Header = h.wsHeader()
			}
			req.Header.Set("Sec-Fetch-Mode", tc.mode)
			w := httptest.NewRecorder()
			h.r.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if w.Code != http.StatusFound {
				if w.Header().Get("Location") != "" || (tc.content != "" && w.Body.String() != tc.content) {
					t.Fatal("unexpected link or body on the proxy path")
				}
				return
			}
			if w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("redirect must keep the credential in an uncacheable response header")
			}
			location, err := url.Parse(w.Header().Get("Location"))
			if err != nil || location.Query().Get("X-Amz-Signature") == "" {
				t.Fatal("signed redirect is missing its signature")
			}
			want := "inline;"
			if strings.Contains(tc.path, "/download") {
				want = "attachment;"
			}
			if !strings.HasPrefix(location.Query().Get("response-content-disposition"), want) {
				t.Fatal("signed redirect used unexpected content disposition")
			}
		})
	}
}

const s3DownloadPDF = "%PDF-1.7\nreport"

func newS3DownloadHarness(t *testing.T) (*harness, blob.Ref) {
	t.Helper()
	h := newHarness(t)
	cfg := s3test.Config(t)
	cfg.SignedDownloads = true
	attachments, err := blob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.h.Blobs = attachments
	media, err := attachments.Put(t.Context(), strings.NewReader("sample audio"), blob.Meta{Name: "theme.mp3", MimeType: "audio/mpeg"})
	if err != nil {
		t.Fatal(err)
	}
	objectClient, err := s3store.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := objectClient.MarkStorageReady(t.Context()); err != nil {
		t.Fatal(err)
	}
	payloads, err := filestore.NewFromConfig(config.StorageConfig{Driver: config.StorageS3, S3: cfg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(payloads.Close)
	ref, _, err := payloads.Put(t.Context(), strings.NewReader(s3DownloadPDF), filestore.Binary)
	if err != nil {
		t.Fatal(err)
	}
	arts := s3ArtifactReader{
		Service: h.h.Arts,
		open: func(ctx context.Context, _ artifactapi.FileRef) (artifactapi.File, error) {
			r, err := payloads.Open(ctx, ref)
			return artifactapi.File{
				Artifact: artifactapi.Artifact{ID: "pdf", Name: "report.pdf"},
				Reader:   r,
				MimeType: "application/pdf",
			}, err
		},
	}
	h.h.Arts = arts

	return h, media
}

type s3ArtifactReader struct {
	artifactapi.Service
	open func(context.Context, artifactapi.FileRef) (artifactapi.File, error)
}

func (s s3ArtifactReader) OpenFile(ctx context.Context, ref artifactapi.FileRef) (artifactapi.File, error) {
	return s.open(ctx, ref)
}
