package sandboxtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

// ServeSSH attaches an echo server to the named SSH service for one guest.
func (fg *FakeGateway) ServeSSH(t *testing.T, id string, cfg *ssh.ServerConfig) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	cfg.AddHostKey(host)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				defer func() { _ = sconn.Close() }()
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, reqs, err := nch.Accept()
					if err != nil {
						continue
					}
					go serveEchoChannel(ch, reqs)
				}
			}()
		}
	}()
	fg.mu.Lock()
	defer fg.mu.Unlock()
	fg.recs[nativeID(id)].ssh = ln.Addr().String()
}

func serveEchoChannel(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	const (
		requestExec  = "exec"
		requestShell = "shell"
	)
	for req := range reqs {
		if req.Type == requestShell {
			_ = req.Reply(true, nil)
			_, _ = io.Copy(ch, ch)
			return
		}
		if req.Type != requestExec {
			_ = req.Reply(true, nil)
			continue
		}
		var p struct{ Command string }
		_ = ssh.Unmarshal(req.Payload, &p)
		_ = req.Reply(true, nil)
		_, _ = fmt.Fprintf(ch, "sandbox:%s", p.Command)
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return
	}
}
