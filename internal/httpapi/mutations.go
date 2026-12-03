package httpapi

import (
	"errors"
	"net/url"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

func mutationRoutes(group *gin.RouterGroup, ws *service.Workspaces) {
	group.POST("/:id/document/rename", func(c *gin.Context) {
		var req service.MutationRequest
		if !editorJSON(c, &req) {
			return
		}
		item, err := ws.MutateDocument(c.Request.Context(), c.Param("id"), req, true)
		mutationResponse(c, item, err)
	})
	group.DELETE("/:id/document", func(c *gin.Context) {
		values, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(values["relativePath"]) != 1 || len(values["expectedRevision"]) != 1 ||
			(len(values) != 2 && (len(values) != 3 || len(values["projectId"]) != 1 || values.Get("projectId") == "")) {
			reject(c, 400, "E_PATH_INVALID")
			return
		}
		req := service.MutationRequest{RelativePath: values.Get("relativePath"), ExpectedRevision: values.Get("expectedRevision"), ProjectID: values.Get("projectId")}
		item, err := ws.MutateDocument(c.Request.Context(), c.Param("id"), req, false)
		mutationResponse(c, item, err)
	})
	group.GET("/:id/trash", func(c *gin.Context) {
		items, err := ws.Trash(c.Param("id"))
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(200, gin.H{"entries": items})
	})
	group.POST("/:id/trash/:entryId/restore", func(c *gin.Context) {
		if c.Request.ContentLength != 0 {
			var empty struct{}
			if !editorJSON(c, &empty) {
				return
			}
		}
		item, err := ws.RestoreTrash(c.Request.Context(), c.Param("id"), c.Param("entryId"))
		mutationResponse(c, item, err)
	})
}

func mutationResponse(c *gin.Context, body service.MutationResult, err error) {
	var conflict *service.OccupiedRestore
	switch {
	case err == nil:
		c.JSON(200, body)
	case errors.As(err, &conflict):
		c.JSON(409, gin.H{"error": gin.H{"code": "E_RESTORE_CONFLICT", "currentHash": conflict.CurrentHash, "trashHash": conflict.TrashHash}})
	case errors.Is(err, fsroot.ErrDurability):
		reject(c, 500, "E_DURABILITY_UNVERIFIED")
	case errors.Is(err, service.ErrTrashInvalid):
		reject(c, 409, "E_TRASH_INVALID")
	default:
		workspaceError(c, err)
	}
}
