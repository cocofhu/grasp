package preview

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
)

var errPreviewGrant = errors.New("preview access unavailable")

func browserDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// GrantPreviewAssets issues a short-lived cookie for one authenticated
// document's subresources. It contains no installation login material.
func (s *Service) GrantPreviewAssets(ctx context.Context, reg previewtypes.PreviewPort, loginID string, expires time.Time) (string, error) {
	if !message.IsProjectChat(reg.SessionID) || loginID == "" || reg.RegistrationID == 0 || !expires.After(time.Now()) {
		return "", errPreviewGrant
	}
	token := rand.Text()
	row := previewschema.PreviewAccessGrant{
		Digest: browserDigest(token), RegistrationID: reg.RegistrationID,
		LoginID: loginID, ExpiresAt: expires.Unix(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", err
	}
	return token, nil
}

// PreviewAssetLogin resolves only the login reference. The request handler
// checks the active login, project role and registration for every request.
func (s *Service) PreviewAssetLogin(ctx context.Context, reg previewtypes.PreviewPort, token string) (string, error) {
	if !message.IsProjectChat(reg.SessionID) || reg.RegistrationID == 0 || token == "" || len(token) > 128 {
		return "", errPreviewGrant
	}
	var row previewschema.PreviewAccessGrant
	err := s.db.WithContext(ctx).Where("digest = ? AND registration_id = ? AND expires_at > ?",
		browserDigest(token), reg.RegistrationID, time.Now().Unix()).Limit(1).Find(&row).Error
	if err != nil || row.LoginID == "" {
		return "", errPreviewGrant
	}
	return row.LoginID, nil
}
