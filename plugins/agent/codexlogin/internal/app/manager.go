package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/settings"
)

const (
	// codexStaleRefreshAge renews a login whose expiry cannot be read.
	codexStaleRefreshAge = 6 * 24 * time.Hour
	codexMaxBackoff      = time.Hour
)

var (
	codexRefreshTimeout = 60 * time.Second
	codexSaveAttempts   = 5
	codexSaveBackoff    = 200 * time.Millisecond
)

// CredentialLogins reads and updates renewals in the Credential module.
type CredentialLogins interface {
	SetCodexLoginHooks(credentialapi.CodexLoginHooks)
	ReadCodexLogin(string) (credentialapi.StoredCodexLogin, error)
	ListCodexLoginIDs() ([]string, error)
	SaveCodexLogin(credentialapi.StoredCodexLogin, string) (uint64, error)
}

// LoginNotifier updates running instances of one credential. The copy never
// contains a refresh token. Forget invalidates it until the next sign-in.
type LoginNotifier interface {
	Broadcast(credentialID, loginCopy string) error
	Forget(credentialID string)
}

type codexLoginState struct {
	revision uint64
	status   credentialapi.CodexLoginStatus
	failures int
	nextTry  time.Time
}

type codexFlight struct {
	done chan struct{}
	// saveOnly flights store a pending renewal without calling OpenAI; a
	// renewal that finds one waits for it and then runs its own.
	saveOnly bool
	copy     string
	err      error
}

// codexUnsaved is a renewed login the database refused to store. OpenAI has
// already rotated the refresh token, so it is retried before anything else.
type codexUnsaved struct {
	prev    credentialapi.StoredCodexLogin
	content string
}

// CodexLoginManager is the only holder and user of Codex refresh tokens. It
// renews each installation login well before the access token expires, merges
// concurrent renewals of one login, stores the result with a compare-and-swap
// and notifies running instances without sharing the refresh token.
type CodexLoginManager struct {
	creds    CredentialLogins
	client   *codexoauth.Client
	notifier LoginNotifier
	lead     time.Duration
	interval time.Duration
	now      func() time.Time

	mu         sync.Mutex
	flights    map[string]*codexFlight
	deliveries map[string]*loginDelivery
	states     map[string]*codexLoginState
	unsaved    map[string]codexUnsaved
	stopping   bool

	bg        sync.WaitGroup
	refreshes sync.WaitGroup
	cancel    context.CancelFunc
	loop      sync.WaitGroup
}

// NewCodexLoginManager prepares the installation login source without starting any workers.
func NewCodexLoginManager(creds CredentialLogins, cfg settings.CodexLoginConfig) *CodexLoginManager {
	return &CodexLoginManager{
		creds: creds, client: codexoauth.NewClient(cfg.CodexAuthBaseURL()),
		lead: cfg.CodexRefreshLead(), interval: cfg.CodexCheckInterval(), now: time.Now,
		deliveries: map[string]*loginDelivery{},
		flights:    map[string]*codexFlight{},
		states:     map[string]*codexLoginState{},
		unsaved:    map[string]codexUnsaved{},
	}
}

// Connect installs the credential hooks once the instance notifier is available.
// Assembly is single-threaded and precedes both reconciliation and polling.
func (m *CodexLoginManager) Connect(notifier LoginNotifier) error {
	if notifier == nil {
		return errors.New("missing Codex login notifier")
	}
	if m.notifier != nil {
		return errors.New("Codex login notifier already connected")
	}
	m.notifier = notifier
	m.creds.SetCodexLoginHooks(m)
	return nil
}

