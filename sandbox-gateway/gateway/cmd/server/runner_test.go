package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"sandbox-gateway/internal/config"

	"github.com/cocofhu/grasp/link"
)

func TestRunnerProbeTracksControlListener(t *testing.T) {
	var mismatch atomic.Bool
	ready := func(context.Context) error {
		if mismatch.Load() {
			return context.Canceled
		}
		return nil
	}
	server := httptest.NewUnstartedServer(controlHandler(t.Context(), ready, http.NotFoundHandler()))
	addr := server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	if err := probeControl(addr); err != nil {
		t.Fatal(err)
	}
	if duplicate, err := net.Listen("tcp", addr); err == nil {
		_ = duplicate.Close()
		t.Fatal("duplicate control listener")
	}
	mismatch.Store(true)
	if err := probeControl(addr); err == nil {
		t.Fatal("mismatched pool is healthy")
	}
	mismatch.Store(false)
	if err := probeControl(addr); err != nil {
		t.Fatal(err)
	}
	server.Close()
	if err := probeControl(addr); err == nil {
		t.Fatal("closed listener is healthy")
	}
	if err := probeControl(""); err == nil {
		t.Fatal("missing control listener is healthy")
	}
}

func TestRunnerConfig(t *testing.T) {
	t.Setenv(link.PoolEnv, "east")
	t.Setenv("GRASP_RUNNER_CA_FILE", "")
	cfg := config.Default()
	t.Setenv(link.ServersEnv, "https://server.test")
	if _, err := runnerConfig(cfg); err == nil {
		t.Fatal("no key accepted")
	}
	key := rand.Text() + rand.Text()
	for _, keys := range [][]string{{key, key}, {"short"}, {strings.Repeat(" ", 32)}, {key + "\n"}} {
		cfg.Auth.APIKeys = keys
		if _, err := runnerConfig(cfg); err == nil {
			t.Fatal("invalid pool key accepted")
		}
	}
	cfg.Auth.APIKeys = []string{key}
	if pool, err := runnerConfig(cfg); err != nil || pool.ID != "east" || pool.Secret != key {
		t.Fatal("missing pool identity", err)
	}
	for _, value := range []string{"http://server.test", "", "https://server.test,https://server.test/"} {
		t.Setenv(link.ServersEnv, value)
		if _, err := runnerConfig(cfg); err == nil {
			t.Fatal("invalid Runtime origin list accepted", value)
		}
	}
}

func TestRuntimeTrustIndependentOfControl(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("gateway dialed a Runtime origin")
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	t.Setenv("GRASP_RUNNER_CA_FILE", ca)
	t.Setenv(link.PoolEnv, "east")
	t.Setenv(link.ServersEnv, server.URL)
	cfg := config.Default()
	cfg.Auth.APIKeys = []string{rand.Text() + rand.Text()}
	if _, err := runnerConfig(cfg); err == nil {
		t.Fatal("accepted missing CA")
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, data, 0600); err != nil {
		t.Fatal(err)
	}
	pool, err := runnerConfig(cfg)
	if err != nil || pool.RootCA != base64.StdEncoding.EncodeToString(data) || pool.Servers != server.URL {
		t.Fatal("lost Runtime settings", err)
	}
}
