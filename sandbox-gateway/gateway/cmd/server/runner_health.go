package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

// The exec probe has no HTTP routes, filesystem input or control operations.
// Its Unix socket is private to the service account.
func healthPath(pool string) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(pool))
	return filepath.Join(root, "grasp-runner", fmt.Sprintf("%x.sock", hash[:8])), nil
}

func probeRunner(pool string) error {
	path, err := healthPath(pool)
	if err != nil {
		return err
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	var ok [1]byte
	_, err = io.ReadFull(c, ok[:])
	if err != nil || ok[0] != 1 {
		return fmt.Errorf("runner is disconnected")
	}
	return nil
}

func healthListener(ctx context.Context, pool string, active *atomic.Int32, ready func(context.Context) error) error {
	path, err := healthPath(pool)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if _, err = os.Lstat(path); err == nil {
		conn, e := net.DialTimeout("unix", path, time.Second)
		if e == nil {
			_ = conn.Close()
			return fmt.Errorf("runner for pool already running")
		}
		if !errors.Is(e, syscall.ECONNREFUSED) {
			return e
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	context.AfterFunc(ctx, func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			probe, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			ok := active.Load() > 0 && ready(probe) == nil
			cancel()
			if ok {
				_ = c.SetWriteDeadline(time.Now().Add(time.Second))
				_, _ = c.Write([]byte{1})
			}
			_ = c.Close()
		}
	}()
	return nil
}
