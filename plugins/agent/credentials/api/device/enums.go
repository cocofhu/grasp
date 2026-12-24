package device

// GitHubDeviceStatus describes the state of a GitHub device authorization request.
//
//grasp:enum
type GitHubDeviceStatus string

const (
	GitHubDevicePending    GitHubDeviceStatus = "pending"
	GitHubDeviceAuthorized GitHubDeviceStatus = "authorized"
	GitHubDeviceDenied     GitHubDeviceStatus = "denied"
	GitHubDeviceExpired    GitHubDeviceStatus = "expired"
	GitHubDeviceError      GitHubDeviceStatus = "error"
	GitHubDeviceCancelled  GitHubDeviceStatus = "cancelled"
)

// CodexDeviceStatus describes the state of a Codex device authorization request.
//
//grasp:enum
type CodexDeviceStatus string

const (
	CodexDevicePending   CodexDeviceStatus = "pending"
	CodexDeviceSuccess   CodexDeviceStatus = "success"
	CodexDeviceExpired   CodexDeviceStatus = "expired"
	CodexDeviceDenied    CodexDeviceStatus = "denied"
	CodexDeviceError     CodexDeviceStatus = "error"
	CodexDeviceCancelled CodexDeviceStatus = "cancelled"
)

// DeviceLoginError identifies a failure in a GitHub or Codex device poll, including errors returned by the provider.
//
//grasp:enum
type DeviceLoginError string

const (
	DeviceLoginErrorUnset                 DeviceLoginError = ""
	DeviceLoginAliasTaken                 DeviceLoginError = "alias_taken"
	DeviceLoginCredentialUnavailable      DeviceLoginError = "credential_unavailable"
	DeviceLoginExchangeFailed             DeviceLoginError = "exchange_failed"
	DeviceLoginInvalidResponse            DeviceLoginError = "invalid_response"
	DeviceLoginInvalidRequest             DeviceLoginError = "invalid_request"
	DeviceLoginSaveFailed                 DeviceLoginError = "save_failed"
	DeviceLoginFlowDisabled               DeviceLoginError = "device_flow_disabled"
	DeviceLoginIncorrectClientCredentials DeviceLoginError = "incorrect_client_credentials"
)
