package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type download struct {
	Ref, Token string
}

func replica(t *testing.T, dir, endpoint, dsn string) (*Bundles, *objectstore.S3) {
	t.Helper()
	cfg := &config.Config{}
	// SQLite has no SELECT FOR UPDATE. Both fixture connections need
	// a write transaction before reading the leases they will edit.
	cfg.Database = databasetest.SQLite(filepath.Join(dir, "replicas.db") + "?_txlock=immediate&_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on")
	if dsn != "" {
		cfg.Database = config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn}
	}
	cfg.Storage.S3 = databasetest.S3Config(endpoint)
	service, err := storage.New(t.Context(), cfg, storage.Options{Schema: serverschema.New()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := service.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
	bucket, err := objectstore.NewS3(cfg.Storage.S3, 0)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := bucket.Scope(database.TenantID(service.DB)+"/bootstrap", 0)
	if err != nil {
		t.Fatal(err)
	}
	return NewBundles(service.DB, service.Bootstrap), objects
}

func seedOwner(t *testing.T, store *Bundles, name string) {
	t.Helper()
	row := sandboxschema.Sandbox{Name: name, ProjectID: name, ProjectOwner: "owner-" + name, Token: "generation-" + name}
	if err := store.records.db.For(t.Context()).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
}

func checkDownload(t *testing.T, store *Bundles, item download, want []byte) {
	t.Helper()
	for range 2 {
		got, err := store.Read(t.Context(), item.Ref, item.Token)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("download = %d bytes, want %d, err %v", len(got), len(want), err)
		}
		got[0] ^= 0xff
	}
}

func rejectDownload(t *testing.T, store *Bundles, ref, token string) {
	t.Helper()
	if got, err := store.Read(t.Context(), ref, token); err == nil || got != nil {
		t.Fatalf("unauthorized or damaged reference returned %d bytes, err %v", len(got), err)
	}
}

func version(i int) []byte { return bytes.Repeat([]byte{byte('a' + i)}, 4096) }

// The child owns all publishing clients. It passes only the two downloads
// to the parent, which opens fresh SQL and S3 connections after Wait returns.
func TestBundlePublisherExit(t *testing.T) {
	if dir := os.Getenv("GRASP_TEST_BUNDLE_CHILD"); dir != "" {
		store, _ := replica(t, dir, os.Getenv("GRASP_TEST_S3"), os.Getenv("GRASP_TEST_BUNDLE_DSN"))
		seedOwner(t, store, "project")
		writeVersions(t, dir, store)
		return
	}
	t.Run("SQLite", func(t *testing.T) { readVersions(t, "") })
	t.Run("PostgreSQL", func(t *testing.T) { readVersions(t, databasetest.PostgresDSN(t)) })
}

