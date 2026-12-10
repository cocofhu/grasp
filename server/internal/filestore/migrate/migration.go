// Package migrate copies storage objects for an offline driver switch.
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/filestore/internal/readctx"
	"github.com/cocofhu/grasp/internal/s3store"
)

type MigrationResult struct {
	Copied   int
	Verified int
}

type migration struct {
	ctx     context.Context
	local   *os.Root
	remote  *s3store.Client
	results MigrationResult
}

// Copy copies immutable attachment and payload objects between local
// storage and S3. The installation must stop writers for the entire operation.
func Copy(ctx context.Context, cfg config.StorageConfig, toLocal, initializeEmpty bool) (MigrationResult, error) {
	client, err := s3store.New(cfg.S3)
	if err != nil {
		return MigrationResult{}, err
	}
	if err := client.HeadBucket(ctx); err != nil {
		return MigrationResult{}, err
	}
	if toLocal || initializeEmpty {
		if err := os.MkdirAll(cfg.BlobsRoot, 0o700); err != nil {
			return MigrationResult{}, err
		}
	}
	root, err := os.OpenRoot(cfg.BlobsRoot)
	if err != nil {
		return MigrationResult{}, err
	}
	defer func() { _ = root.Close() }()
	m := migration{ctx: ctx, local: root, remote: client}
	if toLocal {
		if err := client.StorageReady(ctx); err != nil {
			return m.results, err
		}
		err := m.remote.Walk(ctx, m.copyToLocal)
		return m.results, err
	}
	if err := m.remote.ClearStorageReady(ctx); err != nil {
		return m.results, err
	}
	if err := m.copyToS3(); err != nil {
		return m.results, err
	}
	if m.results.Copied+m.results.Verified == 0 && !initializeEmpty {
		return m.results, errors.New("no local objects found; use --initialize-empty for a new installation")
	}
	err = client.MarkStorageReady(ctx)
	return m.results, err
}

type migrationObject struct {
	local  string
	remote string
	digest string
}

func migrationKey(key string) (migrationObject, bool) {
	parts := strings.Split(key, "/")
	if len(parts) == 4 && parts[0] == s3store.BlobNamespace && (parts[3] == s3store.BlobFile || parts[3] == s3store.BlobMetadata) {
		id := parts[2]
		if ref, err := blob.ParseRef("blob:" + id); err == nil && ref.ID() == id && id[:min(len(id), 2)] == parts[1] {
			return migrationObject{local: strings.Join(parts[1:], "/"), remote: key}, true
		}
	}
	if parts[0] != s3store.PayloadNamespace {
		return migrationObject{}, false
	}
	payload := parts[1:]
	ref := filestore.Prefix
	if len(parts) == 6 && parts[1] == s3store.ArchiveNamespace {
		ref += s3store.ArchiveNamespace + "/" + parts[2] + "/"
		payload = parts[3:]
	}
	if len(payload) != 3 || payload[0] != s3store.DigestNamespace {
		return migrationObject{}, false
	}
	_, digest, err := filestore.Parse(ref + filestore.Text + "/" + payload[2])
	if err != nil || payload[1] != digest[:2] {
		return migrationObject{}, false
	}
	return migrationObject{local: key, remote: key, digest: digest}, true
}

// copyToS3 walks only canonical Grasp objects, excluding spools and local
// installation journals. Workspace archives with payloads keep their IDs.
func (m *migration) copyToS3() error {
	return fs.WalkDir(m.local.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := m.ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if name == s3store.PayloadNamespace+"/tmp" || name == "token-ledger" {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("storage path %q is a symlink", name)
		}
		key := name
		if !strings.HasPrefix(name, s3store.PayloadNamespace+"/") {
			key = s3store.BlobNamespace + "/" + name
		}
		obj, ok := migrationKey(key)
		if !ok {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("storage object %q is not a regular file", name)
		}
		if err := m.upload(obj); err != nil {
			return fmt.Errorf("copy storage object %q: %w", name, err)
		}
		return nil
	})
}

