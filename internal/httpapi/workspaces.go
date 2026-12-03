package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/pathkey"
	"devknowledge/internal/service"

	"github.com/gin-gonic/gin"
)

func (s *router) workspaceRoutes(engine *gin.Engine, workspaces *service.Workspaces) {
	group := engine.Group("/api/workspaces", s.protectWorkspaceAccess)
	editorRoutes(group, workspaces)
	mutationRoutes(group, workspaces)
	gitRoutes(group, workspaces)
	group.GET("", func(c *gin.Context) {
		items, err := workspaces.List(c.Request.Context())
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"workspaces": items})
	})
	index := func(write bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			name, ok := workspacePath(c, "relativePath", false)
			if !ok {
				return
			}
			key, err := workspaces.PathKey(c.Request.Context(), c.Param("id"), name, write)
			if err != nil {
				workspaceError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"pathKey": key})
		}
	}
	group.GET("/:id/path-index", index(false))
	group.PUT("/:id/path-index", index(true))
	group.POST("/:id/path-index/rebuild", func(c *gin.Context) {
		if err := workspaces.RebuildPathIndex(c.Request.Context(), c.Param("id")); err != nil {
			workspaceError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.POST("", func(c *gin.Context) {
		var request service.RegistrationRequest
		decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
			reject(c, http.StatusBadRequest, "E_PATH_INVALID")
			return
		}
		item, err := workspaces.Register(c.Request.Context(), request)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusCreated, item)
	})
	group.GET("/:id/tree", func(c *gin.Context) {
		path, project, ok := workspaceProjectPath(c, "directory", true)
		if !ok {
			return
		}
		items, err := workspaces.ScopedTree(c.Param("id"), path, project)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"entries": items})
	})
	group.GET("/:id/document", func(c *gin.Context) {
		path, project, ok := workspaceProjectPath(c, "relativePath", false)
		if !ok {
			return
		}
		id := c.Param("id")
		document, err := workspaces.ScopedDocument(c.Request.Context(), id, path, project)
		if err != nil {
			workspaceError(c, err)
			return
		}
		html, err := renderMarkdown([]byte(document.Markdown), id, path, project)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, struct {
			service.Document
			HTML string `json:"html"`
		}{document, html})
	})
	group.GET("/:id/image", func(c *gin.Context) {
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		project := query.Get("projectId")
		count := 2
		if project != "" && len(query["projectId"]) == 1 {
			count++
		}
		if err != nil || len(query) != count || len(query["notePath"]) != 1 || len(query["relativePath"]) != 1 {
			reject(c, http.StatusBadRequest, "E_PATH_INVALID")
			return
		}
		data, mediaType, err := workspaces.ScopedImage(c.Param("id"), query.Get("notePath"), query.Get("relativePath"), project)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.Data(http.StatusOK, mediaType, data)
	})
}

func workspaceProjectPath(c *gin.Context, field string, optional bool) (string, string, bool) {
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	path, project := values.Get(field), values.Get("projectId")
	paths, hasPath := values[field]
	projects, hasProject := values["projectId"]
	count := 0
	if hasPath {
		count++
	}
	if hasProject {
		count++
	}
	if err != nil || len(values) != count || (hasPath && (len(paths) != 1 || path == "")) ||
		(!optional && !hasPath) || (hasProject && (len(projects) != 1 || project == "")) {
		reject(c, http.StatusBadRequest, "E_PATH_INVALID")
		return "", "", false
	}
	return path, project, true
}

func (s *router) protectWorkspaceAccess(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !s.originAllowed(c.Request, false) {
		reject(c, http.StatusForbidden, "E_ORIGIN")
		return
	}
	sites := c.Request.Header.Values("Sec-Fetch-Site")
	if len(sites) > 0 && (len(sites) != 1 || (sites[0] != "same-origin" && sites[0] != "none")) {
		reject(c, http.StatusForbidden, "E_FETCH_SITE")
		return
	}
	if !s.validSession(c.Request, cookieValue(c.Request, csrfCookie)) {
		reject(c, http.StatusForbidden, "E_SESSION")
	}
}

func workspacePath(c *gin.Context, field string, optional bool) (string, bool) {
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	paths, present := values[field]
	if err != nil || len(values) > 1 || (len(values) == 1 && !present) || len(paths) > 1 ||
		(!optional && (len(paths) != 1 || paths[0] == "")) || (optional && len(paths) == 1 && paths[0] == "") {
		reject(c, http.StatusBadRequest, "E_PATH_INVALID")
		return "", false
	}
	return values.Get(field), true
}

