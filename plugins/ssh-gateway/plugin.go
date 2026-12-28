// Package sshgateway registers the optional SSH listener after project recovery.
package sshgateway

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync/atomic"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/kernel/registry"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/sshkey"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/sandbox/api/sshaccess"
	gatewayapi "github.com/cocofhu/grasp/plugins/ssh-gateway/api"
	"github.com/cocofhu/grasp/plugins/ssh-gateway/settings"
	sshgateway "github.com/cocofhu/grasp/plugins/ssh-gateway/ssh"
)

type Inputs struct {
	Keys     identityapi.SSHGatewayKeys
	Sessions func() sshaccess.Sessions `cap:"sandbox.ssh-sessions"`
	Audit    auditapi.Recorder         `cap:"identity.audit"`
}

type Outputs struct {
	Gateway gatewayapi.Gateway
}

type gateway struct {
	current atomic.Pointer[gatewayapi.Info]
	decode  func(any) error
}

func (g *gateway) Info() *gatewayapi.Info {
	endpoint := g.current.Load()
	if endpoint == nil {
		return nil
	}
	// Advertise the bound endpoint, but use the same live policy as key authorization.
	cfg, err := settings.Load(g.decode)
	if err != nil {
		return nil
	}
	info := *endpoint
	info.AdminsOnly = cfg.AdminsOnly
	return &info
}

// Register validates the selected plugin before any workers start. Sessions
// become available only after the sandbox service has opened.
func Register(env registry.Env, in Inputs) (Outputs, error) {
	cfg, err := settings.Load(env.DecodeConfig)
	if err != nil {
		return Outputs{}, err
	}
	g := &gateway{decode: env.DecodeConfig}
	if cfg.Enabled {
		env.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
			return g.start(ctx, cfg, in)
		})
	}
	return Outputs{Gateway: g}, nil
}

func (g *gateway) start(ctx context.Context, cfg settings.Config, in Inputs) (lifecycle.Stop, error) {
	sessions := in.Sessions()
	if registry.IsNil(sessions) {
		return nil, errors.New("SSH gateway requires open sandbox sessions")
	}
	srv, err := sshgateway.New(sshgateway.Options{
		HostKeyPath: cfg.HostKeyPath, MaxConns: cfg.MaxConns, MaxConnsPerSandbox: cfg.MaxConnsPerSandbox,
		Connected: projectSSHAudit(sessions.AuthorizeSSH, in.Audit),
	}, authorization{in.Keys, g.decode}, sessions)
	if err != nil {
		return nil, err
	}
	ln, err := listen(ctx, cfg.Listen)
	if err != nil {
		_ = srv.Close()
		return nil, err
	}
	in.Keys.SetRevokeHook(func(fp string) { srv.DisconnectFingerprint(fp) })
	info := &gatewayapi.Info{PublicHost: cfg.PublicHost, PublicPort: cfg.PublicPort,
		HostKeyFingerprint: srv.HostKeyFingerprint(), AdminsOnly: cfg.AdminsOnly}
	g.current.Store(info)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Serve(ln); err != nil {
			g.current.Store(nil)
			log.Error().Err(err).Msg("ssh gateway stopped")
			_ = srv.Close()
		}
	}()
	log.Info().Str("listen", ln.Addr().String()).Str("public_host", info.PublicHost).Int("public_port", info.PublicPort).
		Str("host_key", info.HostKeyFingerprint).Bool("admins_only", info.AdminsOnly).Msg("ssh gateway listening")
	return func(context.Context) error {
		g.current.Store(nil)
		in.Keys.SetRevokeHook(nil)
		err := srv.Close()
		// Stop can race the first call to Serve, before it owns ln.
		<-done
		return err
	}, nil
}

func listen(ctx context.Context, addr string) (net.Listener, error) {
	if ln, ok := ctx.Value(lifecycle.ListenerKey(addr)).(net.Listener); ok {
		if ln.Addr().String() != addr {
			return nil, errors.New("SSH listener address mismatch")
		}
		return ln, nil
	}
	return (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
}

func projectSSHAudit(authorize func(string, uint) error, recorder auditapi.Recorder) func(sshgateway.Identity, uint) {
	return func(who sshgateway.Identity, id uint) {
		if err := authorize(who.Username, id); err != nil {
			return
		}
		recorder.Record(auditapi.Record{
			Actor: auditapi.ActorFromUsername(who.Username), Action: auditapi.AuditActionSandboxSSH,
			ResourceType: "sandbox", ResourceID: strconv.FormatUint(uint64(id), 10),
			Outcome: string(auditapi.AuditOutcomeOK),
		})
	}
}

type authorization struct {
	keys   identityapi.SSHKeyAuthorizer
	decode func(any) error
}

func (a authorization) AuthorizeKey(ctx context.Context, key ssh.PublicKey) (sshgateway.Identity, error) {
	// The listener is fixed at startup. Account checks follow live admin policy.
	cfg, err := settings.Load(a.decode)
	if err != nil {
		return sshgateway.Identity{}, err
	}
	verified, err := a.keys.AuthorizeSSHKey(ctx, ssh.FingerprintSHA256(key), sshkey.Canonical(key), &identityapi.SSHPolicy{AdminsOnly: cfg.AdminsOnly})
	return sshgateway.Identity(verified), err
}
