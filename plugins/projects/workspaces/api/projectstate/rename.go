package projectstate

// RenameInput uses the project revision captured before editing.
type RenameInput struct {
	Name     string `json:"name"`
	Revision *int64 `json:"revision"`
}