// Start runs the renewal loop until Stop or ctx ends.
func (m *CodexLoginManager) Start(ctx context.Context) {
	m.mu.Lock()
	if m.stopping || m.cancel != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	m.loop.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.loop.Done()
		t := time.NewTicker(m.interval)
		defer t.Stop()
		for {
			m.Tick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Stop stops admitting renewals, ends the loop and waits for rotated tokens
// to be saved and pushed. Cancelling a caller must never abandon a renewal.
func (m *CodexLoginManager) Stop() {
	m.mu.Lock()
	m.stopping = true
	cancel := m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.loop.Wait()
	m.refreshes.Wait()
	m.bg.Wait()
	// A database outage may have ended just before shutdown. With renewals
	// drained, retry pending saves once without risking another rotation.
	m.mu.Lock()
	ids := make([]string, 0, len(m.unsaved))
	for id := range m.unsaved {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.saveUnsaved(id)
	}
}

// Tick renews every login that is due and not waiting out a backoff or a
// re-login.
func (m *CodexLoginManager) Tick(ctx context.Context) {
	m.retryUnsaved(ctx)
	ids, err := m.creds.ListCodexLoginIDs()
	if err != nil {
		log.Warn().Msg("list Codex logins for renewal failed")
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		login, auth, err := m.load(id)
		if err != nil || !m.needsRefresh(auth) || m.waiting(id, login.Revision) {
			continue
		}
		if _, err := m.renew(ctx, id, false, ""); err != nil {
			log.Warn().Str("credential_ref", apperr.DiagnosticRef(id)).Str("reason", codexErrSummary(err)).Msg("scheduled Codex login renewal failed")
		}
	}
}

// EnsureFresh returns the sandbox copy for a new sandbox, renewing first when
// the login is due. A failed renewal still serves a login whose access token
// has not expired.
func (m *CodexLoginManager) EnsureFresh(ctx context.Context, credentialID string) (string, error) {
	login, auth, err := m.load(credentialID)
	if err != nil {
		return "", err
	}
	if !m.needsRefresh(auth) || (m.waiting(credentialID, login.Revision) && m.accessValid(auth)) {
		return auth.SandboxCopy()
	}
	out, err := m.renew(ctx, credentialID, false, "")
	if err != nil {
		if !errors.Is(err, credentialapi.ErrCredentialNotFound) && m.accessValid(auth) {
			return auth.SandboxCopy()
		}
		return "", err
	}
	return out, nil
}

// ForceRefresh renews a login a sandbox reported as refused. When the stored
// access token already differs from staleFingerprint, someone renewed it and the
// current copy is returned without calling OpenAI.
func (m *CodexLoginManager) ForceRefresh(ctx context.Context, credentialID, staleFingerprint string) (string, error) {
	login, auth, err := m.load(credentialID)
	if err != nil {
		return "", err
	}
	if staleFingerprint != "" && codexoauth.TokenFingerprint(auth.AccessToken()) != staleFingerprint {
		return auth.SandboxCopy()
	}
	if st := m.state(credentialID, login.Revision); st == credentialapi.CodexLoginNeedsRelogin {
		return "", codexoauth.ErrLoginRejected
	}
	return m.renew(ctx, credentialID, true, staleFingerprint)
}

// Status is the token-free state of one login, or nil when it is not a usable
// Codex login.
func (m *CodexLoginManager) Status(credentialID string) *credentialapi.CodexLoginInfo {
	login, auth, err := m.load(credentialID)
	if errors.Is(err, codexoauth.ErrLoginRejected) && !errors.Is(err, credentialapi.ErrCredentialNotFound) {
		return &credentialapi.CodexLoginInfo{Status: credentialapi.CodexLoginNeedsRelogin}
	}
	if err != nil {
		return nil
	}
	info := &credentialapi.CodexLoginInfo{Status: m.state(credentialID, login.Revision)}
	info.Email = auth.Email()
	if t, ok := auth.LastRefresh(); ok {
		info.LastRefresh = &t
	}
	return info
}

// CodexLoginInfo implements CodexLoginHooks.
func (m *CodexLoginManager) CodexLoginInfo(credentialID string) *credentialapi.CodexLoginInfo {
	return m.Status(credentialID)
}

// CodexLoginSaved implements CodexLoginHooks: a user re-login resets the
// state and the new copy is pushed in the background.
func (m *CodexLoginManager) CodexLoginSaved(credentialID string) {
	d, release := m.holdDelivery(credentialID)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.generation++
	generation := d.generation
	m.mu.Lock()
	delete(m.states, credentialID)
	delete(m.unsaved, credentialID)
	if m.stopping {
		m.mu.Unlock()
		release()
		return
	}
	m.bg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.bg.Done()
		defer release()
		// Read the winning login after any outstanding rotation has settled.
		m.awaitFlight(credentialID)
		_, auth, err := m.load(credentialID)
		if err != nil {
			return
		}
		out, err := auth.SandboxCopy()
		d.mu.Lock()
		defer d.mu.Unlock()
		if err == nil && generation == d.generation {
			m.notify(credentialID, out)
		}
	}()
}

// A failed delivery cannot undo a token rotation. The source must still
// serve the new login to other instances and to callers retrying a write.
func (m *CodexLoginManager) notify(credentialID, loginCopy string) {
	if err := m.notifier.Broadcast(credentialID, loginCopy); err != nil {
		log.Warn().Str("credential_ref", apperr.DiagnosticRef(credentialID)).Msg("Codex login notification failed")
	}
}

// CodexLoginGone implements CodexLoginHooks.
func (m *CodexLoginManager) CodexLoginGone(credentialID string) {
	d, release := m.holdDelivery(credentialID)
	defer release()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.generation++
	m.mu.Lock()
	delete(m.states, credentialID)
	delete(m.unsaved, credentialID)
	m.mu.Unlock()
	m.notifier.Forget(credentialID)
}

// load returns a parsed login or an error. Unparseable data must never reach a sandbox.
func (m *CodexLoginManager) load(credentialID string) (credentialapi.StoredCodexLogin, *codexoauth.AuthFile, error) {
	login, err := m.creds.ReadCodexLogin(credentialID)
	if errors.Is(err, credentialapi.ErrCredentialNotFound) {
		return login, nil, fmt.Errorf("%w: %w", codexoauth.ErrLoginRejected, err)
	}
	if err != nil {
		return login, nil, err
	}
	m.mu.Lock()
	if u, ok := m.unsaved[credentialID]; ok && u.prev.ValueEnc == login.ValueEnc {
		login.Body = u.content
	}
	m.mu.Unlock()
	auth, perr := codexoauth.ParseAuthFile(login.Body)
	if perr != nil {
		return login, nil, codexoauth.ErrLoginRejected
	}
	return login, auth, nil
}

func (m *CodexLoginManager) needsRefresh(auth *codexoauth.AuthFile) bool {
	now := m.now()
	if exp, ok := auth.AccessExpiry(); ok {
		return exp.Sub(now) < m.lead
	}
	if last, ok := auth.LastRefresh(); ok {
		return now.Sub(last) > codexStaleRefreshAge
	}
	return true
}

func (m *CodexLoginManager) accessValid(auth *codexoauth.AuthFile) bool {
	exp, ok := auth.AccessExpiry()
	return ok && exp.After(m.now())
}

// state is the status recorded for the login's current revision; a newer
// revision (the user signed in again) starts clean.
func (m *CodexLoginManager) state(credentialID string, revision uint64) credentialapi.CodexLoginStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.states[credentialID]; st != nil && st.revision == revision {
		return st.status
	}
	return credentialapi.CodexLoginOK
}

