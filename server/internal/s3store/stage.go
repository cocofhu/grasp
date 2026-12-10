package s3store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
)

const BinaryType = "application/octet-stream"

// Staged holds a bounded spool and the digest computed while reading it.
type Staged struct {
	File   *os.File
	Size   int64
	Digest string
}

func Stage(ctx context.Context, reader io.Reader, limit int64) (Staged, error) {
	if err := ctx.Err(); err != nil {
		return Staged{}, err
	}
	if limit > 0 && limit < math.MaxInt64 {
		reader = io.LimitReader(reader, limit+1)
	}
	f, err := os.CreateTemp("", "grasp-s3-*")
	if err != nil {
		return Staged{}, err
	}
	h := sha256.New()
	s := Staged{File: f}
	n, err := io.Copy(io.MultiWriter(f, h), contextReader{ctx: ctx, reader: reader})
	if err != nil {
		s.Close()
		return Staged{}, err
	}
	if limit > 0 && n > limit {
		s.Close()
		return Staged{Size: n}, fmt.Errorf("file exceeds %d byte limit", limit)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		s.Close()
		return Staged{}, err
	}
	s.Size, s.Digest = n, hex.EncodeToString(h.Sum(nil))
	return s, nil
}

func (s Staged) Close() {
	_ = s.File.Close()
	_ = os.Remove(s.File.Name())
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	if ctxErr := r.ctx.Err(); ctxErr != nil {
		return n, ctxErr
	}
	return n, err
}
