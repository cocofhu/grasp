package mcp

import (
	"context"
	"errors"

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
	h := host.NewHost(nil)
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
