package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Environment overrides belong either to the gateway or its selected backend.
// Empty values do not override YAML, which makes optional Compose values safe.
func applyEnv(c *Config) error {
	stringsByKey := map[string]*string{
		"SBGW_DB_DRIVER": &c.Database.Driver,
		"SBGW_DB_DSN":    &c.Database.DSN, "SBGW_DB_HOST": &c.Database.Host,
		"SBGW_DB_USER": &c.Database.User, "SBGW_DB_PASSWORD": &c.Database.Password,
		"SBGW_DB_NAME": &c.Database.Name,
	}
	intsByKey := map[string]*int{
		"SBGW_FINALIZE_TIMEOUT_SEC":   &c.Server.FinalizeTimeoutSeconds,
		"SBGW_DB_PORT":                &c.Database.Port,
		"SBGW_ORPHAN_GC_INTERVAL_SEC": &c.OrphanGC.IntervalSeconds,
		"SBGW_ORPHAN_GC_MIN_AGE_SEC":  &c.OrphanGC.MinAgeSeconds,
	}
	boolsByKey := map[string]*bool{"SBGW_ORPHAN_GC_ENABLED": &c.OrphanGC.Enabled}
	if d := c.Docker; d != nil {
		stringsByKey["SBGW_DOCKER_IMAGE"] = &d.Image
		stringsByKey["SBGW_DOCKER_NETWORK"] = &d.Network
	}
	if k := c.Kubernetes; k != nil {
		stringsByKey["SBGW_K8S_IMAGE"] = &k.Image
		stringsByKey["SBGW_K8S_KUBECONFIG"] = &k.Kubeconfig
		stringsByKey["SBGW_K8S_NAMESPACE"] = &k.Namespace
		stringsByKey["SBGW_K8S_STORAGE_CLASS"] = &k.StorageClass
		stringsByKey["SBGW_K8S_IMAGE_PULL_POLICY"] = &k.ImagePullPolicy
		boolsByKey["SBGW_K8S_IN_CLUSTER"] = &k.InCluster
	}
	if e := c.E2B; e != nil {
		stringsByKey["SBGW_E2B_DIALECT"] = &e.Dialect
		stringsByKey["SBGW_E2B_API_KEY"] = &e.APIKey
		stringsByKey["SBGW_E2B_API_URL"] = &e.APIURL
		stringsByKey["SBGW_E2B_SANDBOX_URL"] = &e.SandboxURL
		intsByKey["SBGW_E2B_BOOT_TIMEOUT_SEC"] = &e.BootTimeoutSeconds
		intsByKey["SBGW_E2B_LEASE_SEC"] = &e.LeaseSeconds
		intsByKey["SBGW_E2B_RENEW_INTERVAL_SEC"] = &e.RenewIntervalSeconds
		boolsByKey["SBGW_E2B_AUTO_PAUSE"] = &e.AutoPause
	}
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(key, "SBGW_") {
			continue
		}
		switch key {
		case "SBGW_POOL_ID", "SBGW_RUNNER_URL", "SBGW_RUNNER_ADDR", "SBGW_RUNNER_TLS_DIR", "SBGW_RUNNER_CA_FILE":
			continue
		case "SBGW_BOOTSTRAP_ADDR", "SBGW_BOOTSTRAP_URL", "SBGW_BOOTSTRAP_SOURCE", "SBGW_CONTROL_ADDR", "SBGW_REDIS_URL", "SBGW_STATE_KEY", "SBGW_CONFIG", "SBGW_DRIVER", "SBGW_LOG_LEVEL", "SBGW_LOG_PRETTY":
			continue
		case "SBGW_REPLICA_ID", "SBGW_REPLICA_ORIGINS":
			// The server passes these to Routes.ConfigureReplicas at startup.
			if c.Kubernetes != nil || c.E2B != nil {
				continue
			}
		case "SBGW_API_KEYS":
			if value != "" {
				c.Auth.APIKeys = splitCSV(value)
			}
			continue
		}
		if destination, ok := stringsByKey[key]; ok {
			if value != "" {
				*destination = value
			}
			continue
		}
		if destination, ok := intsByKey[key]; ok {
			if value == "" {
				continue
			}
			number, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("%s must be an integer", key)
			}
			*destination = number
			continue
		}
		if destination, ok := boolsByKey[key]; ok {
			if value == "" {
				continue
			}
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("%s must be a boolean", key)
			}
			*destination = parsed
			continue
		}
		if hint, ok := removedEnv[key]; ok {
			return fmt.Errorf("%s is no longer supported; %s", key, hint)
		}
		return fmt.Errorf("%s is not supported by the %s gateway configuration", key, c.Driver)
	}
	return nil
}

var removedEnv = map[string]string{
	"SBGW_E2B_STATE_DIR": "use SBGW_DB_DSN, SBGW_REDIS_URL and SBGW_STATE_KEY for the shared journal",
	"SBGW_IMAGE":         "use SBGW_DOCKER_IMAGE or SBGW_K8S_IMAGE for the selected backend; E2B uses e2b.templates",
	"SBGW_E2B_DOMAIN":    "set SBGW_E2B_API_URL and, for a private sandbox proxy, SBGW_E2B_SANDBOX_URL",
}

func splitCSV(value string) []string {
	var values []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			values = append(values, item)
		}
	}
	return values
}
