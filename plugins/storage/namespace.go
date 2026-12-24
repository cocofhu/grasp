package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

const markerName = ".grasp-tenant"

type volumeSet []string

// Each opener has its own private link source. The pending database identity
// distinguishes staging files from unrelated files with a similar name.
func stagedName(id, nonce string) string {
	return fmt.Sprintf(".tenant-%s-%x", nonce, sha256.Sum256([]byte(id+"/"+nonce)))
}

// Reconcile only known files in the exact configured roots. An interruption
// may have left a partial write or both links to a completed marker.
func (dirs volumeSet) RecoverMarker(path, id string) error {
	for _, dir := range dirs {
		if strings.TrimSpace(dir) == "" || filepath.Dir(path) != filepath.Clean(dir) {
			continue
		}
		name := filepath.Base(path)
		if name == markerName {
			return checkMarker(path, id)
		}
		nonce, _, _ := strings.Cut(strings.TrimPrefix(name, ".tenant-"), "-")
		if nonce == "" || name != stagedName(id, nonce) {
			break
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		return (volumeMarker{path, info}).remove(id, true)
	}
	return fmt.Errorf("unrecognized file in pending volume %q: %w", path, tenant.ErrMismatch)
}

func checkMarker(path, id string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(data) != id {
		return fmt.Errorf("%s: %w", path, tenant.ErrMismatch)
	}
	return nil
}

// Keep the identity of every link created by this attempt until the database
// update succeeds. A previous installation or a replacement must survive.
func (dirs volumeSet) Bind(id string, joining bool) (func() error, error) {
	var created []volumeMarker
	rollback := func() error {
		var err error
		for _, m := range created {
			err = errors.Join(err, m.remove(id, false))
		}
		return err
	}
	for _, dir := range dirs {
		if err := bindDirectory(dir, id, joining, &created); err != nil {
			return rollback, fmt.Errorf("bind tenant storage: %w", err)
		}
	}
	return rollback, nil
}

type volumeMarker struct {
	path string
	info os.FileInfo
}

func (m volumeMarker) remove(id string, staged bool) error {
	current, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(m.info, current) || !current.Mode().IsRegular() || current.Size() > int64(len(id)) || (staged && current.Mode().Perm()&0077 != 0) {
		return tenant.ErrMismatch
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return err
	}
	if string(data) != id && !(staged && strings.HasPrefix(id, string(data))) {
		return tenant.ErrMismatch
	}
	return os.Remove(m.path)
}

func bindDirectory(path, id string, joining bool, created *[]volumeMarker) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	marker := filepath.Join(path, markerName)
	if err := checkMarker(marker, id); !errors.Is(err, os.ErrNotExist) || joining {
		return err
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	private := filepath.Join(path, stagedName(id, rand.Text()))
	f, err := os.OpenFile(private, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return errors.Join(err, f.Close())
	}
	staged := volumeMarker{private, info}
	defer func() { _ = staged.remove(id, true) }()
	_, writeErr := f.WriteString(id)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Link(private, marker); err == nil {
		*created = append(*created, volumeMarker{marker, info})
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	return checkMarker(marker, id)
}
