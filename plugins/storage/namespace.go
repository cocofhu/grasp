package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

// bindNamespace never repairs a completed installation. A pending installation
// can retry an interrupted conditional PUT with its already committed ID.
func bindNamespace(parent context.Context, bucket *objectstore.S3, id string, existing bool) error {
	if id == "" || strings.ContainsAny(id, "/\\\\") {
		return tenant.ErrMismatch
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	key := id + "/installation"
	want := []byte("grasp/" + id)
	if !existing {
		keys, err := bucket.List(ctx, id)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if k != key {
				return errors.New("pending installation has unrelated S3 objects")
			}
		}
		if err := bucket.Create(ctx, key, want); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	r, err := bucket.Open(ctx, key)
	if err != nil {
		return fmt.Errorf("verify S3 installation marker: %w", err)
	}
	got, err := io.ReadAll(io.LimitReader(r, int64(len(want))+1))
	if err = errors.Join(err, r.Close()); err != nil {
		return err
	}
	if !bytes.Equal(want, got) {
		return tenant.ErrMismatch
	}
	return nil
}
