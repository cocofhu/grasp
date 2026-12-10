package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageS3Settings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	yaml := []byte(`storage:
  driver: s3
  s3:
    bucket: grasp-files
    endpoint: http://minio.test:9000
    prefix: workspace/files
    access_key_id: test-id
    secret_access_key: test-secret
    signed_downloads: true
`)
	if err := os.WriteFile(file, yaml, 0o600); err != nil {
		t.Fatal(err)
	}
	for key, val := range map[string]string{
		"REGION": "ap-guangzhou", "PATH_STYLE": "true", "SANDBOX_DIRECT": "true",
		"PUBLIC_ENDPOINT": "https://download.example.com", "SIGNED_URL_TTL": "4m",
	} {
		t.Setenv("GRASP_STORAGE_S3_"+key, val)
	}
	c, err := parse(file)
	if err != nil {
		t.Fatal(err)
	}
	s := c.Storage.S3
	if c.Storage.Driver != StorageS3 || s.Bucket != "grasp-files" || s.Prefix != "workspace/files" ||
		s.Region != "ap-guangzhou" || s.PublicEndpoint != "https://download.example.com" ||
		!s.PathStyle || !s.SandboxDirect || !s.SignedDownloads {
		t.Fatal("storage S3 configuration was not loaded")
	}
	if ttl, err := s.URLLifetime(); ttl != 4*time.Minute || err != nil {
		t.Fatalf("URL lifetime = %v (%v)", ttl, err)
	}
	if ttl, err := (StorageS3Config{}).URLLifetime(); ttl != 5*time.Minute || err != nil {
		t.Fatalf("default URL lifetime = %v (%v)", ttl, err)
	}
	t.Setenv("GRASP_STORAGE_S3_SIGNED_URL_TTL", "9h")
	if _, err := parse(file); err == nil {
		t.Fatal("startup accepted an invalid signed URL lifetime")
	}
}

func TestStorageS3RejectsInvalidBucketSettings(t *testing.T) {
	valid := StorageS3Config{S3BucketConfig: S3BucketConfig{
		Bucket: "grasp-files", AccessKeyID: "test-id", SecretAccessKey: "test-secret",
	}}
	for name, invalid := range map[string]func(*StorageS3Config){
		"bucket": func(s *StorageS3Config) { s.Bucket = "bucket/path" },
		"secret": func(s *StorageS3Config) { s.SecretAccessKey = "" },
		"prefix": func(s *StorageS3Config) { s.Prefix = "workspace/../files" },
		"endpoint": func(s *StorageS3Config) {
			s.Endpoint = "https://user:password@files.example.com"
		},
		"public endpoint": func(s *StorageS3Config) { s.PublicEndpoint = "https://files.example.com/path" },
		"expiration":      func(s *StorageS3Config) { s.SignedURLTTL = "1ms" },
	} {
		t.Run(name, func(t *testing.T) {
			c := valid
			invalid(&c)
			if err := c.Validate(); err == nil {
				t.Fatal("invalid S3 configuration was accepted")
			}
		})
	}
}
