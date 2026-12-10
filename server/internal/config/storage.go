package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/previewexpose"
)

// StorageDriver selects where attachment and file payload bytes live.
//
//grasp:enum
type StorageDriver string

const (
	StorageUnset StorageDriver = ""
	StorageLocal StorageDriver = "local"
	StorageS3    StorageDriver = "s3"
)

type StorageConfig struct {
	Driver       StorageDriver   `yaml:"driver"`
	BlobsRoot    string          `yaml:"blobs_root"`
	MaxFileBytes int64           `yaml:"max_file_bytes"`
	S3           StorageS3Config `yaml:"s3"`
}

type StorageS3Config struct {
	S3BucketConfig  `yaml:",inline"`
	PublicEndpoint  string `yaml:"public_endpoint"`
	SignedDownloads bool   `yaml:"signed_downloads"`
	SandboxDirect   bool   `yaml:"sandbox_direct"`
	SignedURLTTL    string `yaml:"signed_url_ttl"`
}

func (s StorageS3Config) URLLifetime() (time.Duration, error) {
	if s.SignedURLTTL == "" {
		return 5 * time.Minute, nil
	}
	ttl, err := time.ParseDuration(s.SignedURLTTL)
	if err != nil || ttl < time.Second || ttl > time.Hour {
		return 0, fmt.Errorf("storage.s3.signed_url_ttl must be between 1s and 1h")
	}
	return ttl, nil
}

// Validate checks the bucket independently of the selected runtime driver, so
// migration can use the same configuration before the driver is switched.
func (s StorageS3Config) Validate() error {
	if s.Bucket == "" || strings.ContainsFunc(s.Bucket, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.')
	}) {
		return fmt.Errorf("storage.s3.bucket must be a bucket name")
	}
	if strings.TrimSpace(s.AccessKeyID) == "" || strings.TrimSpace(s.SecretAccessKey) == "" {
		return fmt.Errorf("storage.s3 requires access_key_id and secret_access_key")
	}
	prefix := strings.Trim(s.Prefix, "/")
	if prefix != "" {
		for _, part := range strings.Split(prefix, "/") {
			if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\\r\n") {
				return fmt.Errorf("storage.s3.prefix must be a relative object prefix")
			}
		}
	}
	for _, endpoint := range []struct{ name, value string }{
		{"endpoint", s.Endpoint}, {"public_endpoint", s.PublicEndpoint},
	} {
		if endpoint.value == "" {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(endpoint.value))
		if err != nil || u.Hostname() == "" || !previewexpose.HTTPScheme(u.Scheme).Valid() ||
			u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("storage.s3.%s must be an HTTP(S) origin", endpoint.name)
		}
	}
	_, err := s.URLLifetime()
	return err
}

func (s StorageConfig) validate() error {
	if s.Driver == StorageS3 {
		return s.S3.Validate()
	}
	return nil
}

func applyStorageS3Env(s *StorageS3Config) {
	for key, dst := range map[string]*string{
		"ENDPOINT": &s.Endpoint, "REGION": &s.Region, "BUCKET": &s.Bucket,
		"PREFIX": &s.Prefix, "ACCESS_KEY_ID": &s.AccessKeyID, "SECRET_ACCESS_KEY": &s.SecretAccessKey,
		"PUBLIC_ENDPOINT": &s.PublicEndpoint, "SIGNED_URL_TTL": &s.SignedURLTTL,
	} {
		if value := env("GRASP_STORAGE_S3_" + key); value != "" {
			*dst = value
		}
	}
	for key, dst := range map[string]*bool{
		"PATH_STYLE": &s.PathStyle, "SIGNED_DOWNLOADS": &s.SignedDownloads, "SANDBOX_DIRECT": &s.SandboxDirect,
	} {
		if value := env("GRASP_STORAGE_S3_" + key); value != "" {
			*dst, _ = strconv.ParseBool(value)
		}
	}
}
