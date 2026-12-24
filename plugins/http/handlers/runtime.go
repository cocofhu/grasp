package handlers

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
	"github.com/cocofhu/grasp/plugins/http/mount"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
)

// Runtime supplies the ports available only after project recovery and SSH
// startup. SSH keys remain available when the optional gateway is disabled.
type Runtime struct {
	Sandbox          ports.Sandbox
	Projects         ProjectRoutes
	Conversation     ports.Conversation
	ConversationRefs chatref.ReferenceSearcher
	Preview          previewapi.Access
	Browser          ports.Browser
	Shutdown         ports.Shutdown
	Maintenance      func(context.Context, bool) (map[string]any, error)
	SSHKeys          identityapi.SSHKeys
	SSHGateway       *SSHGatewayInfo
	PublicAdvertise  string
}

func (h *Handlers) InstallPageHarness(value mount.PageHarness) error {
	if h.featuresBound || h.PageHarness != nil {
		return errors.New("page harness registration closed")
	}
	if len(value.Script) == 0 || value.Head == nil || value.Head(false) == "" || value.Head(true) == "" {
		return errors.New("incomplete page harness")
	}
	value.Script = slices.Clone(value.Script)
	h.PageHarness = &value
	return nil
}

func (h *Handlers) InstallWeb(origins []string) error {
	if h.featuresBound || h.WebEnabled {
		return errors.New("Web registration closed")
	}
	h.WebEnabled = true
	h.FrameAncestors = slices.Clone(origins)
	return nil
}

// BindFeatures finishes the feature stage even in products with neither
// optional store. Both binding stages run on the single startup goroutine.
func (h *Handlers) BindFeatures(artifacts attachments.Service, changes changesapi.Reader) error {
	if h.featuresBound {
		return errors.New("HTTP features already connected")
	}
	h.Arts, h.Changes = artifacts, changes
	h.featuresBound = true
	return nil
}

// BindRuntime validates all required dependencies before changing any port.
func (h *Handlers) BindRuntime(r Runtime) error {
	if !h.featuresBound {
		return errors.New("HTTP features not connected")
	}
	if h.runtimeBound {
		return errors.New("HTTP runtime already bound")
	}
	for _, port := range []struct {
		name  string
		value any
	}{
		{"Sandbox", r.Sandbox}, {"Projects", r.Projects},
		{"Conversation", r.Conversation}, {"ConversationRefs", r.ConversationRefs},
		{"Preview", r.Preview}, {"Browser", r.Browser}, {"Shutdown", r.Shutdown},
		{"Maintenance", r.Maintenance}, {"SSHKeys", r.SSHKeys},
	} {
		// Check typed nil pointers as well as empty interfaces and functions.
		v := reflect.ValueOf(port.value)
		if !v.IsValid() || ((v.Kind() == reflect.Pointer || v.Kind() == reflect.Func) && v.IsNil()) {
			return fmt.Errorf("missing HTTP runtime dependency %s", port.name)
		}
	}
	h.Sbx, h.Projects = r.Sandbox, r.Projects
	h.Conversation, h.ConversationRefs = r.Conversation, r.ConversationRefs
	h.Preview, h.Browser = r.Preview, r.Browser
	h.Shutdown, h.Maintenance = r.Shutdown, r.Maintenance
	h.SSHKeys, h.SSHGateway = r.SSHKeys, r.SSHGateway
	h.PublicAdvertise = r.PublicAdvertise
	h.runtimeBound = true
	return nil
}
