package prompts

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
)

// APIError is an API error whose code is key's name in the errors catalog.
// Browsers translate the code; a record that stores the error renders it in
// its own language. Params are args under lower-camel names: errors as
// apperr.Param, other localized values in English. Error-valued args are
// wrapped, as with NewError.
func APIError(status int, key Key, args Args) *apperr.Error {
	code := strings.TrimPrefix(string(key), "errors.")
	var params map[string]any
	if len(args) > 0 {
		params = make(map[string]any, len(args))
		for k, v := range args {
			switch x := v.(type) {
			case error:
				v = apperr.Param(x)
			case Localized:
				v = x.Text(lang.EN)
			}
			params[strings.ToLower(k[:1])+k[1:]] = v
		}
	}
	cause := errors.Join((&Error{Args: args}).Unwrap()...)
	return apperr.Localized(cause, status, code, params, func(l lang.Tag) string { return Text(l, key, args) })
}
