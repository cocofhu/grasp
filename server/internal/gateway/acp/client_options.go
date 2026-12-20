package acp

import "github.com/cocofhu/grasp/internal/lang"

// Port reports the remote bridge port selected when constructing this client.
func (c *ACPClient) Port() int { return c.port }

// Language reports the locale currently used to interpret bridge events.
func (c *ACPClient) Language() lang.Tag { return c.language }
