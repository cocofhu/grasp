package sandbox

import (
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func (in Inputs) newManager(client *gateway.GatewayClient, resourceOwner string, bundles sandboxrecords.Bundles, bundle *gateway.RuntimeBundle, key gateway.DataPlaneKey, password func(string) string) *gateway.Manager {
	cfg := in.Config
	return gateway.NewManager(client, gateway.ManagerOptions{
		ResourceOwner:     resourceOwner,
		WorkspaceDir:      "/root/workspace",
		InjectStore:       bundles,
		CreateTimeout:     cfg.Sandbox.SandboxCreateTimeout(),
		MemoryMB:          cfg.Sandbox.MemoryMB,
		AgentIdleTimeout:  cfg.Sandbox.ChatIdleTimeout(),
		Blobs:             in.Blobs,
		Runtime:           bundle,
		SSHKey:            key,
		DataPlanePassword: password,
	})
}

func (in Inputs) newResidents(manager *gateway.Manager) *resident.Service {
	cfg := in.Config
	log.Info().Str("default_pool", cfg.Sandbox.DefaultPool).
		Int("pools", len(cfg.Sandbox.Pools)).Msg("sandbox connections configured")
	trimIdle, trimEvery, trimCache := cfg.Sandbox.SandboxMemoryTrim()
	stores := sandboxops.ResidentStores{DB: in.DB, Capacity: in.Capacity, Sessions: in.Sessions}
	return resident.New(stores, manager, in.MCP, resident.Options{
		MCPEndpoint:          cfg.MCPAdvertise,
		Env:                  cfg.Sandbox.Env,
		IdleTTL:              time.Duration(cfg.Sandbox.IdleTTLMinutes) * time.Minute,
		MemoryTrim:           resident.MemoryTrimPolicy{IdleAfter: trimIdle, Interval: trimEvery, MinCacheMiB: trimCache},
		Max:                  cfg.Sandbox.MaxSandboxes,
		CredentialReferences: in.Credentials.ResolveReferences,
		ModelBinding:         in.Models.ResolveModelBinding,
		SelectedCredential:   in.Credentials.ResolveSelectedValue,
		GitCredential:        in.Credentials.ResolveGitValue,
		Repository:           in.Lookup,
	}, in.Usage)
}
