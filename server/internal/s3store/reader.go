package s3store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Open checks existence and size without downloading any object data.
func (c *Client) Open(ctx context.Context, key string) (io.ReadSeekCloser, int64, error) {
	head, err := c.store.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(c.key(key)),
	})
	if err != nil {
		return nil, 0, operationError("stat object", err)
	}
	if head.ContentLength == nil || *head.ContentLength < 0 {
		return nil, 0, errors.New("S3 object size is unavailable")
	}
	size := *head.ContentLength
	return &reader{ctx: ctx, client: c, key: key, etag: head.ETag, size: size}, size, nil
}

type reader struct {
	ctx    context.Context
	client *Client
	key    string
	etag   *string
	size   int64
	offset int64
	body   io.ReadCloser
	closed bool
}

func (r *reader) Read(p []byte) (int, error) {
	if r.closed {
		return 0, fs.ErrClosed
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.offset >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		if err := r.openBody(); err != nil {
			return 0, err
		}
	}
	if remaining := r.size - r.offset; remaining < int64(len(p)) {
		p = p[:remaining]
	}
	n, err := r.body.Read(p)
	r.offset += int64(n)
	if err == io.EOF && r.offset < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (r *reader) openBody() error {
	input := &s3.GetObjectInput{
		Bucket: aws.String(r.client.bucket), Key: aws.String(r.client.key(r.key)), IfMatch: r.etag,
	}
	start := strconv.FormatInt(r.offset, 10)
	if r.offset > 0 {
		input.Range = aws.String("bytes=" + start + "-")
	}
	out, err := r.client.store.GetObject(r.ctx, input)
	if err != nil {
		return operationError("read object", err)
	}
	if r.offset > 0 && !strings.HasPrefix(aws.ToString(out.ContentRange), "bytes "+start+"-") {
		_ = out.Body.Close()
		return errors.New("S3 returned an unexpected byte range")
	}
	r.body = out.Body
	return nil
}

func (r *reader) Seek(offset int64, whence int) (int64, error) {
	if r.closed {
		return 0, fs.ErrClosed
	}
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = r.offset
	case io.SeekEnd:
		base = r.size
	default:
		return 0, errors.New("invalid seek whence")
	}
	if offset < -base || offset > math.MaxInt64-base {
		return 0, errors.New("invalid seek offset")
	}
	if next := base + offset; next != r.offset {
		err := r.closeBody()
		r.offset = next
		return r.offset, err
	}
	return r.offset, nil
}

func (r *reader) Close() error {
	r.closed = true
	return r.closeBody()
}

func (r *reader) closeBody() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
