package apperr

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
)

// APIError is an API error whose code is key's name in the errors catalog.
// Browsers translate the code; a record that stores the error renders it in
// its own language. Params are args under lower-camel names, errors as
// Param. Error-valued args are wrapped, as with i18n.NewError.
func APIError(status int, key i18n.Key, args i18n.Args) *Error {
	code := Code(key.Code())
	if len(code) == 0 {
		code = Code(strings.TrimPrefix(key.String(), "errors."))
	}
	cause := errors.Join((&i18n.Error{Args: args}).Unwrap()...)
	return Localized(cause, status, code, errorParams(args), func(l i18n.Tag) string { return i18n.Text(l, key, args) })
}

// FromCatalog exposes only registered validation errors to API clients.
func FromCatalog(e *i18n.Error, status int) *Error {
	code := Code(e.Key.Code())
	if len(code) == 0 {
		code = Code(strings.ReplaceAll(e.Key.String(), ".", "_"))
	}
	if !Registered(code) {
		return nil
	}
	return Wrap(e, status, code, e.Text(i18n.EN), errorParams(e.Args))
}

func errorParams(args i18n.Args) map[string]any {
	var params map[string]any
	if len(args) > 0 {
		params = make(map[string]any, len(args))
		for k, v := range args {
			if err, ok := v.(error); ok {
				v = Param(err)
			}
			if k != "" {
				k = strings.ToLower(k[:1]) + k[1:]
			}
			params[k] = v
		}
	}
	return params
}
