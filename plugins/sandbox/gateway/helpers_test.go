package gateway

import "golang.org/x/crypto/ssh"

func (c *hostKeyCache) get(host sshHost) ssh.PublicKey {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keys[host]
}
