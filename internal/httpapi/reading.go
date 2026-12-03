package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

func (s *router) readingRoutes(engine *gin.Engine, workspaces *service.Workspaces) {
	group := engine.Group("/api/recents", s.protectWorkspaceAccess)
	group.GET("", func(c *gin.Context) {
		items, err := workspaces.Recents()
		if err != nil {
			workspaceError(c, err)
			return
		}
		var last *service.RecentDocument
		if len(items) > 0 {
			last = &items[0]
		}
		c.JSON(http.StatusOK, gin.H{"lastOpened": last, "recents": items})
	})
	update := func(opened bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var request service.ReadingUpdate
			decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
				reject(c, http.StatusBadRequest, "E_PATH_INVALID")
				return
			}
			if err := workspaces.UpdateReading(c.Request.Context(), request, opened); err != nil {
				workspaceError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
		}
	}
	group.POST("/opened", update(true))
	group.PUT("/position", update(false))
}
