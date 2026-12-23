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
func bindDirectory(path, id string, joining bool) error {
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
	if err := os.Link(f.Name(), marker); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return check()
}
