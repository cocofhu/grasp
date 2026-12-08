package services

import (
	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/api/device"
	"github.com/cocofhu/grasp/internal/envauth"
	"gorm.io/gorm"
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
	CodexLoginStatus          = api.CodexLoginStatus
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
	CodexLoginOK                          = api.CodexLoginOK
	CodexLoginNeedsRelogin                = api.CodexLoginNeedsRelogin
	CodexLoginNetworkError                = api.CodexLoginNetworkError
	GitHubDeviceHost                      = device.GitHubDeviceHost
	GitHubDeviceScopes                    = device.GitHubDeviceScopes
)

type GitHubDeviceFlowService = credential.GitHubDeviceFlowService
type CodexDeviceFlowService = credential.CodexDeviceFlowService

type codexStoredLogin = api.StoredCodexLogin

var errCodexLoginConflict = api.ErrCodexLoginConflict

// CredentialService bridges the older onboarding and login assembly to the
// credential module. Its database handle remains for legacy model validation.
type CredentialService struct {
	*credential.Service
	db *gorm.DB
}

func NewCredentialService(db *gorm.DB, deleteModelConnections func(*gorm.DB, string) error) *CredentialService {
	return &CredentialService{Service: credential.New(db, deleteModelConnections), db: db}
}

func credentialModule(service *CredentialService) *credential.Service {
	if service == nil {
		return nil
	}
	return service.Service
}

func (s *CredentialService) ResolveSelectedValue(id string) (string, string, bool) {
	return credentialModule(s).ResolveSelectedValue(id)
}

func (s *CredentialService) ResolveGitValue(id string) (envauth.GitCredentialValue, bool) {
	return credentialModule(s).ResolveGitValue(id)
}

func (s *CredentialService) codexLogin(id string) (codexStoredLogin, error) {
	return s.ReadCodexLogin(id)
}

func (s *CredentialService) codexLoginIDs() ([]string, error) { return s.ListCodexLoginIDs() }

func (s *CredentialService) saveCodexLogin(prev codexStoredLogin, content string) (uint64, error) {
	return s.SaveCodexLogin(prev, content)
}

func NewGitHubDeviceFlowService(creds *CredentialService, clientID func() string) *GitHubDeviceFlowService {
	return credential.NewGitHubDeviceFlow(credentialModule(creds), clientID)
}

func NewCodexDeviceFlowService(creds *CredentialService, baseURL string) *CodexDeviceFlowService {
	return credential.NewCodexDeviceFlow(credentialModule(creds), baseURL)
}

const (
	EnvGitSSHPrivateKey = envauth.EnvGitSSHPrivateKey
	EnvGitSSHKnownHosts = envauth.EnvGitSSHKnownHosts
)

func RejectSecretEnvKeys(env map[string]string) error { return envauth.RejectSecretEnvKeys(env) }
