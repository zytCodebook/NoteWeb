package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"devknowledge/internal/fsroot"
	"devknowledge/internal/service"
	"github.com/gin-gonic/gin"
)

const editorJSONLimit = 16 << 20
const editorPreviewRoute = "/api/workspaces/:id/preview"

func editorJSON(c *gin.Context, request any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, editorJSONLimit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(request) != nil || decoder.Decode(new(any)) != io.EOF {
		reject(c, http.StatusBadRequest, "E_PATH_INVALID")
		return false
	}
	return true
}

func editorRoutes(group *gin.RouterGroup, workspaces *service.Workspaces) {
	group.POST("/:id/preview", func(c *gin.Context) {
		var req struct {
			RelativePath string `json:"relativePath"`
			Markdown     string `json:"markdown"`
			ProjectID    string `json:"projectId,omitempty"`
		}
		if !editorJSON(c, &req) {
			return
		}
		id := c.Param("id")
		if fsroot.ValidateRelative(req.RelativePath, false) != nil || !fsroot.IsMarkdown(req.RelativePath) || len(req.Markdown) > fsroot.MaxMarkdownBytes {
			workspaceError(c, fsroot.ErrDocument)
			return
		}
		if err := workspaces.CheckPreview(id, req.RelativePath, req.ProjectID); err != nil {
			workspaceError(c, err)
			return
		}
		html, err := renderMarkdown([]byte(req.Markdown), id, req.RelativePath, req.ProjectID)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"html": html})
	})
	group.PATCH("/:id", func(c *gin.Context) {
		var patch service.WorkspacePatch
		if !editorJSON(c, &patch) {
			return
		}
		item, err := workspaces.Patch(c.Request.Context(), c.Param("id"), patch)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, item)
	})
	write := func(create bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			var req service.DocumentWrite
			if !editorJSON(c, &req) {
				return
			}
			item, err := workspaces.WriteDocument(c.Request.Context(), c.Param("id"), req, create)
			if err != nil {
				workspaceError(c, err)
				return
			}
			status := http.StatusOK
			if create {
				status = http.StatusCreated
			}
			c.JSON(status, item)
		}
	}
	group.POST("/:id/document", write(true))
	group.PUT("/:id/document", write(false))
	group.GET("/:id/draft", func(c *gin.Context) {
		state, err := workspaces.Draft(c.Param("id"), c.Query("relativePath"), c.Query("projectId"))
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, state)
	})
	group.PUT("/:id/draft", func(c *gin.Context) {
		var req service.DraftUpdate
		if !editorJSON(c, &req) {
			return
		}
		state, err := workspaces.UpdateDraft(c.Request.Context(), c.Param("id"), req, false)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, state)
	})
	group.DELETE("/:id/draft", func(c *gin.Context) {
		version, err := strconv.ParseUint(c.Query("expectedDraftVersion"), 10, 64)
		if err != nil {
			reject(c, http.StatusBadRequest, "E_PATH_INVALID")
			return
		}
		state, err := workspaces.UpdateDraft(c.Request.Context(), c.Param("id"), service.DraftUpdate{
			RelativePath: c.Query("relativePath"), ProjectID: c.Query("projectId"), ExpectedDraftVersion: &version,
		}, true)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusOK, state)
	})
	group.POST("/:id/staged-images", func(c *gin.Context) {
		if err := workspaces.CheckEdit(c.Request.Context(), c.Param("id")); err != nil {
			workspaceError(c, err)
			return
		}
		name, project, format, body, err := readUpload(c)
		if err != nil {
			workspaceError(c, err)
			return
		}
		stage, err := workspaces.StageImage(c.Request.Context(), c.Param("id"), name, project, format, body)
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.JSON(http.StatusCreated, stage)
	})
	group.GET("/:id/staged-images/:stage", func(c *gin.Context) {
		data, format, err := workspaces.StagedImage(c.Param("id"), c.Query("notePath"), c.Query("projectId"), c.Param("stage"))
		if err != nil {
			workspaceError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(http.StatusOK, format, data)
	})
}

func readUpload(c *gin.Context) (name, project, format string, body []byte, err error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, fsroot.MaxImageBytes+(32<<10))
	parts, err := c.Request.MultipartReader()
	if err != nil {
		return "", "", "", nil, fsroot.ErrImage
	}
	fields := map[string]bool{}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", "", "", nil, fsroot.ErrImage
		}
		field := part.FormName()
		if fields[field] {
			return "", "", "", nil, fsroot.ErrImage
		}
		fields[field] = true
		switch field {
		case "image":
			format = fsroot.RasterType(part.FileName())
			header := part.Header.Get("Content-Type")
			media, _, mediaErr := mime.ParseMediaType(header)
			if header != "" && mediaErr != nil {
				return "", "", "", nil, fsroot.ErrImage
			}
			if format == "" || (media != "" && media != "application/octet-stream" && media != "image/"+format) {
				return "", "", "", nil, fsroot.ErrImage
			}
			body, err = io.ReadAll(io.LimitReader(part, fsroot.MaxImageBytes+1))
			if err != nil || len(body) > fsroot.MaxImageBytes {
				return "", "", "", nil, fsroot.ErrImage
			}
		case "relativePath", "projectId":
			value, err := io.ReadAll(io.LimitReader(part, 1025))
			if err != nil || len(value) > 1024 || part.FileName() != "" {
				return "", "", "", nil, fsroot.ErrImage
			}
			if field == "relativePath" {
				name = string(value)
			} else {
				project = string(value)
			}
		default:
			return "", "", "", nil, fsroot.ErrImage
		}
		part.Close()
	}
	if !fields["image"] || !fields["relativePath"] {
		return "", "", "", nil, fsroot.ErrImage
	}
	return name, project, format, body, nil
}
