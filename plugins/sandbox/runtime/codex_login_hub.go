package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
)

// CodexFileIO is the part of a sandbox the hub writes the login copy through.
type CodexFileIO interface {
	WriteFileAtomic(ctx context.Context, path string, content []byte) error
	ReadFile(ctx context.Context, path string) ([]byte, error)
}

// CodexLoginSource holds the full installation login and is the only place that
// refreshes it. Both calls return a copy without the refresh token.
type CodexLoginSource interface {
	EnsureFresh(ctx context.Context, credentialID string) (sandboxCopy string, err error)
	ForceRefresh(ctx context.Context, credentialID, staleFingerprint string) (sandboxCopy string, err error)
}

// codexHubWriteTimeout bounds one sandbox write during a broadcast or turn.
var codexHubWriteTimeout = 15 * time.Second

type codexLatest struct {
	body        string
	version     string
	fingerprint string
}

type codexReg struct {
	credID string
	key    string
	path   string

	mu          sync.Mutex
	file        CodexFileIO
	version     string
	fingerprint string
}

// CodexLoginHub tracks every sandbox that runs on an installation Codex login and
// keeps their auth.json in step with the platform's copy: it pushes a new copy
// after each platform refresh or re-login, re-checks before every turn, and
// recovers a turn whose login was refused. Sandboxes never write back.
type CodexLoginHub struct {
	mu     sync.Mutex
	source CodexLoginSource
	regs   map[string]*codexReg
	latest map[string]codexLatest
}

// NewCodexLoginHub returns a hub reading logins from source.
func NewCodexLoginHub(source CodexLoginSource) *CodexLoginHub {
	return &CodexLoginHub{source: source, regs: map[string]*codexReg{}, latest: map[string]codexLatest{}}
}

func (h *CodexLoginHub) currentSource() CodexLoginSource {
	if h == nil {
		return nil
	}
	return h.source
}

// codexCopyVersion identifies one sandbox copy.
func codexCopyVersion(sandboxCopy string) string {
	sum := sha256.Sum256([]byte(sandboxCopy))
	return hex.EncodeToString(sum[:8])
}

func codexAccessFingerprint(sandboxCopy string) string {
	a, err := codexoauth.ParseAuthFile(sandboxCopy)
	if err != nil {
		return ""
	}
	return codexoauth.TokenFingerprint(a.AccessToken())
}

func newCodexLatest(body string) codexLatest {
	return codexLatest{body: body, version: codexCopyVersion(body), fingerprint: codexAccessFingerprint(body)}
}

// Prepare returns the copy to install in a new sandbox. With a source and a
// credential ID it refreshes a login close to expiry first; otherwise it only
// strips the refresh token from body.
func (h *CodexLoginHub) Prepare(ctx context.Context, credentialID, body string) (string, string, error) {
	credentialID = strings.TrimSpace(credentialID)
	source := h.currentSource()
	if source == nil || credentialID == "" {
		out, err := codexoauth.SandboxCopyOf(body)
		if err != nil {
			return "", "", codexoauth.ErrLoginRejected
		}
		return out, codexCopyVersion(out), nil
	}
	out, err := source.EnsureFresh(ctx, credentialID)
	if err != nil {
		return "", "", err
	}
	l := newCodexLatest(out)
	h.mu.Lock()
	if _, ok := h.latest[credentialID]; !ok {
		h.latest[credentialID] = l
	}
	h.mu.Unlock()
	return out, l.version, nil
}

// Register records a sandbox under key. file may be nil while the sandbox is
// still being created (see Bind); version is the copy it was started with, or
// empty when unknown. The returned func unregisters this registration only.
func (h *CodexLoginHub) Register(credentialID, key string, file CodexFileIO, path, version string) func() {
	if h == nil || strings.TrimSpace(credentialID) == "" || key == "" {
		return func() {}
	}
	reg := &codexReg{credID: credentialID, key: key, path: path, file: file, version: version}
	h.mu.Lock()
	if l, ok := h.latest[credentialID]; ok && version != "" && l.version == version {
		reg.fingerprint = l.fingerprint
	}
	h.regs[key] = reg
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		if h.regs[key] == reg {
			delete(h.regs, key)
		}
		h.mu.Unlock()
	}
}

// Bind attaches the created sandbox to a pending registration.
func (h *CodexLoginHub) Bind(key string, file CodexFileIO) {
	reg := h.reg(key)
	if reg == nil || file == nil {
		return
	}
	reg.mu.Lock()
	reg.file = file
	reg.mu.Unlock()
}

// Unregister drops the registration under key.
func (h *CodexLoginHub) Unregister(key string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	delete(h.regs, key)
	h.mu.Unlock()
}

// Registered reports whether key has a registration.
func (h *CodexLoginHub) Registered(key string) bool {
	return h.reg(key) != nil
}

func (h *CodexLoginHub) reg(key string) *codexReg {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.regs[key]
}

func (h *CodexLoginHub) regsFor(credentialID string) []*codexReg {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []*codexReg
	for _, reg := range h.regs {
		if reg.credID == credentialID {
			out = append(out, reg)
		}
	}
	return out
}

