package handlers

import (
	"errors"
	"maps"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	onboardingapi "github.com/cocofhu/grasp/plugins/agent/onboarding/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
	"github.com/cocofhu/grasp/plugins/usage/api/statstime"
)

var (
	errAuthenticationRequired = apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil)
	errInvalidRequestBody     = apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid request body", nil)
)

// A service sentinel can have different HTTP statuses at different entry points.
// Keep the handler's status and the specific reason, including when it is wrapped.
var serviceErrorCodes = []struct {
	err  error
	code apperr.Code
}{
	{turnqueue.ErrItemIDRequired, conversationcodes.QueueItemIDRequired},
	{turnqueue.ErrRemoveActive, conversationcodes.QueueItemCannotRemove},
	{turnqueue.ErrItemCountMismatch, conversationcodes.QueueOrderIncomplete},
	{turnqueue.ErrNotFound, conversationcodes.TurnNotFound},
	{turnqueue.ErrItemActive, conversationcodes.QueueItemActive},
	{profile.ErrInvalidAgentName, agentcodes.AgentNameInvalid},
	{profile.ErrInvalidAcpBackend, agentcodes.AgentBackendInvalid},
	{profile.ErrInvalidAgent, agentcodes.AgentInvalid},
	{profile.ErrInstallationImportMode, agentcodes.ImportModeInvalid},
	{installationapi.ErrInstallationMissing, identitycodes.InstallationMissing},
	{gitref.ErrGitCredentialHost, agentcodes.CredentialHostInvalid},
	{credentialapi.ErrCredentialPurpose, agentcodes.CredentialPurposeInvalid},
	{credentialapi.ErrCredentialKnownHosts, agentcodes.CredentialKnownHostsInvalid},
	{credentialapi.ErrCredentialType, agentcodes.CredentialTypeRequired},
	{credentialapi.ErrCredentialName, agentcodes.CredentialNameRequired},
	{credentialapi.ErrCredentialTarget, agentcodes.CredentialTargetRequired},
	{credentialapi.ErrCredentialEnvKey, agentcodes.CredentialEnvKeyInvalid},
	{credentialapi.ErrCredentialNotFound, agentcodes.CredentialNotFound},
	{modelconfigapi.ErrModelConfigurationNotFound, agentcodes.ModelConfigurationNotFound},
	{modelconfigapi.ErrModelConfigurationInvalid, agentcodes.ModelConfigRequestInvalid},
	{modelconfigapi.ErrModelConnectionNotFound, agentcodes.ModelConnectionNotFound},
	{modelconfigapi.ErrModelConnectionInvalid, agentcodes.ModelConnectionRequestInvalid},
	{modelconfigapi.ErrModelBindingInvalid, agentcodes.ModelBindingInvalid},
	{notificationapi.ErrSessionIDRequired, conversationcodes.NotificationSessionRequired},
	{notificationapi.ErrUsernameRequired, apperr.AuthenticationRequired},
	{onboardingapi.ErrOnboardingModelRequired, agentcodes.OnboardingModelRequired},
}

func knownAPIError(status int, err error) *apperr.Error {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		return failure
	}
	var prompt *i18n.Error
	if errors.As(err, &prompt) {
		if failure := apperr.FromCatalog(prompt, status); failure != nil {
			return failure
		}
	}
	for _, entry := range serviceErrorCodes {
		if errors.Is(err, entry.err) {
			return apperr.Wrap(err, status, entry.code, entry.err.Error(), nil)
		}
	}
	return nil
}

func fallbackError(status int, err error) *apperr.Error {
	code := apperr.RequestFailed
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		code = apperr.RequestInvalid
	case http.StatusUnauthorized:
		code = apperr.AuthenticationRequired
	case http.StatusForbidden:
		code = apperr.AccessDenied
	case http.StatusNotFound:
		code = apperr.ResourceNotFound
	case http.StatusConflict:
		code = apperr.RequestConflict
	case http.StatusServiceUnavailable:
		code = apperr.APIServiceUnavailable
	case http.StatusBadGateway, http.StatusGatewayTimeout:
		code = apperr.UpstreamUnavailable
	}
	return apperr.Wrap(err, status, code, http.StatusText(status), nil)
}

