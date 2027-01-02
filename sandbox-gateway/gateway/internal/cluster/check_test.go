// Integration tests require a dedicated empty PostgreSQL database and Redis.
package cluster_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"
)

func TestSharedGateway(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
	if os.Getenv("TEST_REDIS_URL") == "" {
		t.Skip("dedicated Redis required")
	}
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	ctx := context.Background()
	connect := func() *store.Store {
		db, err := database.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		id, err := database.InstallationID(db)
		if err != nil {
			t.Fatal(err)
		}
		sql, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sql.Close() })
		s := store.New(db)
		s.C, err = cluster.Open(sql, id, os.Getenv("TEST_REDIS_URL"), key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.C.Close)
		return s
	}
	s1, s2 := connect(), connect()
	id := rand.Text()
	first, err := s1.C.Lock(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if release, err := s2.C.Lock(deadline, id); err == nil {
		release.Release()
		t.Fatal("duplicate lock")
	}
	first.Release()
	second, err := s2.C.Lock(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	second.Release()
	if !s1.C.Due(ctx, id, time.Minute) || s2.C.Due(ctx, id, time.Minute) {
		t.Fatal("duplicate sweep")
	}
	rev, err := s1.C.Write(ctx, id, "", "protected-content")
	if err != nil {
		t.Fatal(err)
	}
	text, v, err := s2.C.Read(ctx, id)
	if err != nil || v != rev || text != "protected-content" {
		t.Fatal("shared read", err)
	}
	newer, err := s2.C.Write(ctx, id, v, "next")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s1.C.Write(ctx, id, v, "stale"); err == nil {
		t.Fatal("stale write")
	}
	if s1.C.Delete(ctx, id, v) == nil {
		t.Fatal("stale delete")
	}
	if err = s2.C.Delete(ctx, id, newer); err != nil {
		t.Fatal(err)
	}
	obj := &models.Sandbox{ID: id, Status: models.StatusRunning, EnvJSON: "private-value", SpecJSON: "private-spec"}
	if err = s1.Create(ctx, obj); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err = s1.C.DB.QueryRow("SELECT env||spec FROM sandboxes WHERE id=$1", id).Scan(&raw); err != nil || strings.Contains(raw, "private-") {
		t.Fatal("plaintext", err)
	}
	seen, err := s2.Get(ctx, id)
	if err != nil || seen.EnvJSON != obj.EnvJSON {
		t.Fatal("read", err)
	}
	a, b := service.New(nil, s1, service.Config{}), service.New(nil, s2, service.Config{})
	ticket, _, err := a.PrepareFileStop(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	ticket2, _, err := b.PrepareFileStop(ctx, id)
	if err != nil || ticket2 == ticket {
		t.Fatal("ticket", err)
	}
	if err = a.ConfirmFileStop(ctx, id, 1, ticket); err == nil || !strings.Contains(err.Error(), "preparation changed") {
		t.Fatal("stale ticket", err)
	}
	if err = a.ConfirmFileStop(ctx, id, 1, ticket2); err == nil || strings.Contains(err.Error(), "preparation changed") {
		t.Fatal("cross-replica ticket", err)
	}
	seen.Status = models.StatusStopped
	if err = s2.Save(ctx, seen); err != nil {
		t.Fatal("save", err)
	}
	if err = s1.Save(ctx, obj); err == nil {
		t.Fatal("stale write accepted")
	}
	if err = s1.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err = s2.Save(ctx, seen); err == nil {
		t.Fatal("resurrected sandbox")
	}
	if _, err = database.Open(config.DBConfig{Driver: "file", DSN: "unused"}); err == nil || !strings.Contains(err.Error(), "unsupported database.driver") {
		t.Fatalf("expected an unsupported driver error, got %v", err)
	}
}

func TestKeyIsolation(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	c, err := cluster.NewJournal(nil, "owner", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cluster.NewJournal(nil, "owner", "invalid"); err == nil {
		t.Fatal("invalid key")
	}
	if _, err = cluster.Open(nil, "one", "bad", "invalid"); err == nil {
		t.Fatal("invalid configuration")
	}
	if _, err = cluster.Open(nil, "one", "bad", key); err == nil {
		t.Fatal("invalid redis URL")
	}
	v := c.Encode("one", "private")
	if _, err = c.Decode("two", v); err == nil {
		t.Fatal("replayed record")
	}
	if _, err = c.Decode("one", "!"); err == nil {
		t.Fatal("invalid encoding")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Lock(ctx, "any"); err == nil {
		t.Fatal("cancelled lock")
	}
}

func TestEmptyStoreRejectsDifferentStateKeys(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	cfg, _ := dbtest.Postgres(t)
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.Close() }()
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	winners := make(chan *cluster.Cluster, 2)
	for _, v := range []string{"x", "y"} {
		go func() {
			<-start
			c, _ := cluster.Open(pg, owner, url, base64.StdEncoding.EncodeToString([]byte(strings.Repeat(v, 32))))
			winners <- c
		}()
	}
	close(start)
	a, b := <-winners, <-winners
	for _, c := range []*cluster.Cluster{a, b} {
		if c != nil {
			defer c.Close()
		}
	}
	if (a == nil) == (b == nil) {
		t.Fatal("exactly one state key must win concurrent initialization")
	}
	if a == nil {
		a = b
	}
	if err := a.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Exec("UPDATE gateway_state SET body='invalid'"); err != nil {
		t.Fatal(err)
	}
	if err := a.Ready(t.Context()); err == nil {
		t.Fatal("unreadable key verification record reported ready")
	}
}

func TestRefuseEncryptionOfNonemptyPlainStore(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	cfg, _ := dbtest.Postgres(t)
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.Close() }()
	s := store.New(db)
	ctx := t.Context()
	sb := &models.Sandbox{ID: "existing", EnvJSON: "{}", SpecJSON: "{}"}
	if err := s.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if c, err := cluster.Open(pg, owner, url, base64.StdEncoding.EncodeToString(make([]byte, 32))); err == nil {
		c.Close()
		t.Error("enabled encryption over a nonempty plaintext store")
	}
	if err := cluster.CheckPlain(ctx, pg); err != nil {
		t.Fatal("failed transition prevented a plaintext restart", err)
	}
	if v, err := s.Get(ctx, sb.ID); err != nil || v.SpecJSON != sb.SpecJSON {
		t.Fatal("plaintext store changed", err)
	}
}

func TestLatePlainWriterCannotCorruptEncryptedStore(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	db, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.Close() }()
	ctx := t.Context()
	plain := store.New(db)
	if err := cluster.CheckPlain(ctx, pg); err != nil {
		t.Fatal(err)
	}
	if _, err := plain.List(ctx, store.ListFilter{}); err != nil {
		t.Fatal(err)
	}
	owner, err := database.InstallationID(db)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cluster.Open(pg, owner, url, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := plain.Create(ctx, &models.Sandbox{ID: "late", EnvJSON: "private", SpecJSON: "spec"}); err == nil {
		t.Fatal("stale plaintext process wrote to encrypted database")
	}
	shared := store.New(db)
	shared.C = c
	sb := &models.Sandbox{ID: "live", EnvJSON: "private", SpecJSON: "spec", Status: models.StatusRunning}
	if err := shared.Create(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if err := plain.Save(ctx, sb); err == nil {
		t.Fatal("plaintext update accepted")
	}
	if err := plain.Delete(ctx, sb.ID); err == nil {
		t.Fatal("plaintext deletion accepted")
	}
	rows, err := shared.List(ctx, store.ListFilter{})
	if err != nil || len(rows) != 1 || rows[0].EnvJSON != sb.EnvJSON {
		t.Fatal("mixed storage formats", err)
	}
}

func TestEmptyStoreChoosesOneFormatAcrossProcesses(t *testing.T) {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("dedicated Redis required")
	}
	for _, first := range []string{"plain", "shared", "concurrent"} {
		t.Run(first, func(t *testing.T) {
			cfg, _ := dbtest.Postgres(t)
			ctx := t.Context()
			db, err := database.Open(cfg)
			if err != nil {
				t.Fatal(err)
			}
			pg, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = pg.Close() }()
			owner, err := database.InstallationID(db)
			if err != nil {
				t.Fatal(err)
			}
			plain := store.New(db)
			key := base64.StdEncoding.EncodeToString(make([]byte, 32))
			startShared := func() error {
				c, err := cluster.Open(pg, owner, url, key)
				if err == nil {
					c.Close()
				}
				return err
			}
			var plainErr, sharedErr error
			switch first {
			case "plain":
				plainErr = plain.Prepare(ctx)
				sharedErr = startShared()
			case "shared":
				sharedErr = startShared()
				plainErr = plain.Prepare(ctx)
			default:
				ready := make(chan struct{})
				result := make(chan error, 1)
				go func() { <-ready; result <- startShared() }()
				close(ready)
				plainErr = plain.Prepare(ctx)
				sharedErr = <-result
			}
			if (plainErr == nil) == (sharedErr == nil) || (first == "plain" && plainErr != nil) || (first == "shared" && sharedErr != nil) {
				t.Fatalf("expected one storage mode: plain=%v shared=%v", plainErr, sharedErr)
			}
			if err := store.New(db).Prepare(ctx); (err == nil) != (plainErr == nil) {
				t.Fatal("plaintext decision changed on restart", err)
			}
			if err := startShared(); (err == nil) != (sharedErr == nil) {
				t.Fatal("encrypted decision changed on restart", err)
			}
		})
	}
}
