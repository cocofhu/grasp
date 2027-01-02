package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

const (
	codexDeviceProviderAuthorizationDeclined = "authorization_declined"
	codexDeviceProviderDeviceauthExpired     = "deviceauth_expired"
)

const (
	codexDeviceMinInterval = 3 * time.Second
	codexDeviceMaxPerOwner = 5
	codexDevicePollTimeout = 30 * time.Second
)

// codexDeviceClient is the OpenAI device-login API (codexoauth.Client).
type codexDeviceClient interface {
	StartDevice(ctx context.Context) (codexoauth.DeviceStart, error)
	// PollDevice reports authorized=false with a nil error while the user has
	// not finished.
	PollDevice(ctx context.Context, d codexoauth.DeviceStart) (codexoauth.Tokens, bool, error)
}

// CodexDeviceFlowService signs an installation in to ChatGPT with the Codex device
// code flow and stores the full login (with its refresh token) as a Codex
// credential. Encrypted sessions are shared across replicas.
type CodexDeviceFlowService struct {
	creds  *CredentialService
	client codexDeviceClient
	verify string
	now    func() time.Time
}

// NewCodexDeviceFlowService talks to the OpenAI auth server at baseURL.
func NewCodexDeviceFlowService(creds *CredentialService, baseURL string) *CodexDeviceFlowService {
	client := codexoauth.NewClient(baseURL)
	return newCodexDeviceFlowService(creds, client, client.VerificationURL())
}

func newCodexDeviceFlowService(creds *CredentialService, client codexDeviceClient, verificationURL string) *CodexDeviceFlowService {
	return &CodexDeviceFlowService{creds: creds, client: client, verify: verificationURL, now: time.Now}
}

// SetClock replaces the time source used for intervals and expiry.
func (s *CodexDeviceFlowService) SetClock(now func() time.Time) {
	s.now = now
}

// Start validates the target before asking OpenAI for a user code. An empty
// credentialID creates a credential named name; otherwise that credential
// receives the new login and keeps its name.
func (s *CodexDeviceFlowService) Start(ctx context.Context, owner, name, credentialID string) (CodexDeviceStart, error) {
	credentialID = strings.TrimSpace(credentialID)
	name = strings.TrimSpace(name)
	var revision uint64
	if credentialID != "" {
		target, err := s.reloginTarget(ctx, credentialID)
		if err != nil {
			return CodexDeviceStart{}, err
		}
		name = target.Name
		revision = target.SecretRevision
	} else {
		if name == "" {
			return CodexDeviceStart{}, ErrCredentialName
		}
		taken, ok, err := s.creds.credentialAliasTaken(ctx, envauth.EnvCodexAuthFile, name, "")
		if err != nil {
			return CodexDeviceStart{}, err
		}
		if ok {
			return CodexDeviceStart{}, &CredentialAliasTakenError{Alias: taken}
		}
	}
	device, err := s.client.StartDevice(ctx)
	if errors.Is(err, codexoauth.ErrDeviceNotEnabled) {
		return CodexDeviceStart{}, ErrCodexDeviceNotEnabled
	}
	if err != nil {
		return CodexDeviceStart{}, err
	}
	interval := max(device.Interval, codexDeviceMinInterval)
	verify := device.VerificationURL
	if verify == "" {
		verify = s.verify
	}
	now := s.now()
	req := deviceRequest{ID: "cxd-" + uuid.NewString(), Owner: owner, Provider: codexDevice, Name: name, CredentialID: credentialID, Revision: revision, Device: device}
	if err := s.creds.startDevice(ctx, req, now, device.ExpiresIn, interval, codexDeviceMaxPerOwner); err != nil {
		return CodexDeviceStart{}, err
	}
	return CodexDeviceStart{
		SessionID: req.ID, UserCode: device.UserCode, VerificationURI: verify,
		ExpiresIn: int(device.ExpiresIn / time.Second), Interval: int(interval / time.Second),
	}, nil
}

