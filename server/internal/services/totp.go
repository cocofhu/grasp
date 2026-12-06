package services

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP is defined over HMAC-SHA1; authenticator apps use it.
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"time"
)

const totpStep = 30

// totpCode returns the 6-digit RFC 6238 code for seed at t and the seconds it
// stays valid.
func totpCode(seed string, t time.Time) (string, int, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(seed)
	if err != nil {
		return "", 0, err
	}
	unix := t.Unix()
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(unix/totpStep))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000), int(totpStep - unix%totpStep), nil
}
