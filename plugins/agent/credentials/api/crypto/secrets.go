// Package crypto provides reversible encryption for secrets stored at rest
// (e.g. installation credentials in the DB). The master key (base64-encoded
// 32 bytes) is supplied by a pluggable key source: by default the
// GRASP_SECRETS_KEY environment variable, but the server wires it to the
// config layer (config: security.secrets_key, env override wins) via
// SetKeySource so it can live in the config file like other sensitive options.
// The server pins its key until an offline rotation has completed.
package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/internal/prompts"
	agentmsg "github.com/cocofhu/grasp/plugins/agent/messages"
)

// SecretsKeyEnv is the environment variable holding the base64 32-byte AES key.
const SecretsKeyEnv = "GRASP_SECRETS_KEY"

// ErrNoSecretsKey is returned when no encryption key is configured.
var ErrNoSecretsKey = prompts.NewError(agentmsg.CryptoSecretsKeyMissing, nil)

// ErrInvalidSecretsKey is returned when a key is set but is not valid base64 of
// exactly 32 bytes (AES-256).
var ErrInvalidSecretsKey = prompts.NewError(agentmsg.CryptoSecretsKeyInvalid, nil)

// ErrDecrypt is returned when ciphertext cannot be authenticated/decrypted.
var ErrDecrypt = prompts.NewError(agentmsg.CryptoDecryptFailed, nil)

var (
	keyMu     sync.RWMutex
	keySource = func() string { return os.Getenv(SecretsKeyEnv) }
)

// SetKeySource overrides where the raw base64 key is read from. The server
// points this at the config layer (config file + env override) at boot; tests
// and standalone tools fall back to the GRASP_SECRETS_KEY env var.
func SetKeySource(fn func() string) {
	if fn == nil {
		return
	}
	keyMu.Lock()
	keySource = fn
	keyMu.Unlock()
}

func rawKey() string {
	keyMu.RLock()
	fn := keySource
	keyMu.RUnlock()
	return strings.TrimSpace(fn())
}

func decodeKey(value string) ([]byte, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return nil, ErrNoSecretsKey
	}
	k, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(k) != 32 {
		return nil, ErrInvalidSecretsKey
	}
	return k, nil
}

func newCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func currentCipher() (cipher.AEAD, error) {
	key, err := decodeKey(rawKey())
	if err != nil {
		return nil, err
	}
	return newCipher(key)
}

func seal(a cipher.AEAD, plaintext []byte) string {
	return base64.StdEncoding.EncodeToString(a.Seal(nil, nil, plaintext, nil))
}

func open(a cipher.AEAD, encoded string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, ErrDecrypt
	}
	plain, err := a.Open(nil, nil, data, nil)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// Encrypt returns base64(nonce||ciphertext) using AES-256-GCM.
func Encrypt(plaintext string) (string, error) {
	a, err := currentCipher()
	if err != nil {
		return "", err
	}
	return seal(a, []byte(plaintext)), nil
}

// Decrypt authenticates the ciphertext before returning the secret.
func Decrypt(enc string) (string, error) {
	a, err := currentCipher()
	if err != nil {
		return "", err
	}
	plain, err := open(a, enc)
	return string(plain), err
}

// Rewrapper prepares an offline rotation without changing the server key.
// Callers only handle ciphertext. No key material is included in errors.
func Rewrapper(current, next string) (func(string) (string, error), error) {
	from, err := decodeKey(current)
	if err != nil {
		return nil, err
	}
	defer clear(from)
	to, err := decodeKey(next)
	if err != nil {
		return nil, err
	}
	defer clear(to)
	if bytes.Equal(from, to) {
		return nil, errors.New("rotation requires a different secrets key")
	}
	oldKey, err := newCipher(from)
	if err != nil {
		return nil, err
	}
	newKey, err := newCipher(to)
	if err != nil {
		return nil, err
	}
	return func(enc string) (string, error) {
		plain, err := open(oldKey, enc)
		if err != nil {
			return "", err
		}
		defer clear(plain)
		return seal(newKey, plain), nil
	}, nil
}
