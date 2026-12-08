package chatsession

// QueueItemInput identifies one item by its server queue ID.
type QueueItemInput struct {
	ItemID string `json:"itemId"`
}

// QueueReorderInput gives the complete new order of the waiting items.
type QueueReorderInput struct {
	ItemIDs []string `json:"itemIds"`
}

// QueueResult is the successful response to removing or reordering items.
// For an approval gate, ProducerNodeID identifies the upstream queue owner.
type QueueResult struct {
	Status         string `json:"status"`
	ProducerNodeID string `json:"producerNodeId,omitempty"`
}

// QueueSteerResult also reports how the selected item will be handled.
type QueueSteerResult struct {
	Status         string       `json:"status"`
	Steer          SteerOutcome `json:"steer"`
	ProducerNodeID string       `json:"producerNodeId,omitempty"`
}
