package httpapi

import (
	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

const rulesPreviewRoute = "/api/projects/:projectId/rules/preview"

func (s *router) projectRoutes(engine *gin.Engine, ws *service.Workspaces) {
	projects := engine.Group("/api/projects", s.protectWorkspaceAccess)
	projects.GET("", func(c *gin.Context) {
		list, err := ws.ListProjects()
		projectResponse(c, 200, gin.H{"projects": list}, err)
	})
	projects.GET("/:projectId", func(c *gin.Context) {
		p, err := ws.Project(c.Param("projectId"))
		projectResponse(c, 200, p, err)
	})
	projects.POST("", projectRequest(201, func(c *gin.Context, req service.ProjectPatch) (service.Project, error) {
		return ws.CreateProject(c.Request.Context(), req)
	}))
	projects.PATCH("/:projectId", projectRequest(200, func(c *gin.Context, req service.ProjectPatch) (service.Project, error) {
		return ws.PatchProject(c.Request.Context(), c.Param("projectId"), req)
	}))
	projects.PUT("/:projectId/binding", projectRequest(200, func(c *gin.Context, req service.BindingUpdate) (service.Project, error) {
		return ws.BindProject(c.Request.Context(), c.Param("projectId"), req)
	}))
	projects.PUT("/:projectId/shortcuts", projectRequest(200, func(c *gin.Context, req service.ShortcutsUpdate) (service.Project, error) {
		return ws.UpdateShortcuts(c.Request.Context(), c.Param("projectId"), req)
	}))
	projects.GET("/:projectId/rules", func(c *gin.Context) { view, err := ws.Rules(c.Param("projectId")); projectResponse(c, 200, view, err) })
	updateRules := projectRequest(200, func(c *gin.Context, req service.RulesUpdate) (service.RulesView, error) {
		return ws.UpdateRules(c.Request.Context(), c.Param("projectId"), req)
	})
	projects.PUT("/:projectId/rules", updateRules)
	projects.POST("/:projectId/rules/preview", projectRequest(200, func(c *gin.Context, req service.RulesPreviewRequest) (service.RulesPreview, error) {
		return ws.PreviewRules(c.Param("projectId"), req)
	}))
	engine.GET("/api/rules/global", s.protectWorkspaceAccess, func(c *gin.Context) { view, err := ws.Rules(""); projectResponse(c, 200, view, err) })
	engine.PUT("/api/rules/global", s.protectWorkspaceAccess, updateRules)
}

func projectRequest[Request, Response any](status int, run func(*gin.Context, Request) (Response, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req Request
		if !editorJSON(c, &req) {
			return
		}
		response, err := run(c, req)
		projectResponse(c, status, response, err)
	}
}

func projectResponse(c *gin.Context, status int, body any, err error) {
	if err != nil {
		workspaceError(c, err)
		return
	}
	c.JSON(status, body)
}
