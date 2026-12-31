// Package routes exposes diagram saves only on the authenticated conversation API.
package routes

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/excalidraw/api"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

type Handlers interface {
	ConversationUser() func(*gin.Context) (string, bool)
	APIErrorWriter() func(*gin.Context, error)
}

type Inputs struct {
	Editor api.Editor
}

func Mount(g mount.Groups, h Handlers, in Inputs) {
	user, fail := h.ConversationUser(), h.APIErrorWriter()
	g.Conversation.PUT("/artifacts/excalidraw", func(c *gin.Context) {
		actor, ok := user(c)
		if !ok {
			return
		}
		var doc api.Document
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, api.MaxSceneBytes+4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&doc) != nil || decoder.Decode(new(any)) != io.EOF {
			fail(c, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid scene request", nil))
			return
		}
		result, err := in.Editor.Save(c.Request.Context(), c.Param("id"), actor, doc)
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	})
}
