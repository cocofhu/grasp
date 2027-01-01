package auth

import (
	"context"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api/accountname"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

var (
	errInvalidUsername = errors.New("username must be 3-32 lowercase letters, digits, dots, underscores or hyphens")
	errInvalidPassword = errors.New("password must be at least 12 characters and at most 72 bytes")
	errAccountExists   = errors.New("username is already in use")
	errAccountChanged  = errors.New("account has changed")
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

func (s *Service) changeAccounts(ctx context.Context, actor *store.Session, admin bool, lock string, change func(*gorm.DB, store.Account) error) error {
	return s.transaction(ctx, lock, func(tx *gorm.DB) error {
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
		return change(tx, user)
	})
}

func (s *Service) createAccount(ctx context.Context, actor *store.Session, username, password string, admin bool) (store.Account, error) {
	account, err := newAccount(username, password, admin)
	if err != nil {
		return account, err
	}
	err = s.changeAccounts(ctx, actor, true, "", func(tx *gorm.DB, user store.Account) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errAccountExists
		}
		return s.recordChange(tx, user.Username, "account.create", account.Username)
	})
	return account, err
}

type accountPatch struct {
	IsAdmin  *bool `json:"is_admin"`
	Disabled *bool `json:"disabled"`
}

func (s *Service) updateAccount(ctx context.Context, actor *store.Session, username string, patch accountPatch) (store.Account, error) {
	// Choose the lock from the current role, but only disclose the target
	// after authorizing the caller inside the transaction.
	previous, lookupErr := findAccount(s.db.For(ctx).WithContext(ctx), username)
	if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return store.Account{}, lookupErr
	}
	var lock string
	demote := patch.IsAdmin != nil && !*patch.IsAdmin
	disable := patch.Disabled != nil && *patch.Disabled
	if previous.IsAdmin && !previous.Disabled && (demote || disable) {
		lock = adminLock
	}
	var account store.Account
	err := s.changeAccounts(ctx, actor, true, lock, func(tx *gorm.DB, user store.Account) error {
		if lookupErr != nil {
			return lookupErr
		}
		account = previous
		if patch.IsAdmin != nil {
			account.IsAdmin = *patch.IsAdmin
		}
		if patch.Disabled != nil {
			account.Disabled = *patch.Disabled
		}
		if previous.IsAdmin == account.IsAdmin && previous.Disabled == account.Disabled {
			return nil
		}
		if lock == adminLock {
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
		return s.saveAndRevoke(tx, &account, user.Username, "account.update")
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
	return s.changeAccounts(ctx, actor, false, "", func(tx *gorm.DB, currentAccount store.Account) error {
		if currentAccount.PasswordHash != account.PasswordHash {
			return errInvalidCredentials
		}
		currentAccount.PasswordHash = hash
		return s.saveAndRevoke(tx, &currentAccount, currentAccount.Username, "account.password.change")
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
	return s.changeAccounts(ctx, actor, true, "", func(tx *gorm.DB, user store.Account) error {
		account, err := findAccount(tx, username)
		if err != nil {
			return err
		}
		account.PasswordHash = hash
		return s.saveAndRevoke(tx, &account, user.Username, "account.password.reset")
	})
}

func (s *Service) saveAndRevoke(tx *gorm.DB, account *store.Account, actor, action string) error {
	// A concurrent patch or password change invalidates the read used to
	// decide whether this write needs the administrator lock.
	version := account.Version
	account.Version++
	result := tx.Model(account).Where("version = ?", version).
		Select("PasswordHash", "IsAdmin", "Disabled", "Version").Updates(account)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errAccountChanged
	}
	if err := tx.Delete(&store.Session{}, "username = ?", account.Username).Error; err != nil {
		return err
	}
	return s.recordChange(tx, actor, action, account.Username)
}

func (s *Service) recordChange(tx *gorm.DB, actor, action, target string) error {
	if s.Audit == nil {
		return nil
	}
	return s.Audit(database.WithTx(tx.Statement.Context, tx), actor, action, target)
}
