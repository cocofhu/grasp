package main

import (
	"context"
	"net"
	"strconv"

	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity"
	identityapi "github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/sshgateway"
	"github.com/cocofhu/grasp/internal/sshkey"
	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/ssh"
)

// startSSHGateway serves the SSH gateway when enabled. Settings are read once
// at startup; changing them needs a restart.
func startSSHGateway(c config.SSHGatewayConfig, keys *identity.SSHKeys, sbx *resident.Service, connected ...func(sshgateway.Identity, uint)) (*sshgateway.Server, *handlers.SSHGatewayInfo, error) {
	if !c.Enabled {
		return nil, nil, nil
	}
	options := sshgateway.Options{
		HostKeyPath:        c.HostKeyPath,
		MaxConns:           c.MaxConns,
		MaxConnsPerSandbox: c.MaxConnsPerSandbox,
	}
	if len(connected) != 0 {
		options.Connected = connected[0]
	}
	srv, err := sshgateway.New(options, sshGatewayAuthorization{keys: keys}, sbx)
	if err != nil {
		return nil, nil, err
	}
	srv.Start()
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		_ = srv.Close()
		return nil, nil, err
	}
	keys.SetRevokeHook(func(fingerprint string) { srv.DisconnectFingerprint(fingerprint) })
	go func() {
		if err := srv.Serve(ln); err != nil {
			log.Error().Err(err).Msg("ssh gateway stopped")
		}
	}()
	log.Info().Str("listen", c.Listen).Str("public_host", c.PublicHost).Int("public_port", c.PublicPort).
		Str("host_key", srv.HostKeyFingerprint()).Bool("admins_only", c.AdminsOnly).Msg("ssh gateway listening")
	return srv, &handlers.SSHGatewayInfo{
		PublicHost:         c.PublicHost,
		PublicPort:         c.PublicPort,
		HostKeyFingerprint: srv.HostKeyFingerprint(),
		AdminsOnly:         c.AdminsOnly,
	}, nil
}

func workflowSSHAudit(sandbox func(uint) (*sandboxrecord.Resident, error), run func(string) (models.Run, bool), recorder auditapi.Recorder) func(sshgateway.Identity, uint) {
	return func(who sshgateway.Identity, id uint) {
		row, err := sandbox(id)
		if err != nil || row.Purpose != models.SandboxPurposeSolo || row.ThreadID == "" || row.RunID == "" {
			return
		}
		workflowRun, ok := run(row.RunID)
		if !ok || workflowRun.ExecutionVersion != models.RunExecutionSession || workflowRun.SessionID != row.ThreadID {
			return
		}
		recorder.Record(auditapi.Record{
			Actor: audit.ActorFromUsername(who.Username), Action: models.AuditActionRunSSH,
			ResourceType: "sandbox", ResourceID: strconv.FormatUint(uint64(id), 10),
			RunID: workflowRun.ID, Outcome: string(models.AuditOutcomeOK),
		})
	}
}

type sshGatewayAuthorization struct {
	keys identityapi.SSHKeyAuthorizer
}

func (a sshGatewayAuthorization) AuthorizeKey(key ssh.PublicKey) (sshgateway.Identity, error) {
	verified, err := a.keys.AuthorizeSSHKey(context.Background(), ssh.FingerprintSHA256(key), sshkey.Canonical(key))
	return sshgateway.Identity(verified), err
}
