// Package settings owns storage deployment options and their environment overrides.
package settings

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	source "github.com/cocofhu/grasp/kernel/config"
)

// DatabaseDriver selects the GORM database dialect.
//
//grasp:enum
type DatabaseDriver string

const (
	DatabaseDriverUnset    DatabaseDriver = ""
	DatabaseDriverSQLite   DatabaseDriver = "sqlite"
	DatabaseDriverMySQL    DatabaseDriver = "mysql"
	DatabaseDriverPostgres DatabaseDriver = "postgres"
)

const DefaultMaxOpenConns = 20

type DatabaseConfig struct {
	MaxOpenConns int `yaml:"max_open_conns"`
	// TenantID pins this process to a pre-provisioned installation.
	TenantID string `yaml:"tenant_id"`
	// Driver defaults to SQLite. Network databases require an explicit driver.
	Driver DatabaseDriver `yaml:"driver"`
	// Path is the SQLite file; ":memory:" is honored for tests.
	Path string `yaml:"path"`
	// DSN is the connection string for a network database.
	DSN string `yaml:"dsn"`
}

func (c *DatabaseConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_TENANT_ID"); v != "" {
		c.TenantID = v
	}
	if v := env("GRASP_DB"); v != "" {
		c.Path = v
	}
	if v := env("GRASP_DB_DRIVER"); v != "" {
		c.Driver = DatabaseDriver(v)
	}
	if v := env("GRASP_DB_DSN"); v != "" {
		c.DSN = v
	}
	if v := env("GRASP_DB_MAX_OPEN_CONNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			n = -1
		}
		c.MaxOpenConns = n
	}
}

func (c *DatabaseConfig) SetDefaults() {
	if c.MaxOpenConns == 0 {
		c.MaxOpenConns = DefaultMaxOpenConns
	}
	c.Driver = DatabaseDriver(strings.ToLower(strings.TrimSpace(string(c.Driver))))
	if c.Driver == DatabaseDriverUnset {
		c.Driver = DatabaseDriverSQLite
	}
	if c.Driver == DatabaseDriverSQLite && c.Path == "" {
		c.Path = "grasp.db"
	}
}

func (c DatabaseConfig) Validate() error {
	if c.MaxOpenConns < 0 {
		return fmt.Errorf("database.max_open_conns must be positive")
	}
	switch c.Driver {
	case DatabaseDriverSQLite:
		if c.DSN != "" {
			return fmt.Errorf("database.dsn requires database.driver mysql or postgres")
		}
	case DatabaseDriverMySQL, DatabaseDriverPostgres:
		if strings.TrimSpace(c.DSN) == "" {
			return fmt.Errorf("database.driver %s requires database.dsn", c.Driver)
		}
	default:
		return fmt.Errorf("database.driver must be sqlite, mysql, or postgres")
	}
	return nil
}

// StorageConfig selects how attachment bytes are persisted (DB keeps refs only).
type StorageConfig struct {
	// S3 is shared by attachments and compressed sandbox restore points.
	S3 S3Config `yaml:"s3"`
	// BlobsRoot is the mounted directory for payloads and local objects.
	BlobsRoot string `yaml:"blobs_root"`
	// MaxFileBytes limits one Agent file import (default 128 MiB).
	MaxFileBytes int64 `yaml:"max_file_bytes"`
}

