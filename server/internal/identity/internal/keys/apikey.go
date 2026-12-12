package keys

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/identity/api"
	"github.com/cocofhu/grasp/internal/identity/internal/store"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// APIKeyService manages per-workflow external API keys.
type APIKeyService struct {
	db            database.Handle
	checkWorkflow func(context.Context, string) error
}

func NewAPIKeyService(db *gorm.DB, checkWorkflow func(context.Context, string) error) *APIKeyService {
	return &APIKeyService{db: database.NewHandle(db), checkWorkflow: checkWorkflow}
}

// Create generates a named key for a workflow. Plaintext is returned once.
func (s *APIKeyService) Create(ctx context.Context, workflowID, name string, creator ...string) (api.CreatedKey, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return api.CreatedKey{}, errors.New("name is required")
	}
	if err := s.checkWorkflow(ctx, workflowID); err != nil {
		return api.CreatedKey{}, err
	}
	plain, err := generateAPIKeyPlaintext()
	if err != nil {
		return api.CreatedKey{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return api.CreatedKey{}, fmt.Errorf("hash key: %w", err)
	}
	prefix := plain
	if len(plain) > 4 {
		prefix = "cf_wf_" + strings.Repeat("•", 16) + plain[len(plain)-4:]
	}
	key := store.WorkflowAPIKey{
		ID:         "key-" + uuid.NewString()[:8],
		WorkflowID: workflowID,
		Name:       name,
		KeyPrefix:  prefix,
		KeyHash:    string(hash),
		CreatedAt:  time.Now(),
	}
	if len(creator) != 0 {
		key.CreatedBy = creator[0]
	}
	if err := s.db.For(ctx).Create(&key).Error; err != nil {
		return api.CreatedKey{}, err
	}
	return api.CreatedKey{Key: apiKeyFromRow(key), Plaintext: plain}, nil
}

// List returns active (non-revoked) keys for a workflow, newest first.
func (s *APIKeyService) List(_ context.Context, workflowID string) []api.Key {
	var keys []store.WorkflowAPIKey
	s.db.Connection().Where("workflow_id = ? AND revoked_at IS NULL", workflowID).
		Order("created_at desc").Find(&keys)
	if keys == nil {
		return nil
	}
	out := make([]api.Key, len(keys))
	for i, key := range keys {
		out[i] = apiKeyFromRow(key)
	}
	return out
}

func apiKeyFromRow(key store.WorkflowAPIKey) api.Key {
	return api.Key{ID: key.ID, Name: key.Name, KeyPrefix: key.KeyPrefix, CreatedAt: key.CreatedAt, RevokedAt: key.RevokedAt}
}

// Revoke marks a key as revoked. Returns false when not found or already revoked.
func (s *APIKeyService) Revoke(_ context.Context, workflowID, keyID string) bool {
	now := time.Now()
	res := s.db.Connection().Model(&store.WorkflowAPIKey{}).
		Where("id = ? AND workflow_id = ? AND revoked_at IS NULL", keyID, workflowID).
		Update("revoked_at", now)
	return res.RowsAffected > 0
}

// ValidateBearer checks a plaintext API key and returns the bound workflow ID.
// Invalid, revoked, or missing keys all return ok=false (caller returns 401).
func (s *APIKeyService) ValidateBearer(ctx context.Context, plain string) (workflowID string, ok bool) {
	workflowID, _, ok = s.ValidateBearerWithCreator(ctx, plain)
	return workflowID, ok
}

// ValidateBearerWithCreator returns the authenticated workflow and the account
// that created the key. Keys issued before attribution was added have no owner.
func (s *APIKeyService) ValidateBearerWithCreator(ctx context.Context, plain string) (workflowID, creator string, ok bool) {
	plain = strings.TrimSpace(plain)
	if plain == "" || !strings.HasPrefix(plain, "cf_wf_") {
		return "", "", false
	}
	var keys []store.WorkflowAPIKey
	if err := s.db.For(ctx).Where("revoked_at IS NULL").Find(&keys).Error; err != nil {
		return "", "", false
	}
	for _, k := range keys {
		if bcrypt.CompareHashAndPassword([]byte(k.KeyHash), []byte(plain)) == nil {
			return k.WorkflowID, k.CreatedBy, true
		}
	}
	return "", "", false
}

func generateAPIKeyPlaintext() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "cf_wf_" + hex.EncodeToString(b), nil
}
