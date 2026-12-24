package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/kernel/i18n"
)

// requestLanguage is the reader's language for text the server generates for
// a request, such as a suggested name.
func requestLanguage(c *gin.Context) i18n.Tag {
	if c.Request == nil {
		return i18n.Default
	}
	return i18n.FromAcceptLanguage(c.GetHeader("Accept-Language"))
}
