package handlers

import (
	"errors"
	"maps"
	"net/http"

	runmodule "github.com/cocofhu/grasp/internal/run"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"github.com/cocofhu/grasp/internal/agentcatalog"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/chatsession"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/lang"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"github.com/cocofhu/grasp/internal/models"
	notificationapi "github.com/cocofhu/grasp/internal/notification/api"
	onboardingapi "github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/reporting"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/gin-gonic/gin"
)

var (
	errArtifactRecordNotFound = apperr.New(http.StatusNotFound, apperr.ArtifactRecordNotFound, "artifact not found", nil)
	errAuthenticationRequired = apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil)
	errInvalidRequestBody     = apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid request body", nil)
	errRunNotFound            = apperr.New(http.StatusNotFound, apperr.RunNotFound, "run not found", nil)
	errWorkflowNotFound       = apperr.New(http.StatusNotFound, apperr.WorkflowNotFound, "workflow not found", nil)
)

// A service sentinel can have different HTTP statuses at different entry points.
// Keep the handler's status and the specific reason, including when it is wrapped.
var serviceErrorCodes = []struct {
	err  error
	code apperr.Code
}{
	{chatsession.ErrItemIDRequired, apperr.QueueItemIDRequired},
	{chatsession.ErrItemIDsRequired, apperr.QueueOrderRequired},
	{chatsession.ErrRemoveActive, apperr.QueueItemCannotRemove},
	{chatsession.ErrItemCountMismatch, apperr.QueueOrderIncomplete},
	{chatsession.ErrDuplicateItemID, apperr.QueueOrderDuplicate},
	{chatsession.ErrNotFound, apperr.TurnNotFound},
	{chatsession.ErrItemActive, apperr.QueueItemActive},
	{runmodule.ErrRunNotFound, apperr.RunNotFound},
	{workflowapi.ErrWorkflowNotFound, apperr.WorkflowNotFound},
	{artifact.ErrNotFound, apperr.ArtifactRecordNotFound},
	{agentcatalog.ErrInvalidAgentName, apperr.AgentNameInvalid},
	{agentcatalog.ErrInvalidAcpBackend, apperr.AgentBackendInvalid},
	{agentcatalog.ErrInvalidAgent, apperr.AgentInvalid},
	{artifact.ErrRunNotTerminal, apperr.ArtifactDeleteRunActive},
	{runmodule.ErrRunNotDeletable, apperr.RunDeleteActive},
	{workflowapi.ErrWorkflowVersionNotFound, apperr.WorkflowVersionNotFound},
	{onboardingapi.ErrTeamValidation, apperr.TeamSetupInvalid},
	{onboardingapi.ErrTeamAgentConflict, apperr.AgentNameTaken},
	{onboardingapi.ErrTeamSessionNotFound, apperr.TeamSetupNotFound},
	{agentcatalog.ErrWorkspaceImportMode, apperr.ImportModeInvalid},
	{workspaceapi.ErrWorkspaceMissing, apperr.WorkspaceMissing},
	{models.ErrGitCredentialHost, apperr.CredentialHostInvalid},
	{credentialapi.ErrCredentialPurpose, apperr.CredentialPurposeInvalid},
	{credentialapi.ErrCredentialKnownHosts, apperr.CredentialKnownHostsInvalid},
	{credentialapi.ErrCredentialType, apperr.CredentialTypeRequired},
	{credentialapi.ErrCredentialName, apperr.CredentialNameRequired},
	{credentialapi.ErrCredentialTarget, apperr.CredentialTargetRequired},
	{credentialapi.ErrCredentialEnvKey, apperr.CredentialEnvKeyInvalid},
	{credentialapi.ErrCredentialNotFound, apperr.CredentialNotFound},
	{modelconfigapi.ErrModelConfigurationNotFound, apperr.ModelConfigurationNotFound},
	{modelconfigapi.ErrModelConfigurationInvalid, apperr.ModelConfigRequestInvalid},
	{modelconfigapi.ErrModelConnectionNotFound, apperr.ModelConnectionNotFound},
	{modelconfigapi.ErrModelConnectionInvalid, apperr.ModelConnectionRequestInvalid},
	{modelconfigapi.ErrModelBindingInvalid, apperr.ModelBindingInvalid},
	{reporting.ErrInvalidTokenStatsWindow, apperr.StatsWindowInvalid},
	{reporting.ErrInvalidTokenStatsTimezone, apperr.StatsTimezoneInvalid},
	{reporting.ErrInvalidTokenStatsRange, apperr.StatsRangeInvalid},
	{reporting.ErrInvalidTokenPricing, apperr.TokenPricingInvalid},
	{notificationapi.ErrRunIDRequired, apperr.NotificationRunRequired},
	{notificationapi.ErrUsernameRequired, apperr.AuthenticationRequired},
	{onboardingapi.ErrOnboardingModelRequired, apperr.OnboardingModelRequired},
	{models.ErrInvalidRunTag, apperr.RunTagInvalid},
}

func knownAPIError(status int, err error) *apperr.Error {
	var failure *apperr.Error
	if errors.As(err, &failure) {
		return failure
	}
	var prompt *prompts.Error
	if errors.As(err, &prompt) {
		if failure := prompt.APIError(status); failure != nil {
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
	return failure.Code == apperr.ServerHalting && failure.Unwrap() == nil && len(failure.Params) == 0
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

func errorFrame(readerLanguage lang.Tag, err error) map[string]any {
	failure := knownAPIError(http.StatusBadRequest, err)
	if failure == nil {
		failure = fallbackError(http.StatusBadRequest, err)
	}
	r := failure.Response(readerLanguage)
	frame := map[string]any{"code": r.Code, "message": r.Message}
	if len(r.Params) > 0 {
		frame["params"] = r.Params
	}
	return frame
}

// writePublicError keeps the error field expected by embedded clients.
func writePublicError(c *gin.Context, err *apperr.Error, extra gin.H) {
	writeLegacyError(c, err, string(err.Code), extra)
}

// writeLegacyError preserves the original error field for clients of an endpoint
// whose old code was split or whose error string was part of its protocol.
func writeLegacyError(c *gin.Context, err *apperr.Error, legacy string, extra gin.H) {
	if extra == nil {
		extra = gin.H{}
	}
	extra["error"] = legacy
	writeCodedError(c, err, extra)
}

// writeCodedError writes err as writeError does, with extra fields beside it.
func writeCodedError(c *gin.Context, err *apperr.Error, extra gin.H) {
	if err.Status >= http.StatusInternalServerError && err.Unwrap() != nil {
		_ = c.Error(diagnosticError(err))
	}
	r := err.Response(requestLanguage(c))
	body := gin.H{"code": r.Code, "message": r.Message, "error": r.Error}
	if len(r.Params) > 0 {
		body["params"] = r.Params
	}
	maps.Copy(body, extra)
	c.JSON(err.Status, body)
}

var errPublicCSRF = apperr.New(http.StatusForbidden, apperr.CSRF, "request failed the security check", nil)
