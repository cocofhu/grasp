package link

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

const (
	IdentityFileEnv = "GRASP_RUNNER_IDENTITY_FILE"
	RunnerCAEnv     = "GRASP_RUNNER_CA"
	PoolEnv         = "GRASP_RUNNER_POOL"
	GatewayEnv      = "GRASP_RUNNER_GATEWAY"
	InstanceEnv     = "GRASP_RUNNER_INSTANCE"
	RunnerKeyEnv    = "GRASP_RUNNER_KEY"
	GenerationEnv   = "GRASP_RUNNER_GENERATION"
)

// Binding identifies one launch within an allocation. Each allocation gets a
// fresh high-entropy key. No pool credential is ever passed to a workload.
func (a Agent) Binding() string {
	if a.Pool == "" || a.Instance == "" || a.Generation == "" || len(a.Key) < 32 || strings.ContainsAny(a.Pool+a.Instance+a.Generation, "\x00\r\n") {
		return ""
	}
	digest := sha256.Sum256([]byte("grasp-runtime\x00" + a.Pool + "\x00" + a.Instance + "\x00" + a.Key + "\x00" + a.Generation))
	return hex.EncodeToString(digest[:24])
}

// Issue creates an allocation credential scoped to one pool and instance.
// The Gateway can reject unissued credentials before consulting the resource driver.
// The driver must also confirm the exact current allocation on every reconnect.
func Issue(secret, pool, instance string) string {
	nonce := rand.Text()
	return nonce + "." + signature(secret, pool, instance, nonce)
}

func (a Agent) IssuedBy(secret string) bool {
	nonce, signatureText, ok := strings.Cut(a.Key, ".")
	if !ok || nonce == "" || a.Binding() == "" || len(secret) < 32 {
		return false
	}
	return hmac.Equal([]byte(signatureText), []byte(signature(secret, a.Pool, a.Instance, nonce)))
}

func signature(secret, pool, instance, nonce string) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write([]byte("grasp-allocation\x00" + pool + "\x00" + instance + "\x00" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// A memory checkpoint includes the old process environment. Read the
// provider-installed identity for each registration, including reconnects.
// A missing or partially written file must never revive the source launch.
func (a *Agent) readIdentity() error {
	data, err := os.ReadFile(a.IdentityFile)
	key, generation, ok := strings.Cut(string(data), "\n")
	if err != nil || !ok || len(key) < 32 || generation == "" || strings.ContainsAny(key+generation, "\r\n\t \x00") {
		return errors.New("invalid restored Runner identity")
	}
	a.Key, a.Generation = key, generation
	return nil
}
