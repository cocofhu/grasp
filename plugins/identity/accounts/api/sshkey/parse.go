// Package sshkey validates and normalizes SSH public keys.
package sshkey

import (
	"crypto/rsa"
	"net/http"
	"strings"

	"golang.org/x/crypto/ssh"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

var (
	ErrSSHKeyInvalid     = apperr.New(http.StatusBadRequest, identitycodes.SSHKeyInvalid, "this is not a valid SSH public key; paste a whole line from ~/.ssh/*.pub", nil)
	errSSHKeyRSATooShort = apperr.New(http.StatusBadRequest, identitycodes.SSHKeyRSATooShort, "an RSA public key needs at least 2048 bits", nil)
)

// allowedSSHKeyTypes excludes DSA, which OpenSSH itself has dropped.
var allowedSSHKeyTypes = map[string]bool{
	ssh.KeyAlgoED25519:    true,
	ssh.KeyAlgoSKED25519:  true,
	ssh.KeyAlgoECDSA256:   true,
	ssh.KeyAlgoECDSA384:   true,
	ssh.KeyAlgoECDSA521:   true,
	ssh.KeyAlgoSKECDSA256: true,
	ssh.KeyAlgoRSA:        true,
}

// ParseSSHPublicKey validates one authorized_keys line and returns the key
// and its comment.
func ParseSSHPublicKey(line string) (ssh.PublicKey, string, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return nil, "", ErrSSHKeyInvalid
	}
	key, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return nil, "", ErrSSHKeyInvalid
	}
	if !allowedSSHKeyTypes[key.Type()] {
		return nil, "", apperr.New(http.StatusBadRequest, identitycodes.SSHKeyTypeUnsupported, key.Type()+" keys are not supported; use ed25519, ECDSA or RSA", map[string]any{"type": key.Type()})
	}
	if crypto, ok := key.(ssh.CryptoPublicKey); ok {
		if rsaKey, ok := crypto.CryptoPublicKey().(*rsa.PublicKey); ok && rsaKey.N.BitLen() < 2048 {
			return nil, "", errSSHKeyRSATooShort
		}
	}
	return key, strings.TrimSpace(comment), nil
}

// Canonical returns the normalized authorized_keys line without a comment.
func Canonical(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}
