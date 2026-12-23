package conversationops

import (
	"context"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
)

// CreationKey scopes a client request to its owner without using it as a database ID.
func CreationKey(user, requestID string) (string, error) {
	if requestID == "" {
		return "", nil
	}
	if len(requestID) > 128 || strings.TrimSpace(requestID) == "" {
		return "", apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid creation id", nil)
	}
	return ContentDigest([2]string{user, requestID})
}

// CheckCreationAvailable rechecks the optimistic session lookup under the
// project lock, before a competing request can leave an unused checkout.
func CheckCreationAvailable(key string, lookup func(context.Context, string) (string, error)) func(context.Context) error {
	return func(tx context.Context) error {
		id, err := lookup(tx, key)
		if err != nil {
			return err
		}
		if id != "" {
			return apperr.New(http.StatusConflict, apperr.RequestConflict, "creation id already used", nil)
		}
		return nil
	}
}
