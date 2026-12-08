package store

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share/api"
	"gorm.io/gorm"
)

type visitorStore struct {
	db database.Handle
}

func NewVisitors(db *gorm.DB) api.Visitors[models.ReactMessage] {
	return visitorStore{db: database.NewHandle(db)}
}

func (s visitorStore) Load(ctx context.Context, linkID, lane string) (api.VisitorConversation[models.ReactMessage], error) {
	var row GateShareVisitorConversation
	err := s.db.For(ctx).WithContext(ctx).Where("link_id = ? AND lane = ?", linkID, lane).First(&row).Error
	if err != nil {
		return api.VisitorConversation[models.ReactMessage]{}, visitorStoreError(err)
	}
	return api.VisitorConversation[models.ReactMessage](row), nil
}

func (s visitorStore) Insert(ctx context.Context, conversation api.VisitorConversation[models.ReactMessage]) (api.VisitorConversation[models.ReactMessage], error) {
	row := GateShareVisitorConversation(conversation)
	if err := s.db.For(ctx).WithContext(ctx).Create(&row).Error; err != nil {
		return api.VisitorConversation[models.ReactMessage]{}, visitorStoreError(err)
	}
	return api.VisitorConversation[models.ReactMessage](row), nil
}

func (s visitorStore) Save(ctx context.Context, conversation api.VisitorConversation[models.ReactMessage]) error {
	row := GateShareVisitorConversation(conversation)
	return visitorStoreError(s.db.For(ctx).WithContext(ctx).Save(&row).Error)
}

func (s visitorStore) ClearChatID(ctx context.Context, linkID, lane string) error {
	err := s.db.For(ctx).WithContext(ctx).Model(&GateShareVisitorConversation{}).
		Where("link_id = ? AND lane = ?", linkID, lane).Update("chat_id", "").Error
	return visitorStoreError(err)
}

func (s visitorStore) LinkIDsForTokenHashes(ctx context.Context, tokenHashes []string) ([]string, error) {
	var ids []string
	err := s.db.For(ctx).WithContext(ctx).Model(&GateShareLink{}).
		Where("token_hash IN ?", tokenHashes).Pluck("id", &ids).Error
	return ids, visitorStoreError(err)
}

func (s visitorStore) OpenLinkIDs(ctx context.Context, ids []string, now time.Time) (map[string]bool, error) {
	var links []GateShareLink
	if err := s.db.For(ctx).WithContext(ctx).Where("id IN ?", ids).Find(&links).Error; err != nil {
		return nil, visitorStoreError(err)
	}
	open := make(map[string]bool, len(links))
	for _, link := range links {
		open[link.ID] = link.RevokedAt == nil && link.UsedAt == nil && now.Before(link.ExpiresAt)
	}
	return open, nil
}

func visitorStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.Wrap(err, http.StatusNotFound, apperr.ResourceNotFound, err.Error(), nil)
	}
	var localized lang.Localized
	if errors.As(err, &localized) {
		return err
	}
	return apperr.Wrap(err, http.StatusInternalServerError, apperr.RequestFailed, err.Error(), nil)
}
