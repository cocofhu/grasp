package config

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func loadYAML(t *testing.T, value string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}
func TestBackendDefaultsAndIsolation(t *testing.T) {
	for _, driver := range []string{"docker", "kubernetes"} {
		c, err := loadYAML(t, "driver: "+driver)
		if err != nil {
			t.Fatal(err)
		}
		if c.DefaultImage() != "universal-sandbox:local" || c.Database.Driver != "postgres" || c.Database.DSN != "postgresql://grasp_gateway@127.0.0.1:15432/grasp_gateway?sslmode=disable" {
			t.Fatal("incorrect defaults")
		}
		cpu, mem, disk, err := c.ResourcePolicy().Resolve(c.DefaultImage(), 0, 0, 0)
		if err == nil {
			if err := c.ResourcePolicy().ValidateSaved(c.DefaultImage(), cpu, mem, disk); err != nil {
				t.Fatalf("%s cannot start its own defaults: %v", driver, err)
			}
		}
		if driver == "docker" && (err != nil || cpu != 0 || mem != 0 || disk != 0) {
			t.Fatal("docker sandboxes must default to unlimited resources")
		}
		if driver == "kubernetes" && (err != nil || cpu != 2 || mem != 4096 || disk != 25) {
			t.Fatal("incorrect resources")
		}
		if c.FinalizeTimeout() != 20*time.Minute || c.OrphanGCInterval() != 5*time.Minute || c.OrphanGCMinAge() != 10*time.Minute {
			t.Fatal("incorrect timeouts")
		}
		if driver == "docker" && (c.Kubernetes != nil || c.E2B != nil) {
			t.Fatal("backend defaults leaked")
		}
		if driver == "kubernetes" && (c.Docker != nil || c.E2B != nil || c.Kubernetes.StorageClass != "") {
			t.Fatal("backend defaults leaked")
		}
	}
	if _, err := Load(""); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing explicit file accepted")
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("directory accepted")
	}
}
func TestStrictConfiguration(t *testing.T) {
	for _, body := range []string{
		"driver: unknown", "driver: [broken", "driver: docker\n---\ndriver: docker",
		"driver: docker\ne2b: {}", "driver: kubernetes\ndocker: {}", "driver: docker\nkubernetes: {}", "driver: docker\ndocker: null",
		"image: {ref: old}", "profiles: {}", "driver: docker\ndocker: {imag: typo}",
		"driver: e2b\ne2b: {domain: e2b.app}", "database: {driver: invalid}", "database: {path: /tmp/unsupported.db}",
		"docker: {image: ''}", "docker: {profiles: {universal: {image: ''}}}", "docker: {profiles: {'': {image: x}}}",
		"docker: {resources: {default: {memoryMB: -1}}}", "docker: {resources: {default: {cpuCores: 9}}}",
		"docker: {resources: {max: {memoryMB: 0}}}",
		"driver: kubernetes\nkubernetes: {resources: {default: {memoryMB: 0}}}",
		"docker: {resources: {default: {cpuCores: .nan}}}", "docker: {resources: {max: {diskGi: -1}}}",
		"server: {listen: ''}", "server: {finalizeTimeoutSeconds: 0}", "server: {finalizeTimeoutSeconds: 99999999999}",
		"orphanGC: {intervalSeconds: 0}", "orphanGC: {minAgeSeconds: -1}", "database: {port: 65536}",
		"driver: kubernetes\nkubernetes: {cpuRequestCores: -1}",
		"driver: kubernetes\nkubernetes: {memoryRequestRatio: 2}",
		"driver: kubernetes\nkubernetes: {imagePullPolicy: sometimes}",
	} {
		t.Run(body, func(t *testing.T) {
			if _, err := loadYAML(t, body); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
	if _, err := loadYAML(t, "server: {finalizeTimeoutSeconds: secret-value}"); err == nil || strings.Contains(err.Error(), "secret-value") || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("error must locate the value without leaking it: %v", err)
	}
	if _, err := loadYAML(t, "driver: docker\ndocker:\n  imag: typo-secret"); err == nil || !strings.Contains(err.Error(), "line 3: field imag not found") || strings.Contains(err.Error(), "typo-secret") {
		t.Fatalf("unknown field must name its line and key: %v", err)
	}
	if _, err := loadYAML(t, "driver: docker\n  bad: [secret"); err == nil || !strings.Contains(err.Error(), "line") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("syntax error must keep only its line: %v", err)
	}
}

func TestDatabaseDriverSelection(t *testing.T) {
	t.Setenv("SBGW_DB_DRIVER", "")
	for _, tc := range []struct {
		name, fields, dsn string
		valid             bool
	}{
		{"default", "", "", true},
		{"PostgreSQL keywords", "driver: postgres", "host=db dbname=gateway", true},
		{"MySQL DSN", "driver: mysql", "user:pass@tcp(db:3306)/gateway", false},
		{"MySQL fields", "driver: mysql, host: db, user: user, name: gateway", "", false},
		{"implicit PostgreSQL", "", "postgres://user@db/gateway", true},
		{"reject file driver", "driver: file", "", false},
		{"file driver with PostgreSQL DSN", "driver: file", "postgres://user@db/gateway", false},
		{"PostgreSQL without DSN", "driver: postgres", "  ", false},
		{"MySQL without DSN or fields", "driver: mysql", "", false},
		{"incomplete MySQL fields", "driver: mysql, host: db", "", false},
		{"PostgreSQL with MySQL host", "host: db", "", false},
		{"PostgreSQL with MySQL fields", "driver: postgres, port: 3306", "postgres://user@db/gateway", false},
		{"mixed MySQL options", "driver: mysql, host: db", "user:pass@tcp(db:3306)/gateway", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SBGW_DB_DSN", tc.dsn)
			cfg, err := loadYAML(t, "database: {"+tc.fields+"}")
			if !tc.valid {
				if err == nil || !strings.Contains(err.Error(), "database.") ||
					(strings.TrimSpace(tc.dsn) != "" && strings.Contains(err.Error(), tc.dsn)) {
					t.Fatalf("expected a database error without connection details, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			dsn := tc.dsn
			if cfg.Database.Driver == "postgres" && dsn == "" {
				dsn = "postgresql://grasp_gateway@127.0.0.1:15432/grasp_gateway?sslmode=disable"
			}
			if cfg.Database.DSN != dsn {
				t.Fatal("unexpected database configuration")
			}
		})
	}
}

func TestLoadPostgresDatabase(t *testing.T) {
	t.Setenv("SBGW_DB_DSN", "postgresql://user@db/gateway")
	cfg, err := loadYAML(t, "database: {driver: postgres}")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Driver != "postgres" || cfg.Database.DSN != "postgresql://user@db/gateway" {
		t.Fatalf("PostgreSQL database configuration was not loaded")
	}
}

func TestRemovedEnvironmentNamesTheirReplacement(t *testing.T) {
	t.Setenv("SBGW_IMAGE", "old")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "SBGW_DOCKER_IMAGE") {
		t.Fatalf("removed SBGW_IMAGE needs a replacement hint: %v", err)
	}
	_ = os.Unsetenv("SBGW_IMAGE")
	t.Setenv("SBGW_E2B_DOMAIN", "e2b.app")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "SBGW_E2B_API_URL") {
		t.Fatalf("removed SBGW_E2B_DOMAIN needs a replacement hint: %v", err)
	}
}
func TestBackendYAMLAndEnvironment(t *testing.T) {
	t.Setenv("SBGW_DRIVER", "kubernetes")
	for k, v := range map[string]string{
		"SBGW_DB_DRIVER": "postgres", "SBGW_DB_DSN": "postgres://user@db/name",
		"SBGW_API_KEYS": "first, second, ,third", "SBGW_K8S_IMAGE": "custom:image", "SBGW_K8S_IN_CLUSTER": "true", "SBGW_K8S_KUBECONFIG": "/kube", "SBGW_K8S_NAMESPACE": "custom", "SBGW_K8S_STORAGE_CLASS": "fast", "SBGW_K8S_IMAGE_PULL_POLICY": "Always",
		"SBGW_ORPHAN_GC_ENABLED": "true", "SBGW_ORPHAN_GC_INTERVAL_SEC": "60", "SBGW_ORPHAN_GC_MIN_AGE_SEC": "0", "SBGW_FINALIZE_TIMEOUT_SEC": "100", "SBGW_LOG_LEVEL": "info", "SBGW_LOG_PRETTY": "false", "SBGW_CONFIG": "unused",
	} {
		t.Setenv(k, v)
	}
	c, err := loadYAML(t, `driver: kubernetes
kubernetes:
  image: overridden:image
  cpuRequestCores: 0
  memoryRequestMB: 0
  pvcAnnotations: {example.com/owner: gateway}
  profiles: {universal: {image: custom:image}}
  resources:
    default: {cpuCores: 4, memoryMB: 8192, diskGi: 50}
`)
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultImage() != "custom:image" || c.Database.Driver != "postgres" || c.Database.DSN != "postgres://user@db/name" || len(c.Auth.APIKeys) != 3 {
		t.Fatal("environment overlay failed")
	}
	if c.Kubernetes.CPURequestCores != 0 || c.Kubernetes.MemoryRequestMB != 0 || c.Kubernetes.Resources.Default.DiskGi != 50 || c.Kubernetes.PVCAnnotations["example.com/owner"] != "gateway" {
		t.Fatal("YAML overwritten by defaults")
	}
	if !c.Kubernetes.InCluster || c.Kubernetes.StorageClass != "fast" || c.EnvironmentProfiles()["universal"].Image != "custom:image" {
		t.Fatal("backend overlay failed")
	}
	if _, err := loadYAML(t, "driver: docker"); err == nil {
		t.Fatal("conflicting driver accepted")
	}
}
func TestReplicaEnvironment(t *testing.T) {
	const origins = "a=https://gw-a.example,b=https://gw-b.example"
	for _, backend := range []struct{ driver, yaml string }{
		{"kubernetes", "driver: kubernetes"},
		{"e2b", e2bYAML},
	} {
		t.Run(backend.driver, func(t *testing.T) {
			t.Setenv("SBGW_DRIVER", backend.driver)
			t.Setenv("SBGW_REPLICA_ID", "a")
			t.Setenv("SBGW_REPLICA_ORIGINS", origins)
			c, err := loadYAML(t, backend.yaml)
			if err != nil || c.Driver != backend.driver {
				t.Fatalf("load replica configuration: %v", err)
			}
			t.Setenv("SBGW_REPLICA_ORIGIN", origins)
			if _, err := loadYAML(t, backend.yaml); err == nil || !strings.Contains(err.Error(), "SBGW_REPLICA_ORIGIN is not supported") {
				t.Fatalf("expected unknown replica variable error, got %v", err)
			}
		})
	}
	for key, value := range map[string]string{"SBGW_REPLICA_ID": "a", "SBGW_REPLICA_ORIGINS": origins} {
		t.Run("docker/"+key, func(t *testing.T) {
			t.Setenv("SBGW_DRIVER", "docker")
			t.Setenv(key, value)
			if _, err := Load(""); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("Docker must reject %s, got %v", key, err)
			}
		})
	}
}

