package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

// Objects publishes immutable attachment bytes before their metadata. The
// installation's object namespace is selected by storage during construction.
type Objects struct {
	objects objectstore.Store
	journal objectstore.Bucket
}

const uploadTimeout = 30 * time.Minute
const maxMetadataBytes = 1 << 20

func New(objects objectstore.Store) *Objects { return &Objects{objects: objects} }

func attachmentKey(id string) string { return id[:min(len(id), 2)] + "/" + id + "/" }

func (s *Objects) Put(ctx context.Context, r io.Reader, meta Meta) (Ref, error) {
	return s.PutTracked(ctx, r, meta, nil)
}

// PutTracked lets a publisher journal an immutable object reference before
// writing any bytes. The publisher removes the journal entry in the same
// transaction that makes the reference visible.
func (s *Objects) PutTracked(ctx context.Context, r io.Reader, meta Meta, before func(Ref) error) (Ref, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id := strings.ReplaceAll(uuid.NewString(), "-", "")
	if before != nil {
		if err := before(MakeRef(id)); err != nil {
			return "", err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	if err := s.track(ctx, id); err != nil {
		return "", err
	}
	key := attachmentKey(id)
	object, err := s.objects.Put(ctx, key+"blob", r)
	if err != nil {
		return "", errors.Join(err, s.deleteUpload(context.WithoutCancel(ctx), id))
	}
	meta.Size, meta.SHA256 = object.Size, object.SHA256
	if meta.MimeType == "" {
		meta.MimeType = "application/octet-stream"
	}
	raw, err := json.Marshal(meta)
	if len(raw) > maxMetadataBytes {
		err = objectstore.ErrTooLarge
	}
	if err == nil {
		_, err = s.objects.Put(ctx, key+"meta.json", bytes.NewReader(raw))
	}
	if err != nil {
		return "", errors.Join(err, s.deleteUpload(context.WithoutCancel(ctx), id))
	}
	s.published(ctx, id)
	return MakeRef(id), nil
}

func (s *Objects) Open(ctx context.Context, ref Ref) (io.ReadCloser, Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, Meta{}, err
	}
	parsed, err := ParseRef(ref.String())
	if err != nil {
		return nil, Meta{}, err
	}
	key := attachmentKey(parsed.ID())
	r, err := s.objects.Open(ctx, key+"meta.json")
	if err != nil {
		return nil, Meta{}, err
	}
	var meta Meta
	if err := errors.Join(json.NewDecoder(io.LimitReader(r, maxMetadataBytes)).Decode(&meta), r.Close()); err != nil {
		return nil, Meta{}, err
	}
	if meta.Size < 0 || len(meta.SHA256) != sha256.Size*2 {
		return nil, Meta{}, ErrCorrupt
	}
	data, err := s.objects.Open(ctx, key+"blob")
	if err != nil {
		return nil, Meta{}, err
	}
	reader := &verifiedReader{ReadCloser: data, meta: meta, h: sha256.New()}
	if seeker, ok := data.(io.Seeker); ok {
		return &verifiedSeeker{verifiedReader: reader, seeker: seeker}, meta, nil
	}
	return reader, meta, nil
}

func (s *Objects) Delete(ctx context.Context, ref Ref) error {
	parsed, err := ParseRef(ref.String())
	if err != nil {
		return err
	}
	key := attachmentKey(parsed.ID())
	if err := s.objects.Delete(ctx, key+"meta.json"); err != nil {
		return err
	}
	return s.objects.Delete(ctx, key+"blob")
}

var ErrCorrupt = errors.New("attachment size or checksum mismatch")

type verifiedReader struct {
	io.ReadCloser
	meta Meta
	h    hash.Hash
	n    int64
}

func (r *verifiedReader) Read(buf []byte) (int, error) {
	n, err := r.ReadCloser.Read(buf)
	if r.h != nil {
		_, _ = r.h.Write(buf[:n])
	}
	r.n += int64(n)
	if r.n > r.meta.Size || err == io.EOF && r.n != r.meta.Size || r.n == r.meta.Size && r.h != nil && hex.EncodeToString(r.h.Sum(nil)) != r.meta.SHA256 {
		// A fixed-length consumer can discard the error when n fills its buffer.
		return 0, ErrCorrupt
	}
	return n, err
}

// A range has no whole-object digest. Rewinding restores verification.
type verifiedSeeker struct {
	*verifiedReader
	seeker io.Seeker
}

func (r *verifiedSeeker) Seek(off int64, origin int) (int64, error) {
	next, err := r.seeker.Seek(off, origin)
	if err != nil {
		return 0, err
	}
	if origin == io.SeekEnd && next-off != r.meta.Size {
		return 0, ErrCorrupt
	}
	if next != r.n {
		r.h = nil
		if next == 0 {
			r.h = sha256.New()
		}
		r.n = next
	}
	return next, nil
}