func workspaceError(c *gin.Context, err error) {
	var conflict *fsroot.RevisionConflict
	if errors.As(err, &conflict) {
		details := gin.H{"code": "E_REVISION_CONFLICT"}
		if conflict.Revision != "" {
			details["revision"] = conflict.Revision
		}
		c.JSON(http.StatusConflict, gin.H{"error": details})
		return
	}
	var write *service.WriteRejection
	switch {
	case errors.Is(err, service.ErrUnknownProject):
		reject(c, http.StatusNotFound, "E_PROJECT_UNKNOWN")
	case errors.Is(err, service.ErrInvalidProject):
		reject(c, http.StatusBadRequest, "E_PROJECT_INVALID")
	case errors.Is(err, service.ErrProjectRevision):
		reject(c, http.StatusConflict, "E_PROJECT_REVISION_CONFLICT")
	case errors.Is(err, service.ErrSearchQuery):
		reject(c, http.StatusBadRequest, "E_SEARCH_INVALID")
	case errors.Is(err, service.ErrReadOnly):
		reject(c, http.StatusForbidden, "E_WORKSPACE_READ_ONLY")
	case errors.Is(err, service.ErrMutationPending):
		reject(c, http.StatusConflict, "E_OPERATION_PENDING")
	case errors.Is(err, service.ErrDraftVersion):
		reject(c, http.StatusConflict, "E_DRAFT_VERSION_CONFLICT")
	case errors.Is(err, service.ErrDraftState):
		reject(c, http.StatusConflict, "E_DRAFT_UNAVAILABLE")
	case errors.Is(err, service.ErrCopyImages):
		reject(c, http.StatusConflict, "E_COPY_IMAGE_MISMATCH")
	case errors.Is(err, service.ErrAssetCollision):
		reject(c, http.StatusConflict, "E_ASSET_COLLISION")
	case errors.Is(err, service.ErrEditScope):
		reject(c, http.StatusForbidden, "E_PROJECT_SCOPE")
	case errors.Is(err, fsroot.ErrDurability):
		reject(c, http.StatusConflict, "E_DURABILITY_UNVERIFIED")
	case errors.As(err, &write):
		reject(c, http.StatusServiceUnavailable, write.Code)
	case errors.Is(err, fsroot.ErrPath), errors.Is(err, service.ErrInvalidWorkspace):
		reject(c, http.StatusBadRequest, "E_PATH_INVALID")
	case errors.Is(err, fsroot.ErrBoundary):
		reject(c, http.StatusBadRequest, "E_PATH_OUTSIDE_ROOT")
	case errors.Is(err, fsroot.ErrReparse):
		reject(c, http.StatusBadRequest, "E_PATH_REPARSE")
	case errors.Is(err, fsroot.ErrUnavailable):
		reject(c, http.StatusConflict, "E_WORKSPACE_UNAVAILABLE")
	case errors.Is(err, fsroot.ErrChanged):
		reject(c, http.StatusConflict, "E_PATH_CHANGED")
	case errors.Is(err, fsroot.ErrDocument):
		reject(c, http.StatusUnprocessableEntity, "E_DOCUMENT_UNSUPPORTED")
	case errors.Is(err, fsroot.ErrImage):
		reject(c, http.StatusUnprocessableEntity, "E_IMAGE_UNSUPPORTED")
	case errors.Is(err, service.ErrUnknownWorkspace):
		reject(c, http.StatusNotFound, "E_WORKSPACE_UNKNOWN")
	case errors.Is(err, service.ErrWorkspaceOverlap):
		reject(c, http.StatusConflict, "E_WORKSPACE_OVERLAP")
	case errors.Is(err, fs.ErrNotExist):
		reject(c, http.StatusNotFound, "E_NOT_FOUND")
	case errors.Is(err, fs.ErrPermission):
		reject(c, http.StatusForbidden, "E_OS_ACCESS_DENIED")
	case errors.Is(err, service.ErrCatalog):
		reject(c, http.StatusConflict, "E_CATALOG_UNAVAILABLE")
	case errors.Is(err, service.ErrReadingState):
		reject(c, http.StatusConflict, "E_READING_STATE_UNAVAILABLE")
	case errors.Is(err, service.ErrPathKey):
		reject(c, http.StatusConflict, "E_PATH_KEY_UNAVAILABLE")
	case errors.Is(err, pathkey.ErrCollision):
		reject(c, http.StatusConflict, "E_PATH_KEY_COLLISION")
	default:
		reject(c, http.StatusInternalServerError, "E_IO")
	}
}
