package auth

import (
	"context"
	"errors"
	"net/http"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/accountname"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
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

func (p authPorts) InstallationID(ctx context.Context) (string, error) {
	state, err := p.service.installation(ctx)
	return state.Identity, err
}

func (p authPorts) SetupRequired(ctx context.Context) (bool, error) {
	state, err := p.service.installation(ctx)
	if err != nil {
		return false, portAuthError(err)
	}
	return state.InitializedAt == nil, nil
}

func (p authPorts) IssueSetupCode(ctx context.Context) (string, error) {
	code, err := p.service.IssueSetupCode(ctx)
	return code, portAuthError(err)
}

func (p authPorts) Setup(ctx context.Context, code, username, password string) (*api.IssuedSession, error) {
	issued, err := p.service.setup(ctx, code, username, password)
	return issuedSessionDTO(issued), portAuthError(err)
}

func (p authPorts) Login(ctx context.Context, username, password string) (*api.IssuedSession, error) {
	issued, err := p.service.Login(ctx, username, password)
	return issuedSessionDTO(issued), portAuthError(err)
}

func (p authPorts) ValidateSession(ctx context.Context, token string) (*api.Session, error) {
	session, err := p.service.ValidateSession(ctx, token)
	return sessionDTO(session), sessionPortError(err)
}

func (p authPorts) ActiveSession(ctx context.Context, id string) (*api.Session, error) {
	session, err := findActiveSession(p.service.db.For(ctx).WithContext(ctx), id)
	return sessionDTO(session), sessionPortError(err)
}

func (p authPorts) DeleteSession(ctx context.Context, token string) error {
	return portAuthError(p.service.DeleteSession(ctx, token))
}

func (p authPorts) IsAdmin(ctx context.Context, username string) bool {
	return p.service.IsAdmin(ctx, username)
}

func (p authPorts) ListAccounts(ctx context.Context) ([]api.Account, error) {
	rows := []store.Account{}
	err := p.service.db.For(ctx).WithContext(ctx).Omit("password_hash", "version").Order("username").Find(&rows).Error
	accounts := make([]api.Account, 0, len(rows))
	for _, row := range rows {
		accounts = append(accounts, accountDTO(row))
	}
	return accounts, portAuthError(err)
}

func (p authPorts) CreateAccount(ctx context.Context, actor *api.Session, username, password string, admin bool) (api.Account, error) {
	row, err := p.service.createAccount(ctx, sessionRow(actor), username, password, admin)
	return accountDTO(row), portAuthError(err)
}

func (p authPorts) UpdateAccount(ctx context.Context, actor *api.Session, username string, patch api.AccountPatch) (api.Account, error) {
	row, err := p.service.updateAccount(ctx, sessionRow(actor), accountname.Normalize(username), accountPatch(patch))
	return accountDTO(row), portAuthError(err)
}

func (p authPorts) ChangePassword(ctx context.Context, actor *api.Session, current, next string) error {
	if actor == nil {
		return portAuthError(errForbidden)
	}
	err := p.service.changePassword(ctx, sessionRow(actor), current, next)
	if errors.Is(err, errInvalidCredentials) {
		return apperr.New(http.StatusBadRequest, identitycodes.CurrentPasswordIncorrect, "current password is incorrect", nil)
	}
	return portAuthError(err)
}

func (p authPorts) ResetPassword(ctx context.Context, actor *api.Session, username, next string) error {
	if actor == nil {
		return portAuthError(errForbidden)
	}
	return portAuthError(p.service.resetPassword(ctx, sessionRow(actor), accountname.Normalize(username), next))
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
		ID: row.ID, TenantID: row.TenantID,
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
		ID: session.ID, TenantID: session.TenantID,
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
	{errInvalidCredentials, http.StatusUnauthorized, identitycodes.InvalidCredentials},
	{errSetupCode, http.StatusUnauthorized, identitycodes.InvalidSetupCode},
	{errInvalidUsername, http.StatusBadRequest, identitycodes.InvalidUsername},
	{errInvalidPassword, http.StatusBadRequest, identitycodes.InvalidPassword},
	{errSetupComplete, http.StatusConflict, identitycodes.SetupComplete},
	{errAccountExists, http.StatusConflict, identitycodes.AccountExists},
	{errLastAdmin, http.StatusConflict, identitycodes.LastAdmin},
	{errForbidden, http.StatusForbidden, apperr.AccessDenied},
	{gorm.ErrRecordNotFound, http.StatusNotFound, identitycodes.AccountNotFound},
}

func portAuthError(err error) error {
	if err == nil {
		return nil
	}
	for _, entry := range authenticationErrors {
		if errors.Is(err, entry.cause) {
			message := entry.cause.Error()
			if entry.code == identitycodes.AccountNotFound {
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
