package main

import (
	"crypto/x509"
	"encoding/base64"
	"errors"
	"os"
	"regexp"
	"strings"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

var poolIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Server origins and their trust roots are bootstrap inputs for the Runtime.
// The Gateway never dials these origins with the pool credential.
func runnerConfig(c *config.Config) (service.Pool, error) {
	id := os.Getenv(link.PoolEnv)
	hosts := os.Getenv(link.ServersEnv)
	if !poolIDPattern.MatchString(id) || hosts == "" || len(c.Auth.APIKeys) != 1 {
		return service.Pool{}, errors.New("runner requires an ID, Server origins and one strong pool key")
	}
	key := c.Auth.APIKeys[0]
	if len(key) < 32 || len(key) > 512 || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return service.Pool{}, errors.New("expected a 32–512 byte printable pool key without whitespace")
	}
	pool := service.Pool{ID: id, Servers: hosts, Secret: key}
	seen := make(map[string]bool)
	for s := range strings.SplitSeq(hosts, ",") {
		endpoint, err := link.RuntimeEndpoint(strings.TrimSpace(s))
		if err != nil {
			return service.Pool{}, err
		}
		if seen[endpoint] {
			return service.Pool{}, errors.New("duplicate Grasp Server origin")
		}
		seen[endpoint] = true
	}
	if path := os.Getenv("GRASP_RUNNER_CA_FILE"); path != "" {
		pem, err := os.ReadFile(path)
		if err != nil {
			return service.Pool{}, err
		}
		if !x509.NewCertPool().AppendCertsFromPEM(pem) {
			return service.Pool{}, errors.New("invalid GRASP_RUNNER_CA_FILE")
		}
		pool.RootCA = base64.StdEncoding.EncodeToString(pem)
	}
	return pool, nil
}
