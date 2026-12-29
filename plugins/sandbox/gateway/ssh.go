package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"
)

// A pool-qualified sandbox ID and launch binding survive Gateway handoff.
// A recreated guest can have a new host key, even with the same native ID.
type sshHost struct {
	id, binding string
}

type hostKeyCache struct {
	mu   sync.Mutex
	keys map[sshHost]ssh.PublicKey
}

func newHostKeyCache() *hostKeyCache {
	return &hostKeyCache{keys: make(map[sshHost]ssh.PublicKey)}
}

func (c *hostKeyCache) accept(host sshHost, key ssh.PublicKey) error {
	if key == nil {
		return fmt.Errorf("ssh: empty host key from %s", host.id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev := c.keys[host]; prev != nil {
		return ssh.FixedHostKey(prev)("", nil, key)
	}
	c.keys[host] = key
	return nil
}

func (c *hostKeyCache) forget(sandboxID string) {
	if c == nil || sandboxID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for host := range c.keys {
		if host.id == sandboxID {
			delete(c.keys, host)
		}
	}
}

// Each authentication attempt needs a fresh stream to the same guest.
type sshCreds struct {
	executor CommandExecutor
	open     func(context.Context) (net.Conn, error)
	host     sshHost
	signer   ssh.Signer
	authKey  string // authorized_keys line for the current signer
	password string // this sandbox's token; empty skips password auth
	user     string
	hostKeys *hostKeyCache
	forward  *SSHForward
}

// CommandExecutor runs a rendered guest command for an injected executor.
// Nil uses the manager's SSH transport. Credentials remain private to SSH.
type CommandExecutor func(ctx context.Context, command string, stdin io.Reader) ([]byte, error)

func (c sshCreds) hostKeyCallback() ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if c.hostKeys == nil {
			return fmt.Errorf("ssh: host key cache not configured")
		}
		return c.hostKeys.accept(c.host, key)
	}
}

func (c sshCreds) clientConfig() *ssh.ClientConfig {
	user := c.user
	if user == "" {
		user = "root"
	}
	var auths []ssh.AuthMethod
	if c.signer != nil {
		auths = append(auths, ssh.PublicKeys(c.signer))
	}
	if c.password != "" {
		auths = append(auths, ssh.Password(c.password))
	}
	return &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		HostKeyCallback: c.hostKeyCallback(),
		Timeout:         15 * time.Second,
	}
}

// authorizeKeyShell appends the public key read from stdin to root's
// authorized_keys. A line that is already present is left as-is.
const authorizeKeyShell = `set -eu
umask 077
mkdir -p /root/.ssh
chmod 700 /root/.ssh
f=/root/.ssh/authorized_keys
touch "$f"
chmod 600 "$f"
IFS= read -r key || true
[ -n "$key" ]
grep -qxF -e "$key" "$f" && exit 0
printf "%s\n" "$key" >> "$f"
`

// redactSSHText removes a sandbox token and any private-key PEM from a
// dial error or log line. Short strings are left alone so ordinary SSH
// wording is not rewritten.
func redactSSHText(msg, secret string) string {
	secret = strings.TrimSpace(secret)
	if len(secret) >= 8 {
		msg = strings.ReplaceAll(msg, secret, "[redacted]")
	}
	if strings.Contains(msg, "PRIVATE KEY") || strings.Contains(msg, "-----BEGIN ") {
		return "ssh authentication failed"
	}
	return msg
}

