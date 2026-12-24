package blob_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestS3BodyCommit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var mu sync.Mutex
	objects := map[string]string{}
	nput := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PUT":
			objects[r.URL.Path] = string(body)
			nput++
			if strings.HasSuffix(r.URL.Path, "/blob") {
				cancel()
			}
			w.Header().Set("ETag", `"ok"`)
		case "DELETE":
			delete(objects, r.URL.Path)
			w.WriteHeader(204)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	bucket, err := objectstore.NewS3(config.S3Config{Endpoint: server.URL, Bucket: "test", AccessKeyID: "fixture", SecretAccessKey: "fixture", PathStyle: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := blob.New(bucket).Put(ctx, strings.NewReader("uploaded body"), blob.Meta{})
	mu.Lock()
	defer mu.Unlock()
	t.Logf("ref=%q err=%v puts=%d remaining objects=%d", ref, err, nput, len(objects))
	if ref != "" || err == nil || nput != 1 {
		t.Fatal("failed to simulate lost acknowledgement")
	}
	for path, body := range objects {
		if strings.HasSuffix(path, "/blob") && body == "uploaded body" {
			t.Fatal("unpublished body remains after ambiguous first PUT")
		}
	}
}

type unavailableCleanup struct {
	objectstore.Store
}

func (s unavailableCleanup) Delete(context.Context, string) error {
	return errors.New("store temporarily unavailable")
}

func TestLateUploadCleanupAfterRestart(t *testing.T) {
	local, err := databasetest.NewBucket(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	dir := databasetest.Bucket(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := &failMetadata{Store: local, cancel: cancel}
	before := blob.New(first)
	stop := before.StartCleanup(dir)
	ref, err := before.Put(ctx, strings.NewReader("pending"), blob.Meta{})
	stop()
	if ref != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("failed upload: %q %v", ref, err)
	}

	// Simulate a body arriving after the compensating DELETE.
	if _, err := local.Put(t.Context(), first.key, strings.NewReader("late")); err != nil {
		t.Fatal(err)
	}
	after := blob.New(local)

	check := func(want int) {
		t.Helper()
		entries, err := dir.List(t.Context(), "cleanup")
		if err != nil || len(entries) != want {
			t.Fatalf("markers: %d err=%v", len(entries), err)
		}
	}
	now := time.Now()
	blob.RetryForTest(after, dir, t.Context(), now)
	check(1)
	unavailable := blob.New(unavailableCleanup{local})
	blob.RetryForTest(unavailable, dir, t.Context(), now.Add(time.Hour))
	check(1)
	blob.RetryForTest(after, dir, t.Context(), now.Add(2*time.Hour))
	check(0)
	if r, err := local.Open(t.Context(), first.key); !errors.Is(err, os.ErrNotExist) {
		if r != nil {
			_ = r.Close()
		}
		t.Fatalf("late object survived: %v", err)
	}
}