// waiting reports whether the scheduler should leave the login alone: it needs
// a re-login, or a transient failure is backing off.
func (m *CodexLoginManager) waiting(credentialID string, revision uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.states[credentialID]
	if st == nil || st.revision != revision {
		return false
	}
	return st.status == credentialapi.CodexLoginNeedsRelogin || st.status == credentialapi.CodexLoginNetworkError && m.now().Before(st.nextTry)
}

func (m *CodexLoginManager) record(credentialID string, revision uint64, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		m.states[credentialID] = &codexLoginState{revision: revision, status: credentialapi.CodexLoginOK}
		return
	}
	st := m.states[credentialID]
	if st == nil || st.revision != revision {
		st = &codexLoginState{revision: revision}
		m.states[credentialID] = st
	}
	if codexoauth.IsTerminal(err) {
		st.status = credentialapi.CodexLoginNeedsRelogin
		return
	}
	st.status = credentialapi.CodexLoginNetworkError
	st.failures++
	backoff := time.Minute << min(st.failures-1, 6)
	st.nextTry = m.now().Add(min(backoff, codexMaxBackoff))
}

// renew runs one renewal per login however many callers ask at once. The
// renewal outlives a cancelled caller: a rotated refresh token must be saved.
func (m *CodexLoginManager) renew(ctx context.Context, credentialID string, force bool, stale string) (string, error) {
	for {
		m.mu.Lock()
		if m.stopping {
			m.mu.Unlock()
			return "", context.Canceled
		}
		f := m.flights[credentialID]
		if f == nil {
			f = m.startFlight(ctx, credentialID, false, func(rctx context.Context) (string, error) {
				return m.renewOnce(rctx, credentialID, force, stale)
			})
		}
		m.mu.Unlock()
		select {
		case <-f.done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if !f.saveOnly {
			return f.copy, f.err
		}
	}
}

// startFlight runs fn as the login's single in-flight operation. m.mu must be
// held.
func (m *CodexLoginManager) startFlight(ctx context.Context, credentialID string, saveOnly bool, fn func(context.Context) (string, error)) *codexFlight {
	f := &codexFlight{done: make(chan struct{}), saveOnly: saveOnly}
	m.flights[credentialID] = f
	m.refreshes.Add(1)
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), codexRefreshTimeout)
	go func() {
		defer m.refreshes.Done()
		defer cancel()
		f.copy, f.err = fn(rctx)
		m.mu.Lock()
		delete(m.flights, credentialID)
		m.mu.Unlock()
		close(f.done)
	}()
	return f
}

// awaitFlight waits for the login's in-flight operation, if any.
func (m *CodexLoginManager) awaitFlight(credentialID string) {
	m.mu.Lock()
	f := m.flights[credentialID]
	m.mu.Unlock()
	if f != nil {
		<-f.done
	}
}

