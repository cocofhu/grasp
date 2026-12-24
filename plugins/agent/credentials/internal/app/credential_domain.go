package app

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
)

// Credential domains are stored explicitly. Reading a credential never infers
// a model provider or coding tool from its name, metadata or environment key.
func credentialDomain(row store.Credential) (purpose, issuer, tool, kind string) {
	return string(row.Purpose), row.Issuer, row.ToolID, string(row.SecretKind)
}

// currentCredential accepts only metadata written using the explicit domain
// contract. Reading never upgrades an old row or invents a missing field.
func currentCredential(row store.Credential) bool {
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
	if row.Purpose == envauth.CredentialPurposeMCP || row.Purpose == envauth.CredentialPurposeCustom {
		if envauth.IsSecretEnvKey(row.EnvKey) || envauth.IsGitAuthorizationEnvKey(row.EnvKey) {
			return false
		}
		return row.Purpose != envauth.CredentialPurposeCustom || row.EnvKey != "" || row.Target != ""
	}
	return row.Purpose == envauth.CredentialPurposeModelAPI && row.EnvKey == "" || row.Purpose != envauth.CredentialPurposeModelAPI && row.EnvKey == defaultCredentialEnvKey(in)
}

func normalizeCredentialDomainInput(in *CredentialInput) error {
	in.Purpose = envauth.CredentialPurpose(strings.ToLower(strings.TrimSpace(string(in.Purpose))))
	in.Type = envauth.CredentialType(strings.ToLower(strings.TrimSpace(string(in.Type))))
	in.Provider = strings.TrimSpace(in.Provider)
	in.Issuer = strings.TrimSpace(in.Issuer)
	in.ToolID = strings.TrimSpace(in.ToolID)
	in.SecretKind = envauth.CredentialSecretKind(strings.TrimSpace(string(in.SecretKind)))
	if in.Purpose == envauth.CredentialPurposeUnset {
		return ErrCredentialPurpose
	}
	if err := normalizeCredentialKind(in); err != nil {
		return err
	}
	if in.Issuer == "" {
		in.Issuer = in.Provider
	}
	if in.Purpose == envauth.CredentialPurposeGit {
		var err error
		in.Host, err = codehosting.CredentialOrigin(in.Provider, in.Host)
		if err != nil {
			return err
		}
	} else if strings.TrimSpace(in.Host) != "" {
		return gitref.ErrGitCredentialHost
	}
	return nil
}

func normalizeCredentialKind(in *CredentialInput) error {
	switch in.Purpose {
	case envauth.CredentialPurposeModelAPI:
		if in.ToolID != "" || in.EnvKey != "" || len(in.Metadata) != 0 {
			return ErrCredentialPurpose
		}
		in.Type = envauth.CredentialTypeAI
		if in.Provider == "" {
			in.Provider = in.Issuer
		}
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = envauth.CredentialSecretKindAPIKey
		}
		if in.SecretKind != envauth.CredentialSecretKindAPIKey && in.SecretKind != envauth.CredentialSecretKindToken {
			return ErrCredentialPurpose
		}
	case envauth.CredentialPurposeToolAuth:
		if !envauth.AllowsPlatformToolAuth(in.ToolID) {
			return ErrCredentialPurpose
		}
		in.Type, in.Provider = envauth.CredentialTypeAI, in.ToolID
		if in.Issuer == "" {
			in.Issuer = in.ToolID
		}
		auth, _ := envauth.ToolAuthFor(in.ToolID)
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = envauth.CredentialSecretKind(auth.DefaultKind)
		}
		if !auth.AllowsSecretKind(string(in.SecretKind)) {
			return ErrCredentialPurpose
		}
	case envauth.CredentialPurposeGit:
		in.Type = envauth.CredentialTypeGit
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = envauth.CredentialSecretKindToken
		}
		if in.SecretKind != envauth.CredentialSecretKindToken && in.SecretKind != envauth.CredentialSecretKindAPIKey {
			return ErrCredentialPurpose
		}
	case envauth.CredentialPurposeSSH:
		in.Type = envauth.CredentialTypeSSH
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = envauth.CredentialSecretKindSSHPrivateKey
		}
		if in.SecretKind != envauth.CredentialSecretKindSSHPrivateKey {
			return ErrCredentialPurpose
		}
	case envauth.CredentialPurposeMCP, envauth.CredentialPurposeCustom:
		in.Type = envauth.CredentialType(in.Purpose)
		if in.SecretKind == envauth.CredentialSecretKindUnset {
			in.SecretKind = envauth.CredentialSecretKindToken
		}
	default:
		return ErrCredentialPurpose
	}
	return nil
}

func nextSecretRevision(current uint64) uint64 {
	return current + 1
}
