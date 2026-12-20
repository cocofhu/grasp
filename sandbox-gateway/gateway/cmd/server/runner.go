package main

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/service"
)

func runnerConfig(c *config.Config) (service.Pool, error) {
	id := os.Getenv(link.PoolEnv)
	hosts := os.Getenv(link.ServersEnv)
	if id == "" || hosts == "" || len(c.Auth.APIKeys) != 1 || len(c.Auth.APIKeys[0]) < 32 || len(c.Auth.APIKeys[0]) > 512 {
		return service.Pool{}, errors.New("runner requires an ID, Server origins and one strong pool key")
	}
	a := link.Agent{Pool: id, Key: c.Auth.APIKeys[0]}
	for _, s := range strings.Split(hosts, ",") {
		if _, err := a.Endpoint(strings.TrimSpace(s)); err != nil {
			return service.Pool{}, err
		}
	}
	if path := os.Getenv("GRASP_RUNNER_CA_FILE"); path != "" {
		pem, err := os.ReadFile(path)
		if err != nil {
			return service.Pool{}, err
		}
		if !x509.NewCertPool().AppendCertsFromPEM(pem) {
			return service.Pool{}, errors.New("invalid GRASP_RUNNER_CA_FILE")
		}
		a.RootCA = base64.StdEncoding.EncodeToString(pem)
	}
	return service.Pool{ID: id, Servers: hosts, Secret: c.Auth.APIKeys[0], RootCA: a.RootCA}, nil
}

func runPool(pool service.Pool, api http.Handler) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	var active atomic.Int32
	if err := healthListener(ctx, pool.ID, &active); err != nil {
		return err
	}
	a := link.Agent{Pool: pool.ID, Key: pool.Secret, RootCA: pool.RootCA}
	serve := func(lifetime context.Context, l net.Listener) {
		active.Add(1)
		defer active.Add(-1)
		server := &http.Server{Handler: api, ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return lifetime }}
		defer func() { _ = server.Close() }()
		if err := server.Serve(l); err != nil && lifetime.Err() == nil && !errors.Is(err, net.ErrClosed) {
			log.Debug().Err(err).Msg("runner control stream closed")
		}
	}
	err := a.Run(ctx, strings.Split(pool.Servers, ","), serve, func(err error) { log.Warn().Err(err).Str("pool", pool.ID).Msg("runner reconnecting") })
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return fmt.Errorf("runner stopped: %w", err)
}
