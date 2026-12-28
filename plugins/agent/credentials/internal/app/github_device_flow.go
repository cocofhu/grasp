package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

const (
	oauthDeviceAccessDenied         = "access_denied"
	oauthDeviceExpiredToken         = "expired_token"
	oauthDeviceAuthorizationPending = "authorization_pending"
	oauthDeviceSlowDown             = "slow_down"
)

const (
	githubDeviceGrantType     = "urn:ietf:params:oauth:grant-type:device_code"
	githubDeviceSlowDownStep  = 5 * time.Second
	githubDeviceMinInterval   = 5 * time.Second
	githubDeviceDefaultTTL    = 15 * time.Minute
	githubDeviceMaxPerOwner   = 5
	githubDeviceResponseLimit = 1 << 20
)

// GitHubDeviceFlowService runs the GitHub OAuth device flow on behalf of the
// browser and stores the resulting token as a regular GitHub credential.
// Encrypted sessions are shared across replicas.
type GitHubDeviceFlowService struct {
	creds    *CredentialService
	clientID func() string
	webBase  string
	apiBase  string
	client   *http.Client
	now      func() time.Time
}

// NewGitHubDeviceFlowService reads the client ID on every call so a config
// reload takes effect without a restart.
func NewGitHubDeviceFlowService(creds *CredentialService, clientID func() string) *GitHubDeviceFlowService {
	return &GitHubDeviceFlowService{
		creds:    creds,
		clientID: clientID,
		webBase:  "https://github.com",
		apiBase:  "https://api.github.com",
		client:   &http.Client{Timeout: 10 * time.Second},
		now:      time.Now,
	}
}

// SetBaseURLs points the service at another GitHub (tests use httptest).
func (s *GitHubDeviceFlowService) SetBaseURLs(web, api string) {
	s.webBase = strings.TrimRight(web, "/")
	s.apiBase = strings.TrimRight(api, "/")
}

// SetClock replaces the time source used for intervals and expiry.
func (s *GitHubDeviceFlowService) SetClock(now func() time.Time) {
	s.now = now
}

func (s *GitHubDeviceFlowService) currentClientID() string {
	if s == nil || s.clientID == nil {
		return ""
	}
	return strings.TrimSpace(s.clientID())
}

// Enabled reports whether a client ID is configured.
func (s *GitHubDeviceFlowService) Enabled() bool {
	return s.currentClientID() != ""
}

// Start validates the target before asking GitHub for a device code. An empty
// credentialID creates a new credential named name; otherwise that credential
// gets the new token and keeps its name.
func (s *GitHubDeviceFlowService) Start(ctx context.Context, owner, name, credentialID string) (GitHubDeviceStart, error) {
	clientID := s.currentClientID()
	if clientID == "" {
		return GitHubDeviceStart{}, ErrGitHubDeviceFlowDisabled
	}
	credentialID = strings.TrimSpace(credentialID)
	name = strings.TrimSpace(name)
	var revision uint64
	if credentialID != "" {
		target, err := s.reloginTarget(ctx, credentialID)
		if err != nil {
			return GitHubDeviceStart{}, err
		}
		name = target.Name
		revision = target.SecretRevision
	} else {
		if name == "" {
			return GitHubDeviceStart{}, ErrCredentialName
		}
		if err := s.checkAlias(ctx, name); err != nil {
			return GitHubDeviceStart{}, err
		}
	}

	var resp struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
	}
	form := url.Values{"client_id": {clientID}, "scope": {GitHubDeviceScopes}}
	if err := s.postForm(ctx, s.webBase+"/login/device/code", form, &resp); err != nil {
		return GitHubDeviceStart{}, err
	}
	if resp.DeviceCode == "" || resp.UserCode == "" {
		return GitHubDeviceStart{}, &GitHubAPIError{Code: "invalid_response", Description: "missing device code"}
	}
	if resp.VerificationURI == "" {
		resp.VerificationURI = s.webBase + "/login/device"
	}
	interval := time.Duration(resp.Interval) * time.Second
	if interval < githubDeviceMinInterval {
		interval = githubDeviceMinInterval
	}
	ttl := time.Duration(resp.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = githubDeviceDefaultTTL
	}
	now := s.now()
	req := deviceRequest{ID: "ghd-" + uuid.NewString(), Owner: owner, Provider: githubDevice, Name: name, CredentialID: credentialID, Revision: revision, DeviceCode: resp.DeviceCode}
	if err := s.creds.startDevice(ctx, req, now, ttl, interval, githubDeviceMaxPerOwner); err != nil {
		return GitHubDeviceStart{}, err
	}
	return GitHubDeviceStart{
		SessionID: req.ID, UserCode: resp.UserCode, VerificationURI: resp.VerificationURI,
		ExpiresIn: int(ttl / time.Second), Interval: int(interval / time.Second),
	}, nil
}

