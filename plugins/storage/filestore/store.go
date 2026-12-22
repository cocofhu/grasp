// Package filestore keeps persistent payload bytes outside SQL. References are
// relative, content-addressed keys. Callers authorize their owning records
// before opening them. The package manages reference formats and delegates
// payload bytes to the storage backend.
package filestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
	"github.com/cocofhu/grasp/plugins/storage/filestore/internal/readctx"
)

const Prefix = "fileref:v1/"

// Encoding describes the in-memory representation, not the file bytes. Images
// are stored as their original bytes; image models receive base64 on demand.
const (
	Text   = "text"
	JSON   = "json"
	Image  = "image"
	Binary = "binary"
	Bytes  = "bytes"
)

type Store struct {
	backend api.Backend
}

var ErrClosed = api.ErrClosed

func (s *Store) Close() {
	s.backend.Close(context.Background())
}

func Parse(ref string) (encoding, digest string, err error) {
	_, encoding, digest, err = parseRef(ref)
	return
}

func parseRef(ref string) (archive, encoding, digest string, err error) {
	rest, ok := strings.CutPrefix(ref, Prefix)
	if !ok {
		return "", "", "", errors.New("invalid file reference")
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 4 && parts[0] == workspaceArchiveNamespace && validArchiveID(parts[1]) {
		archive, parts = parts[1], parts[2:]
	}
	if len(parts) != 2 {
		return "", "", "", errors.New("invalid file reference")
	}
	switch parts[0] {
	case Text, JSON, Image, Binary, Bytes:
	default:
		return "", "", "", errors.New("invalid file encoding")
	}
	b, e := hex.DecodeString(parts[1])
	if e != nil || len(b) != sha256.Size || parts[1] != strings.ToLower(parts[1]) {
		return "", "", "", errors.New("invalid file digest")
	}
	return archive, parts[0], parts[1], nil
}

func IsRef(s string) bool { _, _, err := Parse(s); return err == nil }

// Put durably publishes immutable bytes before a caller commits their SQL
// reference. A failed SQL write can leave an orphaned file.
func (s *Store) Put(ctx context.Context, r io.Reader, encoding string) (ref string, size int64, err error) {
	return s.put(ctx, r, encoding, 0)
}

func (s *Store) PutBounded(ctx context.Context, r io.Reader, encoding string, limit int64) (string, int64, error) {
	if limit < 1 {
		return "", 0, errors.New("invalid file size limit")
	}
	return s.put(ctx, r, encoding, limit)
}

func (s *Store) put(ctx context.Context, r io.Reader, encoding string, limit int64) (string, int64, error) {
	if _, _, err := Parse(Prefix + encoding + "/" + strings.Repeat("0", 64)); err != nil {
		return "", 0, err
	}
	key, size, err := s.backend.Put(ctx, r, limit)
	if err != nil {
		return "", size, err
	}
	prefix := Prefix
	if key.ArchiveID != "" {
		prefix += workspaceArchiveNamespace + "/" + key.ArchiveID + "/"
	}
	return prefix + encoding + "/" + key.Digest, size, nil
}

func (s *Store) Open(ctx context.Context, ref string) (io.ReadSeekCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, _, err := s.open(ctx, ref)
	return f, err
}

func (s *Store) open(ctx context.Context, ref string) (io.ReadSeekCloser, string, error) {
	archive, _, digest, err := parseRef(ref)
	if err != nil {
		return nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	f, err := s.backend.Open(ctx, archive, digest)
	if err != nil {
		return nil, "", fmt.Errorf("file unavailable (%s): %w", digest, err)
	}
	return f, digest, nil
}

func (s *Store) Read(ctx context.Context, ref string) ([]byte, error) {
	var data bytes.Buffer
	if err := s.copyVerified(ctx, ref, &data); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func (s *Store) Verify(ctx context.Context, ref string) error {
	return s.copyVerified(ctx, ref, io.Discard)
}

// A damaged payload can still be valid JSON. Check the exact bytes read
// from this handle before exposing them to a serializer or recovery worker.
func (s *Store) copyVerified(ctx context.Context, ref string, dst io.Writer) error {
	f, digest, err := s.open(ctx, ref)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err = io.Copy(dst, io.TeeReader(readctx.Wrap(ctx, f), h)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("file checksum mismatch")
	}
	return nil
}

// ClaimStore supports process-lifetime ownership on the same shared storage
// that holds the pending payloads. A missing marker never proves abandonment.
type ClaimStore interface {
	// Release with retire=false if the durable head still needs recovery.
	HoldClaim(key string) (func(retire bool), error)
	// A missing marker returns an error matching fs.ErrNotExist.
	ClaimAbandoned(key string) (bool, error)
	// Concurrent attempts share an in-flight marker until the last exits.
	HoldPreparation(key string) (func(), error)
	Preparing(key string) (bool, error)
	// Each transfer is private to one forwarding attempt. Releasing it
	// retires both the temporary bytes and the sender's proof of liveness.
	StageTransfer(ctx context.Context, data []byte) (ref string, release func(), err error)
	ReadTransfer(ctx context.Context, ref string) ([]byte, error)
	TransferActive(ref string) (bool, error)
	SweepTransfers() error
}

// Claims returns nil for providers without process-lifetime locking.
func (s *Store) Claims() ClaimStore {
	claims, _ := s.backend.(ClaimStore)
	return claims
}
