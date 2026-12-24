package app

import (
	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
)

type (
	CredentialInput           = api.CredentialInput
	CredentialView            = api.CredentialView
	CredentialAliasTakenError = api.CredentialAliasTakenError
	CodexLoginHooks           = api.CodexLoginHooks
	CodexLoginInfo            = api.CodexLoginInfo
	GitHubAPIError            = device.GitHubAPIError
	GitHubDeviceStart         = device.GitHubDeviceStart
	GitHubDevicePoll          = device.GitHubDevicePoll
	CodexDeviceStart          = device.CodexDeviceStart
	CodexDevicePoll           = device.CodexDevicePoll
	GitHubDeviceStatus        = device.GitHubDeviceStatus
	CodexDeviceStatus         = device.CodexDeviceStatus
	DeviceLoginError          = device.DeviceLoginError
)

var (
	ErrCredentialNotFound          = api.ErrCredentialNotFound
	ErrCredentialType              = api.ErrCredentialType
	ErrCredentialName              = api.ErrCredentialName
	ErrCredentialTarget            = api.ErrCredentialTarget
	ErrCredentialEnvKey            = api.ErrCredentialEnvKey
	ErrCredentialAliasTaken        = api.ErrCredentialAliasTaken
	ErrCredentialPurpose           = api.ErrCredentialPurpose
	ErrCredentialKnownHosts        = api.ErrCredentialKnownHosts
	ErrGitHubDeviceFlowDisabled    = device.ErrGitHubDeviceFlowDisabled
	ErrGitHubDeviceSessionNotFound = device.ErrGitHubDeviceSessionNotFound
	ErrGitHubDeviceTarget          = device.ErrGitHubDeviceTarget
	ErrCodexDeviceSessionNotFound  = device.ErrCodexDeviceSessionNotFound
	ErrCodexDeviceTarget           = device.ErrCodexDeviceTarget
	ErrCodexDeviceNotEnabled       = device.ErrCodexDeviceNotEnabled
	ErrKimiCodeAPIKeyOnly          = api.ErrKimiCodeAPIKeyOnly
)

const (
	GitHubDevicePending                   = device.GitHubDevicePending
	GitHubDeviceAuthorized                = device.GitHubDeviceAuthorized
	GitHubDeviceDenied                    = device.GitHubDeviceDenied
	GitHubDeviceExpired                   = device.GitHubDeviceExpired
	GitHubDeviceError                     = device.GitHubDeviceError
	GitHubDeviceCancelled                 = device.GitHubDeviceCancelled
	CodexDevicePending                    = device.CodexDevicePending
	CodexDeviceSuccess                    = device.CodexDeviceSuccess
	CodexDeviceExpired                    = device.CodexDeviceExpired
	CodexDeviceDenied                     = device.CodexDeviceDenied
	CodexDeviceError                      = device.CodexDeviceError
	CodexDeviceCancelled                  = device.CodexDeviceCancelled
	DeviceLoginErrorUnset                 = device.DeviceLoginErrorUnset
	DeviceLoginAliasTaken                 = device.DeviceLoginAliasTaken
	DeviceLoginCredentialUnavailable      = device.DeviceLoginCredentialUnavailable
	DeviceLoginExchangeFailed             = device.DeviceLoginExchangeFailed
	DeviceLoginInvalidResponse            = device.DeviceLoginInvalidResponse
	DeviceLoginInvalidRequest             = device.DeviceLoginInvalidRequest
	DeviceLoginSaveFailed                 = device.DeviceLoginSaveFailed
	DeviceLoginFlowDisabled               = device.DeviceLoginFlowDisabled
	DeviceLoginIncorrectClientCredentials = device.DeviceLoginIncorrectClientCredentials
	GitHubDeviceHost                      = device.GitHubDeviceHost
	GitHubDeviceScopes                    = device.GitHubDeviceScopes
)
