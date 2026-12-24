package app

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
)

// SetCodexLoginHooks wires the Codex login manager.
func (s *CredentialService) SetCodexLoginHooks(h CodexLoginHooks) {
	s.codexHooks = h
}

// codexLoginRow reports whether row is an installation Codex ChatGPT login.
func codexLoginRow(row store.Credential) bool {
	return currentCredential(row) && row.Purpose == envauth.CredentialPurposeToolAuth && row.ToolID == string(clicatalog.BackendCodex) && row.EnvKey == envauth.EnvCodexAuthFile
}

func codexLoginUsable(row store.Credential) bool {
	return codexLoginRow(row) && row.Enabled && row.RevokedAt == nil && strings.TrimSpace(row.ValueEnc) != ""
}

// notifyCodexLogin tells the hooks whether a just-written row still holds a
// usable Codex login.
func (s *CredentialService) notifyCodexLogin(row store.Credential, secretChanged bool) {
	if s.codexHooks == nil || !codexLoginRow(row) {
		return
	}
	if !codexLoginUsable(row) {
		s.codexHooks.CodexLoginGone(row.ID)
		return
	}
	if secretChanged {
		s.codexHooks.CodexLoginSaved(row.ID)
	}
}

func (s *CredentialService) forgetCodexLogin(id string) {
	if s.codexHooks != nil {
		s.codexHooks.CodexLoginGone(strings.TrimSpace(id))
	}
}

// ReadCodexLogin loads a usable Codex login. Anything else is ErrCredentialNotFound.
func (s *CredentialService) ReadCodexLogin(id string) (api.StoredCodexLogin, error) {
	row, err := s.rows.GetEnabled(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return api.StoredCodexLogin{}, ErrCredentialNotFound
		}
		return api.StoredCodexLogin{}, err
	}
	if !codexLoginUsable(row) {
		return api.StoredCodexLogin{}, ErrCredentialNotFound
	}
	body, err := crypto.Decrypt(row.ValueEnc)
	if err != nil {
		return api.StoredCodexLogin{}, err
	}
	return api.StoredCodexLogin{ID: row.ID, Body: body, ValueEnc: row.ValueEnc, Revision: row.SecretRevision}, nil
}

// ListCodexLoginIDs lists the usable Codex logins.
func (s *CredentialService) ListCodexLoginIDs() ([]string, error) {
	rows, err := s.rows.ListEnabledByEnvKey(envauth.EnvCodexAuthFile)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, row := range rows {
		if codexLoginUsable(row) {
			out = append(out, row.ID)
		}
	}
	return out, nil
}

// SaveCodexLogin stores a renewed login only if the row still holds prev. It
// returns the new revision.
func (s *CredentialService) SaveCodexLogin(prev api.StoredCodexLogin, content string) (uint64, error) {
	enc, err := crypto.Encrypt(content)
	if err != nil {
		return 0, err
	}
	next := nextSecretRevision(prev.Revision)
	updated, err := s.rows.SaveCodexLogin(prev.ID, prev.ValueEnc, enc, next, time.Now())
	if err != nil {
		return 0, err
	}
	if updated == 0 {
		return 0, api.ErrCodexLoginConflict
	}
	return next, nil
}
