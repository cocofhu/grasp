package objectstore

import (
	"errors"
	"io"
)

// rangeBody defers the next GET until a read after a seek. ServeContent
// probes the size and rewinds even when serving the complete object.
type rangeBody struct {
	body                 io.ReadCloser
	open                 func(int64) (io.ReadCloser, error)
	size, offset, cursor int64
}

func (r *rangeBody) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += r.offset
	case io.SeekEnd:
		offset += r.size
	default:
		return 0, errors.New("invalid object seek origin")
	}
	if offset < 0 {
		return 0, errors.New("negative object position")
	}
	r.offset = offset
	return offset, nil
}

func (r *rangeBody) Read(p []byte) (int, error) {
	if r.offset >= r.size {
		return 0, io.EOF
	}
	if r.cursor != r.offset {
		body, err := r.open(r.offset)
		if err != nil {
			return 0, err
		}
		_ = r.body.Close()
		r.body = body
		r.cursor = r.offset
	}
	n, err := r.body.Read(p)
	r.cursor += int64(n)
	r.offset = r.cursor
	return n, err
}

func (r *rangeBody) Close() error { return r.body.Close() }
