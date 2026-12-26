package httpplugin

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	previewapi "github.com/cocofhu/grasp/plugins/agent-loop/preview/api"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	"github.com/cocofhu/grasp/plugins/agent/opencodecatalog"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/internal/version"
	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/http/router"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	exposure "github.com/cocofhu/grasp/plugins/preview-expose/api"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Catalog interface {
	agentapi.Profiles
	agentapi.Workspace
}

type Inputs struct {
	Notifications       notificationapi.Service     `cap:"conversation.notifications"`
	Issues              previewapi.Feedback         `cap:"agent-loop.issues"`
	Ping                func(context.Context) error `cap:"storage.ping"`
	Auth                identityapi.Auth
	Settings            installationapi.Settings
	Audit               auditapi.Service `cap:"identity.audit"`
	Installation        installationapi.Service
	Embedding           shareapi.Embedding
	Catalog             Catalog                  `cap:"agent.catalog"`
	Credentials         credentialapi.Management `cap:"agent.credentials"`
	GitHubDevice        deviceapi.GitHubDeviceFlow
	CodexDevice         deviceapi.CodexDeviceFlow
	Shared              agentapi.SharedSettings
	ModelConnections    modelconfigapi.Connections
	ModelConfigurations modelconfigapi.Configurations
	Onboarding          onboardingapi.Onboarding
	OpenCode            *opencodecatalog.Store
	MCP                 *mcp.Host
	Repositories        repositoryapi.Repositories `cap:"projects.repositories"`
	Blobs               blob.Store
	Bundles             *gateway.BundleStore
	TrustedProxies      []string          `cap:"server.trusted-proxies"`
	PreviewExpose       exposure.Selector `cap:"preview-expose.selector"`
}

type Outputs struct {
	Routes             *router.RouteInputs
	Handlers           *handlers.Handlers
	InstallPageHarness func(mount.PageHarness) error `cap:"http.page-harness"`
	Router             func(handlers.Runtime) (http.Handler, error)
	InstallWeb         func([]string) error `cap:"http.frame-ancestors"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	auth := authhttp.NewHTTP(in.Auth)
	h := &handlers.Handlers{
		BuildRevision: version.Revision(),
		Notifications: in.Notifications, Issues: in.Issues,
		Ping: in.Ping, Auth: auth, Settings: in.Settings, Audit: in.Audit, Installation: in.Installation, Embed: in.Embedding,
		Agents: in.Catalog, AgentWorkspace: in.Catalog, SharedAgent: in.Shared, Credentials: in.Credentials,
		GitHubDevice: in.GitHubDevice, CodexDevice: in.CodexDevice,
		ModelConnections: in.ModelConnections, ModelConfigurations: in.ModelConfigurations,
		Onboarding: in.Onboarding, OpenCodeCatalog: in.OpenCode,
		Repositories: in.Repositories,
		Blobs:        in.Blobs, InjectBundles: in.Bundles, PreviewExpose: in.PreviewExpose,
	}

	// Keep the handler interface nil when a standalone router has no transport.
	if in.MCP != nil {
		h.MCP = in.MCP
	}

	env.OnStart(func(context.Context) (lifecycle.Stop, error) {
		auth.Start()
		h.Start()
		return func(context.Context) error {
			h.Stop()
			auth.Stop()
			return nil
		}, nil
	})
	// Web can supply its embedding policy before the server publishes the router.
	routes := &router.RouteInputs{}
	return Outputs{
		Routes:             routes,
		Handlers:           h,
		InstallPageHarness: h.InstallPageHarness,
		InstallWeb:         h.InstallWeb,
		Router: func(runtime handlers.Runtime) (http.Handler, error) {
			if err := h.BindRuntime(runtime); err != nil {
				return nil, err
			}
			return routes.Router(h, in.TrustedProxies), nil
		},
	}, nil
}

// Bindings supplies the read ports used by shared session and embed endpoints.
type Bindings struct {
	VNCPreview interface{ Active() bool } `cap:"desktop-browser.service" optional:"true"`
	Search     chatref.ReferenceSearcher  `optional:"true"`
	Artifacts  attachments.Service        `cap:"artifact.service" optional:"true"`
	Changes    *capture.Hooks             `optional:"true"`
}

func (o Outputs) Connect(in Bindings) error {
	var reader changesapi.Reader
	if in.Changes != nil {
		reader = in.Changes.Reader
	}
	if err := o.Handlers.BindFeatures(in.Artifacts, reader, in.Search); err != nil {
		return err
	}
	if in.VNCPreview != nil {
		o.Handlers.VNCPreview = in.VNCPreview.Active
	}
	return nil
}
