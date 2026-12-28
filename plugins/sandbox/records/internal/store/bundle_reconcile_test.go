package store

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func TestBundleLostReply(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { lostReply(t, "") })
	t.Run("PostgreSQL", func(t *testing.T) { lostReply(t, databasetest.PostgresDSN(t)) })
}

// Drop the first successful PUT response and all subsequent precondition
// responses. The SDK sees a broken connection on every attempt.
func lostReply(t *testing.T, dsn string) {
	target, err := url.Parse(testEndpoint(t))
	if err != nil {
		t.Fatal(err)
	}
	var writes, conflicts, reads atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = func(r *http.Response) error {
		req := r.Request
		if !strings.Contains(req.URL.Path, "/bootstrap/sha256/") {
			return nil
		}
		switch req.Method {
		case http.MethodPut:
			if req.Header.Get("If-None-Match") != "*" {
				t.Error("unconditional write")
			}
			switch r.StatusCode {
			case http.StatusOK:
				writes.Add(1)
			case http.StatusPreconditionFailed:
				conflicts.Add(1)
			default:
				t.Errorf("unexpected PUT status %d", r.StatusCode)
			}
			return io.ErrUnexpectedEOF
		case http.MethodGet:
			reads.Add(1)
		default:
			t.Errorf("unexpected operation %s", req.Method)
		}
		return nil
	}
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	server := httptest.NewServer(proxy)
	t.Cleanup(server.Close)
	store, bucket := replica(t, t.TempDir(), server.URL, dsn)
	now, err := store.records.ActivityTime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ttl := now.Truncate(30 * time.Minute).Add(45 * time.Minute).Sub(now)
	var items []download
	for i, name := range []string{"first", "second"} {
		seedOwner(t, store, name)
		set, err := store.Publish(t.Context(), name, ttl, version(0))
		if err != nil || len(set.Refs) != 1 {
			t.Fatalf("lost reply: %v", err)
		}
		items = append(items, download{set.Refs[0], set.Token})
		if writes.Load() != 1 || conflicts.Load() != int32(2+3*i) || reads.Load() != int32(i+1) {
			t.Fatalf("writes=%d conflicts=%d verification reads=%d", writes.Load(), conflicts.Load(), reads.Load())
		}
		var row sandboxschema.Sandbox
		if err := store.records.db.For(t.Context()).Where("name = ?", name).First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 1 {
			t.Fatalf("expected one grant per project: %v", err)
		}
	}
	for i, item := range items {
		checkDownload(t, store, item, version(0))
		rejectDownload(t, store, item.Ref, items[1-i].Token)
	}
	if keys, err := bucket.List(t.Context(), "sha256"); err != nil || len(keys) != 1 {
		t.Fatalf("expected a single shared object: %v %v", keys, err)
	}
}

type uncertainBucket struct {
	objectstore.ImmutableBucket
	t      *testing.T
	fault  string
	cancel context.CancelFunc
	key    string
	reads  int
	stored []byte
}

func (b *uncertainBucket) Create(ctx context.Context, key string, data []byte) error {
	if !bytes.Equal(data, version(1)) {
		return b.ImmutableBucket.Create(ctx, key, data)
	}
	if b.key != "" {
		b.t.Fatal("publication retried PUT")
	}
	b.key = key
	b.stored = data
	switch b.fault {
	case "missing":
		b.stored = nil
		return objectstore.ErrCreateUncertain
	case "short":
		b.stored = data[:len(data)-1]
	case "long":
		b.stored = append(bytes.Clone(data), 0)
	case "different":
		b.stored = version(3)
	}
	if err := b.ImmutableBucket.Create(ctx, key, b.stored); err != nil {
		b.t.Fatal(err)
	}
	switch b.fault {
	case "cancelled":
		b.cancel()
	case "denied":
		return os.ErrPermission
	case "unclassified":
		return errors.New("object storage create failed (0)")
	}
	return objectstore.ErrCreateUncertain
}

func (b *uncertainBucket) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if b.key != "" {
		b.reads++
		if key != b.key {
			b.t.Fatal("verification used another key")
		}
		if b.fault == "read error" {
			return nil, io.ErrUnexpectedEOF
		}
	}
	return b.ImmutableBucket.Open(ctx, key)
}

func (b *uncertainBucket) Delete(context.Context, string) error {
	b.t.Fatal("publication deleted an object")
	return nil
}

func TestBundleUnconfirmedSetRollback(t *testing.T) {
	for _, fault := range []string{"missing", "short", "long", "different", "read error", "cancelled", "denied", "unclassified"} {
		t.Run(fault, func(t *testing.T) {
			store, bucket := bundleFixture(t)
			previous := publish(t, store, version(2))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := &uncertainBucket{ImmutableBucket: bucket, t: t, fault: fault, cancel: cancel}
			store.objects = b
			set, err := store.Publish(ctx, "reserved", time.Minute, version(0), version(1))
			if err == nil || set.Grant != "" || set.Token != "" || len(set.Refs) != 0 || b.key == "" {
				t.Fatalf("unconfirmed publication: %v", err)
			}
			wantReads := 1
			if fault == "cancelled" || fault == "denied" || fault == "unclassified" {
				wantReads = 0
			}
			if b.reads != wantReads {
				t.Fatalf("verification reads = %d, want %d", b.reads, wantReads)
			}
			var row sandboxschema.Sandbox
			if err := store.records.db.For(t.Context()).First(&row).Error; err != nil || len(row.WorkspaceLeases.Bundles) != 1 {
				t.Fatalf("partial grant: %v", err)
			}
			store.objects = bucket
			checkDownload(t, store, download{previous.Refs[0], previous.Token}, version(2))
			r, err := bucket.Open(t.Context(), b.key)
			if b.stored == nil && errors.Is(err, os.ErrNotExist) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			if err != nil || r.Close() != nil || !bytes.Equal(data, b.stored) {
				t.Fatal("unexpected change to stored object")
			}
		})
	}
}
