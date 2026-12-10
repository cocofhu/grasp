package engine

import (
	"github.com/cocofhu/grasp/internal/models"
	previewapi "github.com/cocofhu/grasp/internal/preview/api"
)

// NodeTurnResponse acknowledges a workflow node reply or cancellation.
type NodeTurnResponse struct {
	ProducerNodeID *string               `json:"producerNodeId,omitempty"`
	Status         models.NodeTurnStatus `json:"status"`
	Waiting        *int                  `json:"waiting,omitempty"`
}

// NodeLiveReplyResponse acknowledges a workflow node Live request.
type NodeLiveReplyResponse struct {
	Live   *previewapi.Session   `json:"live"`
	Status models.NodeTurnStatus `json:"status"`
}
