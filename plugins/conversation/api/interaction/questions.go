// Package interaction defines the question and form payloads shared by conversation tools and records.
package interaction

// ReactQuestion is one structured question the agent raised during
// clarification, rendered by the UI as a single/multi choice card.
type ReactQuestion struct {
	ID            string        `json:"id"`
	Prompt        string        `json:"prompt"`
	Options       []ReactOption `json:"options"`
	AllowMultiple bool          `json:"allowMultiple,omitempty"`
}

// ReactForm is one plaintext form the agent raised via ask_form (preflight).
type ReactForm struct {
	Title  string           `json:"title,omitempty"`
	Fields []ReactFormField `json:"fields"`
}

// ReactFormField is one input in a ReactForm. Type is text|url only (default text);
// passwords are ordinary plaintext — no password type / secret flag.
type ReactFormField struct {
	Name        string        `json:"name"`
	Label       string        `json:"label"`
	Type        FormFieldType `json:"type,omitempty"` // text|url
	Placeholder string        `json:"placeholder,omitempty"`
	Value       string        `json:"value,omitempty"`
	Required    bool          `json:"required,omitempty"`
	// Why is the hover reason (plan gap explanation); agents may send "why" or "reason".
	Why string `json:"why,omitempty"`
}

// ReactOption is one selectable answer of a ReactQuestion.
type ReactOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Recommended marks an Agent suggestion. Single-choice questions can
	// recommend one answer, and multiple-choice questions can recommend several.
	Recommended bool `json:"recommended,omitempty"`
	// DemoHtml is an optional self-contained HTML document (<!doctype html>…) for
	// UI/layout visual decisions. Rendered in the clarify card iframe preview.
	DemoHtml string `json:"demoHtml,omitempty"`
}
