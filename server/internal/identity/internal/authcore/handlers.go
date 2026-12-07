package auth

import (
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	models "github.com/cocofhu/grasp/internal/identity/compatrows"
	"github.com/cocofhu/grasp/internal/lang"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// LoginRequest is the JSON body for POST /api/auth/login.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Redirect string `json:"redirect"`
}

// MeResponse is returned by GET /api/auth/me.
type MeResponse struct {
	Username  string `json:"username"`
	ExpiresAt string `json:"expires_at"`
	IsAdmin   bool   `json:"is_admin"`
}

// LoginHandler handles POST /api/auth/login.
func (s *Service) LoginHandler(c *gin.Context) {
	var body LoginRequest
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, body.Username) {
		return
	}
	sess, err := s.Login(body.Username, body.Password)
	if err != nil {
		if errors.Is(err, errInvalidCredentials) {
			log.Warn().Str("client_ip", c.ClientIP()).Msg("login failed: invalid credentials")
		}
		authError(c, err)
		return
	}
	writeLogin(c, http.StatusOK, sess, s.IsAdmin(sess.Username), body.Redirect)
}

func (s *Service) SetupStatusHandler(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	state, err := s.installation()
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"required": state.InitializedAt == nil})
}

func (s *Service) SetupHandler(c *gin.Context) {
	var body struct {
		LoginRequest
		Code string `json:"setup_code"`
	}
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, "") {
		return
	}
	sess, err := s.setup(body.Code, body.Username, body.Password)
	if err != nil {
		authError(c, err)
		return
	}
	writeLogin(c, http.StatusCreated, sess, true, body.Redirect)
}

func writeLogin(c *gin.Context, status int, sess *IssuedSession, admin bool, redirect string) {
	c.Header("Cache-Control", "no-store")
	SetSessionCookie(c, sess.Token, sess.ExpiresAt)
	c.JSON(status, gin.H{
		"username": sess.Username, "expires_at": sess.ExpiresAt.UTC().Format(timeRFC3339),
		"is_admin": admin, "redirect": ValidateRedirect(redirect),
	})
}

func bindAuthJSON(c *gin.Context, dst any) bool {
	const maxAuthBody = 4 << 10
	if c.Request.ContentLength > maxAuthBody {
		writeAuthError(c, apperr.New(http.StatusRequestEntityTooLarge, apperr.BodyTooLarge, "request body too large", nil))
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBody)
	if err := c.ShouldBindJSON(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAuthError(c, apperr.New(http.StatusRequestEntityTooLarge, apperr.BodyTooLarge, "request body too large", nil))
		} else {
			writeAuthError(c, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid body", nil))
		}
		return false
	}
	return true
}

func (s *Service) allowAttempt(c *gin.Context, username string) bool {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		username = ""
	}
	clientIP := c.ClientIP()
	if s.attempts.allow(clientIP, username, time.Now()) {
		return true
	}
	if clientIP != "" && clientIP == c.RemoteIP() &&
		(c.GetHeader("X-Forwarded-For") != "" || c.GetHeader("X-Real-IP") != "") {
		s.warnedUnresolvedIP.Do(func() {
			log.Warn().Str("peer_ip", clientIP).
				Msg("auth rate limit used the connection IP despite a forwarded IP header. Check server.trusted_proxies and the proxy headers")
		})
	}
	c.Header("Retry-After", "60")
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusTooManyRequests, apperr.New(http.StatusTooManyRequests, apperr.RateLimited, "too many attempts", nil).Response(lang.FromAcceptLanguage(c.GetHeader("Accept-Language"))))
	return false
}

// writeAuthError writes a coded API error in the reader's language.
func writeAuthError(c *gin.Context, failure *apperr.Error) {
	c.JSON(failure.Status, failure.Response(lang.FromAcceptLanguage(c.GetHeader("Accept-Language"))))
}

var authErrorCodes = []struct {
	err    error
	status int
	code   apperr.Code
}{
	{errInvalidCredentials, http.StatusUnauthorized, apperr.InvalidCredentials},
	{errSetupCode, http.StatusUnauthorized, apperr.InvalidSetupCode},
	{errInvalidUsername, http.StatusBadRequest, apperr.InvalidUsername},
	{errInvalidPassword, http.StatusBadRequest, apperr.InvalidPassword},
	{errSetupComplete, http.StatusConflict, apperr.SetupComplete},
	{errAccountExists, http.StatusConflict, apperr.AccountExists},
	{errLastAdmin, http.StatusConflict, apperr.LastAdmin},
	{errForbidden, http.StatusForbidden, apperr.AccessDenied},
	{gorm.ErrRecordNotFound, http.StatusNotFound, apperr.AccountNotFound},
}

func authError(c *gin.Context, err error) {
	c.Header("Cache-Control", "no-store")
	for _, entry := range authErrorCodes {
		if !errors.Is(err, entry.err) {
			continue
		}
		message := entry.err.Error()
		if entry.code == apperr.AccountNotFound {
			message = "account not found"
		}
		writeAuthError(c, apperr.Wrap(err, entry.status, entry.code, message, nil))
		return
	}
	// The statement may contain credential material on some drivers.
	log.Error().Str("path", c.FullPath()).Msg("authentication storage operation failed")
	writeAuthError(c, apperr.New(http.StatusServiceUnavailable, apperr.AuthUnavailable, "authentication unavailable", nil))
}

// LogoutHandler handles POST /api/auth/logout (idempotent).
func (s *Service) LogoutHandler(c *gin.Context) {
	tokens := SessionTokens(c)
	for _, token := range tokens {
		_ = s.DeleteSession(token)
	}
	if len(tokens) > 1 {
		clearSessionCookieCopies(c)
	}
	ClearSessionCookie(c)
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// MeHandler handles GET /api/auth/me (requires valid session via middleware).
func (s *Service) MeHandler(c *gin.Context) {
	sess, ok := GetSession(c)
	if !ok {
		writeAuthError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
		return
	}
	c.JSON(http.StatusOK, MeResponse{
		Username:  sess.Username,
		ExpiresAt: sess.ExpiresAt.UTC().Format(timeRFC3339),
		IsAdmin:   s.IsAdmin(sess.Username),
	})
}

const timeRFC3339 = "2006-01-02T15:04:05Z07:00"

// GetSession returns the validated session from gin context.
func GetSession(c *gin.Context) (*models.Session, bool) {
	v, ok := c.Get("auth_session")
	if !ok {
		return nil, false
	}
	sess, ok := v.(*models.Session)
	return sess, ok && sess != nil
}
