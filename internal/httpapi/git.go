package httpapi

import (
	"net/url"
	"strconv"

	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

func gitRoutes(group *gin.RouterGroup, ws *service.Workspaces) {
	view := func(history bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			values, err := url.ParseQuery(c.Request.URL.RawQuery)
			offset, limit := 0, 50
			if err != nil || (!history && len(values) != 0) {
				reject(c, 400, "E_GIT_QUERY_INVALID")
				return
			}
			for key, list := range values {
				var target *int
				var min, max int
				switch key {
				case "offset":
					target, min, max = &offset, 0, 1000000
				case "limit":
					target, min, max = &limit, 1, 100
				}
				n, err := strconv.Atoi(list[0])
				if target == nil || len(list) != 1 || err != nil || n < min || n > max {
					reject(c, 400, "E_GIT_QUERY_INVALID")
					return
				}
				*target = n
			}
			result, err := ws.Git(c.Request.Context(), c.Param("id"), history, offset, limit)
			if err != nil {
				workspaceError(c, err)
				return
			}
			c.JSON(200, result)
		}
	}
	group.GET("/:id/git/status", view(false))
	group.GET("/:id/git/log", view(true))
}