// Broadcast records a new copy for the credential and writes it to every
// registered sandbox in parallel. A failed write leaves that registration
// behind so BeforeTurn can retry it without another token rotation.
func (h *CodexLoginHub) Broadcast(credentialID, sandboxCopy string) error {
	if h == nil || credentialID == "" {
		return nil
	}
	l := newCodexLatest(sandboxCopy)
	h.mu.Lock()
	h.latest[credentialID] = l
	h.mu.Unlock()
	var writes errgroup.Group
	for _, reg := range h.regsFor(credentialID) {
		writes.Go(func() error {
			ctx, cancel := context.WithTimeout(context.Background(), codexHubWriteTimeout)
			defer cancel()
			err := reg.write(ctx, l)
			if err != nil {
				log.Warn().Str("credential_ref", apperr.DiagnosticRef(credentialID)).Str("sandbox_ref", apperr.DiagnosticRef(reg.key)).
					Msg("push Codex login to sandbox failed; retrying before its next turn")
			}
			return err
		})
	}
	return writes.Wait()
}

// Forget drops the cached copy of a revoked, cleared or deleted credential so
// no turn re-installs it. Registrations stay: a later re-login still reaches
// the sandboxes.
func (h *CodexLoginHub) Forget(credentialID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	delete(h.latest, credentialID)
	h.mu.Unlock()
}

// BeforeTurn writes the current copy when the sandbox is behind; an up-to-date
// sandbox is not touched.
func (h *CodexLoginHub) BeforeTurn(ctx context.Context, key string) error {
	reg := h.reg(key)
	if reg == nil {
		return nil
	}
	h.mu.Lock()
	l, ok := h.latest[reg.credID]
	source := h.source
	h.mu.Unlock()
	if !ok {
		if source == nil {
			return nil
		}
		out, err := source.EnsureFresh(ctx, reg.credID)
		if err != nil {
			return err
		}
		l = newCodexLatest(out)
		h.mu.Lock()
		if cur, ok := h.latest[reg.credID]; ok {
			l = cur
		} else {
			h.latest[reg.credID] = l
		}
		h.mu.Unlock()
	}
	wctx, cancel := context.WithTimeout(ctx, codexHubWriteTimeout)
	defer cancel()
	return reg.write(wctx, l)
}

// Snapshot identifies the installed copy and access token without exposing
// either value. Recover compares these fingerprints after a refused turn.
func (h *CodexLoginHub) Snapshot(key string) (version, fingerprint string) {
	reg := h.reg(key)
	if reg == nil {
		return "", ""
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	return reg.version, reg.fingerprint
}

// Recover handles a turn whose Codex login was refused. seenVersion and
// seenFingerprint are the turn's Snapshot. When a newer copy reached the sandbox
// during the turn it is simply retried; otherwise the source renews the login
// (once, however many sandboxes ask) and the new copy is installed. It reports
// whether the turn should be retried.
func (h *CodexLoginHub) Recover(ctx context.Context, key, seenVersion, seenFingerprint string) bool {
	reg := h.reg(key)
	source := h.currentSource()
	if reg == nil || source == nil {
		return false
	}
	reg.mu.Lock()
	current, file := reg.version, reg.file
	reg.mu.Unlock()
	if current != "" && current != seenVersion {
		return true
	}
	before, stale := seenVersion, seenFingerprint
	if stale == "" && file != nil {
		if body, err := file.ReadFile(ctx, reg.path); err == nil {
			stale = codexAccessFingerprint(string(body))
		}
	}
	if stale == "" && seenVersion != "" {
		h.mu.Lock()
		l, ok := h.latest[reg.credID]
		h.mu.Unlock()
		switch {
		case ok && l.version == seenVersion:
			stale = l.fingerprint
		case ok && l.version != "":
			wctx, cancel := context.WithTimeout(ctx, codexHubWriteTimeout)
			defer cancel()
			if err := reg.write(wctx, l); err != nil {
				log.Warn().Str("credential_ref", apperr.DiagnosticRef(reg.credID)).Str("sandbox_ref", apperr.DiagnosticRef(key)).Msg("install latest Codex login failed")
				return false
			}
			return true
		}
	}
	out, err := source.ForceRefresh(ctx, reg.credID, stale)
	if err != nil {
		log.Warn().Str("credential_ref", apperr.DiagnosticRef(reg.credID)).Str("sandbox_ref", apperr.DiagnosticRef(key)).Msg("Codex login recovery failed")
		return false
	}
	l := newCodexLatest(out)
	h.mu.Lock()
	h.latest[reg.credID] = l
	h.mu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, codexHubWriteTimeout)
	defer cancel()
	if err := reg.write(wctx, l); err != nil {
		log.Warn().Str("credential_ref", apperr.DiagnosticRef(reg.credID)).Str("sandbox_ref", apperr.DiagnosticRef(key)).Msg("install recovered Codex login failed")
		return false
	}
	return l.version != before
}

func (r *codexReg) write(ctx context.Context, l codexLatest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil || l.version == "" || r.version == l.version {
		return nil
	}
	if err := r.file.WriteFileAtomic(ctx, r.path, []byte(l.body)); err != nil {
		// A transport error may include the file content.
		return errors.New("write Codex login copy failed")
	}
	r.version, r.fingerprint = l.version, l.fingerprint
	return nil
}
