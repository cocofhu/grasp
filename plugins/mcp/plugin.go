package mcp

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	host "github.com/cocofhu/grasp/plugins/mcp/host"
	exposure "github.com/cocofhu/grasp/plugins/preview-expose/api"
)

type Inputs struct {
	PreviewExpose exposure.Selector `cap:"preview-expose.selector"`
	Audit         auditapi.Recorder `cap:"identity.audit"`
}

type Outputs struct {
	Host *host.Host
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	if in.Audit == nil {
		return Outputs{}, errors.New("mcp requires an audit recorder")
	}
	h := host.NewTransport()
	h.SetPreviewExposePolicy(in.PreviewExpose)
	h.SetAuditHook(auditHook(in.Audit))
	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		h.Start()
		return func(context.Context) error {
			h.Stop()
			return nil
		}, nil
	})
	return Outputs{Host: h}, nil
}

// Bindings connects the optional session attachment store after feature registration.
type Bindings struct {
	Artifacts attachments.Service `cap:"artifact.service" optional:"true"`
}

func (o Outputs) Connect(in Bindings) error {
	if in.Artifacts != nil {
		o.Host.BindArtifactStore(host.NewArtifactStore(in.Artifacts))
	}
	return nil
}