func (m *CodexLoginManager) renewOnce(ctx context.Context, credentialID string, force bool, stale string) (string, error) {
	d, release := m.holdDelivery(credentialID)
	defer release()
	generation := d.snapshot()
	login, auth, err := m.load(credentialID)
	if err != nil {
		return "", err
	}
	if force && stale != "" && codexoauth.TokenFingerprint(auth.AccessToken()) != stale || !force && !m.needsRefresh(auth) {
		return auth.SandboxCopy()
	}
	if m.state(credentialID, login.Revision) == credentialapi.CodexLoginNeedsRelogin {
		// OpenAI already refused this refresh token; only a new sign-in helps.
		return "", codexoauth.ErrLoginRejected
	}
	tokens, err := m.client.Refresh(ctx, auth.RefreshToken())
	if err != nil {
		m.record(credentialID, login.Revision, err)
		if codexoauth.IsTerminal(err) {
			log.Warn().Str("credential_ref", apperr.DiagnosticRef(credentialID)).Str("reason", codexErrSummary(err)).Msg("Codex login needs a new sign-in")
			return "", fmt.Errorf("%w: %s", codexoauth.ErrLoginRejected, codexErrSummary(err))
		}
		return "", fmt.Errorf("renew Codex login: %w", err)
	}
	auth.ApplyTokens(tokens, m.now())
	content, err := auth.Encode()
	if err != nil {
		return "", err
	}
	revision, err := m.save(login, content)
	d.mu.Lock()
	if generation != d.generation || errors.Is(err, credentialapi.ErrCodexLoginConflict) {
		d.mu.Unlock()
		// A revoke or sign-in can also land after a successful save. Never
		// notify or return the superseded copy to the caller in that case.
		_, current, lerr := m.load(credentialID)
		if lerr != nil {
			return "", lerr
		}
		return current.SandboxCopy()
	}
	defer d.mu.Unlock()
	// A pending sign-in may have read the pre-rotation copy.
	d.generation++
	if err != nil {
		log.Error().Str("credential_ref", apperr.DiagnosticRef(credentialID)).Msg("save renewed Codex login failed; retrying on the next check")
		m.mu.Lock()
		m.unsaved[credentialID] = codexUnsaved{prev: login, content: content}
		m.mu.Unlock()
		revision = login.Revision
	} else {
		m.mu.Lock()
		delete(m.unsaved, credentialID)
		m.mu.Unlock()
	}
	m.record(credentialID, revision, nil)
	out, err := auth.SandboxCopy()
	if err != nil {
		return "", err
	}
	m.notify(credentialID, out)
	return out, nil
}

func (m *CodexLoginManager) save(prev credentialapi.StoredCodexLogin, content string) (uint64, error) {
	var err error
	for attempt := range codexSaveAttempts {
		var revision uint64
		revision, err = m.creds.SaveCodexLogin(prev, content)
		if err == nil || errors.Is(err, credentialapi.ErrCodexLoginConflict) {
			return revision, err
		}
		time.Sleep(codexSaveBackoff << attempt)
	}
	return 0, err
}

// retryUnsaved stores pending renewals inside the login's flight, so a
// concurrent renewal cannot rotate the refresh token underneath the save. A
// login with a renewal already running is skipped: that renewal starts from
// the pending content and stores its own result.
func (m *CodexLoginManager) retryUnsaved(ctx context.Context) {
	var flights []*codexFlight
	m.mu.Lock()
	if m.stopping {
		m.mu.Unlock()
		return
	}
	for id := range m.unsaved {
		if m.flights[id] != nil {
			continue
		}
		flights = append(flights, m.startFlight(ctx, id, true, func(context.Context) (string, error) {
			m.saveUnsaved(id)
			return "", nil
		}))
	}
	m.mu.Unlock()
	for _, f := range flights {
		<-f.done
	}
}

func (m *CodexLoginManager) saveUnsaved(credentialID string) {
	m.mu.Lock()
	u, ok := m.unsaved[credentialID]
	m.mu.Unlock()
	if !ok {
		return
	}
	revision, err := m.creds.SaveCodexLogin(u.prev, u.content)
	if err != nil && !errors.Is(err, credentialapi.ErrCodexLoginConflict) {
		log.Error().Str("credential_ref", apperr.DiagnosticRef(credentialID)).Msg("save renewed Codex login failed again")
		return
	}
	m.mu.Lock()
	if cur, ok := m.unsaved[credentialID]; ok && cur.content == u.content {
		delete(m.unsaved, credentialID)
	}
	m.mu.Unlock()
	if err == nil {
		m.record(credentialID, revision, nil)
	}
}

// Only known codes and the HTTP status are safe to log. An upstream error
// or a store failure may echo the request, including credential material.
func codexErrSummary(err error) string {
	var oe *codexoauth.Error
	if errors.As(err, &oe) {
		return oe.SafeReason()
	}
	return "renewal failed"
}
