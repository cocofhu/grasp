package agentcatalog_test

import (
	"errors"

	"github.com/cocofhu/grasp/internal/apperr"
)

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}
