package solo

import "github.com/cocofhu/grasp/internal/models"

// MessagePage is one page of saved messages, oldest first.
type MessagePage struct {
	Messages []models.SoloMessage `json:"messages"`
	HasMore  bool                 `json:"hasMore"`
}
