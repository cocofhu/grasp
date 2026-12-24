package handlers

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestGetBlobSniffsImageMIMEWithoutRewritingStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := blob.NewMemory()
	webp := []byte("RIFF\x00\x00\x00\x00WEBP extra-bytes-keep-original")
	storedMIME := "image/jpeg; charset=utf-8"
	ref, err := store.Put(context.Background(), bytes.NewReader(webp), blob.Meta{
		MimeType: storedMIME,
		Name:     "70345B2BE",
	})
	if err != nil {
		t.Fatal(err)
	}

	h := &Handlers{Blobs: store}
	r := gin.New()
	r.GET("/api/blobs/:id", h.GetBlob)

	id := strings.TrimPrefix(ref.String(), "blob:")

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/blobs/"+id, nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/webp" {
		t.Fatalf("Content-Type = %q want image/webp (g2.1)", ct)
	}
	if strings.Contains(w.Header().Get("Content-Type"), "charset") {
		t.Fatalf("Content-Type still has charset: %q", w.Header().Get("Content-Type"))
	}
	body, _ := io.ReadAll(w.Body)
	if !bytes.Equal(body, webp) {
		t.Fatalf("response bytes rewritten")
	}

	_, meta, err := store.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if meta.MimeType != storedMIME {
		t.Fatalf("store meta rewritten: %q want %q (g2.2)", meta.MimeType, storedMIME)
	}
	rc, _, err := store.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(stored, webp) {
		t.Fatalf("store bytes rewritten (g2.2)")
	}
}

func TestAttachmentRanges(t *testing.T) {
	bucketlocal, err := databasetest.NewBucket(t.TempDir(), 0)
	local := blob.New(bucketlocal)
	if err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]blob.Store{"memory": blob.NewMemory(), "local": local} {
		t.Run(name, func(t *testing.T) {
			checkAttachmentRanges(t, store)
		})
	}
}

func checkAttachmentRanges(t *testing.T, store blob.Store) {
	t.Helper()
	raw := strings.Repeat("media-", 200)
	ref, err := store.Put(context.Background(), strings.NewReader(raw), blob.Meta{MimeType: "application/octet-stream", Name: "演示.webm"})
	if err != nil {
		t.Fatal(err)
	}
	h := &Handlers{Blobs: store}
	r := gin.New()
	r.GET("/blobs/:id", h.GetBlob)
	r.HEAD("/blobs/:id", h.GetBlob)
	for _, tc := range []struct {
		method, byteRange  string
		status             int
		body, contentRange string
	}{
		{http.MethodGet, "", http.StatusOK, raw, ""},
		{http.MethodGet, "bytes=0-3", http.StatusPartialContent, raw[:4], "bytes 0-3/1200"},
		{http.MethodGet, "bytes=512-", http.StatusPartialContent, raw[512:], "bytes 512-1199/1200"},
		{http.MethodGet, "bytes=-6", http.StatusPartialContent, raw[len(raw)-6:], "bytes 1194-1199/1200"},
		{http.MethodHead, "", http.StatusOK, "", ""},
	} {
		t.Run(tc.method+tc.byteRange, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/blobs/"+ref.ID(), nil)
			req.Header.Set("Range", tc.byteRange)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || w.Body.String() != tc.body {
				t.Fatalf("status/body: %d %q", w.Code, w.Body.String())
			}
			if w.Header().Get("Content-Type") != "video/webm" || w.Header().Get("Accept-Ranges") != "bytes" || w.Header().Get("Content-Range") != tc.contentRange {
				t.Fatalf("media headers: %v", w.Header())
			}
			if !strings.Contains(w.Header().Get("Content-Disposition"), "filename*=utf-8''") {
				t.Fatalf("original unicode filename missing: %s", w.Header().Get("Content-Disposition"))
			}
			wantLength := len(tc.body)
			if tc.method == http.MethodHead {
				wantLength = len(raw)
			}
			if w.Header().Get("Content-Length") != strconv.Itoa(wantLength) {
				t.Fatalf("content-length: %v", w.Header())
			}
		})
	}
	for _, byteRange := range []string{"bytes=9999-", "bytes=bad"} {
		req := httptest.NewRequest(http.MethodGet, "/blobs/"+ref.ID(), nil)
		req.Header.Set("Range", byteRange)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("range %s: %d", byteRange, w.Code)
		}
	}
}

func TestFullDownloadRejectsCorruptBlob(t *testing.T) {
	root := t.TempDir()
	bucketstore, err := databasetest.NewBucket(root, 0)
	store := blob.New(bucketstore)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handlers{Blobs: store}
	r := gin.New()
	r.GET("/blobs/:id", h.GetBlob)
	for _, size := range []int{511, 512, 65536, 2 << 20} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			data := bytes.Repeat([]byte("z"), size)
			ref, err := store.Put(t.Context(), bytes.NewReader(data), blob.Meta{Name: "probe.bin"})
			if err != nil {
				t.Fatal(err)
			}
			get := func(fallback bool) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/blobs/"+ref.ID(), nil)
				if fallback {
					req.Header.Set("Range", "bytes=1-4")
					req.Header.Set("If-Range", `"different"`)
				}
				r.ServeHTTP(w, req)
				return w
			}
			if w := get(false); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), data) {
				t.Fatal("valid object rejected")
			}
			data[size-1] = 'x'
			if err := os.WriteFile(filepath.Join(root, ref.ID()[:2], ref.ID(), "blob"), data, 0600); err != nil {
				t.Fatal(err)
			}
			for _, fallback := range []bool{false, true} {
				w := get(fallback)
				if w.Code != http.StatusInternalServerError || bytes.Contains(w.Body.Bytes(), data[:256]) {
					t.Fatalf("corrupt response: %d %d bytes", w.Code, w.Body.Len())
				}
				if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Security-Policy") == "" {
					t.Fatal("missing attachment headers on read failure")
				}
			}
		})
	}
}
