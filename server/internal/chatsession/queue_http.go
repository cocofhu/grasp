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
type QueueResult struct {
	Status string `json:"status"`
}

// QueueSteerResult also reports how the selected item will be handled.
type QueueSteerResult struct {
	Status string       `json:"status"`
	Steer  SteerOutcome `json:"steer"`
}
