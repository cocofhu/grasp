package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"sandbox-gateway/internal/api"
	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/database"
	"sandbox-gateway/internal/dbtest"
	"sandbox-gateway/internal/driver/docker"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
)

func TestReadinessDockerDatabaseOutageAndRecovery(t *testing.T) {
	cfg, _ := dbtest.Postgres(t)
	conn, err := pgx.ParseConfig(cfg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	// Refuse connections only for this pool, leaving the test database and
	// other schemas accessible to parallel test processes.
	var offline atomic.Bool
	pool := stdlib.OpenDB(*conn, stdlib.OptionBeforeConnect(func(context.Context, *pgx.ConnConfig) error {
		if offline.Load() {
			return errors.New("synthetic connection failure at private-host")
		}
		return nil
	}))
	defer func() { _ = pool.Close() }()
	db, err := database.OpenWithDialector(postgres.New(postgres.Config{Conn: pool}))
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxIdleConns(0)
	st := store.New(db)
	st.Routes, err = cluster.OpenRoutes(t.Context(), rand.Text(), os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Routes.Close)
	svc := service.New(docker.New(docker.Options{}), st, service.Config{})
	router := api.NewControlRouter(api.NewHandler(svc), &config.Config{Driver: "docker", Docker: &config.DockerConfig{}})
	handler := controlHandler(t.Context(), svc.Ready, router)
	check := func(status int, body string) {
		t.Helper()
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if r.Code != status || r.Body.String() != body {
			t.Fatalf("unexpected readiness response: %d %q", r.Code, r.Body.String())
		}
		h := httptest.NewRecorder()
		handler.ServeHTTP(h, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		var meta struct{ Driver, Status string }
		if err := json.Unmarshal(h.Body.Bytes(), &meta); err != nil || h.Code != 200 || meta.Driver != "docker" || meta.Status != "ok" {
			t.Fatalf("driver discovery failed: %d %q", h.Code, h.Body.String())
		}
	}
	check(200, "")
	offline.Store(true)
	check(503, "unavailable\n")
	offline.Store(false)
	check(200, "")
	st.Routes.Close()
	check(503, "unavailable\n")
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := svc.Ready(expired); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("readiness ignored the caller's deadline: %v", err)
	}
}
