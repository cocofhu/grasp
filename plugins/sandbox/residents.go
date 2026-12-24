package sandbox

import (
	"time"

	"github.com/rs/zerolog/log"

	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func (in Inputs) newManager(client *gateway.GatewayClient, installationID string, bundles *gateway.BundleStore, bundle *gateway.RuntimeBundle, key string) *gateway.Manager {
	cfg := in.Config
	return gateway.NewManager(client, gateway.ManagerOptions{
		InstallationID:    installationID,
		WorkspaceDir:      "/root/workspace",
		SyncConfigHome:    true,
		MCPHostProxy:      cfg.Sandbox.MCPHostProxy,
		InjectStore:       bundles,
		InjectAdvertise:   cfg.MCPAdvertise,
		CreateTimeout:     cfg.Sandbox.SandboxCreateTimeout(),
		Blobs:             in.Blobs,
		Runtime:           bundle,
		SSHKeyFile:        key,
		DataPlanePassword: sandboxrecords.NewRecords(in.DB).DataPlanePassword,
	})
}

func (in Inputs) newResidents(manager *gateway.Manager) *resident.Service {
	cfg := in.Config
	log.Info().Str("default_runner", cfg.Sandbox.DefaultRunner).
		Int("runners", len(cfg.Sandbox.Runners)).Msg("sandbox connections configured")
	trimIdle, trimEvery, trimCache := cfg.Sandbox.SandboxMemoryTrim()
	stores := sandboxops.ResidentStores{DB: in.DB, Capacity: in.Capacity, Sessions: in.Sessions}
	return resident.New(stores, manager, in.Catalog, in.MCP, resident.Options{
		MCPEndpoint:          cfg.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(in.Settings.Value(installationapi.KeySandboxIdleTTLMin)) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  in.Settings.Value(installationapi.KeyMaxSandboxes),
		CredentialReferences: in.Credentials.ResolveReferences,
		ModelBinding:         in.Models.ResolveModelBinding,
		SelectedCredential:   in.Credentials.ResolveSelectedValue,
		GitCredential:        in.Credentials.ResolveGitValue,
		Repository:           in.Lookup,
	}, in.Usage)
}
