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

func TestReadinessTracksPoolAndControlListener(t *testing.T) {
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
	checkControlStatus(t, server.URL, "/readyz", 200)
	if duplicate, err := net.Listen("tcp", addr); err == nil {
		_ = duplicate.Close()
		t.Fatal("duplicate control listener")
	}
	mismatch.Store(true)
	checkControlStatus(t, server.URL, "/readyz", 503)
	mismatch.Store(false)
	checkControlStatus(t, server.URL, "/readyz", 200)
	server.Close()
	checkControlClosed(t, addr)
}

func TestPoolConfig(t *testing.T) {
	t.Setenv("SBGW_POOL_ID", "east")
	t.Setenv("SBGW_RUNNER_CA_FILE", "")
	cfg := config.Default()
	t.Setenv("SBGW_RUNNER_URL", "wss://gateway.test/runner")
	if _, err := poolConfig(cfg); err == nil {
		t.Fatal("no key accepted")
	}
	key := rand.Text() + rand.Text()
	for _, keys := range [][]string{{key, key}, {"short"}, {strings.Repeat(" ", 32)}, {key + "\n"}} {
		cfg.Auth.APIKeys = keys
		if _, err := poolConfig(cfg); err == nil {
			t.Fatal("invalid pool key accepted")
		}
	}
	cfg.Auth.APIKeys = []string{key}
	if pool, err := poolConfig(cfg); err != nil || pool.ID != "east" || pool.Secret != key {
		t.Fatal("missing pool identity", err)
	}
	for _, value := range []string{"http://server.test", "", "https://server.test,https://server.test/"} {
		t.Setenv("SBGW_RUNNER_URL", value)
		if _, err := poolConfig(cfg); err == nil {
			t.Fatal("invalid registration endpoint accepted", value)
		}
	}
}

func TestRuntimeTrustIndependentOfControl(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("gateway dialed a Runtime origin")
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	t.Setenv("SBGW_RUNNER_CA_FILE", ca)
	t.Setenv("SBGW_POOL_ID", "east")
	endpoint := "wss" + server.URL[5:] + link.RegistrationPath
	t.Setenv("SBGW_RUNNER_URL", endpoint)
	cfg := config.Default()
	cfg.Auth.APIKeys = []string{rand.Text() + rand.Text()}
	if _, err := poolConfig(cfg); err == nil {
		t.Fatal("accepted missing CA")
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, data, 0600); err != nil {
		t.Fatal(err)
	}
	pool, err := poolConfig(cfg)
	if err != nil || pool.RootCA != base64.StdEncoding.EncodeToString(data) || pool.RunnerURL != endpoint {
		t.Fatal("lost Runtime settings", err)
	}
}
