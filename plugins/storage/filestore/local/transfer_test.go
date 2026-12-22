//go:build linux || darwin || freebsd

package local

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

func TestTransferLifetimeIndependentOfOtherAttemptsAndObjects(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	sender, peer := &store{root: root}, &store{root: root}
	const text = "same message"
	durable, _, err := sender.Put(ctx, strings.NewReader(text), 0)
	if err != nil {
		t.Fatal(err)
	}
	ref, release, err := sender.StageTransfer(ctx, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	retry, stop, err := sender.StageTransfer(ctx, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if ref == retry {
		t.Fatal("shared transfer")
	}
	reader, err := os.Open(peer.transferPath(ref))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	release()
	if _, err := peer.ReadTransfer(ctx, ref); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retired: %v", err)
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != text {
		t.Fatalf("in-flight: %q %v", data, err)
	}
	if data, err := peer.ReadTransfer(ctx, retry); err != nil || string(data) != text {
		t.Fatalf("retry: %q %v", data, err)
	}
	stop()
	if data, err := os.ReadFile(sender.path("", durable.Digest)); err != nil || string(data) != text {
		t.Fatalf("durable: %q %v", data, err)
	}
	if entries, err := os.ReadDir(filepath.Join(root, "transfers")); err != nil || len(entries) != 0 {
		t.Fatalf("leftovers: %v %v", entries, err)
	}
}

func TestTransferSweepRespectsSenderLock(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	sender, peer := &store{root: root}, &store{root: root}
	if err := peer.SweepTransfers(); err != nil {
		t.Fatal(err)
	}
	ref, release, err := sender.StageTransfer(ctx, []byte("live"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Model a process exit which drops the lock without unlinking the file.
	orphan := sender.transferPath("dead")
	if err := os.WriteFile(orphan, []byte("abandoned"), 0600); err != nil {
		t.Fatal(err)
	}
	if live, err := peer.TransferActive("dead"); err != nil || live {
		t.Fatalf("abandoned sender %v %v", live, err)
	}
	if err := peer.SweepTransfers(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan: %v", err)
	}
	if live, err := peer.TransferActive(ref); err != nil || !live {
		t.Fatalf("sender: %v %v", live, err)
	}
	if data, err := peer.ReadTransfer(ctx, ref); err != nil || string(data) != "live" {
		t.Fatalf("swept live transfer: %q %v", data, err)
	}
	if err := os.WriteFile(sender.transferPath(ref), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.ReadTransfer(ctx, ref); err == nil {
		t.Fatal("accepted corrupt transfer")
	}
	release()
	if live, err := peer.TransferActive(ref); err != nil || live {
		t.Fatalf("retired sender: %v %v", live, err)
	}
}

func TestTransferRespectsCancellationAndClose(t *testing.T) {
	s := &store{root: t.TempDir()}
	ctx, cancel := context.WithCancel(t.Context())
	ref, release, err := s.StageTransfer(ctx, []byte("live"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	cancel()
	if _, err := s.ReadTransfer(ctx, ref); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := s.StageTransfer(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s.Close(t.Context())
	if _, _, err := s.StageTransfer(t.Context(), nil); !errors.Is(err, api.ErrClosed) {
		t.Fatal(err)
	}
}
