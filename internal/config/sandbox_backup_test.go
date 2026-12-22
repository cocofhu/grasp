package config

import (
	"path/filepath"
	"testing"
)

func TestSandboxBackupEnvAndDefaults(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.yaml")
	c, err := parse(missing)
	if err != nil {
		t.Fatal(err)
	}
	if c.SandboxBackup.LocalDir != "data/sandbox-backups" || c.SandboxBackup.MaxBytes != 4<<30 || c.Storage.S3.Enabled() ||
		c.SandboxBackup.Keep != 1 {
		t.Fatalf("defaults = %+v", c.SandboxBackup)
	}

	t.Setenv("GRASP_SANDBOX_BACKUP_DIR", "/var/backups")
	t.Setenv("GRASP_SANDBOX_BACKUP_MAX_BYTES", "1024")
	t.Setenv("GRASP_STORAGE_S3_ENDPOINT", "https://s3.example.test")
	t.Setenv("GRASP_STORAGE_S3_REGION", "us-east-1")
	t.Setenv("GRASP_STORAGE_S3_BUCKET", "grasp")
	t.Setenv("GRASP_STORAGE_S3_PREFIX", "prod")
	t.Setenv("GRASP_STORAGE_S3_ACCESS_KEY_ID", "ak")
	t.Setenv("GRASP_STORAGE_S3_SECRET_ACCESS_KEY", "sk")
	t.Setenv("GRASP_STORAGE_S3_PATH_STYLE", "true")
	t.Setenv("GRASP_SANDBOX_BACKUP_KEEP", "3")
	c, err = parse(missing)
	if err != nil {
		t.Fatal(err)
	}
	want := SandboxBackupConfig{LocalDir: "/var/backups", MaxBytes: 1024, Keep: 3}
	bucket := S3Config{
		Endpoint: "https://s3.example.test", Region: "us-east-1", Bucket: "grasp", Prefix: "prod",
		AccessKeyID: "ak", SecretAccessKey: "sk", PathStyle: true,
	}
	if c.SandboxBackup != want || c.Storage.S3 != bucket {
		t.Fatalf("env = %+v", c.SandboxBackup)
	}

	t.Setenv("GRASP_STORAGE_S3_SECRET_ACCESS_KEY", "")
	if _, err := parse(missing); err == nil {
		t.Fatal("bucket without a secret must fail startup")
	}
}

func TestValidateSandboxBackup(t *testing.T) {
	ok := S3Config{Bucket: "grasp", AccessKeyID: "ak", SecretAccessKey: "sk"}
	for _, tc := range []struct {
		name   string
		s3     S3Config
		wantOK bool
	}{
		{"local", S3Config{}, true},
		{"aws", ok, true},
		{"origin", s3With(ok, func(s *S3Config) { s.Endpoint = "http://minio:9000/" }), true},
		{"endpoint-without-bucket", S3Config{Endpoint: "https://s3.test"}, false},
		{"keys-without-bucket", S3Config{AccessKeyID: "ak"}, false},
		{"bucket-path", s3With(ok, func(s *S3Config) { s.Bucket = "a/b" }), false},
		{"missing-secret", s3With(ok, func(s *S3Config) { s.SecretAccessKey = "" }), false},
		{"scheme", s3With(ok, func(s *S3Config) { s.Endpoint = "ftp://s3.test" }), false},
		{"path", s3With(ok, func(s *S3Config) { s.Endpoint = "https://s3.test/bucket" }), false},
		{"userinfo", s3With(ok, func(s *S3Config) { s.Endpoint = "https://u:p@s3.test" }), false},
		{"query", s3With(ok, func(s *S3Config) { s.Endpoint = "https://s3.test?x=1" }), false},
		{"no-host", s3With(ok, func(s *S3Config) { s.Endpoint = "https://" }), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBucket(tc.s3)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok=%v", err, tc.wantOK)
			}
		})
	}
}

func s3With(s S3Config, fn func(*S3Config)) S3Config {
	fn(&s)
	return s
}