// S3Config is an S3-compatible bucket (AWS, MinIO, COS, OSS...).
type S3Config struct {
	// Endpoint is an HTTP(S) origin. Empty uses the AWS endpoint for Region.
	Endpoint        string `yaml:"endpoint"`
	Region          string `yaml:"region"`
	Bucket          string `yaml:"bucket"`
	Prefix          string `yaml:"prefix"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	// PathStyle addresses the bucket in the path; most self-hosted servers need it.
	PathStyle bool `yaml:"path_style"`
}

// Enabled selects the shared S3 bucket for attachments and archives.
func (s S3Config) Enabled() bool { return strings.TrimSpace(s.Bucket) != "" }

func (c *StorageConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_BLOBS_ROOT"); v != "" {
		c.BlobsRoot = v
	}
	if v := env("GRASP_MAX_FILE_BYTES"); v != "" {
		c.MaxFileBytes, _ = strconv.ParseInt(v, 10, 64)
	}
	for key, dst := range map[string]*string{
		"GRASP_STORAGE_S3_ENDPOINT":          &c.S3.Endpoint,
		"GRASP_STORAGE_S3_REGION":            &c.S3.Region,
		"GRASP_STORAGE_S3_BUCKET":            &c.S3.Bucket,
		"GRASP_STORAGE_S3_PREFIX":            &c.S3.Prefix,
		"GRASP_STORAGE_S3_ACCESS_KEY_ID":     &c.S3.AccessKeyID,
		"GRASP_STORAGE_S3_SECRET_ACCESS_KEY": &c.S3.SecretAccessKey,
	} {
		if v := env(key); v != "" {
			*dst = v
		}
	}
	if v := env("GRASP_STORAGE_S3_PATH_STYLE"); v != "" {
		c.S3.PathStyle, _ = strconv.ParseBool(v)
	}
}

func (c *StorageConfig) SetDefaults() {
	if c.BlobsRoot == "" {
		c.BlobsRoot = "data/blobs"
	}
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = 128 << 20
	}
}

const (
	httpScheme  = "http"
	httpsScheme = "https"
)

// Validate fails startup on a half-configured bucket instead of
// silently keeping archives on local disk.
func (s S3Config) Validate() error {
	if !s.Enabled() {
		if s.Endpoint != "" || s.AccessKeyID != "" || s.SecretAccessKey != "" || s.Region != "" || s.Prefix != "" || s.PathStyle {
			return fmt.Errorf("storage.s3 requires bucket when endpoint or credentials are set")
		}
		return nil
	}
	if strings.ContainsAny(s.Bucket, "/\\\r\n") {
		return fmt.Errorf("storage.s3.bucket must be a bucket name")
	}
	if s.AccessKeyID == "" || s.SecretAccessKey == "" {
		return fmt.Errorf("storage.s3 requires access_key_id and secret_access_key")
	}
	if s.Endpoint != "" {
		u, err := url.Parse(strings.TrimSpace(s.Endpoint))
		if err != nil || u.Hostname() == "" || (u.Scheme != httpScheme && u.Scheme != httpsScheme) ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("storage.s3.endpoint must be an HTTP(S) origin")
		}
	}
	return nil
}

// SandboxBackupConfig controls workspace restore points and retention.
type SandboxBackupConfig struct {
	LocalDir string `yaml:"local_dir"`
	// MaxBytes caps one compressed archive; a larger workspace cannot stop.
	MaxBytes int64 `yaml:"max_bytes"`
	// Keep is the number of successful restore points retained per sandbox, for both files and E2B snapshots. 0 = 1.
	Keep int `yaml:"keep"`
}

func (b *SandboxBackupConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_SANDBOX_BACKUP_DIR"); v != "" {
		b.LocalDir = v
	}
	if v := env("GRASP_SANDBOX_BACKUP_MAX_BYTES"); v != "" {
		b.MaxBytes, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := env("GRASP_SANDBOX_BACKUP_KEEP"); v != "" {
		b.Keep, _ = strconv.Atoi(v)
	}
}

func (b *SandboxBackupConfig) SetDefaults() {
	if b.LocalDir == "" {
		b.LocalDir = "data/sandbox-backups"
	}
	if b.MaxBytes <= 0 {
		b.MaxBytes = 4 << 30
	}
	if b.Keep <= 0 {
		b.Keep = 1
	}
}

// LocalSecretsKeyPath selects the key file beside a persistent SQLite database.
// Ephemeral databases and URI connections require an explicit key.
func (c DatabaseConfig) LocalSecretsKeyPath() string {
	if c.Driver != DatabaseDriverSQLite {
		return ""
	}
	p := strings.TrimSpace(c.Path)
	if p == "" || p == ":memory:" || strings.HasPrefix(p, "file:") {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "secrets.key")
}

// Config contains the startup sections needed to open storage and backups.
type Config struct {
	Database      DatabaseConfig
	Storage       StorageConfig
	SandboxBackup SandboxBackupConfig
}
