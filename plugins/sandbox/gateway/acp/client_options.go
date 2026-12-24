package acp

// Port reports the remote bridge port selected when constructing this client.
func (c *ACPClient) Port() int { return c.port }