var statsRequestErrors = []struct {
	err  error
	code apperr.Code
}{
	{statstime.ErrInvalidOffset, conversationcodes.UTCOffsetInvalid},
	{statstime.ErrInvalidTimezone, conversationcodes.StatsTimezoneInvalid},
	{stats.ErrInvalidTokenStatsWindow, conversationcodes.StatsWindowInvalid},
	{stats.ErrInvalidTokenStatsRange, conversationcodes.StatsRangeInvalid},
	{pricing.ErrInvalidPricing, conversationcodes.TokenPricingInvalid},
}

// WriteStatsError preserves the shared error contract for usage and platform status.
func (*Handlers) WriteStatsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, stats.ErrUnavailable):
		writeError(c, errInstallationUnavailable)
	case errors.Is(err, stats.ErrTokenStatsTimeout):
		writeCodedError(c, apperr.Wrap(err, http.StatusServiceUnavailable, conversationcodes.TokenStatsTimeout, err.Error(), nil), gin.H{"retryable": true})
	default:
		for _, entry := range statsRequestErrors {
			if errors.Is(err, entry.err) {
				writeError(c, apperr.Wrap(err, http.StatusBadRequest, entry.code, entry.err.Error(), nil))
				return
			}
		}
		writeError(c, err)
	}
}

// APIErrorWriter shares the server's error format with plugin routes.
func (*Handlers) APIErrorWriter() func(*gin.Context, error) { return writeError }

func writeError(c *gin.Context, err error) {
	writeErrorStatus(c, http.StatusInternalServerError, err)
}

func writeErrorStatus(c *gin.Context, status int, err error) {
	failure := knownAPIError(status, err)
	if failure == nil {
		failure = fallbackError(status, err)
	}
	if failure.Status >= http.StatusInternalServerError {
		_ = c.Error(diagnosticError(err))
	}
	c.JSON(failure.Status, failure.Response(requestLanguage(c)))
}

// A coded error's Error method returns its public message. Keep the wrapped
// cause available to the request logger when it carries a separate diagnostic.
func diagnosticError(err error) error {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		if cause := failure.Unwrap(); cause != nil && cause.Error() != err.Error() {
			return errors.Join(err, cause)
		}
	}
	return err
}

// Public callers can use validation and state errors. System faults and nested
// diagnostics may identify an upstream service, file, credential or workspace.
func safePublicError(failure *apperr.Error) bool {
	if _, detail := failure.Params["detail"]; detail || !apperr.Registered(failure.Code) {
		return false
	}
	if failure.Status < http.StatusInternalServerError {
		return true
	}
	return failure.Code == httpcodes.ServerHalting && failure.Unwrap() == nil && len(failure.Params) == 0
}

func writePublicServiceError(c *gin.Context, status int, err error) {
	if failure := knownAPIError(status, err); failure != nil {
		if safePublicError(failure) {
			c.JSON(failure.Status, failure.Response(requestLanguage(c)))
			return
		}
		status = failure.Status
	}
	_ = c.Error(diagnosticError(err))
	failure := fallbackError(status, err)
	c.JSON(status, failure.Response(requestLanguage(c)))
}

// writeCodedError writes err as writeError does, with extra fields beside it.
func writeCodedError(c *gin.Context, err *apperr.Error, extra gin.H) {
	if err.Status >= http.StatusInternalServerError && err.Unwrap() != nil {
		_ = c.Error(diagnosticError(err))
	}
	r := err.Response(requestLanguage(c))
	body := gin.H{"code": r.Code, "id": r.ID, "kind": r.Kind, "message": r.Message}
	if len(r.Params) > 0 {
		body["params"] = r.Params
	}
	maps.Copy(body, extra)
	c.JSON(err.Status, body)
}

var errPublicCSRF = apperr.New(http.StatusForbidden, identitycodes.CSRF, "request failed the security check", nil)
