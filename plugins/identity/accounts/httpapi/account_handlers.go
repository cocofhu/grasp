package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

func (s *HTTP) adminSession(c *gin.Context) *api.Session {
	session, ok := GetSession(c)
	if !ok || !s.IsAdmin(c.Request.Context(), session.Username) {
		authError(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "forbidden", nil))
		return nil
	}
	return session
}

func (s *HTTP) ListAccountsHandler(c *gin.Context) {
	if s.adminSession(c) == nil {
		return
	}
	accounts, err := s.ports.Accounts.ListAccounts(c.Request.Context())
	if err != nil {
		authError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, accounts)
}

func (s *HTTP) CreateAccountHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	account, err := s.ports.Accounts.CreateAccount(c.Request.Context(), session, body.Username, body.Password, body.IsAdmin)
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusCreated, account)
}

func (s *HTTP) UpdateAccountHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body api.AccountPatch
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	account, err := s.ports.Accounts.UpdateAccount(c.Request.Context(), session, c.Param("username"), body)
	if err != nil {
		authError(c, err)
		return
	}
	if account.Username == session.Username && account.Version != session.AccountVersion {
		ClearSessionCookie(c)
	}
	c.JSON(http.StatusOK, account)
}

func (s *HTTP) ChangePasswordHandler(c *gin.Context) {
	session, ok := GetSession(c)
	if !ok {
		authError(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "forbidden", nil))
		return
	}
	var body struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if !bindAuthJSON(c, &body) || !s.allowAttempt(c, session.Username) {
		return
	}
	if err := s.ports.Accounts.ChangePassword(c.Request.Context(), session, body.Current, body.Next); err != nil {
		var failure *apperr.Error
		if errors.As(err, &failure) && failure.Code == identitycodes.CurrentPasswordIncorrect {
			writeAuthError(c, failure)
			return
		}
		authError(c, err)
		return
	}
	ClearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

func (s *HTTP) ResetPasswordHandler(c *gin.Context) {
	session := s.adminSession(c)
	var body struct {
		Password string `json:"new_password"`
	}
	if session == nil || !bindAuthJSON(c, &body) {
		return
	}
	if err := s.ports.Accounts.ResetPassword(c.Request.Context(), session, c.Param("username"), body.Password); err != nil {
		authError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
