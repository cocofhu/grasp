package turnqueue

import (
	"bytes"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// Observe the SDK transport, including requests that a serializer might
// accidentally make while a queue transaction or cursor is holding the pool.
func TestS3QueueIO(t *testing.T) {
	endpoint := os.Getenv("GRASP_TEST_S3")
	if endpoint == "" {
		t.Skip("run scripts/check-object-store.py")
	}
	target, err := url.Parse(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	var pool atomic.Pointer[sql.DB]
	var reads, writes, held atomic.Int64
	proxy := httputil.NewSingleHostReverseProxy(target)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if conn := pool.Load(); conn != nil && conn.Stats().InUse != 0 {
			held.Add(1)
		}
		switch req.Method {
		case http.MethodGet:
			reads.Add(1)
		case http.MethodPut:
			writes.Add(1)
		}
		proxy.ServeHTTP(w, req)
	}))
	defer server.Close()
	t.Setenv("GRASP_TEST_S3", server.URL)
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "test.db")}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.Store(conn)
	store := NewPendingStore(db)
	const size = 50
	items := make([]PendingTurn, size)
	for i := range items {
		items[i] = PendingTurn{ID: fmt.Sprint(i), Payload: fmt.Appendf(nil, `{"text":"item %d"}`, i)}
	}
	if err := store.Save("session", items); err != nil {
		t.Fatal(err)
	}
	const samples = 20
	var elapsed []time.Duration
	for range samples {
		start := time.Now()
		got, err := store.ReadQueue(t.Context(), "session", true)
		if err != nil || len(got) != size {
			t.Fatalf("cold read: %d %v", len(got), err)
		}
		elapsed = append(elapsed, time.Since(start))
		for i := range got {
			if !bytes.Equal(got[i].Payload, items[i].Payload) {
				t.Fatalf("out-of-order payload at %d", i)
			}
		}
	}
	slices.Sort(elapsed)
	t.Logf("queue=%d samples=%d cold_gets=%d p95_ms=%d", size, samples, reads.Load(), elapsed[18].Milliseconds())
	if reads.Load() != size*samples || writes.Load() != size {
		t.Fatalf("unexpected I/O: GET=%d PUT=%d", reads.Load(), writes.Load())
	}
	items[1].Payload = items[0].Payload
	if err := store.Save("session", items); err != nil {
		t.Fatal(err)
	}
	reads.Store(0)
	if _, err := store.ReadQueue(t.Context(), "session", true); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != size-1 || held.Load() != 0 {
		t.Fatalf("GET=%d, S3 requests holding SQL connections=%d", reads.Load(), held.Load())
	}
}
