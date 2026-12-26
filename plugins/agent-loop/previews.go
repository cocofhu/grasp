package agentloop

import (
	"errors"
	"sync"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
)

// StartPreview binds the app proxy after reconciliation. Its registrations
// belong to the database and survive release of the local MCP bindings.
func (p *Project) StartPreview(manager preview.Runtime) (*preview.Service, func(), error) {
	if p.sessions == nil || registry.IsNil(manager) {
		return nil, nil, errors.New("preview requires open project sessions and a sandbox manager")
	}
	if !p.previewStarted.CompareAndSwap(false, true) {
		return nil, nil, errors.New("preview already started")
	}
	in := p.in
	service := preview.New(in.DB, manager, preview.Options{
		Policy: p.previewPolicy, Agents: in.Catalog, Allocation: p.access.Allocation,
	})
	in.MCP.SetPreviewStore(service)
	in.MCP.SetPreviewSandboxOps(service)
	return service, sync.OnceFunc(func() {
		in.MCP.SetPreviewSandboxOps(nil)
		in.MCP.SetPreviewStore(nil)
		p.previewStarted.Store(false)
	}), nil
}