// Poll asks GitHub for the token at most once per interval. Calls in between
// (or while a request is in flight) return pending without contacting GitHub.
func (s *GitHubDeviceFlowService) Poll(ctx context.Context, owner, sessionID string) (GitHubDevicePoll, error) {
	now := s.now()
	sess, err := s.creds.claimDevice(ctx, owner, githubDevice, sessionID, now, ErrGitHubDeviceSessionNotFound)
	if err != nil {
		return GitHubDevicePoll{}, err
	}
	pending := func() GitHubDevicePoll {
		return GitHubDevicePoll{Status: GitHubDevicePending, Interval: int(sess.Interval / time.Second), ExpiresIn: sess.remaining(now)}
	}
	if !sess.claimed {
		if sess.ExpiresAt <= now.UnixMilli() && sess.LeaseUntil <= now.UnixMilli() {
			return GitHubDevicePoll{Status: GitHubDeviceExpired}, nil
		}
		return pending(), nil
	}
	if result := sess.request.Result; result != nil {
		return s.commitAuthorization(ctx, sess, *result)
	}
	pctx, cancelPoll := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	tok, err := s.requestToken(pctx, s.currentClientID(), sess.request.DeviceCode)
	cancelPoll()
	var apiErr *GitHubAPIError
	retry := false
	if err != nil {
		if !errors.As(err, &apiErr) {
			log.Warn().Err(err).Msg("GitHub device token poll failed")
			retry = true
		} else {
			switch apiErr.Code {
			case oauthDeviceAuthorizationPending:
				retry = true
			case oauthDeviceSlowDown:
				sess.Interval = max(sess.Interval+githubDeviceSlowDownStep, time.Duration(tok.Interval)*time.Second)
				retry = true
			}
		}
	}
	var login string
	var scopes []string
	if err == nil && tok.AccessToken != "" {
		userCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		login, scopes = s.fetchUser(userCtx, tok.AccessToken)
		cancel()
		if scopes == nil {
			scopes = splitScopes(tok.Scope)
		}
		return s.commitAuthorization(ctx, sess, deviceAuthorization{Token: tok.AccessToken, Login: login, Scopes: scopes})
	}
	// Release the lease even if the browser disconnected.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelSave()
	if finishErr := s.creds.finishDevice(saveCtx, sess, s.now(), !retry); finishErr != nil {
		return GitHubDevicePoll{}, finishErr
	}
	if retry {
		return pending(), nil
	}
	if apiErr != nil {
		switch apiErr.Code {
		case oauthDeviceAccessDenied:
			return GitHubDevicePoll{Status: GitHubDeviceDenied}, nil
		case oauthDeviceExpiredToken:
			return GitHubDevicePoll{Status: GitHubDeviceExpired}, nil
		}
		return GitHubDevicePoll{Status: GitHubDeviceError, Error: DeviceLoginError(apiErr.Code)}, nil
	}
	return GitHubDevicePoll{Status: GitHubDeviceError, Error: DeviceLoginInvalidResponse}, nil
}

func (s *GitHubDeviceFlowService) commitAuthorization(ctx context.Context, sess deviceSession, result deviceAuthorization) (GitHubDevicePoll, error) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := s.creds.stageDevice(saveCtx, &sess, s.now, result); err != nil {
		return GitHubDevicePoll{}, err
	}
	out := s.save(saveCtx, &sess.request, result.Token, result.Login, result.Scopes)
	retry := out.Error == DeviceLoginSaveFailed
	if err := s.creds.finishDevice(saveCtx, sess, s.now(), !retry); err != nil {
		if out.Credential == nil {
			return GitHubDevicePoll{}, err
		}
		log.Warn().Err(err).Msg("device login saved but Redis cleanup failed")
	}
	if retry {
		return GitHubDevicePoll{Status: GitHubDevicePending, Interval: int(sess.Interval / time.Second), ExpiresIn: sess.remaining(s.now())}, nil
	}
	return out, nil
}

// Cancel drops only the owner's matching session, including an in-flight poll.
func (s *GitHubDeviceFlowService) Cancel(ctx context.Context, owner, sessionID string) error {
	return s.creds.devices.CancelDevice(ctx, owner, githubDevice, sessionID, s.now().UnixMilli())
}

func (s *GitHubDeviceFlowService) reloginTarget(ctx context.Context, id string) (CredentialView, error) {
	v, err := s.creds.get(ctx, id)
	if err != nil {
		return CredentialView{}, err
	}
	if v.Purpose != envauth.CredentialPurposeGit || !strings.EqualFold(v.Provider, "github") || v.Host != GitHubDeviceHost || v.RevokedAt != nil {
		return CredentialView{}, ErrGitHubDeviceTarget
	}
	return v, nil
}

