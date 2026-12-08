package models

import "github.com/cocofhu/grasp/internal/envauth"

type CredentialType = envauth.CredentialType

const (
	CredentialTypeUnset    = envauth.CredentialTypeUnset
	CredentialTypeAI       = envauth.CredentialTypeAI
	CredentialTypeGit      = envauth.CredentialTypeGit
	CredentialTypeSSH      = envauth.CredentialTypeSSH
	CredentialTypeMCP      = envauth.CredentialTypeMCP
	CredentialTypeCustom   = envauth.CredentialTypeCustom
	CredentialTypeWorkflow = envauth.CredentialTypeWorkflow
)

type CredentialPurpose = envauth.CredentialPurpose

const (
	CredentialPurposeUnset    = envauth.CredentialPurposeUnset
	CredentialPurposeGit      = envauth.CredentialPurposeGit
	CredentialPurposeSSH      = envauth.CredentialPurposeSSH
	CredentialPurposeMCP      = envauth.CredentialPurposeMCP
	CredentialPurposeCustom   = envauth.CredentialPurposeCustom
	CredentialPurposeModelAPI = envauth.CredentialPurposeModelAPI
	CredentialPurposeToolAuth = envauth.CredentialPurposeToolAuth
)

type CredentialSecretKind = envauth.CredentialSecretKind

const (
	CredentialSecretKindUnset         = envauth.CredentialSecretKindUnset
	CredentialSecretKindAPIKey        = envauth.CredentialSecretKindAPIKey
	CredentialSecretKindToken         = envauth.CredentialSecretKindToken
	CredentialSecretKindLoginFile     = envauth.CredentialSecretKindLoginFile
	CredentialSecretKindSSHPrivateKey = envauth.CredentialSecretKindSSHPrivateKey
)
