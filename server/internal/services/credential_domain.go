package services

import (
	"strings"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
)

// Credential domains are stored explicitly. Reading a credential never infers
// a model provider or coding tool from its name, metadata or environment key.
func credentialDomain(row models.Credential) (purpose, issuer, tool, kind string) {
	return string(row.Purpose), row.Issuer, row.ToolID, string(row.SecretKind)
}

// currentCredential accepts only metadata written using the explicit domain
// contract. Reading never upgrades an old row or invents a missing field.
func currentCredential(row models.Credential) bool {
	if row.BuiltinSlot != "" || row.SecretRevision < 1 || row.Name == "" || strings.TrimSpace(row.Name) != row.Name {
		return false
	}
	in := CredentialInput{Purpose: row.Purpose, Type: row.Type, Issuer: row.Issuer, Provider: row.Provider, ToolID: row.ToolID, SecretKind: row.SecretKind, Host: row.Host, EnvKey: row.EnvKey, Metadata: row.Metadata}
	if normalizeCredentialDomainInput(&in) != nil || in.Purpose != row.Purpose || in.Type != row.Type || in.ToolID != row.ToolID || in.SecretKind != row.SecretKind || in.Issuer != row.Issuer || in.Provider != row.Provider || in.Host != row.Host {
		return false
	}
	if !validCredentialEnvKey(row.EnvKey) {
		return false
	}
	if row.Purpose == models.CredentialPurposeMCP || row.Purpose == models.CredentialPurposeCustom {
		if envauth.IsSecretEnvKey(row.EnvKey) || runtime.IsGitAuthorizationEnvKey(row.EnvKey) {
			return false
		}
		return row.Purpose != models.CredentialPurposeCustom || row.EnvKey != "" || row.Target != ""
	}
	return row.Purpose == models.CredentialPurposeModelAPI && row.EnvKey == "" || row.Purpose != models.CredentialPurposeModelAPI && row.EnvKey == defaultCredentialEnvKey(in)
}

func normalizeCredentialDomainInput(in *CredentialInput) error {
	in.Purpose = models.CredentialPurpose(strings.ToLower(strings.TrimSpace(string(in.Purpose))))
	in.Type = models.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	in.Provider = strings.TrimSpace(in.Provider)
	in.Issuer = strings.TrimSpace(in.Issuer)
	in.ToolID = strings.TrimSpace(in.ToolID)
	in.SecretKind = models.CredentialSecretKind(strings.TrimSpace(string(in.SecretKind)))
	if in.Purpose == models.CredentialPurposeUnset {
		return ErrCredentialPurpose
	}
	switch in.Purpose {
	case models.CredentialPurposeModelAPI:
		if in.ToolID != "" || in.EnvKey != "" || len(in.Metadata) != 0 {
			return ErrCredentialPurpose
		}
		in.Type = models.CredentialTypeAI
		if in.Provider == "" {
			in.Provider = in.Issuer
		}
		if in.SecretKind == models.CredentialSecretKindUnset {
			in.SecretKind = models.CredentialSecretKindAPIKey
		}
		if in.SecretKind != models.CredentialSecretKindAPIKey && in.SecretKind != models.CredentialSecretKindToken {
			return ErrCredentialPurpose
		}
	case models.CredentialPurposeToolAuth:
		capability, ok := modelrouting.CapabilityFor(in.ToolID)
		if !ok {
			return ErrCredentialPurpose
		}
		platform := false
		for _, mode := range capability.Modes {
			if mode == string(models.AgentModelModePlatform) {
				platform = true
			}
		}
		if !platform {
			return ErrCredentialPurpose
		}
		in.Type, in.Provider = models.CredentialTypeAI, in.ToolID
		if in.Issuer == "" {
			in.Issuer = in.ToolID
		}
		if in.SecretKind == models.CredentialSecretKindUnset {
			in.SecretKind = models.CredentialSecretKindAPIKey
			if in.ToolID == string(models.AcpBackendCodex) {
				in.SecretKind = models.CredentialSecretKindLoginFile
			} else if in.ToolID == string(models.AcpBackendTrae) {
				in.SecretKind = models.CredentialSecretKindToken
			}
		}
		if in.ToolID == string(models.AcpBackendCodex) && in.SecretKind != models.CredentialSecretKindLoginFile {
			return ErrCredentialPurpose
		}
		if (in.ToolID == string(models.AcpBackendOpenCode) || in.ToolID == string(models.AcpBackendDeepSeekHarness) || in.ToolID == string(models.AcpBackendKimiCode)) && in.SecretKind != models.CredentialSecretKindAPIKey {
			return ErrCredentialPurpose
		}
		if in.ToolID != string(models.AcpBackendCodex) && in.SecretKind != models.CredentialSecretKindAPIKey && in.SecretKind != models.CredentialSecretKindToken {
			return ErrCredentialPurpose
		}
	case models.CredentialPurposeGit:
		in.Type = models.CredentialTypeGit
		if in.SecretKind == models.CredentialSecretKindUnset {
			in.SecretKind = models.CredentialSecretKindToken
		}
		if in.SecretKind != models.CredentialSecretKindToken && in.SecretKind != models.CredentialSecretKindAPIKey {
			return ErrCredentialPurpose
		}
	case models.CredentialPurposeSSH:
		in.Type = models.CredentialTypeSSH
		if in.SecretKind == models.CredentialSecretKindUnset {
			in.SecretKind = models.CredentialSecretKindSSHPrivateKey
		}
		if in.SecretKind != models.CredentialSecretKindSSHPrivateKey {
			return ErrCredentialPurpose
		}
	case models.CredentialPurposeMCP, models.CredentialPurposeCustom:
		in.Type = models.CredentialType(in.Purpose)
		if in.SecretKind == models.CredentialSecretKindUnset {
			in.SecretKind = models.CredentialSecretKindToken
		}
	default:
		return ErrCredentialPurpose
	}
	if in.Issuer == "" {
		in.Issuer = in.Provider
	}
	if in.Purpose == models.CredentialPurposeGit {
		var err error
		in.Host, err = models.NormalizeGitCredentialHost(in.Provider, in.Host)
		if err != nil {
			return err
		}
	} else if strings.TrimSpace(in.Host) != "" {
		return models.ErrGitCredentialHost
	}
	return nil
}

func nextSecretRevision(current uint64) uint64 {
	return current + 1
}
