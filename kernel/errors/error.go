// Package apperr carries stable API error codes with localizable parameters.
package apperr

import (
	"errors"

	"github.com/cocofhu/grasp/kernel/i18n"
)

type Error struct {
	Code   Code
	Params map[string]any
	Msg    string
	Status int
	cause  error
	text   func(i18n.Tag) string
}

func New(status int, code Code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status}
}

func Wrap(err error, status int, code Code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status, cause: err}
}

// Localized returns an error the server also renders itself, in the language
// of a record that stores it. Msg is its English text, the API fallback;
// cause, which may be nil, is what it wraps.
func Localized(cause error, status int, code Code, params map[string]any, text func(i18n.Tag) string) *Error {
	return &Error{Code: code, Params: params, Msg: text(i18n.EN), Status: status, cause: cause, text: text}
}

func (e *Error) Error() string { return e.Msg }

// Text renders the error in language l, or returns Msg when it has no
// localized text.
func (e *Error) Text(l i18n.Tag) string {
	if e.text == nil {
		return e.Msg
	}
	return e.text(l)
}

func (e *Error) Unwrap() error { return e.cause }

// Param preserves a nested code when it represents the entire parameter.
// A wrapper that adds context is rendered in the response language instead.
func Param(err error) any {
	var coded *Error
	if errors.As(err, &coded) && coded.Error() == err.Error() {
		return coded
	}
	var localized i18n.Localized
	if errors.As(err, &localized) {
		return err
	}
	return err.Error()
}

// ResponseCodeKey identifies the outer response code in request metadata.
// Nested errors and localized parameters must never overwrite this value.
type ResponseCodeKey struct{}

type Response struct {
	ID      string         `json:"id,omitempty"`
	Kind    Kind           `json:"kind,omitempty"`
	Code    Code           `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
}

// Response keeps the English diagnostic on the wire and renders localizable
// parameters in the reader's language, including inside nested coded errors.
func (e *Error) Response(readerLanguage i18n.Tag) Response {
	d := e.Code.definition()
	r := Response{Code: e.Code, ID: d.id, Kind: d.kind, Message: e.Msg}
	if len(e.Params) > 0 {
		r.Params = make(map[string]any, len(e.Params))
		for k, v := range e.Params {
			switch x := v.(type) {
			case *Error:
				v = x.Response(readerLanguage)
			case error:
				v = i18n.Message(readerLanguage, x)
			case i18n.Localized:
				v = x.Text(readerLanguage)
			}
			r.Params[k] = v
		}
	}
	return r
}
