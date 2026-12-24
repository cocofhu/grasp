package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

// A shared volume belongs to one installation. Publish the complete marker
// atomically: another starting replica must never see a partially written ID.
func bindDirectories(dirs []string, id string, joining bool) error {
	var created []volumeMarker
	for _, dir := range dirs {
		if err := bindDirectory(dir, id, joining, &created); err != nil {
			// The caller still holds the schema lock. Only undo links made by
			// this opening attempt, never a previous installation or a replacement.
			for _, m := range created {
				err = errors.Join(err, m.rollback(id))
			}
			return err
		}
	}
	return nil
}

type volumeMarker struct {
	path string
	info os.FileInfo
}

func (m volumeMarker) rollback(id string) error {
	current, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(m.info, current) {
		return tenant.ErrMismatch
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return err
	}
	if string(data) != id {
		return tenant.ErrMismatch
	}
	return os.Remove(m.path)
}

func bindDirectory(path, id string, joining bool, created *[]volumeMarker) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	marker := filepath.Join(path, ".grasp-tenant")
	check := func() error {
		data, err := os.ReadFile(marker)
		if err != nil {
			return err
		}
		if string(data) != id {
			return fmt.Errorf("%s: %w", path, tenant.ErrMismatch)
		}
		return nil
	}
	if err := check(); !errors.Is(err, os.ErrNotExist) || joining {
		return err
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(path, ".tenant-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, writeErr := f.WriteString(id)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	info, err := os.Stat(f.Name())
	if err != nil {
		return err
	}
	if err := os.Link(f.Name(), marker); err == nil {
		*created = append(*created, volumeMarker{marker, info})
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	return check()
}
