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
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	config "github.com/cocofhu/grasp/plugins/sandbox/settings"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type ModelResolver interface {
	ResolveModelBinding(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error)
}

type Inputs struct {
	Config      config.Config
	DB          *gorm.DB
	Blobs       blob.Store
	Backups     objectstore.Store
	Settings    installationapi.Settings
	Capacity    installationapi.CapacityPolicy
	Sessions    conversationapi.ProjectSessions
	BindSandbox func(installationapi.SandboxTuner) `cap:"identity.sandbox-limits"`
	Usage       ledgerapi.Writer
	Catalog     agentapi.RuntimeProfiles `cap:"agent.catalog"`
	Models      ModelResolver            `cap:"agent"`
	Credentials *credential.Service      `cap:"agent.credentials"`
	Lookup      envauth.RepositoryLookup `cap:"projects.lookup"`
	MCP         *mcp.Host
}

type Outputs struct {
	ExecutionResidents sandboxrecords.ExecutionResidents
	Bundles            *gateway.BundleStore
	Logins             *runtime.CodexLoginHub
	ConfigureGateway   func()
	OpenResidents      func(*gateway.GatewayClient, string) *resident.Service
	Reconcile          func(context.Context, *resident.Service)
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	cfg := in.Config
	bundles := gateway.NewBundleStore()
	bundle := gateway.NewRuntimeBundle(cfg.Sandbox.SandboxRuntimeBundle())
	key := gateway.DataPlaneKeyPath(cfg.SecretsKeyFile)
	logins := runtime.NewCodexLoginHub(nil)
	records := sandboxrecords.NewRecords(in.DB)
	return Outputs{
		ExecutionResidents: records,
		Bundles:            bundles, Logins: logins,
		// Publish process defaults only after all server plugins have started.
		ConfigureGateway: func() {
			if _, _, err := bundle.Current(); err != nil {
				log.Warn().Err(err).Msg("sandbox runtime bundle unavailable; sandbox creation will fail until it exists")
			}
			gateway.SetDataPlaneKeyFile(key)
			log.Info().Str("path", key).Msg("data-plane ssh key file")
			gateway.HomeBaseDir = cfg.Sandbox.WorkDir
		},
		OpenResidents: func(client *gateway.GatewayClient, installationID string) *resident.Service {
			manager := in.newManager(client, installationID, bundles, bundle, key, records.DataPlanePassword)
			service := in.newResidents(manager)
			service.SetCodexLogins(logins)
			return service
		},
		// Feature callbacks and idle policy must be bound before reconciliation.
		Reconcile: func(ctx context.Context, service *resident.Service) {
			in.BindSandbox(service)
			service.SetBackupStore(in.Backups)
			service.SetBackupKeep(cfg.BackupKeep)
			log.Info().Str("store", in.Backups.Kind()).Int("keep", cfg.BackupKeep).Msg("sandbox recovery storage")
			service.ReconcileOnStartup(ctx)
		},
	}, nil
}
