package gateway

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
)

// DataPlaneKey is immutable for the lifetime of a sandbox manager.
type DataPlaneKey struct {
	signer     ssh.Signer
	authorized string
}

// LoadDataPlaneKey only reads the mounted secret. A damaged or missing file
// must never cause a controller to mint an unrelated key during a takeover.
func LoadDataPlaneKey(path string) (DataPlaneKey, error) {
	if strings.TrimSpace(path) == "" {
		return DataPlaneKey{}, errors.New("sandbox.ssh_key_path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return DataPlaneKey{}, fmt.Errorf("read sandbox SSH key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return DataPlaneKey{}, errors.New("invalid sandbox SSH private key")
	}
	return DataPlaneKey{signer: signer, authorized: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))}, nil
}
