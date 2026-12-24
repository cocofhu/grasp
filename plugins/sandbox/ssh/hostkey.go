package sshgateway

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/crypto/ssh"
)

// readHostKey accepts only a deployment-provisioned host key.
func readHostKey(path string) (ssh.Signer, error) {
	if path == "" {
		return nil, errors.New("ssh gateway: host_key_path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("ssh gateway: parse host key %s: %w", path, err)
	}
	return signer, nil
}