func (c sshCreds) redactErr(err error) error {
	if err == nil {
		return nil
	}
	msg := redactSSHText(err.Error(), c.password)
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

func sshAuthFailed(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods")
}

// dial opens an SSH client to the sandbox. Public key is tried first. When
// that is refused and this sandbox has a token, the token is used as the root
// password and the current public key is appended to authorized_keys.
// Callers must Close the client. A failed append does not close it.
func (c sshCreds) dial(ctx context.Context) (*ssh.Client, error) {
	if c.signer != nil {
		keyOnly := c
		keyOnly.password = ""
		cli, err := keyOnly.dialOnce(ctx)
		if err == nil {
			return cli, nil
		}
		if strings.TrimSpace(c.password) == "" || !sshAuthFailed(err) {
			return nil, c.redactErr(err)
		}
	}
	if strings.TrimSpace(c.password) == "" {
		cli, err := c.dialOnce(ctx)
		if err != nil {
			return nil, c.redactErr(err)
		}
		return cli, nil
	}
	pw := c
	pw.signer = nil
	cli, err := pw.dialOnce(ctx)
	if err != nil {
		return nil, c.redactErr(err)
	}
	if strings.TrimSpace(c.authKey) != "" {
		if herr := c.authorizeCurrentKey(ctx, cli); herr != nil {
			log.Warn().Str("id", c.host.id).Msg("ssh authorized_keys update failed; session kept")
		}
	}
	return cli, nil
}

// dialOnce opens one SSH connection with whatever auth methods clientConfig
// currently includes. Callers must Close the client.
func (c sshCreds) dialOnce(ctx context.Context) (*ssh.Client, error) {
	if c.open == nil {
		return nil, fmt.Errorf("ssh: sandbox has no service stream")
	}
	addr := c.host.id
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, err := c.open(dial)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	// The handshake honors the dial timeout and ctx; the session that follows
	// keeps its own lifetime.
	deadline := time.Now().Add(15 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if c.forward != nil {
		c.forward.socket = &forwardSocket{Conn: conn}
		conn = c.forward.socket
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, c.clientConfig())
	if !stop() && err == nil {
		_ = sshConn.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sshConn, chans, reqs), nil
}

// authorizeCurrentKey appends the current public key on an already
// authenticated connection. Failure leaves the connection usable.
func (c sshCreds) authorizeCurrentKey(ctx context.Context, cli *ssh.Client) error {
	key := strings.TrimSpace(c.authKey)
	if key == "" || cli == nil {
		return nil
	}
	sess, err := cli.NewSession()
	if err != nil {
		return fmt.Errorf("append authorized key failed")
	}
	defer func() { _ = sess.Close() }()
	sess.Stdin = strings.NewReader(key + "\n")
	done := make(chan error, 1)
	go func() {
		done <- sess.Run("sh -c " + ShellQuote(authorizeKeyShell))
	}()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("append authorized key failed")
		}
		return nil
	case <-ctx.Done():
		_ = sess.Close()
		return fmt.Errorf("append authorized key failed")
	case <-timer.C:
		_ = sess.Close()
		return fmt.Errorf("append authorized key failed")
	}
}

// waitReady polls until sshd accepts an authenticated connection or maxWait
// elapses. Used after create so the first exec doesn't race the sandbox boot.
func (c sshCreds) waitReady(ctx context.Context, maxWait time.Duration) error {
	cli, err := c.dialReady(ctx, maxWait)
	if cli != nil {
		_ = cli.Close()
	}
	return err
}