func writeVersions(t *testing.T, dir string, store *Bundles) {
	t.Helper()
	var items [2]download
	var group sync.WaitGroup
	for i := range items {
		group.Go(func() {
			data := version(i)
			set, err := store.Publish(t.Context(), "project", 5*time.Minute, data)
			if err != nil {
				t.Error(err)
				return
			}
			clear(data)
			items[i] = download{set.Refs[0], set.Token}
		})
	}
	group.Wait()
	if t.Failed() {
		t.FailNow()
	}
	for i, item := range items {
		checkDownload(t, store, item, version(i))
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "refs"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func testEndpoint(t *testing.T) string {
	t.Helper()
	if endpoint := os.Getenv("GRASP_TEST_S3"); endpoint != "" {
		return endpoint
	}
	return databasetest.S3Server(t).Endpoint
}

func readVersions(t *testing.T, dsn string) {
	t.Helper()
	dir, endpoint := t.TempDir(), testEndpoint(t)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestBundlePublisherExit$")
	cmd.Env = append(os.Environ(), "GRASP_TEST_BUNDLE_CHILD="+dir, "GRASP_TEST_S3="+endpoint, "GRASP_TEST_BUNDLE_DSN="+dsn)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("publisher: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "refs"))
	if err != nil {
		t.Fatal(err)
	}
	var items [2]download
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	store, objects := replica(t, dir, endpoint, dsn)
	for i, item := range items {
		if !strings.HasSuffix(item.Ref, fmt.Sprintf(".%x", sha256.Sum256(version(i)))) || items[0].Ref == items[1].Ref {
			t.Fatal("reference does not pin the original version")
		}
		checkDownload(t, store, item, version(i))
		rejectDownload(t, store, item.Ref, items[1-i].Token)
	}
	testBrokenVersion(t, store, objects, items)
}

func testBrokenVersion(t *testing.T, store *Bundles, objects *objectstore.S3, items [2]download) {
	t.Helper()
	keys, err := objects.List(t.Context(), "sha256")
	if err != nil || len(keys) != 2 {
		t.Fatalf("versions: %v, %v", keys, err)
	}
	key := keys[0]
	if !strings.HasSuffix(key, fmt.Sprintf("/%x", sha256.Sum256(version(0)))) {
		key = keys[1]
	}
	if _, err := objects.Put(t.Context(), key, bytes.NewReader(version(1))); err != nil {
		t.Fatal(err)
	}
	rejectDownload(t, store, items[0].Ref, items[0].Token)
	checkDownload(t, store, items[1], version(1))
	if err := objects.Delete(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	rejectDownload(t, store, items[0].Ref, items[0].Token)
	checkDownload(t, store, items[1], version(1))
}

func TestBundleConcurrentGrants(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { concurrentGrants(t, "") })
	t.Run("PostgreSQL", func(t *testing.T) { concurrentGrants(t, databasetest.PostgresDSN(t)) })
}

func concurrentGrants(t *testing.T, dsn string) {
	t.Helper()
	dir, endpoint := t.TempDir(), testEndpoint(t)
	a, objects := replica(t, dir, endpoint, dsn)
	b, _ := replica(t, dir, endpoint, dsn)
	seedOwner(t, a, "one")
	seedOwner(t, b, "two")
	stores := []*Bundles{a, b}
	names := []string{"one", "two"}
	var results [2]sandboxrecord.BundleSet
	var group sync.WaitGroup
	// Keep both deadlines in one cleanup window even at a clock boundary.
	now, err := a.records.ActivityTime(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ttl := now.Truncate(30 * time.Minute).Add(45 * time.Minute).Sub(now)
	start := make(chan struct{})
	for i, store := range stores {
		group.Go(func() {
			<-start
			set, err := store.Publish(t.Context(), names[i], ttl, version(0))
			if err != nil {
				t.Error(err)
			}
			results[i] = set
		})
	}
	close(start)
	group.Wait()
	if t.Failed() {
		t.FailNow()
	}
	first, second := results[0], results[1]
	keys, err := objects.List(t.Context(), "sha256")
	if err != nil || len(keys) != 1 || first.Token == second.Token || first.Refs[0] == second.Refs[0] {
		t.Fatalf("expected one immutable object with two grants: %v %v", keys, err)
	}
	for i, set := range results {
		peer := stores[1-i]
		checkDownload(t, peer, download{set.Refs[0], set.Token}, version(0))
		rejectDownload(t, peer, set.Refs[0], results[1-i].Token)
	}
	if err := b.Revoke(t.Context(), first.Grant); err != nil {
		t.Fatal(err)
	}
	if err := a.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	rejectDownload(t, a, first.Refs[0], first.Token)
	checkDownload(t, a, download{second.Refs[0], second.Token}, version(0))
}

// A trigger can suppress a row update without returning a SQL error.
func TestBundlePublishRequiresGrantUpdate(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { skippedGrantUpdate(t, "") })
	t.Run("PostgreSQL", func(t *testing.T) { skippedGrantUpdate(t, databasetest.PostgresDSN(t)) })
}

func skippedGrantUpdate(t *testing.T, dsn string) {
	dir, endpoint := t.TempDir(), testEndpoint(t)
	a, _ := replica(t, dir, endpoint, dsn)
	b, _ := replica(t, dir, endpoint, dsn)
	seedOwner(t, a, "reserved")
	previous := []sandboxrecord.BundleSet{publish(t, a, version(0)), publish(t, a, version(1))}

	db := a.records.db.For(t.Context())
	trigger := `CREATE TRIGGER skip_grant BEFORE UPDATE OF workspace_leases ON sandboxes
		BEGIN SELECT RAISE(IGNORE); END`
	if dsn != "" {
		if err := db.Exec(`CREATE FUNCTION skip_grant() RETURNS trigger LANGUAGE plpgsql
			AS $$ BEGIN RETURN NULL; END; $$`).Error; err != nil {
			t.Fatal(err)
		}
		trigger = `CREATE TRIGGER skip_grant BEFORE UPDATE OF workspace_leases ON sandboxes
			FOR EACH ROW EXECUTE FUNCTION skip_grant()`
	}
	if err := db.Exec(trigger).Error; err != nil {
		t.Fatal(err)
	}
	set, err := a.Publish(t.Context(), "reserved", time.Minute, version(2), version(3))
	if !errors.Is(err, errBundleUnavailable) || set.Grant != "" || set.Token != "" || len(set.Refs) != 0 {
		t.Errorf("skipped grant update returned %d references, err %v", len(set.Refs), err)
	}
	for i, prev := range previous {
		checkDownload(t, b, download{prev.Refs[0], prev.Token}, version(i))
	}
}
