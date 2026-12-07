package auth

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	models "github.com/cocofhu/grasp/internal/identity/compatrows"
	"github.com/gin-gonic/gin"
)

func (s *Service) adminSession(c *gin.Context) *models.Session {
	session, ok := GetSession(c)
	if !ok || !s.IsAdmin(session.Username) {
		authError(c, errForbidden)
		return nil
	}
	return session
}

func (s *Service) ListAccountsHandler(c *gin.Context) {
	if s.adminSession(c) == nil {
		return
	}
	accounts := []models.Account{}
	if err := s.db.Omit("password_hash", "version").Order("username").Find(&accounts).Error; err != nil {
		authError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, accounts)
}

func (s *Service) CreateAccountHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	account, err := s.createAccount(session, body.Username, body.Password, body.IsAdmin)
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusCreated, account)
}

func (s *Service) UpdateAccountHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body accountPatch
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	account, err := s.updateAccount(session, normalizeUsername(c.Param("username")), body)
	if err != nil {
		authError(c, err)
		return
	}
	if account.Username == session.Username && account.Version != session.AccountVersion {
		ClearSessionCookie(c)
	}
	c.JSON(http.StatusOK, account)
}

func (s *Service) ChangePasswordHandler(c *gin.Context) {
	session, ok := GetSession(c)
	if !ok {
		authError(c, errForbidden)
		return
	}
	var body struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, session.Username) {
		return
	}
	if err := s.changePassword(session, body.Current, body.Next); err != nil {
		if errors.Is(err, errInvalidCredentials) {
			writeAuthError(c, apperr.New(http.StatusBadRequest, apperr.CurrentPasswordIncorrect, "current password is incorrect", nil))
			return
		}
		authError(c, err)
		return
	}
	ClearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

func (s *Service) ResetPasswordHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body struct {
		Password string `json:"new_password"`
	}
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	if err := s.resetPassword(session, normalizeUsername(c.Param("username")), body.Password); err != nil {
		authError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