func (s *GitHubDeviceFlowService) checkAlias(ctx context.Context, name string) error {
	taken, ok, err := s.creds.credentialAliasTaken(ctx, envauth.EnvGitHubToken, name, "")
	if err != nil {
		return err
	}
	if ok {
		return &CredentialAliasTakenError{Alias: taken}
	}
	return nil
}

func (s *GitHubDeviceFlowService) save(ctx context.Context, sess *deviceRequest, token, login string, scopes []string) GitHubDevicePoll {
	metadata := map[string]any{"authMethod": "device_flow", "scopes": scopes}
	if login != "" {
		metadata["githubLogin"] = login
	}
	var (
		view CredentialView
		err  error
	)
	updated := sess.CredentialID != ""
	if updated {
		if _, err = s.reloginTarget(ctx, sess.CredentialID); err == nil {
			view, err = s.creds.updateDevice(ctx, sess, CredentialInput{Purpose: envauth.CredentialPurposeGit, Value: token}, metadata)
		}
	} else {
		view, err = s.creds.createDevice(ctx, sess, CredentialInput{
			Purpose: envauth.CredentialPurposeGit, Type: envauth.CredentialTypeGit, Provider: "github", Issuer: "github", Host: GitHubDeviceHost,
			EnvKey: envauth.EnvGitHubToken, Name: sess.Name, Value: token,
		}, metadata)
	}
	if err != nil {
		out := GitHubDevicePoll{Status: GitHubDeviceError, Error: DeviceLoginSaveFailed}
		var taken *CredentialAliasTakenError
		switch {
		case errors.As(err, &taken):
			out.Error, out.Alias = DeviceLoginAliasTaken, taken.Alias
		case errors.Is(err, ErrCredentialNotFound), errors.Is(err, ErrGitHubDeviceTarget):
			out.Error = DeviceLoginCredentialUnavailable
		default:
			log.Warn().Err(err).Str("session", sess.ID).Msg("save GitHub device-flow credential failed")
		}
		return out
	}
	return GitHubDevicePoll{
		Status: GitHubDeviceAuthorized, Credential: &view, GitHubLogin: login, Scopes: scopes,
		ScopeWarning: !hasScope(scopes, "repo"), Updated: updated,
	}
}

type githubTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
	Interval    int    `json:"interval"`
}

func (s *GitHubDeviceFlowService) requestToken(ctx context.Context, clientID, deviceCode string) (githubTokenResponse, error) {
	var tok githubTokenResponse
	form := url.Values{"client_id": {clientID}, "device_code": {deviceCode}, "grant_type": {githubDeviceGrantType}}
	err := s.postForm(ctx, s.webBase+"/login/oauth/access_token", form, &tok)
	return tok, err
}

// postForm sends an OAuth form request. GitHub reports OAuth errors with HTTP
// 200 and an "error" field, so the body is always checked.
func (s *GitHubDeviceFlowService) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, githubDeviceResponseLimit))
	if err != nil {
		return err
	}
	var oauthErr struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &oauthErr)
	if oauthErr.Error != "" {
		_ = json.Unmarshal(body, out)
		return &GitHubAPIError{Code: oauthErr.Error, Description: oauthErr.ErrorDescription}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &GitHubAPIError{Code: fmt.Sprintf("http_%d", res.StatusCode)}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &GitHubAPIError{Code: "invalid_response", Description: err.Error()}
	}
	return nil
}

// fetchUser reads the account login and granted scopes. Failure is not fatal:
// the token is still saved, without the account name. A nil scope slice means
// the header was absent.
func (s *GitHubDeviceFlowService) fetchUser(ctx context.Context, token string) (string, []string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiBase+"/user", nil)
	if err != nil {
		return "", nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := s.client.Do(req)
	if err != nil {
		log.Warn().Err(err).Msg("GitHub /user lookup failed")
		return "", nil
	}
	defer func() { _ = res.Body.Close() }()
	var scopes []string
	if _, ok := res.Header["X-Oauth-Scopes"]; ok {
		scopes = splitScopes(res.Header.Get("X-OAuth-Scopes"))
	}
	if res.StatusCode != http.StatusOK {
		log.Warn().Int("status", res.StatusCode).Msg("GitHub /user lookup failed")
		return "", scopes
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, githubDeviceResponseLimit)).Decode(&user); err != nil {
		return "", scopes
	}
	return user.Login, scopes
}

// LookupLogin returns the github.com account a token belongs to, or "" when
// it cannot be read.
func (s *GitHubDeviceFlowService) LookupLogin(ctx context.Context, token string) string {
	login, _ := s.fetchUser(ctx, token)
	return login
}

func splitScopes(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func hasScope(scopes []string, want string) bool {
	for _, scope := range scopes {
		if scope == want {
			return true
		}
	}
	return false
}
