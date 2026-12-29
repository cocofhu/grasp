// Package preview owns application registrations and feedback for each session.
package preview

import (
	"context"
	"errors"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/preview/settings"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Project interface {
	SessionAllocation() func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident)
}

type Inputs struct {
	Preview  settings.PolicyOptions
	DB       *gorm.DB
	Blobs    blob.Store
	Sessions conversationapi.PreviewQueries
	Catalog  agentapi.Getter `cap:"agent.catalog"`
	Project  Project         `cap:"agent-loop.project"`
}

type Outputs struct {
	Issues      *Issues                                  `cap:"preview.issues"`
	SetPreview  toolapi.Handler                          `cap:"preview.set-preview"`
	BindDesktop func(previewapi.Desktop) (func(), error) `cap:"preview.desktop"`
	Open        func(Runtime) (*Service, func(), error)
}

// Register validates addresses at node startup. Project recovery supplies
// the session lookup and live sandbox manager before the proxy is opened.
func Register(_ registry.Env, in Inputs) (Outputs, error) {
	policy, _, err := NewPolicy(in.Preview)
	if err != nil {
		return Outputs{}, err
	}
	// Tool installation precedes project recovery. Never retain a closed
	// project's manager or fall back to a process-local registration.
	var current atomic.Pointer[Service]
	return Outputs{
		SetPreview: func(ctx context.Context, call toolapi.Invocation) (string, bool) {
			return current.Load().SetPreview(ctx, call)
		},
		BindDesktop: func(desktop previewapi.Desktop) (func(), error) {
			return current.Load().bindDesktop(desktop)
		},
		Issues: NewIssues(in.DB, in.Blobs),
		Open: func(manager Runtime) (*Service, func(), error) {
			allocation := in.Project.SessionAllocation()
			if allocation == nil || registry.IsNil(manager) {
				return nil, nil, errors.New("preview requires open project sessions and a sandbox manager")
			}
			svc := New(in.DB, manager, Options{Policy: policy, Agents: in.Catalog, Allocation: allocation, Sessions: in.Sessions})
			background, cancel := context.WithCancel(context.Background())
			svc.background, svc.blobs, svc.shots = background, in.Blobs, make(chan struct{}, 2)
			if !current.CompareAndSwap(nil, svc) {
				cancel()
				return nil, nil, errors.New("preview already started")
			}
			done := make(chan struct{})
			go svc.runMaintenance(done)
			return svc, func() {
				cancel()
				current.CompareAndSwap(svc, nil)
				<-done
			}, nil
		},
	}, nil
}
