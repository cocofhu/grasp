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

// The public registration URL and its trust roots belong only to this pool.
func poolConfig(c *config.Config) (service.Pool, error) {
	id := os.Getenv("SBGW_POOL_ID")
	endpoint := os.Getenv("SBGW_RUNNER_URL")
	if !poolIDPattern.MatchString(id) || link.ValidateGateway(endpoint) != nil || len(c.Auth.APIKeys) != 1 {
		return service.Pool{}, errors.New("Gateway requires SBGW_POOL_ID, SBGW_RUNNER_URL (wss://host/runner) and one strong pool key")
	}
	key := c.Auth.APIKeys[0]
	if len(key) < 32 || len(key) > 512 || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
		return service.Pool{}, errors.New("expected a 32–512 byte printable pool key without whitespace")
	}
	pool := service.Pool{ID: id, RunnerURL: endpoint, Secret: key}
	if path := os.Getenv("SBGW_RUNNER_CA_FILE"); path != "" {
		pem, err := os.ReadFile(path)
		if err != nil {
			return service.Pool{}, err
		}
		if !x509.NewCertPool().AppendCertsFromPEM(pem) {
			return service.Pool{}, errors.New("invalid SBGW_RUNNER_CA_FILE")
		}
		pool.RootCA = base64.StdEncoding.EncodeToString(pem)
	}
	return pool, nil
}