func (m *migration) upload(obj migrationObject) error {
	source, err := m.local.Open(filepath.FromSlash(obj.local))
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	digest, n, err := hashReader(m.ctx, source)
	if err != nil {
		return err
	}
	if err := obj.checkSource(digest, n, func(name string) (io.ReadCloser, error) {
		return m.local.Open(filepath.FromSlash(name))
	}); err != nil {
		return err
	}
	existing, _, err := m.remote.Open(m.ctx, obj.remote)
	if err == nil {
		if err := verifyDigest(m.ctx, existing, digest); err != nil {
			return err
		}
		m.results.Verified++
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := m.remote.Put(m.ctx, obj.remote, source, n, s3store.BinaryType); err != nil {
		return err
	}
	uploaded, _, err := m.remote.Open(m.ctx, obj.remote)
	if err != nil {
		return err
	}
	if err := verifyDigest(m.ctx, uploaded, digest); err != nil {
		return err
	}
	m.results.Copied++
	return nil
}

func (m *migration) copyToLocal(key string) error {
	obj, ok := migrationKey(key)
	if !ok {
		return nil
	}
	if err := m.download(obj); err != nil {
		return fmt.Errorf("copy storage object %q: %w", key, err)
	}
	return nil
}

func (m *migration) download(obj migrationObject) error {
	source, size, err := m.remote.Open(m.ctx, obj.remote)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	staged, err := s3store.Stage(m.ctx, source, size)
	if err != nil {
		return err
	}
	defer staged.Close()
	if staged.Size != size {
		return errors.New("object size changed during migration")
	}
	if err := obj.checkSource(staged.Digest, size, func(local string) (io.ReadCloser, error) {
		file, _, err := m.remote.Open(m.ctx, s3store.BlobNamespace+"/"+local)
		return file, err
	}); err != nil {
		return err
	}
	name := filepath.FromSlash(obj.local)
	existing, err := m.local.Open(name)
	if err == nil {
		if err := verifyDigest(m.ctx, existing, staged.Digest); err != nil {
			return err
		}
		m.results.Verified++
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := m.installLocal(name, staged.File); err != nil {
		return err
	}
	installed, err := m.local.Open(name)
	if err != nil {
		return err
	}
	if err := verifyDigest(m.ctx, installed, staged.Digest); err != nil {
		return err
	}
	m.results.Copied++
	return nil
}

func (m *migration) installLocal(name string, source io.Reader) error {
	dir := filepath.Dir(name)
	if err := m.local.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".migrating-"+uuid.NewString())
	f, err := m.local.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = m.local.Remove(tmp) }()
	_, copyErr := io.Copy(f, readctx.Wrap(m.ctx, source))
	if copyErr == nil {
		copyErr = f.Sync()
	}
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return err
	}
	if err := m.local.Rename(tmp, name); err != nil {
		return err
	}
	for parent := dir; ; parent = filepath.Dir(parent) {
		file, err := m.local.Open(parent)
		if err != nil {
			return err
		}
		if err := errors.Join(file.Sync(), file.Close()); err != nil {
			return err
		}
		if parent == "." {
			return nil
		}
	}
}

func (o migrationObject) checkSource(digest string, size int64, open func(string) (io.ReadCloser, error)) error {
	if o.digest != "" {
		if o.digest != digest {
			return errors.New("payload checksum does not match its key")
		}
		return nil
	}
	if path.Base(o.local) == s3store.BlobMetadata {
		reader, err := open(path.Join(path.Dir(o.local), s3store.BlobFile))
		if err != nil {
			return err
		}
		return reader.Close()
	}
	reader, err := open(path.Join(path.Dir(o.local), s3store.BlobMetadata))
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()
	var meta blob.Meta
	if err := json.NewDecoder(reader).Decode(&meta); err != nil {
		return err
	}
	if meta.Size != size || (meta.SHA256 != "" && meta.SHA256 != digest) {
		return errors.New("attachment checksum or size does not match metadata")
	}
	return nil
}

func hashReader(ctx context.Context, r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, readctx.Wrap(ctx, r))
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func verifyDigest(ctx context.Context, r io.ReadCloser, expected string) error {
	defer func() { _ = r.Close() }()
	digest, _, err := hashReader(ctx, r)
	if err != nil {
		return err
	}
	if digest != expected {
		return errors.New("existing object checksum differs from the source")
	}
	return nil
}
