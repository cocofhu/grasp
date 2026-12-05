package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/lang"
)

// requestLanguage is the reader's language for text the server generates for
// a request, such as a suggested name.
func requestLanguage(c *gin.Context) lang.Tag {
	return lang.FromAcceptLanguage(c.GetHeader("Accept-Language"))
}
