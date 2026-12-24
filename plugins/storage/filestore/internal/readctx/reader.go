// Package readctx checks for cancellation before reads from a payload stream.
package readctx

import (
	"context"
	"io"
)

type reader struct {
	ctx context.Context
	src io.Reader
}

func Wrap(ctx context.Context, src io.Reader) io.Reader {
	return reader{ctx: ctx, src: src}
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}
