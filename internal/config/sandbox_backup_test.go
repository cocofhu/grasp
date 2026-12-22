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
	if c.SandboxBackup.LocalDir != "data/sandbox-backups" || c.SandboxBackup.MaxBytes != 4<<30 || c.SandboxBackup.S3.Enabled() ||
		c.SandboxBackup.Keep != 1 {
		t.Fatalf("defaults = %+v", c.SandboxBackup)
	}

	t.Setenv("GRASP_SANDBOX_BACKUP_DIR", "/var/backups")
	t.Setenv("GRASP_SANDBOX_BACKUP_MAX_BYTES", "1024")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_ENDPOINT", "https://s3.example.test")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_REGION", "us-east-1")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_BUCKET", "grasp")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_PREFIX", "prod")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_ACCESS_KEY_ID", "ak")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_SECRET_ACCESS_KEY", "sk")
	t.Setenv("GRASP_SANDBOX_BACKUP_S3_PATH_STYLE", "true")
	t.Setenv("GRASP_SANDBOX_BACKUP_KEEP", "3")
	c, err = parse(missing)
	if err != nil {
		t.Fatal(err)
	}
	want := SandboxBackupConfig{LocalDir: "/var/backups", MaxBytes: 1024, Keep: 3, S3: SandboxBackupS3{
		Endpoint: "https://s3.example.test", Region: "us-east-1", Bucket: "grasp", Prefix: "prod",
		AccessKeyID: "ak", SecretAccessKey: "sk", PathStyle: true,
	}}
	if c.SandboxBackup != want {
		t.Fatalf("env = %+v", c.SandboxBackup)
	}

	t.Setenv("GRASP_SANDBOX_BACKUP_S3_SECRET_ACCESS_KEY", "")
	if _, err := parse(missing); err == nil {
		t.Fatal("bucket without a secret must fail startup")
	}
}

func TestValidateSandboxBackup(t *testing.T) {
	ok := SandboxBackupS3{Bucket: "grasp", AccessKeyID: "ak", SecretAccessKey: "sk"}
	for _, tc := range []struct {
		name   string
		s3     SandboxBackupS3
		wantOK bool
	}{
		{"local", SandboxBackupS3{}, true},
		{"aws", ok, true},
		{"origin", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "http://minio:9000/" }), true},
		{"endpoint-without-bucket", SandboxBackupS3{Endpoint: "https://s3.test"}, false},
		{"keys-without-bucket", SandboxBackupS3{AccessKeyID: "ak"}, false},
		{"bucket-path", s3With(ok, func(s *SandboxBackupS3) { s.Bucket = "a/b" }), false},
		{"missing-secret", s3With(ok, func(s *SandboxBackupS3) { s.SecretAccessKey = "" }), false},
		{"scheme", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "ftp://s3.test" }), false},
		{"path", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "https://s3.test/bucket" }), false},
		{"userinfo", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "https://u:p@s3.test" }), false},
		{"query", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "https://s3.test?x=1" }), false},
		{"no-host", s3With(ok, func(s *SandboxBackupS3) { s.Endpoint = "https://" }), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSandboxBackup(SandboxBackupConfig{S3: tc.s3})
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok=%v", err, tc.wantOK)
			}
		})
	}
}

func s3With(s SandboxBackupS3, fn func(*SandboxBackupS3)) SandboxBackupS3 {
	fn(&s)
	return s
}
