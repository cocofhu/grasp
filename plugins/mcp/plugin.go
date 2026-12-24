package mcp

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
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

// Bindings connects authoritative session grants and the optional attachment store.
type Bindings struct {
	SessionSource host.SessionSource
	Artifacts     attachments.Service `cap:"artifact.service" optional:"true"`
}

func (o Outputs) Connect(in Bindings) error {
	if err := o.Host.SetSessionSource(in.SessionSource); err != nil {
		return err
	}
	if in.Artifacts != nil {
		o.Host.BindArtifactStore(in.Artifacts)
	}
	return nil
}
