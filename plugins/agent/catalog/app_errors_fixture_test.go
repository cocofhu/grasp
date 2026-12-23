package agentcatalog_test

import (
	"errors"

	apperr "github.com/cocofhu/grasp/kernel/errors"
)

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}
