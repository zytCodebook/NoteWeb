package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"devknowledge/internal/service"

	"github.com/gin-gonic/gin"
)

const (
	sessionCookie = "dk_session"
	csrfCookie    = "dk_csrf"
	csrfHeader    = "X-DevKnowledge-CSRF"
)

type router struct {
	port   int
	key    [32]byte
	health func(context.Context) service.Health
}

func New(port int, health func(context.Context) service.Health, spa fs.FS) *gin.Engine {
	return NewWithWorkspaces(port, health, spa, nil)
}

func NewWithWorkspaces(port int, health func(context.Context) service.Health, spa fs.FS, workspaces *service.Workspaces) *gin.Engine {
	server := &router{port: port, health: health}
	rand.Read(server.key[:])

	engine := gin.New()
	engine.RedirectTrailingSlash = false
	engine.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) {
		reject(c, http.StatusInternalServerError, "E_INTERNAL")
	}))
	engine.Use(server.validateHost, server.protectMutations)
	engine.GET("/healthz", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, health(c.Request.Context()))
	})
	engine.GET("/api/session", server.issueSession)
	if workspaces != nil {
		server.workspaceRoutes(engine, workspaces)
		server.readingRoutes(engine, workspaces)
		server.searchRoutes(engine, workspaces)
		server.projectRoutes(engine, workspaces)
	}
	engine.NoRoute(func(c *gin.Context) {
		serveSPA(c, spa)
	})
	return engine
}

func reject(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code}})
}

func (s *router) validateHost(c *gin.Context) {
	port := strconv.Itoa(s.port)
	host := c.Request.Host
	if host != "127.0.0.1:"+port && !strings.EqualFold(host, "localhost:"+port) {
		reject(c, http.StatusBadRequest, "E_HOST")
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
}

func (s *router) originAllowed(req *http.Request, required bool) bool {
	values := req.Header.Values("Origin")
	if len(values) == 0 {
		return !required
	}
	port := strconv.Itoa(s.port)
	return len(values) == 1 && (values[0] == "http://127.0.0.1:"+port || values[0] == "http://localhost:"+port)
}

func (s *router) protectMutations(c *gin.Context) {
	if c.FullPath() == "" {
		return
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return
	}
	if !s.originAllowed(c.Request, true) {
		reject(c, http.StatusForbidden, "E_ORIGIN")
		return
	}
	csrf := cookieValue(c.Request, csrfCookie)
	values := c.Request.Header.Values(csrfHeader)
	if csrf == "" || len(values) != 1 || !hmac.Equal([]byte(csrf), []byte(values[0])) {
		reject(c, http.StatusForbidden, "E_CSRF")
		return
	}
	if !s.validSession(c.Request, csrf) {
		reject(c, http.StatusForbidden, "E_SESSION")
		return
	}
	// Preview renders a supplied buffer without touching any persistent state.
	if c.FullPath() == editorPreviewRoute || c.FullPath() == rulesPreviewRoute {
		return
	}
	var denied *service.WriteRejection
	if err := s.health(c.Request.Context()).RequireWritable(); errors.As(err, &denied) {
		reject(c, http.StatusServiceUnavailable, denied.Code)
	}
}

func (s *router) issueSession(c *gin.Context) {
	if !s.originAllowed(c.Request, false) {
		reject(c, http.StatusForbidden, "E_ORIGIN")
		return
	}
	fetchSite := c.Request.Header.Values("Sec-Fetch-Site")
	if len(fetchSite) > 0 && (len(fetchSite) != 1 || (fetchSite[0] != "same-origin" && fetchSite[0] != "none")) {
		reject(c, http.StatusForbidden, "E_FETCH_SITE")
		return
	}

	csrf := cookieValue(c.Request, csrfCookie)
	if !s.validSession(c.Request, csrf) {
		var random [32]byte
		rand.Read(random[:])
		csrf = base64.RawURLEncoding.EncodeToString(random[:])
	}

	c.Header("Cache-Control", "no-store")
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: s.sessionValue(csrf), HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Path: "/",
	})
	http.SetCookie(c.Writer, &http.Cookie{
		Name: csrfCookie, Value: csrf, SameSite: http.SameSiteStrictMode, Path: "/",
	})
	c.JSON(http.StatusOK, gin.H{"csrf": csrf})
}

func (s *router) validSession(req *http.Request, csrf string) bool {
	return csrf != "" && hmac.Equal([]byte(cookieValue(req, sessionCookie)), []byte(s.sessionValue(csrf)))
}

func (s *router) sessionValue(csrf string) string {
	mac := hmac.New(sha256.New, s.key[:])
	mac.Write([]byte(csrf))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func cookieValue(req *http.Request, name string) string {
	cookies := req.CookiesNamed(name)
	if len(cookies) == 1 {
		return cookies[0].Value
	}
	return ""
}

func serveSPA(c *gin.Context, spa fs.FS) {
	requestPath := c.Request.URL.Path
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		reject(c, http.StatusNotFound, "E_NOT_FOUND")
		return
	}
	if strings.Contains(requestPath, "\\") ||
		requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") ||
		requestPath == "/healthz" || strings.HasPrefix(requestPath, "/healthz/") {
		reject(c, http.StatusNotFound, "E_NOT_FOUND")
		return
	}
	for _, segment := range strings.Split(requestPath, "/") {
		if strings.HasPrefix(segment, ".") {
			reject(c, http.StatusNotFound, "E_NOT_FOUND")
			return
		}
	}

	name := "index.html"
	if requestPath == "/assets" || strings.HasPrefix(requestPath, "/assets/") {
		name = strings.TrimPrefix(requestPath, "/")
		if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) {
			reject(c, http.StatusNotFound, "E_NOT_FOUND")
			return
		}
	}
	data, err := fs.ReadFile(spa, name)
	if err != nil {
		reject(c, http.StatusNotFound, "E_NOT_FOUND")
		return
	}
	http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(data))
}
