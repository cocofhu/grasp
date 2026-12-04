// Package apperr carries stable API error codes with localizable parameters.
package apperr

type Error struct {
	Code   string
	Params map[string]any
	Msg    string
	Status int
	cause  error
}

func New(status int, code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status}
}

func Wrap(err error, status int, code, msg string, params map[string]any) *Error {
	return &Error{Code: code, Params: params, Msg: msg, Status: status, cause: err}
}

func (e *Error) Error() string { return e.Msg }

func (e *Error) Unwrap() error { return e.cause }

type Response struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
	Error   string         `json:"error"` // Legacy message alias.
}

func (e *Error) Response() Response {
	return Response{Code: e.Code, Message: e.Msg, Params: e.Params, Error: e.Msg}
}
