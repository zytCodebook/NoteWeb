package httpapi

import (
	"net/http"
	"net/url"

	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

func (s *router) searchRoutes(engine *gin.Engine, workspaces *service.Workspaces) {
	read := func(tags bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			values, err := url.ParseQuery(c.Request.URL.RawQuery)
			if err != nil {
				workspaceError(c, service.ErrSearchQuery)
				return
			}
			for key, list := range values {
				switch key {
				case "scope", "workspaceId", "projectId":
					if len(list) != 1 {
						workspaceError(c, service.ErrSearchQuery)
						return
					}
				case "q", "cursor":
					if tags || len(list) != 1 {
						workspaceError(c, service.ErrSearchQuery)
						return
					}
				case "tag":
					if tags {
						workspaceError(c, service.ErrSearchQuery)
						return
					}
				default:
					workspaceError(c, service.ErrSearchQuery)
					return
				}
			}
			query := service.SearchQuery{Q: values.Get("q"), Tags: values["tag"], Scope: values.Get("scope"), Workspace: values.Get("workspaceId"), Project: values.Get("projectId"), Cursor: values.Get("cursor")}
			if tags {
				result, err := workspaces.Tags(c.Request.Context(), query)
				if err != nil {
					workspaceError(c, err)
					return
				}
				c.JSON(http.StatusOK, result)
				return
			}
			result, err := workspaces.Search(c.Request.Context(), query)
			if err != nil {
				workspaceError(c, err)
				return
			}
			c.JSON(http.StatusOK, result)
		}
	}
	engine.GET("/api/search", s.protectWorkspaceAccess, read(false))
	engine.GET("/api/tags", s.protectWorkspaceAccess, read(true))
}
