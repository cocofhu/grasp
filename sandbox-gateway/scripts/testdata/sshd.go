// A single inetd session in TestIsolatedRunner's private root. No shell or
// network listener. Only the test key can read and write the workspace marker.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
)

func main() {
	host, err := os.ReadFile("/run/host")
	if err != nil {
		panic(err)
	}
	signer, err := ssh.ParsePrivateKey(host)
	if err != nil {
		panic(err)
	}
	authorized, err := os.ReadFile("/run/authorized")
	if err != nil {
		panic(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "root" || !bytes.Equal(key.Marshal(), authorized) {
			return nil, errors.New("unknown key")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	local, peer := net.Pipe()
	go func() {
		_, _ = io.Copy(peer, os.Stdin)
		_ = peer.Close()
	}()
	go func() { _, _ = io.Copy(os.Stdout, peer) }()
	server, channels, requests, err := ssh.NewServerConn(local, cfg)
	if err != nil {
		panic(err)
	}
	defer func() { _ = server.Close() }()
	if err := os.WriteFile(fmt.Sprintf("/run/active-%d", os.Getpid()), nil, 0600); err != nil {
		panic(err)
	}
	go ssh.DiscardRequests(requests)
	for in := range channels {
		ch, reqs, err := in.Accept()
		if err != nil {
			return
		}
		serve(ch, reqs)
	}
}

func serve(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for r := range reqs {
		if r.Type == "pty-req" {
			terminal(ch, r, reqs)
			return
		}
		var cmd struct{ Command string }
		if r.Type != "exec" || ssh.Unmarshal(r.Payload, &cmd) != nil {
			_ = r.Reply(false, nil)
			continue
		}
		_ = r.Reply(true, nil)
		result := "sandbox:" + cmd.Command
		if marker, ok := strings.CutPrefix(cmd.Command, "save "); ok {
			if err := os.WriteFile("/run/workspace", []byte(marker), 0600); err != nil {
				return
			}
		}
		if cmd.Command == "read" {
			data, err := os.ReadFile("/run/workspace")
			if err != nil {
				return
			}
			result = string(data)
		}
		_, _ = fmt.Fprint(ch, result)
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return
	}
}

// Acknowledge real SSH PTY and window-change messages. The test protocol
// exposes only the workspace marker and the size seen by the server.
func terminal(ch ssh.Channel, pty *ssh.Request, reqs <-chan *ssh.Request) {
	var start struct {
		Term                      string
		Cols, Rows, Width, Height uint32
		Modes                     string
	}
	if ssh.Unmarshal(pty.Payload, &start) != nil || start.Term != "xterm-256color" || start.Rows != 40 || start.Cols != 120 {
		_ = pty.Reply(false, nil)
		return
	}
	_ = pty.Reply(true, nil)
	shell, ok := <-reqs
	if !ok || shell.Type != "shell" {
		return
	}
	_ = shell.Reply(true, nil)
	go func() {
		input := bufio.NewScanner(ch)
		for input.Scan() {
			marker, err := os.ReadFile("/run/workspace")
			if err != nil {
				return
			}
			_, _ = fmt.Fprintf(ch, "%s %s\n", input.Text(), marker)
		}
	}()
	for req := range reqs {
		var size struct{ Cols, Rows, Width, Height uint32 }
		if req.Type != "window-change" || ssh.Unmarshal(req.Payload, &size) != nil {
			return
		}
		_, _ = fmt.Fprintf(ch, "%d %d\n", size.Rows, size.Cols)
	}
}
