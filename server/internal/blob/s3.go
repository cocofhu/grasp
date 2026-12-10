package blob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore/api"
	"github.com/cocofhu/grasp/internal/s3store"
)

type S3 struct {
	client *s3store.Client
	cfg    config.StorageS3Config
}

func NewS3(cfg config.StorageS3Config) (*S3, error) {
	client, err := s3store.New(cfg)
	if err != nil {
		return nil, err
	}
	return &S3{client: client, cfg: cfg}, nil
}

func (s *S3) Put(ctx context.Context, r io.Reader, meta Meta) (Ref, error) {
	ref := MakeRef(strings.ReplaceAll(uuid.NewString(), "-", ""))
	staged, err := s3store.Stage(ctx, r, 0)
	if err != nil {
		return "", err
	}
	defer staged.Close()
	meta.Size, meta.SHA256 = staged.Size, staged.Digest
	if meta.MimeType == "" {
		meta.MimeType = s3store.BinaryType
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	prefix := s3store.AttachmentPrefix(ref.ID())
	if err := s.client.Put(ctx, prefix+s3store.BlobFile, staged.File, staged.Size, s3store.BinaryType); err != nil {
		return "", err
	}
	if err := s.client.Put(ctx, prefix+s3store.BlobMetadata, bytes.NewReader(raw), int64(len(raw)), "application/json"); err != nil {
		return "", err
	}
	return ref, nil
}

func (s *S3) Open(ctx context.Context, ref Ref) (io.ReadCloser, Meta, error) {
	parsed, err := ParseRef(ref.String())
	if err != nil {
		return nil, Meta{}, err
	}
	prefix := s3store.AttachmentPrefix(parsed.ID())
	metadata, _, err := s.client.Open(ctx, prefix+s3store.BlobMetadata)
	if err != nil {
		return nil, Meta{}, err
	}
	defer func() { _ = metadata.Close() }()
	var meta Meta
	if err := json.NewDecoder(metadata).Decode(&meta); err != nil {
		return nil, Meta{}, fmt.Errorf("read S3 attachment metadata: %w", err)
	}
	reader, size, err := s.client.Open(ctx, prefix+s3store.BlobFile)
	if err != nil {
		return nil, Meta{}, err
	}
	if size != meta.Size {
		_ = reader.Close()
		return nil, Meta{}, errors.New("S3 attachment size does not match metadata")
	}
	return reader, meta, nil
}

func (s *S3) Delete(ctx context.Context, ref Ref) error {
	parsed, err := ParseRef(ref.String())
	if err != nil {
		return err
	}
	prefix := s3store.AttachmentPrefix(parsed.ID())
	return errors.Join(s.client.Delete(ctx, prefix+s3store.BlobMetadata), s.client.Delete(ctx, prefix+s3store.BlobFile))
}

func (s *S3) PresignGet(ctx context.Context, ref Ref, options api.DownloadOptions) (string, error) {
	if !options.Enabled(s.cfg.SignedDownloads, s.cfg.SandboxDirect) {
		return "", nil
	}
	parsed, err := ParseRef(ref.String())
	if err != nil {
		return "", err
	}
	return s.client.PresignGet(ctx, s3store.AttachmentPrefix(parsed.ID())+s3store.BlobFile, options.ContentType, options.Disposition)
}