func TestEnvironmentRejectsTyposInactiveBackendsAndBadValues(t *testing.T) {
	for k, v := range map[string]string{"SBGW_IMAGE": "old", "SBGW_DOKCER_IMAGE": "typo", "SBGW_E2B_API_URL": "https://api.example", "SBGW_DB_PORT": "bad", "SBGW_ORPHAN_GC_ENABLED": "perhaps"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := Load(""); err == nil || !strings.Contains(err.Error(), k) {
				t.Fatal("invalid environment accepted")
			}
		})
	}
	t.Setenv("SBGW_DOCKER_IMAGE", "custom:image")
	t.Setenv("SBGW_DOCKER_NETWORK", "test-net")
	t.Setenv("SBGW_DB_PORT", "")
	t.Setenv("SBGW_ORPHAN_GC_ENABLED", "")
	t.Setenv("SBGW_API_KEYS", "")
	c, err := Load("")
	if err != nil || c.DefaultImage() != "custom:image" || c.Docker.Network != "test-net" {
		t.Fatal("docker overrides failed")
	}
}
func TestPublishedBackendExamplesLoad(t *testing.T) {
	for driver, path := range map[string]string{
		"docker":     "../../config.docker.example.yaml",
		"kubernetes": "../../config.kubernetes.example.yaml",
		"e2b":        "../../../deploy/e2b/gateway.example.yaml",
	} {
		t.Run(driver, func(t *testing.T) {
			if driver == "e2b" {
				t.Setenv("SBGW_E2B_API_KEY", "test-key")
			}
			c, err := Load(path)
			if err != nil || c.Driver != driver || c.Database.Driver != "postgres" || !strings.Contains(c.Database.DSN, "/grasp_gateway?") {
				t.Fatalf("example failed: %v", err)
			}
			if _, _, _, err := c.ResourcePolicy().Resolve(c.DefaultImage(), 0, 0, 0); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKubernetesDeploymentConfigLoads(t *testing.T) {
	f, err := os.Open("../../../deploy/k8s/stack.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	for {
		var manifest struct {
			Kind     string
			Metadata struct{ Name string }
			Data     map[string]string
		}
		if err := decoder.Decode(&manifest); err == io.EOF {
			t.Fatal("deployment is missing the gateway ConfigMap")
		} else if err != nil {
			t.Fatal(err)
		}
		if manifest.Kind != "ConfigMap" || manifest.Metadata.Name != "sandbox-gateway-config" {
			continue
		}
		c, err := loadYAML(t, manifest.Data["config.yaml"])
		if err != nil {
			t.Fatal(err)
		}
		if c.Database.Driver != "postgres" || c.Database.DSN != "postgresql://grasp_gateway@grasp-postgres:5432/grasp_gateway?sslmode=disable" {
			t.Fatal("Kubernetes Gateway must use the dedicated PostgreSQL database")
		}
		if c.Driver != "kubernetes" || c.DefaultImage() != "ghcr.io/cocofhu/universal-sandbox:replace-with-revision" {
			t.Fatal("incorrect deployment configuration")
		}
		cpu, memory, disk, err := c.ResourcePolicy().Resolve(c.DefaultImage(), 0, 0, 0)
		if err != nil || cpu != 2 || memory != 4096 || disk != 25 {
			t.Fatal("incorrect deployment resource defaults")
		}
		return
	}
}

func TestListenerSettingsRejected(t *testing.T) {
	for _, key := range []string{"SBGW_K8S_ENABLE_LB", "SBGW_DOCKER_BIND_IP", "SBGW_LISTEN"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "1")
			if _, err := loadYAML(t, "driver: docker"); err == nil {
				t.Fatal("retired switch accepted")
			}
		})
	}
}

func TestKubernetesRoleAllowsReleaseAndRecovery(t *testing.T) {
	f, err := os.Open("../../../deploy/k8s/rbac.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	for {
		var manifest struct {
			Kind     string
			Metadata struct{ Name, Namespace string }
			Rules    []struct {
				Groups    []string `yaml:"apiGroups"`
				Resources []string
				Verbs     []string
			}
		}
		if err := decoder.Decode(&manifest); err == io.EOF {
			t.Fatal("missing sandbox Gateway role")
		} else if err != nil {
			t.Fatal(err)
		}
		if manifest.Kind != "Role" || manifest.Metadata.Name != "sandbox-gateway" || manifest.Metadata.Namespace != "grasp-sandboxes" {
			continue
		}
		allowed := func(resource, verb string) bool {
			for _, rule := range manifest.Rules {
				if slices.Contains(rule.Groups, "") && slices.Contains(rule.Resources, resource) && slices.Contains(rule.Verbs, verb) {
					return true
				}
			}
			return false
		}
		// Verify deletion of the named secret and clean up any orphaned pods.
		if !allowed("secrets", "get") || !allowed("pods", "delete") {
			t.Error("Gateway cannot confirm workload cleanup")
		}
		if allowed("secrets", "list") || allowed("services", "create") {
			t.Error("Gateway does not need a secret inventory or sandbox Services")
		}
		return
	}
}

func TestRemovedE2BDirectoryNamesSharedSettings(t *testing.T) {
	t.Setenv("SBGW_E2B_STATE_DIR", "/unused")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "SBGW_STATE_KEY") {
		t.Fatal(err)
	}
}
