package api

import (
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

// Image identifies an attachment on a saved message.
type Image struct {
	Data      string `json:"data,omitempty"`
	Ref       string `json:"ref,omitempty"`
	MimeType  string `json:"mimeType"`
	Name      string `json:"name,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	History   bool   `json:"history,omitempty"`
}

// Annotation presents stored DOM picks and legacy field or quote annotations.
type Annotation struct {
	JSONPath  string `json:"jsonPath,omitempty"`
	Selector  string `json:"selector,omitempty"`
	URL       string `json:"url,omitempty"`
	Label     string `json:"label,omitempty"`
	Note      string `json:"note,omitempty"`
	Quote     string `json:"quote,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	TagName   string `json:"tagName,omitempty"`
	Text      string `json:"text,omitempty"`
	OuterHTML string `json:"outerHTML,omitempty"`
}

// Reference carries the context pinned to a saved turn.
type Reference struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Title     string    `json:"title"`
	URL       string    `json:"url,omitempty"`
	Anchor    string    `json:"anchor,omitempty"`
	Messages  int       `json:"messages,omitempty"`
	State     string    `json:"state,omitempty"`
	Access    string    `json:"access,omitempty"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type Question struct {
	ID            string   `json:"id"`
	Prompt        string   `json:"prompt"`
	Options       []Option `json:"options"`
	AllowMultiple bool     `json:"allowMultiple,omitempty"`
}

type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
	DemoHtml    string `json:"demoHtml,omitempty"`
}

type Form struct {
	Title  string      `json:"title,omitempty"`
	Fields []FormField `json:"fields"`
}

type FormField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Type        string `json:"type,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Value       string `json:"value,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Why         string `json:"why,omitempty"`
}

// Execution is the applied model route saved when the turn started.
type Execution struct {
	AgentName       string             `json:"agentName"`
	Backend         clicatalog.Backend `json:"backend"`
	ConfigurationID string             `json:"configurationId,omitempty"`
	ModelID         string             `json:"modelId,omitempty"`
	ReasoningEffort string             `json:"reasoningEffort,omitempty"`
	ServiceTier     string             `json:"serviceTier,omitempty"`
	StartedAt       time.Time          `json:"startedAt"`
}
