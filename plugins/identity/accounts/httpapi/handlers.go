package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/accountname"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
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
func (s *HTTP) LoginHandler(c *gin.Context) {
	var body LoginRequest
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, body.Username) {
		return
	}
	sess, err := s.ports.Sessions.Login(c.Request.Context(), body.Username, body.Password)
	if err != nil {
		if hasAuthCode(err, identitycodes.InvalidCredentials) {
			log.Warn().Str("client_ip", c.ClientIP()).Msg("login failed: invalid credentials")
		}
		authError(c, err)
		return
	}
	writeLogin(c, http.StatusOK, sess, s.IsAdmin(c.Request.Context(), sess.Username), body.Redirect)
}

func (s *HTTP) SetupStatusHandler(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	required, err := s.ports.Installation.SetupRequired(c.Request.Context())
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"required": required})
}

func (s *HTTP) SetupHandler(c *gin.Context) {
	var body struct {
		LoginRequest
		Code string `json:"setupCode"`
	}
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, "") {
		return
	}
	sess, err := s.ports.Installation.Setup(c.Request.Context(), body.Code, body.Username, body.Password)
	if err != nil {
		authError(c, err)
		return
	}
	writeLogin(c, http.StatusCreated, sess, true, body.Redirect)
}

func writeLogin(c *gin.Context, status int, sess *api.IssuedSession, admin bool, redirect string) {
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

func (s *HTTP) allowAttempt(c *gin.Context, username string) bool {
	username = accountname.Normalize(username)
	if !accountname.Valid(username) {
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
	c.JSON(http.StatusTooManyRequests, apperr.New(http.StatusTooManyRequests, apperr.RateLimited, "too many attempts", nil).Response(i18n.FromAcceptLanguage(c.GetHeader("Accept-Language"))))
	return false
}

// writeAuthError writes a coded API error in the reader's language.
func writeAuthError(c *gin.Context, failure *apperr.Error) {
	c.JSON(failure.Status, failure.Response(i18n.FromAcceptLanguage(c.GetHeader("Accept-Language"))))
}

func hasAuthCode(err error, code apperr.Code) bool {
	var failure *apperr.Error
	return errors.As(err, &failure) && failure.Code == code
}

func authError(c *gin.Context, err error) {
	c.Header("Cache-Control", "no-store")
	var failure *apperr.Error
	if errors.As(err, &failure) {
		writeAuthError(c, failure)
		return
	}

	// The statement may contain credential material on some drivers.
	log.Error().Str("path", c.FullPath()).Msg("authentication storage operation failed")
	writeAuthError(c, apperr.New(http.StatusServiceUnavailable, identitycodes.AuthUnavailable, "authentication unavailable", nil))
}

// LogoutHandler handles POST /api/auth/logout (idempotent).
func (s *HTTP) LogoutHandler(c *gin.Context) {
	tokens := SessionTokens(c)
	for _, token := range tokens {
		_ = s.ports.Sessions.DeleteSession(c.Request.Context(), token)
	}
	if len(tokens) > 1 {
		clearSessionCookieCopies(c)
	}
	ClearSessionCookie(c)
	c.JSON(http.StatusOK, gin.H{"status": statusOK})
}

// MeHandler handles GET /api/auth/me (requires valid session via middleware).
func (s *HTTP) MeHandler(c *gin.Context) {
	sess, ok := GetSession(c)
	if !ok {
		writeAuthError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
		return
	}
	c.JSON(http.StatusOK, MeResponse{
		Username:  sess.Username,
		ExpiresAt: sess.ExpiresAt.UTC().Format(timeRFC3339),
		IsAdmin:   s.IsAdmin(c.Request.Context(), sess.Username),
	})
}

const timeRFC3339 = "2006-01-02T15:04:05Z07:00"

// GetSession returns the validated session from gin context.
func GetSession(c *gin.Context) (*api.Session, bool) {
	v, ok := c.Get("auth_session")
	if !ok {
		return nil, false
	}
	sess, ok := v.(*api.Session)
	return sess, ok && sess != nil
}
