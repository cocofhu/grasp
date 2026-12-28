package databasetest

import "os"

// RedisURL accepts the dedicated URL used by the Gateway and the host:port
// supplied by the Server test job. Never use the installation's Redis.
func RedisURL() string {
	if url := os.Getenv("TEST_REDIS_URL"); url != "" {
		return url
	}
	if addr := os.Getenv("TEST_REDIS_ADDR"); addr != "" {
		return "redis://" + addr + "/0"
	}
	return ""
}
