package runtime

import sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

func (c *acpProvider) registerLive(req NodeReq, sb *sandbox.Sandbox, acp *sandbox.ACPClient) {
	c.mu.Lock()
	c.registerLiveLocked(req, sb, acp)
}
