package embed

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
)

func (s *Store) CreateSession(c embedapi.EmbedClaims) (string, time.Time, error) {
	if s == nil || s.db.For(context.Background()) == nil {
		return "", time.Time{}, errors.New("embed store unavailable")
	}
	var (
		token string
		exp   time.Time
	)
	now := s.now()
	err := s.db.For(context.Background()).Transaction(func(tx *gorm.DB) error {
		var err error
		token, exp, err = createSessionTx(tx, c, now)
		return err
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, exp, nil
}
