package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// BindSecretsKey authenticates the configured process key before serving.
func (s *CredentialService) BindSecretsKey(ctx context.Context) error {
	tenant := s.rows.TenantID(ctx)
	first, err := crypto.Encrypt(tenant)
	if err != nil && !errors.Is(err, crypto.ErrNoSecretsKey) {
		return err
	}
	marker, err := s.rows.KeyMarker(ctx, first)
	if err != nil {
		return err
	}
	if first == "" && marker == "" {
		return nil
	}
	actual, err := crypto.Decrypt(marker)
	if err != nil {
		return err
	}
	if actual != tenant || tenant == "" {
		return errors.New("credential key belongs to another tenant")
	}
	return nil
}

type RotationAudit interface {
	Append(context.Context, auditapi.Record) error
}

// RotateSecretsKey is an offline operation performed with all writers drained.
func (s *CredentialService) RotateSecretsKey(ctx context.Context, current, next string, audit RotationAudit) error {
	if audit == nil {
		return errors.New("key rotation requires an audit writer")
	}
	rotate, err := crypto.Rewrapper(current, next)
	if err != nil {
		return err
	}
	return s.rows.Transaction(ctx, func(ctx context.Context) error {
		changed, err := s.rows.Rewrap(ctx, rotate)
		if err != nil {
			return err
		}
		return audit.Append(ctx, auditapi.Record{
			Action: "credentials.rotate_key", ResourceType: "installation", ResourceID: s.rows.TenantID(ctx),
			Actor: auditapi.SystemActor(), Summary: fmt.Sprintf("Re-encrypted %d credentials", changed),
		})
	})
}
