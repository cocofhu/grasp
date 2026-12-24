package conversationops

import (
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
