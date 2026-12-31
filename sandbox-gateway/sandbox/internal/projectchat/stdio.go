package projectchat

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
)

// The abstract socket is only a rendezvous. Authorize kernel peer identities,
// never a chat, PID, directory or environment variable supplied by the CLI.
func workerAddress(pid int) *net.UnixAddr {
	return &net.UnixAddr{Name: "@grasp-mcp-" + strconv.Itoa(pid), Net: "unix"}
}

func sameBinary(pid int) bool {
	self, err := os.Stat("/proc/self/exe")
	if err != nil {
		return false
	}
	exe, err := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
	return err == nil && os.SameFile(self, exe)
}

func peerPID(c *net.UnixConn) int {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0
	}
	var peer *syscall.Ucred
	if raw.Control(func(fd uintptr) {
		peer, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}) != nil || peer == nil || !sameBinary(int(peer.Pid)) {
		return 0
	}
	return int(peer.Pid)
}

func parentPID(pid int) int {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// comm can contain spaces and parentheses. State and PPID follow it.
	info := string(stat)
	fields := strings.Fields(info[strings.LastIndexByte(info, ')')+1:])
	if len(fields) < 2 {
		return 0
	}
	parent, _ := strconv.Atoi(fields[1])
	return parent
}

func workerAncestor(pid int) int {
	for range 64 {
		pid = parentPID(pid)
		if pid <= 1 {
			return 0
		}
		if sameBinary(pid) {
			return pid
		}
	}
	return 0
}

func dialSupervisor(worker int) *net.UnixConn {
	if worker <= 1 {
		return nil
	}
	c, err := net.DialUnix("unix", nil, workerAddress(worker))
	if err != nil {
		return nil
	}
	if peer := peerPID(c); peer == 0 || peer != parentPID(worker) {
		_ = c.Close()
		return nil
	}
	return c
}

// RunStdio is the entire CLI-facing transport. Only MCP lines cross here.
func RunStdio() bool {
	c := dialSupervisor(workerAncestor(os.Getpid()))
	if c == nil {
		return false
	}
	defer func() { _ = c.Close() }()
	go func() {
		_, _ = io.Copy(c, os.Stdin)
		_ = c.CloseWrite()
	}()
	_, err := io.Copy(os.Stdout, c)
	return err == nil
}

// BeginPlatformTurn runs in the Worker. Only this process can open a control
// stream. Hold it across the prompt, including controller reconnects.
func BeginPlatformTurn(ctx context.Context, operation string, native bool) (provider.PlatformCall, func()) {
	return openPlatformTurn(ctx, dialSupervisor(os.Getpid()), operation, native)
}

func openPlatformTurn(ctx context.Context, c *net.UnixConn, operation string, native bool) (provider.PlatformCall, func()) {
	noop := func() {}
	if c == nil {
		return nil, noop
	}
	closeConn := func() { _ = c.Close() }
	stop := context.AfterFunc(ctx, closeConn)
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if native {
		operation = "native " + operation
	}
	var ack [1]byte
	_, err := io.WriteString(c, operation+"\n")
	if err == nil {
		_, err = io.ReadFull(c, ack[:])
	}
	if err != nil || ack[0] != 1 {
		stop()
		closeConn()
		return nil, noop
	}
	_ = c.SetDeadline(time.Time{})
	var call provider.PlatformCall
	var done <-chan struct{}
	if native {
		call, done = nativeCalls(ctx, c)
	}
	return call, func() {
		if stop() {
			_ = c.CloseWrite()
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			// EOF acknowledges revocation. Only one reader owns this socket.
			if done != nil {
				<-done
			} else {
				_, _ = c.Read(ack[:])
			}
		}
		closeConn()
	}
}

func (s *platformSlot) control(c *net.UnixConn, tools *toolCatalog) {
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	line, err := bufio.NewReaderSize(c, 256).ReadSlice('\n')
	if err != nil {
		return
	}
	op, native := strings.CutPrefix(strings.TrimSuffix(string(line), "\n"), "native ")
	if !link.IsTurnOperation(op) {
		return
	}
	turn := s.begin(op, native)
	if turn == nil {
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	if _, err = c.Write([]byte{1}); err == nil {
		if native {
			// Revoke on EOF before draining outstanding calls. An invocation
			// can itself be blocked waiting for the turn to be cancelled.
			serveMCPStream(turn.ctx, c, tools, func() *platformTurn { return turn }, func() { s.end(turn) })
			return
		}
		var end [1]byte
		_, _ = c.Read(end[:])
	}
	s.end(turn)
}

func (s *platformSlot) listen(worker int, tools *toolCatalog) (func(), error) {
	ln, err := net.ListenUnix("unix", workerAddress(worker))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			c, err := ln.AcceptUnix()
			if err != nil {
				return
			}
			s.mu.Lock()
			lifetime := s.lifetime
			s.mu.Unlock()
			go s.servePeer(ctx, c, tools, worker, lifetime)
		}
	}()
	return func() {
		cancel()
		_ = ln.Close()
	}, nil
}

func (s *platformSlot) servePeer(ctx context.Context, c *net.UnixConn, tools *toolCatalog, worker int, lifetime uint64) {
	closeConn := func() { _ = c.Close() }
	defer closeConn()
	stop := context.AfterFunc(ctx, closeConn)
	defer stop()
	pid := peerPID(c)
	switch {
	case pid == worker:
		s.control(c, tools)
	case pid > 0 && workerAncestor(pid) == worker:
		// A complete frame can first arrive after a different prompt
		// starts. Neither its JSON-RPC id nor its arguments identify
		// the originating operation. Never upgrade an existing pipe.
		serveMCP(ctx, c, tools, func() *platformTurn {
			turn := s.pin()
			if turn == nil || turn.native || turn.lifetime != lifetime || workerAncestor(pid) != worker {
				return nil
			}
			return turn
		})
	}
}
