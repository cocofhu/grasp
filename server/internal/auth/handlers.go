package auth

import (
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"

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
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large", "error": "request body too large"})
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBody)
	if err := c.ShouldBindJSON(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large", "error": "request body too large"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_body", "error": "invalid body"})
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

func authError(c *gin.Context, err error) {
	status, code, message := http.StatusServiceUnavailable, "auth_unavailable", "authentication unavailable"
	switch {
	case errors.Is(err, errInvalidCredentials):
		status, code, message = http.StatusUnauthorized, "invalid_credentials", ErrInvalidCred
	case errors.Is(err, errSetupCode):
		status, code, message = http.StatusUnauthorized, err.Error(), "invalid or expired setup code"
	case errors.Is(err, errInvalidUsername), errors.Is(err, errInvalidPassword):
		status, code, message = http.StatusBadRequest, err.Error(), err.Error()
	case errors.Is(err, errSetupComplete), errors.Is(err, errAccountExists), errors.Is(err, errLastAdmin):
		status, code, message = http.StatusConflict, err.Error(), err.Error()
	case errors.Is(err, errForbidden):
		status, code, message = http.StatusForbidden, "forbidden", "forbidden"
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, code, message = http.StatusNotFound, "account_not_found", "account not found"
	default:
		// The statement may contain credential material on some drivers.
		log.Error().Str("path", c.FullPath()).Msg("authentication storage operation failed")
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(status, gin.H{"code": code, "error": message})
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
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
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