// Poll asks OpenAI at most once per interval; calls in between, or while a
// request is in flight, return pending.
func (s *CodexDeviceFlowService) Poll(ctx context.Context, owner, sessionID string) (CodexDevicePoll, error) {
	now := s.now()
	sess, err := s.creds.claimDevice(ctx, owner, codexDevice, sessionID, now, ErrCodexDeviceSessionNotFound)
	if err != nil {
		return CodexDevicePoll{}, err
	}
	pending := func() CodexDevicePoll {
		return CodexDevicePoll{Status: CodexDevicePending, Interval: int(sess.Interval / time.Second), ExpiresIn: sess.remaining(now)}
	}
	if !sess.claimed {
		if sess.ExpiresAt <= now.UnixMilli() && sess.LeaseUntil <= now.UnixMilli() {
			return CodexDevicePoll{Status: CodexDeviceExpired}, nil
		}
		return pending(), nil
	}
	if result := sess.request.Result; result != nil {
		return s.commitAuthorization(ctx, sess, *result)
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), codexDevicePollTimeout)
	tokens, authorized, err := s.client.PollDevice(pctx, sess.request.Device)
	cancel()
	if err == nil && authorized && tokens.AccessToken != "" && tokens.RefreshToken != "" {
		return s.commitAuthorization(ctx, sess, deviceAuthorization{Codex: tokens})
	}
	var oe *codexoauth.Error
	retry := err == nil && !authorized
	if err != nil && !errors.As(err, &oe) {
		log.Warn().Err(err).Msg("Codex device token poll failed")
		retry = true
	}
	// Release the lease even if the browser disconnected.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelSave()
	if finishErr := s.creds.finishDevice(saveCtx, sess, s.now(), !retry); finishErr != nil {
		return CodexDevicePoll{}, finishErr
	}
	if retry {
		return pending(), nil
	}
	if err != nil {
		switch {
		case oe.Code == oauthDeviceAccessDenied || oe.Code == codexDeviceProviderAuthorizationDeclined:
			return CodexDevicePoll{Status: CodexDeviceDenied}, nil
		case oe.Code == oauthDeviceExpiredToken || oe.Code == codexDeviceProviderDeviceauthExpired:
			return CodexDevicePoll{Status: CodexDeviceExpired}, nil
		}
		code := DeviceLoginError(oe.Code)
		if code == DeviceLoginErrorUnset {
			code = DeviceLoginExchangeFailed
		}
		return CodexDevicePoll{Status: CodexDeviceError, Error: code}, nil
	}
	return CodexDevicePoll{Status: CodexDeviceError, Error: DeviceLoginInvalidResponse}, nil
}

func (s *CodexDeviceFlowService) commitAuthorization(ctx context.Context, sess deviceSession, result deviceAuthorization) (CodexDevicePoll, error) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := s.creds.stageDevice(saveCtx, &sess, s.now, result); err != nil {
		return CodexDevicePoll{}, err
	}
	out := s.save(saveCtx, &sess.request, result.Codex)
	retry := out.Error == DeviceLoginSaveFailed
	if err := s.creds.finishDevice(saveCtx, sess, s.now(), !retry); err != nil {
		if out.Credential == nil {
			return CodexDevicePoll{}, err
		}
		log.Warn().Err(err).Msg("device login saved but Redis cleanup failed")
	}
	if retry {
		return CodexDevicePoll{Status: CodexDevicePending, Interval: int(sess.Interval / time.Second), ExpiresIn: sess.remaining(s.now())}, nil
	}
	return out, nil
}

// Cancel drops only the owner's matching session, including an in-flight poll.
func (s *CodexDeviceFlowService) Cancel(ctx context.Context, owner, sessionID string) error {
	return s.creds.devices.CancelDevice(ctx, owner, codexDevice, sessionID, s.now().UnixMilli())
}

// reloginTarget accepts a current Codex login credential, including a revoked
// or cleared one the user is signing in again.
func (s *CodexDeviceFlowService) reloginTarget(ctx context.Context, id string) (CredentialView, error) {
	v, err := s.creds.get(ctx, id)
	if err != nil {
		return CredentialView{}, err
	}
	if v.Purpose != envauth.CredentialPurposeToolAuth || v.ToolID != string(clicatalog.BackendCodex) || v.EnvKey != envauth.EnvCodexAuthFile {
		return CredentialView{}, ErrCodexDeviceTarget
	}
	return v, nil
}

func (s *CodexDeviceFlowService) save(ctx context.Context, sess *deviceRequest, tokens codexoauth.Tokens) CodexDevicePoll {
	auth := codexoauth.NewAuthFile(tokens, s.now())
	content, err := auth.Encode()
	if err != nil {
		return CodexDevicePoll{Status: CodexDeviceError, Error: DeviceLoginSaveFailed}
	}
	metadata := map[string]any{"authMethod": "device_code"}
	var view CredentialView
	updated := sess.CredentialID != ""
	if updated {
		if _, err = s.reloginTarget(ctx, sess.CredentialID); err == nil {
			view, err = s.creds.updateDevice(ctx, sess, CredentialInput{Purpose: envauth.CredentialPurposeToolAuth, Value: content}, metadata)
		}
	} else {
		view, err = s.creds.createDevice(ctx, sess, CredentialInput{
			Purpose: envauth.CredentialPurposeToolAuth, ToolID: "codex", Type: envauth.CredentialTypeAI, Provider: "codex",
			EnvKey: envauth.EnvCodexAuthFile, Name: sess.Name, Value: content,
		}, metadata)
	}
	if err != nil {
		out := CodexDevicePoll{Status: CodexDeviceError, Error: DeviceLoginSaveFailed}
		var taken *CredentialAliasTakenError
		switch {
		case errors.As(err, &taken):
			out.Error, out.Alias = DeviceLoginAliasTaken, taken.Alias
		case errors.Is(err, ErrCredentialNotFound), errors.Is(err, ErrCodexDeviceTarget):
			out.Error = DeviceLoginCredentialUnavailable
		default:
			log.Warn().Err(err).Str("session_ref", apperr.DiagnosticRef(sess.ID)).Msg("save Codex device-login credential failed")
		}
		return out
	}
	return CodexDevicePoll{Status: CodexDeviceSuccess, Credential: &view, Email: auth.Email(), Updated: updated}
}
