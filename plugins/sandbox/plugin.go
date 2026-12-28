package sandbox

import (
	"context"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	config "github.com/cocofhu/grasp/plugins/sandbox/settings"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

type ModelResolver interface {
	ResolveModelBinding(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
}

type Inputs struct {
	Config      config.Config
	DB          *gorm.DB
	Blobs       blob.Store
	Backups     objectstore.Store
	Bootstrap   objectstore.ImmutableBucket
	Settings    installationapi.Settings
	Capacity    installationapi.CapacityPolicy
	Sessions    conversationapi.ProjectSessions
	BindSandbox func(installationapi.SandboxTuner) `cap:"identity.sandbox-limits"`
	Usage       usageinput.Reporter
	Catalog     agentapi.RuntimeProfiles `cap:"agent.catalog"`
	Models      ModelResolver            `cap:"agent"`
	Credentials *credential.Service      `cap:"agent.credentials"`
	Logins      runtime.CodexLoginSource `cap:"agent.codex-logins"`
	Lookup      envauth.RepositoryLookup `cap:"projects.lookup"`
	MCP         *mcp.Host
}

type Outputs struct {
	ExecutionResidents sandboxrecords.ExecutionResidents
	SSHSessions        func() sshaccess.Sessions `cap:"sandbox.ssh-sessions"`
	Bundles            *gateway.BundleHandler
	Logins             *runtime.CodexLoginHub `cap:"sandbox.codex-notifier"`
	ConfigureGateway   func()
	Manager            func() *gateway.Manager `cap:"sandbox.manager"`
	OpenResidents      func(*gateway.GatewayClient, string) *resident.Service
	Reconcile          func(context.Context, *resident.Service)
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	cfg := in.Config
	bundles := sandboxrecords.NewBundles(in.DB, in.Bootstrap)
	bundle := gateway.NewRuntimeBundle(cfg.Sandbox.SandboxRuntimeBundle())
	key, err := gateway.LoadDataPlaneKey(cfg.Sandbox.SSHKeyPath)
	if err != nil {
		return Outputs{}, err
	}
	logins := runtime.NewCodexLoginHub(in.Logins)
	records := sandboxrecords.NewRecords(in.DB)
	var manager *gateway.Manager
	var sessions sshaccess.Sessions
	return Outputs{
		Manager:            func() *gateway.Manager { return manager },
		ExecutionResidents: records,
		SSHSessions:        func() sshaccess.Sessions { return sessions },
		Bundles:            &gateway.BundleHandler{Store: bundles},
		Logins:             logins,
		// Publish process defaults only after all server plugins have started.
		ConfigureGateway: func() {
			if _, _, err := bundle.Current(); err != nil {
				log.Warn().Err(err).Msg("sandbox runtime bundle unavailable; sandbox creation will fail until it exists")
			}
			gateway.HomeBaseDir = cfg.Sandbox.WorkDir
		},
		OpenResidents: func(client *gateway.GatewayClient, installationID string) *resident.Service {
			manager = in.newManager(client, installationID, bundles, bundle, key, records.DataPlanePassword)
			service := in.newResidents(manager)
			service.SetCodexLogins(logins)
			sessions = service
			return service
		},
		// Feature callbacks and idle policy must be bound before reconciliation.
		Reconcile: func(ctx context.Context, service *resident.Service) {
			in.BindSandbox(service)
			service.SetBackupStore(in.Backups)
			service.SetBackupKeep(cfg.BackupKeep)
			log.Info().Int("keep", cfg.BackupKeep).Msg("sandbox recovery storage")
			service.ReconcileOnStartup(ctx)
		},
	}, nil
}