// dialReady retains the successful readiness connection for callers that have
// work to do immediately. Probing and then dialing again repeats SSH auth.
func (c sshCreds) dialReady(ctx context.Context, maxWait time.Duration) (*ssh.Client, error) {
	if c.executor != nil {
		return nil, nil
	}
	deadline := time.Now().Add(maxWait)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		cli, err := c.dial(ctx)
		if err == nil {
			return cli, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("ssh not ready after %s: %w", maxWait, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// sshOutputBuffer merges SSH's independently copied stdout and stderr. Expose
// only Write: bytes.Buffer.ReadFrom can wait for stderr EOF while a concurrent
// stdout copy writes, then overwrite the buffer length with its stale value.
// Snapshots also stay safe when cancellation returns before copying finishes.
type sshOutputBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *sshOutputBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *sshOutputBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.buf.Bytes())
}

// run executes a validated safeCmd on the sandbox and returns combined
// stdout+stderr. A non-zero exit is returned as an error carrying the output.
func (c sshCreds) run(ctx context.Context, timeout time.Duration, cmd safeCmd) ([]byte, error) {
	command, err := cmd.render()
	if err != nil {
		return nil, err
	}
	if c.executor != nil {
		return c.executor(ctx, command, nil)
	}
	cli, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cli.Close() }()

	sess, err := cli.NewSession()
	if err != nil {
		return nil, fmt.Errorf("ssh session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	var buf sshOutputBuffer
	sess.Stdout = &buf
	sess.Stderr = &buf

	done := make(chan error, 1)
	if err := sess.Start(command); err != nil {
		return nil, fmt.Errorf("ssh start: %w", err)
	}
	go func() { done <- sess.Wait() }()

	tctx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		tctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	select {
	case err := <-done:
		return buf.Bytes(), err
	case <-tctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		return buf.Bytes(), tctx.Err()
	}
}

// runInput executes a validated safeCmd feeding stdin from r (used for file writes).
func (c sshCreds) runInput(ctx context.Context, timeout time.Duration, cmd safeCmd, r io.Reader) ([]byte, error) {
	return c.runInputOnClient(ctx, timeout, nil, cmd, r)
}

// runInputOnClient uses a caller-owned authenticated connection when supplied.
// Each operation still gets its own bounded session and drains both streams.
func (c sshCreds) runInputOnClient(ctx context.Context, timeout time.Duration, cli *ssh.Client, cmd safeCmd, r io.Reader) ([]byte, error) {
	command, err := cmd.render()
	if err != nil {
		return nil, err
	}
	if c.executor != nil {
		return c.executor(ctx, command, r)
	}
	if cli == nil {
		cli, err = c.dial(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = cli.Close() }()
	}

	sess, err := cli.NewSession()
	if err != nil {
		return nil, fmt.Errorf("ssh session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	var buf sshOutputBuffer
	sess.Stdout = &buf
	sess.Stderr = &buf
	sess.Stdin = r

	tctx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		tctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	select {
	case err := <-done:
		return buf.Bytes(), err
	case <-tctx.Done():
		_ = sess.Close()
		return buf.Bytes(), tctx.Err()
	}
}

// SSHTerminal is an interactive PTY-backed shell session over SSH. It replaces
// the old docker-exec PTY: the terminal handler reads/writes the combined
// stream and resizes the window; Close/Wait end the session.
type SSHTerminal struct {
	forward *SSHForward
	sess    *ssh.Session
	stdin   io.WriteCloser
	stdout  io.Reader
}

// Read returns terminal output (merged stdout/stderr via the PTY).
func (t *SSHTerminal) Read(p []byte) (int, error) { return t.stdout.Read(p) }

// Write sends keystrokes to the shell.
func (t *SSHTerminal) Write(p []byte) (int, error) { return t.stdin.Write(p) }

// Resize adjusts the PTY window size.
func (t *SSHTerminal) Resize(rows, cols uint16) error {
	if t.sess == nil {
		return nil
	}
	return t.sess.WindowChange(int(rows), int(cols))
}

// Wait blocks until the shell exits.
func (t *SSHTerminal) Wait() error {
	if t.sess == nil {
		return nil
	}
	return t.sess.Wait()
}

// Limit bounds the transport lifetime by the caller's external lease.
func (t *SSHTerminal) Limit(until time.Time) error {
	return t.forward.Limit(until)
}

// Close tears down the session and the underlying connection.
func (t *SSHTerminal) Close() error {
	if t.sess != nil {
		_ = t.sess.Close()
	}
	if t.forward != nil {
		return t.forward.Close()
	}
	return nil
}

// DialSSH opens an authenticated root SSH client to this sandbox with the same
// credentials as the platform's own terminal. Callers must Close it.
func (s *Sandbox) DialSSH(ctx context.Context) (*SSHForward, error) {
	var forward SSHForward
	creds := s.creds()
	creds.forward = &forward
	client, err := creds.dial(ctx)
	if err != nil {
		return nil, err
	}
	forward.Client = client
	return &forward, nil
}

// openTerminal starts an interactive login shell with a PTY over SSH.
func (c sshCreds) openTerminal(ctx context.Context, dir string) (*SSHTerminal, error) {
	var forward SSHForward
	c.forward = &forward
	cli, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	// The SSH handshake is complete, but PTY or shell negotiation can
	// still block until the browser cancels or the launch retires.
	stop := context.AfterFunc(ctx, func() { _ = cli.Close() })
	defer stop()
	sess, err := cli.NewSession()
	if err != nil {
		_ = cli.Close()
		return nil, fmt.Errorf("ssh session: %w", err)
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty("xterm-256color", 40, 120, modes); err != nil {
		_ = sess.Close()
		_ = cli.Close()
		return nil, fmt.Errorf("request pty: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		_ = cli.Close()
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		_ = cli.Close()
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	sess.Stderr = nil // merged into the PTY stdout
	forward.Client = cli
	t := &SSHTerminal{forward: &forward, sess: sess, stdin: stdin, stdout: stdout}
	if err := startTerminalShell(sess, dir); err != nil {
		_ = t.Close()
		return nil, fmt.Errorf("start shell: %w", err)
	}
	if !stop() {
		_ = t.Close()
		return nil, ctx.Err()
	}
	return t, nil
}

// Change directory before the shell reads the PTY. A missing checkout must
// fail the launch instead of silently accepting commands in the home directory.
func startTerminalShell(sess *ssh.Session, dir string) error {
	if dir == "" {
		return sess.Shell()
	}
	if !path.IsAbs(dir) {
		return errors.New("terminal requires an absolute workspace directory")
	}
	cmd, err := newSafeCmd("env", "-C", dir, "/bin/bash", "-il")
	if err != nil {
		return err
	}
	command, err := cmd.render()
	if err != nil {
		return err
	}
	return sess.Start(command)
}
