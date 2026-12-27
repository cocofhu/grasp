package gateway

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestQuoteShellPathRejectsMetacharacters(t *testing.T) {
	t.Parallel()
	bad := []string{
		"",
		"foo;id",
		"foo`id`",
		"foo$(id)",
		"foo && id",
		"foo|id",
		"foo\nid",
		"../etc/passwd",
		"/tmp/foo bar",
		"foo'bar",
	}
	for _, p := range bad {
		if _, err := quoteShellPath(p); err == nil {
			t.Fatalf("quoteShellPath(%q) want error", p)
		}
	}
	ok, err := quoteShellPath("/root/workspace/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if ok != `'/root/workspace/a.txt'` {
		t.Fatalf("got %q", ok)
	}
}

func TestNewSafeCmdRejectsMetacharacters(t *testing.T) {
	t.Parallel()
	if _, err := newSafeCmd(); err == nil {
		t.Fatal("empty argv should fail")
	}
	bad := []string{"foo;id", "foo`id`", "foo$(id)", "a&&b", "a|b", "../x", "a b", "a'b"}
	for _, a := range bad {
		if _, err := newSafeCmd("echo", a); err == nil {
			t.Fatalf("newSafeCmd echo %q want error", a)
		}
	}
	cmd, err := newSafeCmd("cat", "--", "/root/workspace/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := cmd.render()
	if err != nil {
		t.Fatal(err)
	}
	want := `'cat' '--' '/root/workspace/a.txt'`
	if got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}

func TestExecRejectsUnvalidatedArgv(t *testing.T) {
	t.Parallel()
	gw, fg := newInlineGW(t)
	fg.seed("gw-safe", "running")
	m := NewManager(gw, ManagerOptions{InstallationID: testInstallationID, WorkspaceDir: "/root/workspace"})
	m.executor = func(context.Context, string, io.Reader) ([]byte, error) {
		t.Fatal("executor must not run for rejected argv")
		return nil, nil
	}
	sb, err := m.Attach(context.Background(), localID("gw-safe"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sb.Exec(context.Background(), time.Second, "echo", "hi;id"); err == nil {
		t.Fatal("Exec with metacharacters should fail before Start")
	}
}

func TestHostKeyTOFUPinAndMismatch(t *testing.T) {
	t.Parallel()
	cache := newHostKeyCache()
	c := sshCreds{host: sshHost{localID("guest"), "first"}, hostKeys: cache}

	key1 := mustSSHPublicKey(t)
	key2 := mustSSHPublicKey(t)

	cb1 := c.hostKeyCallback()
	if err := cb1("127.0.0.1", dummyAddr{}, key1); err != nil {
		t.Fatalf("first trust: %v", err)
	}
	if got := cache.get(c.host); got == nil || string(got.Marshal()) != string(key1.Marshal()) {
		t.Fatal("host key not pinned after first trust")
	}

	cb2 := c.hostKeyCallback()
	if err := cb2("127.0.0.1", dummyAddr{}, key1); err != nil {
		t.Fatalf("same key should pass FixedHostKey: %v", err)
	}
	err := cb2("127.0.0.1", dummyAddr{}, key2)
	if err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("mismatch should be rejected, got %v", err)
	}
}

func TestHostKeyIsolatedBySandboxAndLaunch(t *testing.T) {
	t.Parallel()
	cache := newHostKeyCache()
	first := sshCreds{host: sshHost{localID("sandbox-a"), "first"}, hostKeys: cache}
	second := first
	second.host.id = localID("sandbox-b")
	keyA := mustSSHPublicKey(t)
	keyB := mustSSHPublicKey(t)
	keyB2 := mustSSHPublicKey(t)

	if err := first.hostKeyCallback()("192.168.2.181", dummyAddr{}, keyA); err != nil {
		t.Fatalf("pin sandbox-a: %v", err)
	}
	if err := second.hostKeyCallback()("192.168.2.181", dummyAddr{}, keyB); err != nil {
		t.Fatalf("sandbox-b must have its own pin: %v", err)
	}
	if got := cache.get(second.host); got == nil || string(got.Marshal()) != string(keyB.Marshal()) {
		t.Fatal("missing pin for sandbox-b")
	}
	if err := second.hostKeyCallback()("192.168.2.181", dummyAddr{}, keyB2); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("same sandbox must keep its key, got %v", err)
	}
	if got := cache.get(second.host); string(got.Marshal()) != string(keyB.Marshal()) {
		t.Fatal("rejected key replaced the pin")
	}

	next := second
	next.host.binding = "next"
	if err := next.hostKeyCallback()("", dummyAddr{}, keyB2); err != nil {
		t.Fatal("recreated sandbox refused its new key", err)
	}
	if err := second.hostKeyCallback()("", dummyAddr{}, keyB2); err == nil {
		t.Fatal("replacement changed the original pin")
	}
	cache.forget(second.host.id)
	if cache.get(second.host) != nil || cache.get(next.host) != nil || cache.get(first.host) == nil {
		t.Fatal("forget left sandbox-b's pin")
	}
	if err := second.hostKeyCallback()("192.168.2.181", dummyAddr{}, keyB2); err != nil {
		t.Fatalf("sandbox-b can establish a fresh pin after forget: %v", err)
	}
}

func mustSSHPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type dummyAddr struct{}

func (dummyAddr) Network() string { return "tcp" }
func (dummyAddr) String() string  { return "127.0.0.1:2222" }

var _ net.Addr = dummyAddr{}
