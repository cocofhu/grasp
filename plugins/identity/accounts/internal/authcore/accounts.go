package auth

import (
	"context"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/database"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api/accountname"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
)

var (
	errInvalidUsername = errors.New("username must be 3-32 lowercase letters, digits, dots, underscores or hyphens")
	errInvalidPassword = errors.New("password must be at least 12 characters and at most 72 bytes")
	errAccountExists   = errors.New("username is already in use")
	errLastAdmin       = errors.New("at least one active administrator must remain")
	errForbidden       = errors.New("forbidden")
)

func passwordHash(password string) (string, error) {
	if len(password) > 72 || utf8.RuneCountInString(password) < 12 {
		return "", errInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func newAccount(username, password string, admin bool) (store.Account, error) {
	username = accountname.Normalize(username)
	if !accountname.Valid(username) {
		return store.Account{}, errInvalidUsername
	}
	hash, err := passwordHash(password)
	return store.Account{Username: username, PasswordHash: hash, IsAdmin: admin, Version: 1}, err
}

// Serialize account changes across replicas, including concurrent changes to
// different administrators. The first statement takes the write lock even on SQLite.
func (s *Service) changeAccounts(ctx context.Context, actor *store.Session, admin bool, action, target string, change func(*gorm.DB, store.Account) error) error {
	if actor == nil || actor.TenantID != database.TenantID(s.db.For(ctx)) {
		return errForbidden
	}
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := tx.Model(&store.Installation{}).Where("id = ?", store.InstallationRowID).
			UpdateColumn("account_revision", gorm.Expr("account_revision + 1"))
		if lock.Error != nil {
			return lock.Error
		}
		if lock.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		session, err := findActiveSession(tx, actor.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errForbidden
		}
		if err != nil {
			return err
		}
		user, err := findAccount(tx, session.Username)
		if err != nil {
			return err
		}
		if admin && !user.IsAdmin {
			return errForbidden
		}
		if err := change(tx, user); err != nil {
			return err
		}
		return s.recordChange(tx, user.Username, action, target)
	})
}

func (s *Service) createAccount(ctx context.Context, actor *store.Session, username, password string, admin bool) (store.Account, error) {
	account, err := newAccount(username, password, admin)
	if err != nil {
		return account, err
	}
	err = s.changeAccounts(ctx, actor, true, "account.create", account.Username, func(tx *gorm.DB, _ store.Account) error {
		_, err := findAccount(tx, account.Username)
		if err == nil {
			return errAccountExists
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Create(&account).Error
	})
	return account, err
}

type accountPatch struct {
	IsAdmin  *bool `json:"is_admin"`
	Disabled *bool `json:"disabled"`
}

func (s *Service) updateAccount(ctx context.Context, actor *store.Session, username string, patch accountPatch) (store.Account, error) {
	var account store.Account
	err := s.changeAccounts(ctx, actor, true, "account.update", username, func(tx *gorm.DB, _ store.Account) error {
		var err error
		account, err = findAccount(tx, username)
		if err != nil {
			return err
		}
		wasActiveAdmin := account.IsAdmin && !account.Disabled
		previous := account
		if patch.IsAdmin != nil {
			account.IsAdmin = *patch.IsAdmin
		}
		if patch.Disabled != nil {
			account.Disabled = *patch.Disabled
		}
		if previous.IsAdmin == account.IsAdmin && previous.Disabled == account.Disabled {
			return nil
		}
		if wasActiveAdmin && (account.Disabled || !account.IsAdmin) {
			var otherAdmins int64
			if err := tx.Model(&store.Account{}).
				Where("is_admin = ? AND disabled = ? AND username <> ?", true, false, account.Username).
				Count(&otherAdmins).Error; err != nil {
				return err
			}
			if otherAdmins == 0 {
				return errLastAdmin
			}
		}
		return saveAndRevoke(tx, &account)
	})
	return account, err
}

func (s *Service) changePassword(ctx context.Context, actor *store.Session, current, next string) error {
	account, err := findAccount(s.db.For(ctx).WithContext(ctx), actor.Username)
	if err != nil {
		return err
	}
	if len(current) > 72 || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(current)) != nil {
		return errInvalidCredentials
	}
	hash, err := passwordHash(next)
	if err != nil {
		return err
	}
	return s.changeAccounts(ctx, actor, false, "account.password.change", actor.Username, func(tx *gorm.DB, currentAccount store.Account) error {
		if currentAccount.PasswordHash != account.PasswordHash {
			return errInvalidCredentials
		}
		currentAccount.PasswordHash = hash
		return saveAndRevoke(tx, &currentAccount)
	})
}

func (s *Service) resetPassword(ctx context.Context, actor *store.Session, username, password string) error {
	if username == actor.Username {
		return errForbidden
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	return s.changeAccounts(ctx, actor, true, "account.password.reset", username, func(tx *gorm.DB, _ store.Account) error {
		account, err := findAccount(tx, username)
		if err != nil {
			return err
		}
		account.PasswordHash = hash
		return saveAndRevoke(tx, &account)
	})
}

func saveAndRevoke(tx *gorm.DB, account *store.Account) error {
	account.Version++
	if err := tx.Model(account).Select("PasswordHash", "IsAdmin", "Disabled", "Version").Updates(account).Error; err != nil {
		return err
	}
	return tx.Delete(&store.Session{}, "username = ?", account.Username).Error
}

func (s *Service) recordChange(tx *gorm.DB, actor, action, target string) error {
	if s.Audit == nil {
		return nil
	}
	return s.Audit(database.WithTx(tx.Statement.Context, tx), actor, action, target)
}
