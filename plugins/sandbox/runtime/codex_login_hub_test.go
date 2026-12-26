package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
)

type fakeCodexFile struct {
	mu       sync.Mutex
	body     string
	writes   int
	fail     bool
	attempts int
	readErr  error
}

func (f *fakeCodexFile) WriteFileAtomic(_ context.Context, _ string, content []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts++
	if f.fail {
		return errors.New(string(content))
	}
	f.body = string(content)
	f.writes++
	return nil
}

func (f *fakeCodexFile) ReadFile(context.Context, string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return nil, f.readErr
	}
	return []byte(f.body), nil
}

func (f *fakeCodexFile) state() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.body, f.writes
}

func (f *fakeCodexFile) setFail(v bool) {
	f.mu.Lock()
	f.fail = v
	f.mu.Unlock()
}

// fakeCodexSource hands out numbered copies; ForceRefresh mints a new one
// unless the stale token is already outdated.
type fakeCodexSource struct {
	mu        sync.Mutex
	gen       int
	ensures   int
	refreshes int
	stales    []string
	err       error
	hub       *CodexLoginHub
}

func codexCopy(gen int) string {
	return fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"access_token":"at-%d","refresh_token":""}}`, gen)
}

func (s *fakeCodexSource) EnsureFresh(context.Context, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensures++
	if s.err != nil {
		return "", s.err
	}
	c := codexCopy(s.gen)
	return c, nil
}

func (s *fakeCodexSource) ForceRefresh(_ context.Context, credID, stale string) (string, error) {
	s.mu.Lock()
	s.stales = append(s.stales, stale)
	if s.err != nil {
		s.mu.Unlock()
		return "", s.err
	}
	if stale == codexoauth.TokenFingerprint(fmt.Sprintf("at-%d", s.gen)) {
		s.gen++
		s.refreshes++
	}
	c := codexCopy(s.gen)
	hub := s.hub
	s.mu.Unlock()
	if hub != nil {
		_ = hub.Broadcast(credID, c)
	}
	return c, nil
}

func TestCodexLoginHubNilIsInert(t *testing.T) {
	var h *CodexLoginHub
	out, version, err := h.Prepare(context.Background(), "cred", chatgptLogin)
	if err != nil || strings.Contains(out, `"rt"`) || version != codexCopyVersion(out) {
		t.Fatal("nil hub must strip the refresh token")
	}
	h.Register("cred", "k", nil, "/p", "v")()
	h.Bind("k", &fakeCodexFile{})
	h.Unregister("k")
	if err := h.Broadcast("cred", "x"); err != nil {
		t.Fatal(err)
	}
	h.Forget("cred")
	h.SetSource(nil)
	if v, a := h.Snapshot("k"); v != "" || a != "" {
		t.Fatal("nil hub snapshot")
	}
	if h.Registered("k") || h.Recover(context.Background(), "k", "", "") || h.BeforeTurn(context.Background(), "k") != nil {
		t.Fatal("nil hub has no registrations")
	}
	if body, version, err := h.Prepare(context.Background(), "cred", "not json"); body != "" || version != "" || !errors.Is(err, codexoauth.ErrLoginRejected) {
		t.Fatal("invalid login should never be installed")
	}
}

func TestCodexLoginHubPrepareUsesSource(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(nil)
	h.SetSource(src)
	out, version, err := h.Prepare(context.Background(), " cred ", chatgptLogin)
	if err != nil || out != codexCopy(0) || version != codexCopyVersion(out) || src.ensures != 1 {
		t.Fatal("prepare did not return the expected copy")
	}
	if out, _, _ := h.Prepare(context.Background(), "", chatgptLogin); strings.Contains(out, `"rt"`) {
		t.Fatal("no credential: local strip")
	}
	src.err = errors.New("needs relogin")
	if _, _, err := h.Prepare(context.Background(), "cred", chatgptLogin); err == nil {
		t.Fatal("source error must surface")
	}
}

func TestCodexLoginHubBroadcastAndBeforeTurn(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	c0 := codexCopy(0)
	v0 := codexCopyVersion(c0)
	if _, _, err := h.Prepare(context.Background(), "cred", ""); err != nil {
		t.Fatal(err)
	}
	files := make([]*fakeCodexFile, 3)
	for i := range files {
		files[i] = &fakeCodexFile{body: c0}
		h.Register("cred", fmt.Sprintf("k%d", i), files[i], "/root/.codex/auth.json", v0)
	}
	pending := h.Register("cred", "pending", nil, "/root/.codex/auth.json", v0)
	other := &fakeCodexFile{}
	h.Register("other", "o", other, "/p", "")

	// Up to date: no write before the turn.
	if err := h.BeforeTurn(context.Background(), "k0"); err != nil {
		t.Fatal(err)
	}
	if _, n := files[0].state(); n != 0 {
		t.Fatal("up-to-date sandbox must not be written")
	}

	files[2].setFail(true)
	c1 := codexCopy(1)
	if err := h.Broadcast("cred", c1); err == nil || strings.Contains(err.Error(), "at-1") {
		t.Fatal("partial delivery must report the failed write")
	}
	if v, _ := h.Snapshot("k2"); v != v0 || files[2].attempts != 1 {
		t.Fatal("failed write advanced the installed version")
	}
	for i, f := range files[:2] {
		if body, n := f.state(); body != c1 || n != 1 {
			t.Fatalf("unexpected copy for sandbox %d, writes=%d", i, n)
		}
	}
	if _, n := other.state(); n != 0 || other.attempts != 0 {
		t.Fatal("other credential written")
	}
	// The failed push is repaired before the next turn.
	files[2].setFail(false)
	if err := h.BeforeTurn(context.Background(), "k2"); err != nil {
		t.Fatal(err)
	}
	if body, n := files[2].state(); body != c1 || n != 1 || files[2].attempts != 2 {
		t.Fatalf("unexpected repaired copy, writes=%d", n)
	}
	// A pending registration picks the copy up once bound.
	late := &fakeCodexFile{}
	h.Bind("pending", late)
	h.Bind("missing", late)
	h.Bind("pending", nil)
	if err := h.BeforeTurn(context.Background(), "pending"); err != nil {
		t.Fatal(err)
	}
	if body, _ := late.state(); body != c1 {
		t.Fatal("pending registration missed the latest copy")
	}
	pending()
	if h.Registered("pending") {
		t.Fatal("unregister func")
	}
	// A replaced registration is not removed by the old unregister func.
	old := h.Register("cred", "dup", &fakeCodexFile{}, "/p", "")
	h.Register("cred", "dup", &fakeCodexFile{}, "/p", "")
	old()
	if !h.Registered("dup") {
		t.Fatal("old unregister removed the replacement")
	}
	h.Unregister("dup")
	if h.Registered("dup") || h.BeforeTurn(context.Background(), "dup") != nil {
		t.Fatal("unregistered key")
	}
	if err := h.Broadcast("", "x"); err != nil {
		t.Fatal(err)
	}
	if h.Register("", "k", nil, "/p", "") == nil {
		t.Fatal("unregister func must not be nil")
	}
}

func TestCodexLoginHubBroadcastWithoutRunningInstances(t *testing.T) {
	h := NewCodexLoginHub(nil)
	other := &fakeCodexFile{}
	h.Register("other", "elsewhere", other, "/p", "")
	if err := h.Broadcast("cred", codexCopy(1)); err != nil || other.attempts != 0 {
		t.Fatal("broadcast without matching registrations must be a no-op for other credentials")
	}
	h.Forget("cred")
	late := &fakeCodexFile{}
	h.Register("cred", "late", late, "/p", "")
	if err := h.BeforeTurn(t.Context(), "late"); err != nil || late.attempts != 0 {
		t.Fatal("forgotten copy reached a later registration")
	}
}

func TestCodexLoginHubRevocationCancelsFailedDelivery(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	file := &fakeCodexFile{fail: true}
	h.Register("cred", "chat", file, "/p", "")
	if err := h.Broadcast("cred", codexCopy(1)); err == nil || file.attempts != 1 {
		t.Fatal("expected a single failed delivery")
	}
	h.Forget("cred")
	src.err = codexoauth.ErrLoginRejected
	file.setFail(false)
	if err := h.BeforeTurn(t.Context(), "chat"); !errors.Is(err, codexoauth.ErrLoginRejected) || file.attempts != 1 {
		t.Fatal("a revoked copy must not be retried before a turn")
	}
	src.err = nil
	if err := h.Broadcast("cred", codexCopy(2)); err != nil {
		t.Fatal(err)
	}
	if err := h.BeforeTurn(t.Context(), "chat"); err != nil {
		t.Fatal(err)
	}
	if body, writes := file.state(); body != codexCopy(2) || writes != 1 || file.attempts != 2 {
		t.Fatal("only the new sign-in should reach the original instance")
	}
}

func TestCodexLoginHubBeforeTurnFallsBackToSource(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	f := &fakeCodexFile{}
	h.Register("cred", "k", f, "/p", "")
	if err := h.BeforeTurn(context.Background(), "k"); err != nil {
		t.Fatal(err)
	}
	if body, _ := f.state(); body != codexCopy(0) || src.ensures != 1 {
		t.Fatalf("unexpected fallback, ensures=%d", src.ensures)
	}
	if err := h.BeforeTurn(context.Background(), "k"); err != nil || src.ensures != 1 {
		t.Fatal("cached copy must be reused")
	}
	h.Forget("cred")
	src.err = errors.New("offline")
	if err := h.BeforeTurn(context.Background(), "k"); err == nil {
		t.Fatal("source error must be reported")
	}
	noSource := NewCodexLoginHub(nil)
	noSource.Register("cred", "k", f, "/p", "")
	if err := noSource.BeforeTurn(context.Background(), "k"); err != nil {
		t.Fatal(err)
	}
}

func TestCodexLoginHubRecover(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	src.hub = h
	c0 := codexCopy(0)
	if _, _, err := h.Prepare(context.Background(), "cred", ""); err != nil {
		t.Fatal(err)
	}
	f := &fakeCodexFile{body: c0}
	h.Register("cred", "k", f, "/p", codexCopyVersion(c0))
	v, a := h.Snapshot("k")
	if v != codexCopyVersion(c0) || a == "at-0" || a != codexoauth.TokenFingerprint("at-0") {
		t.Fatal("expected only fingerprints in the turn snapshot")
	}
	if !h.Recover(context.Background(), "k", v, a) {
		t.Fatal("renewed login must allow a retry")
	}
	if body, _ := f.state(); body != codexCopy(1) || src.stales[0] != codexoauth.TokenFingerprint("at-0") {
		t.Fatal("recovery did not use the refused login")
	}
	// A copy that arrived during the turn is retried without a refresh.
	if !h.Recover(context.Background(), "k", v, a) || len(src.stales) != 1 {
		t.Fatal("newer copy must retry without refresh")
	}
	// Unknown version: the stale token is read from the sandbox.
	f2 := &fakeCodexFile{body: codexCopy(1)}
	h.Register("cred", "k2", f2, "/p", "")
	if !h.Recover(context.Background(), "k2", "", "") || src.stales[1] != codexoauth.TokenFingerprint("at-1") {
		t.Fatal("expected stale fingerprint from file")
	}
	// Read failure: the source is asked without a stale token.
	f3 := &fakeCodexFile{readErr: errors.New("gone")}
	h.Register("cred", "k3", f3, "/p", "")
	h.Recover(context.Background(), "k3", "", "")
	if src.stales[2] != "" {
		t.Fatal("unreadable copy should have no fingerprint")
	}
	v, a = h.Snapshot("k")
	src.err = errors.New("refresh_token_reused")
	if h.Recover(context.Background(), "k", v, a) {
		t.Fatal("terminal refresh failure must not retry")
	}
	src.err = nil
	f.setFail(true)
	if h.Recover(context.Background(), "k", v, a) {
		t.Fatal("a failed install must not retry")
	}
	if h.Recover(context.Background(), "missing", "", "") {
		t.Fatal("unregistered key")
	}
}

func TestCodexLoginHubRecoverUsesLatestWhenFileUnreadable(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	v0 := codexCopyVersion(codexCopy(0))
	// Registered before the copy was cached: the version is known but not
	// the access token, and the sandbox file cannot be read.
	f := &fakeCodexFile{readErr: errors.New("gone")}
	h.Register("cred", "k", f, "/p", v0)
	if _, _, err := h.Prepare(context.Background(), "cred", ""); err != nil {
		t.Fatal(err)
	}
	if !h.Recover(context.Background(), "k", v0, "") || len(src.stales) != 1 || src.stales[0] != codexoauth.TokenFingerprint("at-0") {
		t.Fatal("stale fingerprint must come from the cached copy")
	}

	// A newer copy that never reached the sandbox is installed without a refresh.
	g := &fakeCodexFile{readErr: errors.New("gone")}
	h.Register("cred", "g", g, "/p", v0)
	g.setFail(true)
	c2 := codexCopy(2)
	if err := h.Broadcast("cred", c2); err == nil {
		t.Fatal("failed write was reported as successful")
	}
	if h.Recover(context.Background(), "g", v0, "") {
		t.Fatal("a failed install must not retry")
	}
	g.setFail(false)
	if !h.Recover(context.Background(), "g", v0, "") || len(src.stales) != 1 {
		t.Fatal("newer cached copy must retry without refresh")
	}
	if body, _ := g.state(); body != c2 {
		t.Fatal("latest copy was not installed")
	}
}

func TestCodexLoginHubConcurrentRecoverRefreshesOnce(t *testing.T) {
	src := &fakeCodexSource{}
	h := NewCodexLoginHub(src)
	src.hub = h
	c0 := codexCopy(0)
	if _, _, err := h.Prepare(context.Background(), "cred", ""); err != nil {
		t.Fatal(err)
	}
	files := make([]*fakeCodexFile, 5)
	for i := range files {
		files[i] = &fakeCodexFile{body: c0}
		h.Register("cred", fmt.Sprintf("k%d", i), files[i], "/p", codexCopyVersion(c0))
	}
	type snap struct{ v, a string }
	seen := make([]snap, len(files))
	for i := range files {
		seen[i].v, seen[i].a = h.Snapshot(fmt.Sprintf("k%d", i))
	}
	var wg sync.WaitGroup
	retried := make([]bool, len(files))
	for i := range files {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			retried[i] = h.Recover(context.Background(), fmt.Sprintf("k%d", i), seen[i].v, seen[i].a)
		}(i)
	}
	wg.Wait()
	if src.refreshes != 1 {
		t.Fatalf("refreshes=%d, want 1", src.refreshes)
	}
	for i, f := range files {
		if body, _ := f.state(); body != codexCopy(1) || !retried[i] {
			t.Fatalf("unexpected copy for sandbox %d, retried=%v", i, retried[i])
		}
	}
}

func TestCodexAccessFingerprint(t *testing.T) {
	if codexAccessFingerprint("x") != "" {
		t.Fatal("non JSON")
	}
	a := codexoauth.NewAuthFile(codexoauth.Tokens{AccessToken: "tok"}, time.Now())
	body, _ := a.Encode()
	if codexAccessFingerprint(body) != codexoauth.TokenFingerprint("tok") {
		t.Fatal("access token")
	}
}
