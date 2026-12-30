package cursorsdk

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Cursor discovers AGENTS.md in workspace roots. Give the SDK a private
// non-repository root containing this file alone, never the entire config
// directory (which may also hold credentials, MCP settings and history).
func stageInstructions(configRoot string) (string, error) {
	const name = "AGENTS.md"
	src, err := os.OpenFile(filepath.Join(configRoot, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Close() }()
	info, err := src.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("invalid Cursor instructions file")
	}
	dir, err := os.MkdirTemp("", "grasp-cursor-instructions-")
	if err != nil {
		return "", err
	}
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = io.Copy(dst, src)
		err = errors.Join(err, dst.Close())
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}
