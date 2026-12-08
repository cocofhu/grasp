package envauth

// CredentialType identifies the stored credential category in Credential.Type.
//
//grasp:enum
type CredentialType string

const (
	CredentialTypeUnset    CredentialType = ""
	CredentialTypeAI       CredentialType = "ai"
	CredentialTypeGit      CredentialType = "git"
	CredentialTypeSSH      CredentialType = "ssh"
	CredentialTypeMCP      CredentialType = "mcp"
	CredentialTypeCustom   CredentialType = "custom"
	CredentialTypeWorkflow CredentialType = "workflow"
)

// CredentialPurpose describes use of a workspace credential in Credential.Purpose.
//
//grasp:enum
type CredentialPurpose string

const (
	CredentialPurposeUnset    CredentialPurpose = ""
	CredentialPurposeGit      CredentialPurpose = "git"
	CredentialPurposeSSH      CredentialPurpose = "ssh"
	CredentialPurposeMCP      CredentialPurpose = "mcp"
	CredentialPurposeCustom   CredentialPurpose = "custom"
	CredentialPurposeModelAPI CredentialPurpose = "model_api"
	CredentialPurposeToolAuth CredentialPurpose = "tool_auth"
)

// CredentialSecretKind identifies the secret format in Credential.SecretKind.
//
//grasp:enum
type CredentialSecretKind string

const (
	CredentialSecretKindUnset         CredentialSecretKind = ""
	CredentialSecretKindAPIKey        CredentialSecretKind = "api_key"
	CredentialSecretKindToken         CredentialSecretKind = "token"
	CredentialSecretKindLoginFile     CredentialSecretKind = "login_file"
	CredentialSecretKindSSHPrivateKey CredentialSecretKind = "ssh_private_key"
)
