package api

// TurnWaiting is the number of pending items when the turn joins the queue.
type TurnWaiting struct {
	Waiting int `json:"waiting"`
}
