// Package codex drives the Codex CLI through its app-server: one long-lived
// `codex app-server` process per session, speaking JSON-RPC over stdio. A
// thread holds the conversation and every prompt is one turn on it; a running
// turn is steered with turn/steer and stopped with turn/interrupt, so neither
// steering nor the watchdog has to kill the process.
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"

	"backend/internal/acp"
	"backend/internal/provider"
	"backend/internal/provider/modelconnection"
)

const (
	bin        = provider.CodexBinary
	runtime    = provider.CodexRuntime
	configRoot = provider.CodexConfigRoot
)

type codexProvider struct {
	ledger *provider.UsageLedger[threadUsage]
}

// New returns the Codex app-server provider.
func New() provider.Provider { return codexProvider{ledger: &provider.UsageLedger[threadUsage]{}} }

func (codexProvider) Name() provider.Name               { return provider.Codex }
func (codexProvider) Runtime() string                   { return runtime }
func (codexProvider) DefaultConfigRoot() string         { return configRoot }
func (codexProvider) Transport() provider.TransportKind { return provider.LongLived }

// AuthEnv does not inject an API key. Codex authenticates from
// CODEX_HOME/auth.json, or from GRASP_MODEL_API_KEY for a model connection.
func (codexProvider) AuthEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case "OPENAI_API_KEY", "CODEX_API_KEY", "ACP_CODEX_API_KEY":
			continue
		default:
			out = append(out, item)
		}
	}
	return out
}

func (p codexProvider) ListModels(context.Context) ([]provider.Model, error) {
	models, _, err := modelconnection.Catalog(p.Name(), os.Environ())
	return models, err
}

// Open starts `codex app-server`, initializes it and starts (or resumes) the
// session's thread.
func (p codexProvider) Open(procCtx, handshakeCtx context.Context, opts provider.OpenOptions,
	onEvent func(json.RawMessage), _ provider.PermissionChooser) (provider.Session, error) {
	prepared, err := modelconnection.Prepare(p.Name(), p.AuthEnv(os.Environ()), opts.Model, configRoot)
	if err != nil {
		return nil, err
	}
	if err := prepared.ValidateOptions(p.Name(), opts); err != nil {
		prepared.Cleanup()
		return nil, err
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		prepared.Cleanup()
		return nil, fmt.Errorf("agent %q not found on PATH (sandbox image lacks this CLI; rebuild it with AGENT_PROVIDERS including %q): %w",
			bin, provider.Codex, err)
	}
	if prepared.Platform || prepared.Connection != nil {
		if err := modelconnection.CheckVersion(procCtx, p.Name(), path, prepared.Env); err != nil {
			prepared.Cleanup()
			return nil, err
		}
	}
	args := appServerArgs(opts, prepared.Args)
	cleanup := prepared.Cleanup
	if c := prepared.Connection; c != nil && slices.Contains(c.ModelServiceTiers[prepared.ChatModelID()], "fast") {
		wireTier := "default"
		if fastMode(opts) {
			wireTier = "priority"
		}
		localURL, closeProxy, err := startResponsesTierProxy(c.BaseURL, prepared.ChatModelID(), wireTier)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("start Codex Responses tier proxy: %w", err)
		}
		prefix := "model_providers." + prepared.RouteID + "."
		args = append(args, "-c", prefix+"base_url="+quoteTOML(localURL), "-c", prefix+"supports_websockets=false")
		prepared.Env = withLoopbackNoProxy(prepared.Env)
		cleanup = func() {
			closeProxy()
			prepared.Cleanup()
		}
	}
	conn, err := acp.StartAgent(procCtx, path, args, prepared.Env)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("start codex app-server: %w", err)
	}
	s := newSession(conn, opts, prepared.Env, onEvent, cleanup)
	s.ledger = p.ledger
	if prepared.Connection != nil {
		s.model = prepared.ChatModelID()
	}
	if err := s.handshake(handshakeCtx, opts); err != nil {
		_ = s.Close()
		return nil, errors.New(s.diagnostic(err.Error()))
	}
	log.Printf("codex: ready thread=%s bin=%s transport=app-server", s.threadID, path)
	return s, nil
}

// appServerArgs builds the CLI arguments. Everything the session needs
// for its whole life (model routing, reasoning effort, speed tier) is a -c
// override; per-thread settings travel in thread/start.
func appServerArgs(opts provider.OpenOptions, connectionArgs []string) []string {
	args := []string{"app-server"}
	args = append(args, connectionArgs...)
	args = append(args, opts.CustomArgs...)
	effort := strings.TrimSpace(opts.ReasoningEffort)
	if effort != "" && effort != "auto" {
		args = append(args, "-c", "model_reasoning_effort="+quoteTOML(effort))
	}
	if fastMode(opts) {
		return append(args, "-c", "features.fast_mode=true", "-c", `service_tier="fast"`)
	}
	return append(args, "-c", `service_tier="default"`)
}

func fastMode(opts provider.OpenOptions) bool {
	return strings.TrimSpace(opts.ServiceTier) == "fast"
}

func quoteTOML(value string) string {
	b, _ := json.Marshal(value)
	return string(b)
}
