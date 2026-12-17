package prompts

import (
	"errors"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
)

// APIError is an API error whose code is key's name in the errors catalog.
// Browsers translate the code; a record that stores the error renders it in
// its own language. Params are args under lower-camel names, errors as
// apperr.Param. Error-valued args are wrapped, as with NewError.
func APIError(status int, key Key, args Args) *apperr.Error {
	code := apperr.Code(strings.TrimPrefix(string(key), "errors."))
	cause := errors.Join((&Error{Args: args}).Unwrap()...)
	return apperr.Localized(cause, status, code, errorParams(args), func(l lang.Tag) string { return Text(l, key, args) })
}

// APIError exposes registered validation errors to API clients while allowing
// Agent messages and stored records to keep using the prompt catalog.
func (e *Error) APIError(status int) *apperr.Error {
	code := apperr.Code(strings.ReplaceAll(string(e.Key), ".", "_"))
	switch e.Key {
	case GraphEdgeMismatch, GraphFanoutAmbiguous, GraphSuccessMissing, GraphSuccessCycle, GraphEdgeUnsupported, GraphUnknownNodeType, GraphRollbackLimitInvalid:
		status = http.StatusBadRequest
	case CommandAttachments:
		code = apperr.CommandHasAttachments
	case CommandSharedContext:
		code = apperr.CommandContextShared
	case CommandSkillRequired:
		code = apperr.SkillRequired
	case CommandSkillUnknown:
		code = apperr.SkillNotFound
	} //exhaustive:ignore Only these catalog keys need an explicit public error code.
	if !apperr.Registered(code) {
		return nil
	}
	return apperr.Wrap(e, status, code, e.Text(lang.EN), errorParams(e.Args))
}

func errorParams(args Args) map[string]any {
	var params map[string]any
	if len(args) > 0 {
		params = make(map[string]any, len(args))
		for k, v := range args {
			if err, ok := v.(error); ok {
				v = apperr.Param(err)
			}
			params[strings.ToLower(k[:1])+k[1:]] = v
		}
	}
	return params
}
