package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/identity/internal/accountname"
	"github.com/cocofhu/grasp/internal/identity/internal/store"
	"gorm.io/gorm"
)

type authPorts struct {
	service *Service
}

// Ports exposes the authentication operations without their persisted rows.
func (s *Service) Ports() api.Auth {
	ports := authPorts{service: s}
	return api.Auth{
		Installation: ports,
		Sessions:     ports,
		Accounts:     ports,
	}
}

func (p authPorts) InstallationID(_ context.Context) (string, error) {
	state, err := p.service.installation()
	return state.Identity, err
}

func (p authPorts) SetupRequired(_ context.Context) (bool, error) {
	state, err := p.service.installation()
	if err != nil {
		return false, portAuthError(err)
	}
	return state.InitializedAt == nil, nil
}

func (p authPorts) IssueSetupCode(_ context.Context) (string, error) {
	code, err := p.service.IssueSetupCode()
	return code, portAuthError(err)
}

func (p authPorts) Setup(_ context.Context, code, username, password string) (*api.IssuedSession, error) {
	issued, err := p.service.setup(code, username, password)
	return issuedSessionDTO(issued), portAuthError(err)
}

func (p authPorts) Login(_ context.Context, username, password string) (*api.IssuedSession, error) {
	issued, err := p.service.Login(username, password)
	return issuedSessionDTO(issued), portAuthError(err)
}

func (p authPorts) ValidateSession(_ context.Context, token string) (*api.Session, error) {
	session, err := p.service.ValidateSession(token)
	return sessionDTO(session), sessionPortError(err)
}

func (p authPorts) ActiveSession(ctx context.Context, id string) (*api.Session, error) {
	session, err := findActiveSession(p.service.db.For(ctx).WithContext(ctx), id)
	return sessionDTO(session), sessionPortError(err)
}

func (p authPorts) DeleteSession(_ context.Context, token string) error {
	return portAuthError(p.service.DeleteSession(token))
}

func (p authPorts) IsAdmin(_ context.Context, username string) bool {
	return p.service.IsAdmin(username)
}

func (p authPorts) ListAccounts(_ context.Context) ([]api.Account, error) {
	rows := []store.Account{}
	err := p.service.db.For(context.Background()).Omit("password_hash", "version").Order("username").Find(&rows).Error
	accounts := make([]api.Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, accountDTO(row))
	}
	return accounts, portAuthError(err)
}

func (p authPorts) CreateAccount(_ context.Context, actor *api.Session, username, password string, admin bool) (api.Account, error) {
	row, err := p.service.createAccount(sessionRow(actor), username, password, admin)
	return accountDTO(row), portAuthError(err)
}

func (p authPorts) UpdateAccount(_ context.Context, actor *api.Session, username string, patch api.AccountPatch) (api.Account, error) {
	row, err := p.service.updateAccount(sessionRow(actor), accountname.Normalize(username), accountPatch(patch))
	return accountDTO(row), portAuthError(err)
}

func (p authPorts) ChangePassword(_ context.Context, actor *api.Session, current, next string) error {
	if actor == nil {
		return portAuthError(errForbidden)
	}
	err := p.service.changePassword(sessionRow(actor), current, next)
	if errors.Is(err, errInvalidCredentials) {
		return apperr.New(http.StatusBadRequest, apperr.CurrentPasswordIncorrect, "current password is incorrect", nil)
	}
	return portAuthError(err)
}

func (p authPorts) ResetPassword(_ context.Context, actor *api.Session, username, next string) error {
	if actor == nil {
		return portAuthError(errForbidden)
	}
	return portAuthError(p.service.resetPassword(sessionRow(actor), accountname.Normalize(username), next))
}

func issuedSessionDTO(issued *IssuedSession) *api.IssuedSession {
	if issued == nil {
		return nil
	}
	return &api.IssuedSession{Session: sessionDTO(issued.Session), Token: issued.Token}
}

func sessionDTO(row *store.Session) *api.Session {
	if row == nil {
		return nil
	}
	return &api.Session{
		ID:             row.ID,
		Username:       row.Username,
		AccountVersion: row.AccountVersion,
		ExpiresAt:      row.ExpiresAt,
		CreatedAt:      row.CreatedAt,
	}
}

func sessionRow(session *api.Session) *store.Session {
	if session == nil {
		return nil
	}
	return &store.Session{
		ID:             session.ID,
		Username:       session.Username,
		AccountVersion: session.AccountVersion,
		ExpiresAt:      session.ExpiresAt,
		CreatedAt:      session.CreatedAt,
	}
}

func accountDTO(row store.Account) api.Account {
	return api.Account{
		Username:  row.Username,
		IsAdmin:   row.IsAdmin,
		Disabled:  row.Disabled,
		Version:   row.Version,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
}

var authenticationErrors = [...]struct {
	cause  error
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

func portAuthError(err error) error {
	if err == nil {
		return nil
	}
	for _, entry := range authenticationErrors {
		if errors.Is(err, entry.cause) {
			message := entry.cause.Error()
			if entry.code == apperr.AccountNotFound {
				message = "account not found"
			}
			return apperr.Wrap(err, entry.status, entry.code, message, nil)
		}
	}
	return err
}

func sessionPortError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.Wrap(err, http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil)
	}
	return err
}
