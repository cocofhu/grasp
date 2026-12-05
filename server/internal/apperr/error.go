// Package apperr carries stable API error codes with localizable parameters.
package apperr

import (
	"errors"

	"github.com/cocofhu/grasp/internal/lang"
)

type Error struct {
	Code   string
	Params map[string]any
	Msg    string
	Status int
	cause  error
	text   func(lang.Tag) string
}

func New(status int, code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status}
}

func Wrap(err error, status int, code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status, cause: err}
}

// Localized returns an error the server also renders itself, in the language
// of a record that stores it. Msg is its English text, the API fallback;
// cause, which may be nil, is what it wraps.
func Localized(cause error, status int, code string, params map[string]any, text func(lang.Tag) string) *Error {
	return &Error{Code: code, Params: params, Msg: text(lang.EN), Status: status, cause: cause, text: text}
}

func (e *Error) Error() string { return e.Msg }

// Text renders the error in language l, or returns Msg when it has no
// localized text.
func (e *Error) Text(l lang.Tag) string {
	if e.text == nil {
		return e.Msg
	}
	return e.text(l)
}

func (e *Error) Unwrap() error { return e.cause }

// localized is a value that renders itself in a reader's language.
type localized interface{ Text(lang.Tag) string }

// Param carries err as a parameter of another error. A coded error keeps its
// code and parameters, so the browser translates it as well; one that renders
// itself does so in the response's language.
func Param(err error) any {
	var coded *Error
	if errors.As(err, &coded) {
		return coded
	}
	if _, ok := err.(localized); ok {
		return err
	}
	return err.Error()
}

type Response struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
	Error   string         `json:"error"` // Legacy message alias.
}

// Response renders e for a reader of language l: its message and any
// parameter that renders itself in l, nested coded errors as responses.
func (e *Error) Response(l lang.Tag) Response {
	msg := e.Text(l)
	r := Response{Code: e.Code, Message: msg, Error: msg}
	if len(e.Params) > 0 {
		r.Params = make(map[string]any, len(e.Params))
		for k, v := range e.Params {
			switch x := v.(type) {
			case *Error:
				v = x.Response(l)
			case localized:
				v = x.Text(l)
			}
			r.Params[k] = v
		}
	}
	return r
}
