package api

type ContextChange struct {
	TurnID     string
	Text       string
	Pending    string
	NewContext bool
}

type ReferenceTarget struct {
	ID    string
	Title string
}
