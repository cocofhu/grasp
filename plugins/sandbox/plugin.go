package sandbox

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type Inputs struct {
	Config *config.Config
	DB     *gorm.DB
	Blobs  blob.Store
}

type Outputs struct {
	Bundles    *gateway.BundleStore
	Runtime    *gateway.RuntimeBundle
	Logins     *runtime.CodexLoginHub
	SSHKeyPath string `cap:"sandbox.ssh-key-path"`
	Manager    func(*gateway.GatewayClient, string) *gateway.Manager
}

func Register(_ registry.Env, in Inputs) (Outputs, error) {
	cfg := in.Config
	bundles := gateway.NewBundleStore()
	bundle := gateway.NewRuntimeBundle(cfg.SandboxRuntimeBundle())
	key := gateway.DataPlaneKeyPath(cfg.SecretsKeyFile())
	return Outputs{
		Bundles: bundles, Runtime: bundle, Logins: runtime.NewCodexLoginHub(nil), SSHKeyPath: key,
		Manager: func(client *gateway.GatewayClient, installationID string) *gateway.Manager {
			return gateway.NewManager(client, gateway.ManagerOptions{
				InstallationID:    installationID,
				WorkspaceDir:      "/root/workspace",
				InstallHelpers:    true,
				InjectStore:       bundles,
				InjectAdvertise:   cfg.Server.MCPAdvertise,
				CreateTimeout:     cfg.SandboxCreateTimeout(),
				Blobs:             in.Blobs,
				Runtime:           bundle,
				SSHKeyFile:        key,
				DataPlanePassword: sandboxrecords.NewRecords(in.DB).DataPlanePassword,
			})
		},
	}, nil
}
