package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

// publish stages a complete replacement on the catalog filesystem. Readers
// and other writers share the catalog lock. The Git sidecar stays in place.
func (w agentWrite) publish(commit func() error) (err error) {
	stage, err := os.MkdirTemp(filepath.Dir(w.dir), ".agent-save-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stage)
		}
	}()
	if err = w.stageFiles(stage); err != nil {
		return err
	}

	// A new profile becomes visible with a single rename.
	if _, err = os.Stat(w.dir); errors.Is(err, fs.ErrNotExist) && commit == nil {
		if err = os.Chmod(stage, 0755); err != nil {
			return err
		}
		return os.Rename(stage, w.dir)
	} else if err != nil {
		return err
	}

	// Keep the old files until both replacements and the revision succeed.
	// If rollback itself fails, leave the backup on disk for recovery.
	type move struct{ from, to string }
	var undo []move
	rename := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		undo = append(undo, move{to, from})
		return nil
	}
	defer func() {
		if err == nil {
			return
		}
		for i := len(undo) - 1; i >= 0; i-- {
			if e := os.Rename(undo[i].from, undo[i].to); e != nil {
				keep = true
				err = errors.Join(err, fmt.Errorf("restore agent from %s: %w", stage, e))
			}
		}
	}()
	for _, name := range []string{profile.WorkDirName, "agent.json"} {
		current := filepath.Join(w.dir, name)
		if err = rename(current, filepath.Join(stage, "old-"+name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err = rename(filepath.Join(stage, name), current); err != nil {
			return err
		}
	}
	if commit != nil {
		return commit()
	}
	return nil
}

func (w agentWrite) stageFiles(stage string) error {
	work := filepath.Join(stage, profile.WorkDirName)
	if err := os.Mkdir(work, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "agent.json"), w.cfg, 0644); err != nil {
		return err
	}
	for _, file := range w.files {
		target, err := underRoot(work, file.rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		mode, err := w.fileMode(file.rel)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, file.content, mode); err != nil {
			return err
		}
	}
	return nil
}

// Preserve a script's owner execute bit on same-path Studio edits. A new file
// (including one under a former regular file) is never executable by default.
func (w agentWrite) fileMode(rel string) (fs.FileMode, error) {
	path, err := underRoot(filepath.Join(w.dir, profile.WorkDirName), rel)
	if err != nil {
		return 0, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return 0644, nil
	}
	if err != nil {
		return 0, err
	}
	if info.Mode().IsRegular() && info.Mode()&0100 != 0 {
		return 0700, nil
	}
	return 0644, nil
}
