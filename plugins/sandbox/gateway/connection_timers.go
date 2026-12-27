package gateway

import "github.com/cocofhu/grasp/kernel/lifecycle"

// ConnectionTimers owns the local polling and keepalive timers across a gateway client.
type ConnectionTimers struct {
	ticks lifecycle.Tickers
}

// ConnectionTimers returns the lifetime of the Gateway connection's periodic work.
func (g *GatewayClient) ConnectionTimers() *ConnectionTimers { return &g.connectionTimers }

func (t *ConnectionTimers) Start() { t.ticks.Start() }

// Stop releases timers while leaving in-flight Agent sessions available for reattach.
func (t *ConnectionTimers) Stop() { t.ticks.Stop() }
