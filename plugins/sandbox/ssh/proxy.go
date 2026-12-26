package sshgateway

import (
	"errors"
	"io"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
)

// forwardedChannels are relayed to the sandbox sshd unchanged. Remote
// forwarding, X11 and agent channels are refused.
var forwardedChannels = map[string]bool{
	"session":                        true,
	"direct-tcpip":                   true,
	"direct-streamlocal@openssh.com": true,
}

// blockedRequests are channel requests the gateway answers with failure
// instead of relaying: they would expose the user's machine to the sandbox.
var blockedRequests = map[string]bool{
	"auth-agent-req@openssh.com": true,
	"x11-req":                    true,
}

// proxyChannel opens the same channel on upstream and relays it.
func proxyChannel(nc ssh.NewChannel, upstream sshaccess.Forward) {
	up, upReqs, err := upstream.OpenChannel(nc.ChannelType(), nc.ExtraData())
	if err != nil {
		var oce *ssh.OpenChannelError
		if errors.As(err, &oce) {
			_ = nc.Reject(oce.Reason, oce.Message)
		} else {
			_ = nc.Reject(ssh.ConnectionFailed, "sandbox connection lost")
		}
		return
	}
	down, downReqs, err := nc.Accept()
	if err != nil {
		_ = up.Close()
		go ssh.DiscardRequests(upReqs)
		return
	}
	pipeChannels(down, downReqs, up, upReqs)
}

// pipeChannels relays data, stderr and requests both ways. Requests in both
// directions pass through one lock, so their order is preserved: upstream
// answers exec before it sends exit-status, and the client must see that
// answer first. The client channel is closed under the same lock, only after
// upstream output, its final requests (exit-status) and every pending reply
// were delivered.
func pipeChannels(down ssh.Channel, downReqs <-chan *ssh.Request, up ssh.Channel, upReqs <-chan *ssh.Request) {
	var order sync.Mutex
	var output sync.WaitGroup
	output.Add(2)
	go func() {
		defer output.Done()
		_, _ = io.Copy(down, up)
	}()
	go func() {
		defer output.Done()
		_, _ = io.Copy(down.Stderr(), up.Stderr())
	}()
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		_, _ = io.Copy(up, down)
		_ = up.CloseWrite()
	}()
	// EOF closes only the output direction. A forwarded service may still
	// be waiting for a reply from the client before closing its channel.
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		output.Wait()
		order.Lock()
		_ = down.CloseWrite()
		order.Unlock()
	}()
	upDone := make(chan struct{})
	go func() {
		defer close(upDone)
		forwardRequests(upReqs, down, nil, &order)
		<-outputDone
		order.Lock()
		_ = down.Close()
		order.Unlock()
	}()
	forwardRequests(downReqs, up, blockedRequests, &order)
	// The request stream can close before the last client bytes are copied.
	<-inputDone
	_ = up.Close()
	<-upDone
}

func forwardRequests(reqs <-chan *ssh.Request, target ssh.Channel, blocked map[string]bool, order *sync.Mutex) {
	for req := range reqs {
		order.Lock()
		if blocked[req.Type] {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			order.Unlock()
			continue
		}
		ok, err := target.SendRequest(req.Type, req.WantReply, req.Payload)
		if req.WantReply {
			_ = req.Reply(ok && err == nil, nil)
		}
		order.Unlock()
	}
}
