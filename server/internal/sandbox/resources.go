package sandbox

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"
)

// MemoryMode describes how the gateway receiving new sandboxes assigns memory.
type MemoryMode string

const (
	MemoryAdjustable  MemoryMode = "adjustable"
	MemoryTemplate    MemoryMode = "template"
	MemoryUnavailable MemoryMode = "unavailable"
)

func (g *GatewayClient) MemoryMode(ctx context.Context) MemoryMode {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	client := g.createGateway()
	info, err := client.capabilities(ctx)
	if err != nil && !gatewayHTTPStatus(err, http.StatusNotFound) {
		return MemoryUnavailable
	}
	var driver string
	if info != nil && info.Driver != "" {
		driver = info.Driver
	} else {
		// Gateways predating discovery reported their driver on the health endpoint.
		driver, _ = client.driver(ctx)
	}
	switch driver {
	case "docker", "kubernetes":
		return MemoryAdjustable
	case "e2b": // Includes the Tencent Cloud AGS dialect.
		return MemoryTemplate
	}
	return MemoryUnavailable
}

// agentIdleTimeout is the platform-wide Agent no-activity limit (settings page
// agent_idle_timeout_minutes); 0 until the settings service applies it.
var agentIdleTimeout atomic.Int64

// SetAgentIdleTimeout updates the no-activity limit sent with every later
// turn. A non-positive value clears it, so the boot value applies again.
func SetAgentIdleTimeout(d time.Duration) {
	agentIdleTimeout.Store(int64(max(d, 0)))
}

// AgentIdleTimeout returns the configured no-activity limit, or 0 when the
// settings service has not set one.
func AgentIdleTimeout() time.Duration { return time.Duration(agentIdleTimeout.Load()) }

// defaultMemoryMB is the platform-wide sandbox memory limit (settings page
// sandbox_memory_mb). It is process-global because both the runtime provider
// and the interactive sandbox service own their own Manager.
var defaultMemoryMB atomic.Int64

// SetDefaultMemoryMB updates the memory limit applied to sandboxes whose Spec
// leaves it unset. Zero clears the override and follows the gateway.
func SetDefaultMemoryMB(mb int) {
	if mb >= 0 {
		defaultMemoryMB.Store(int64(mb))
	}
}

// DefaultMemoryMB returns the current platform sandbox memory limit, or 0
// when none has been configured (the gateway default applies).
func DefaultMemoryMB() int { return int(defaultMemoryMB.Load()) }

// withDefaultMemory applies a saved override unless the gateway uses fixed
// templates. If discovery is unavailable, preserve the configured limit.
func (g *GatewayClient) withDefaultMemory(ctx context.Context, r *GWResources) *GWResources {
	mb := defaultMemoryMB.Load()
	if mb <= 0 || (r != nil && r.MemoryMB > 0) || g.MemoryMode(ctx) == MemoryTemplate {
		return r
	}
	out := GWResources{}
	if r != nil {
		out = *r
	}
	out.MemoryMB = mb
	return &out
}
