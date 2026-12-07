package auth

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	models "github.com/cocofhu/grasp/internal/identity/compatrows"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	errInvalidUsername = errors.New("username must be 3-32 lowercase letters, digits, dots, underscores or hyphens")
	errInvalidPassword = errors.New("password must be at least 12 characters and at most 72 bytes")
	errAccountExists   = errors.New("username is already in use")
	errLastAdmin       = errors.New("at least one active administrator must remain")
	errForbidden       = errors.New("forbidden")
	usernamePattern    = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)
)

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func passwordHash(password string) (string, error) {
	if len(password) > 72 || utf8.RuneCountInString(password) < 12 {
		return "", errInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func newAccount(username, password string, admin bool) (models.Account, error) {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		return models.Account{}, errInvalidUsername
	}
	hash, err := passwordHash(password)
	return models.Account{Username: username, PasswordHash: hash, IsAdmin: admin, Version: 1}, err
}

// Serialize account changes across replicas, including concurrent changes to
// different administrators. The first statement takes the write lock even on SQLite.
func (s *Service) changeAccounts(actor *models.Session, admin bool, change func(*gorm.DB, models.Account) error) error {
	if actor == nil {
		return errForbidden
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		lock := tx.Model(&models.Installation{}).Where("id = ?", models.InstallationRowID).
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
		return change(tx, user)
	})
}

func (s *Service) createAccount(actor *models.Session, username, password string, admin bool) (models.Account, error) {
	account, err := newAccount(username, password, admin)
	if err != nil {
		return account, err
	}
	err = s.changeAccounts(actor, true, func(tx *gorm.DB, _ models.Account) error {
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

func (s *Service) updateAccount(actor *models.Session, username string, patch accountPatch) (models.Account, error) {
	var account models.Account
	err := s.changeAccounts(actor, true, func(tx *gorm.DB, _ models.Account) error {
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
			if err := tx.Model(&models.Account{}).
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

func (s *Service) changePassword(actor *models.Session, current, next string) error {
	account, err := findAccount(s.db, actor.Username)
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
	return s.changeAccounts(actor, false, func(tx *gorm.DB, currentAccount models.Account) error {
		if currentAccount.PasswordHash != account.PasswordHash {
			return errInvalidCredentials
		}
		currentAccount.PasswordHash = hash
		return saveAndRevoke(tx, &currentAccount)
	})
}

func (s *Service) resetPassword(actor *models.Session, username, password string) error {
	if username == actor.Username {
		return errForbidden
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	return s.changeAccounts(actor, true, func(tx *gorm.DB, _ models.Account) error {
		account, err := findAccount(tx, username)
		if err != nil {
			return err
		}
		account.PasswordHash = hash
		return saveAndRevoke(tx, &account)
	})
}

func saveAndRevoke(tx *gorm.DB, account *models.Account) error {
	account.Version++
	if err := tx.Model(account).Select("PasswordHash", "IsAdmin", "Disabled", "Version").Updates(account).Error; err != nil {
		return err
	}
	return tx.Delete(&models.Session{}, "username = ?", account.Username).Error
}
