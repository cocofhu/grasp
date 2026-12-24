package message

import "github.com/cocofhu/grasp/plugins/storage/blob"

// SteerItem is a mid-turn user input and the metadata of its delivered images.
type SteerItem struct {
	Text        string             `json:"text"`
	Attachments []blob.PromptImage `json:"attachments,omitempty"`
}
