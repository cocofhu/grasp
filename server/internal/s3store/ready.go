package s3store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
)

const readyKey = ".grasp-file-storage-v1"
const readyVersion = "grasp-file-storage-v1\n"

func (c *Client) StorageReady(ctx context.Context) error {
	marker, size, err := c.Open(ctx, readyKey)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("S3 file storage is not initialized; run storage-migrate before switching")
	}
	if err != nil {
		return err
	}
	defer func() { _ = marker.Close() }()
	if size != int64(len(readyVersion)) {
		return errors.New("invalid S3 file storage migration marker")
	}
	body, err := io.ReadAll(marker)
	if err != nil {
		return err
	}
	if string(body) != readyVersion {
		return errors.New("invalid S3 file storage migration marker")
	}
	return nil
}

func (c *Client) MarkStorageReady(ctx context.Context) error {
	return c.Put(ctx, readyKey, strings.NewReader(readyVersion), int64(len(readyVersion)), "text/plain")
}

func (c *Client) ClearStorageReady(ctx context.Context) error {
	return c.Delete(ctx, readyKey)
}
