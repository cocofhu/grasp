// Package s3store shares the S3-compatible transport used by Grasp file stores.
package s3store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/cocofhu/grasp/internal/config"
)

const partSize = 8 << 20

type Client struct {
	store  *s3.Client
	upload *transfermanager.Client
	signer *s3.PresignClient
	bucket string
	prefix string
	ttl    time.Duration
}

func New(cfg config.StorageS3Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	ttl, err := cfg.URLLifetime()
	if err != nil {
		return nil, err
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}
	options := s3.Options{
		Region:                     region,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		UsePathStyle:               cfg.PathStyle,
		HTTPClient:                 &http.Client{Timeout: 10 * time.Minute},
		RetryMaxAttempts:           3,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if endpoint := origin(cfg.Endpoint); endpoint != "" {
		options.BaseEndpoint = aws.String(endpoint)
	}
	client := s3.New(options)
	upload := transfermanager.New(client, func(o *transfermanager.Options) {
		o.PartSizeBytes = partSize
		o.MultipartUploadThreshold = partSize
		o.Concurrency = 2
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	signClient := client
	if endpoint := origin(cfg.PublicEndpoint); endpoint != "" {
		options.BaseEndpoint = aws.String(endpoint)
		signClient = s3.New(options)
	}
	return &Client{
		store: client, upload: upload, signer: s3.NewPresignClient(signClient),
		bucket: cfg.Bucket, prefix: strings.Trim(cfg.Prefix, "/"), ttl: ttl,
	}, nil
}

func origin(value string) string {
	return strings.TrimSuffix(strings.TrimSpace(value), "/")
}

func (c *Client) key(key string) string {
	if c.prefix == "" {
		return key
	}
	return c.prefix + "/" + key
}

func (c *Client) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := c.upload.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(c.key(key)), Body: r,
		ContentLength: aws.Int64(size), ContentType: aws.String(contentType),
	})
	return operationError("upload", err)
}

// HeadBucket checks access without writing to the bucket.
func (c *Client) HeadBucket(ctx context.Context) error {
	_, err := c.store.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(c.bucket)})
	return operationError("check bucket", err)
}

func (c *Client) Delete(ctx context.Context, key string) error {
	_, err := c.store.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(c.key(key))})
	if err = operationError("delete", err); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RemovePrefix deletes current objects under a namespace. Each page is taken
// from the beginning because deleting keys can invalidate a continuation token
// on S3-compatible providers.
func (c *Client) RemovePrefix(ctx context.Context, prefix string) error {
	if !strings.HasSuffix(prefix, "/") {
		return errors.New("invalid S3 archive prefix")
	}
	var previous string
	for {
		page, err := c.store.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket: aws.String(c.bucket), Prefix: aws.String(c.key(prefix)),
		})
		if err != nil {
			return operationError("list archive", err)
		}
		if len(page.Contents) == 0 {
			return nil
		}
		first := aws.ToString(page.Contents[0].Key)
		if first == previous {
			return errors.New("S3 archive deletion made no progress")
		}
		previous = first
		objects := make([]types.ObjectIdentifier, 0, len(page.Contents))
		for _, object := range page.Contents {
			if !strings.HasPrefix(aws.ToString(object.Key), c.key(prefix)) {
				return errors.New("S3 listed an object outside the requested archive")
			}
			objects = append(objects, types.ObjectIdentifier{Key: object.Key})
		}
		out, err := c.store.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(c.bucket), Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return operationError("delete archive", err)
		}
		if len(out.Errors) > 0 {
			return fmt.Errorf("S3 could not delete %d archive objects", len(out.Errors))
		}
	}
}

func (c *Client) PresignGet(ctx context.Context, key, contentType, disposition string) (string, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(c.bucket), Key: aws.String(c.key(key)),
		ResponseCacheControl: aws.String("private, no-store"),
	}
	if contentType != "" {
		input.ResponseContentType = aws.String(contentType)
	}
	if disposition != "" {
		input.ResponseContentDisposition = aws.String(disposition)
	}
	request, err := c.signer.PresignGetObject(ctx, input, s3.WithPresignExpires(c.ttl))
	if err != nil {
		return "", operationError("sign download", err)
	}
	return request.URL, nil
}

// operationError omits upstream response bodies and request URLs from errors.
func operationError(op string, err error) error {
	if err == nil {
		return nil
	}
	var response *smithyhttp.ResponseError
	var status int
	if errors.As(err, &response) {
		status = response.HTTPStatusCode()
		if status == http.StatusNotFound {
			err = os.ErrNotExist
		}
	}
	return &s3Error{op: op, status: status, cause: err}
}

type s3Error struct {
	op     string
	status int
	cause  error
}

func (e *s3Error) Error() string {
	if e.status != 0 {
		return fmt.Sprintf("S3 %s failed (HTTP %d)", e.op, e.status)
	}
	return "S3 " + e.op + " failed"
}

func (e *s3Error) Unwrap() error { return e.cause }

// Walk visits the current object keys under the configured prefix.
func (c *Client) Walk(ctx context.Context, visit func(string) error) error {
	pager := s3.NewListObjectsV2Paginator(c.store, &s3.ListObjectsV2Input{
		Bucket: aws.String(c.bucket), Prefix: aws.String(c.key("")),
	})
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return operationError("list objects", err)
		}
		for _, object := range page.Contents {
			key, scoped := strings.CutPrefix(aws.ToString(object.Key), c.key(""))
			if !scoped {
				return errors.New("S3 listed an object outside the configured prefix")
			}
			if err := visit(key); err != nil {
				return err
			}
		}
	}
	return nil
}
