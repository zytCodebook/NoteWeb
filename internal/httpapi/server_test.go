package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"devknowledge/internal/service"

	"github.com/gin-gonic/gin"
)

const testHost = "127.0.0.1:8080"
const localOrigin = "http://" + testHost

func testRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := New(8080, func(context.Context) service.Health {
		return service.ClassifySchema(service.MigrationState{Version: 1, Applied: true}, 1)
	},
		fstest.MapFS{"index.html": {Data: []byte("<div id=\"app\"></div>")}})
	engine.POST("/api/test", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return engine
}

func perform(engine http.Handler, req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func request(method, path string) *http.Request {
	return httptest.NewRequest(method, localOrigin+path, nil)
}

func sessionRequest(engine http.Handler, origin, fetchSite string) *httptest.ResponseRecorder {
	req := request(http.MethodGet, "/api/session")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if fetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", fetchSite)
	}
	return perform(engine, req)
}

func TestHostValidation(t *testing.T) {
	engine := testRouter()
	req := request(http.MethodGet, "/api/session")
	req.Host = "unrelated.invalid:8080"
	req.Header.Set("X-Forwarded-Host", testHost)
	res := perform(engine, req)
	if res.Code != http.StatusBadRequest || len(res.Result().Cookies()) != 0 {
		t.Fatal("foreign Host accepted or issued credentials")
	}
}

func TestSessionOriginForeign(t *testing.T) {
	res := sessionRequest(testRouter(), "https://unrelated.invalid", "")
	if res.Code != http.StatusForbidden || len(res.Result().Cookies()) != 0 {
		t.Fatal("foreign Origin accepted or issued credentials")
	}
}

func TestSessionOriginMatch(t *testing.T) {
	res := sessionRequest(testRouter(), localOrigin, "same-origin")
	if res.Code != http.StatusOK || len(res.Result().Cookies()) != 2 {
		t.Fatal("local Origin did not issue both cookies")
	}
}

func TestSessionOriginAbsent(t *testing.T) {
	res := sessionRequest(testRouter(), "", "")
	var body map[string]string
	if res.Code != http.StatusOK || len(res.Result().Cookies()) != 2 ||
		json.Unmarshal(res.Body.Bytes(), &body) != nil || len(body) != 1 || body["csrf"] == "" {
		t.Fatal("absent Origin did not yield the specified bootstrap response")
	}
}

func TestSessionSecFetchSite(t *testing.T) {
	res := sessionRequest(testRouter(), "", "cross-site")
	if res.Code != http.StatusForbidden || len(res.Result().Cookies()) != 0 {
		t.Fatal("cross-site session request accepted or issued credentials")
	}
}

func TestOriginValidation(t *testing.T) {
	engine := testRouter()
	req := request(http.MethodPost, "/api/test")
	req.Header.Set("Origin", "https://unrelated.invalid")
	res := perform(engine, req)
	if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "E_ORIGIN") {
		t.Fatal("foreign Origin was not rejected")
	}
}

func TestOriginMissing(t *testing.T) {
	res := perform(testRouter(), request(http.MethodPost, "/api/test"))
	if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "E_ORIGIN") {
		t.Fatal("missing Origin was not rejected")
	}
}

func TestCSRFRequired(t *testing.T) {
	engine := testRouter()
	cookies := sessionRequest(engine, localOrigin, "").Result().Cookies()
	for _, tc := range []struct {
		name       string
		header     string
		addSession bool
		want       int
	}{
		{"missing", "", true, http.StatusForbidden},
		{"mismatched", "different", true, http.StatusForbidden},
		{"unsigned", "match", false, http.StatusForbidden},
		{"valid", "match", true, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request(http.MethodPost, "/api/test")
			req.Header.Set("Origin", localOrigin)
			var csrf string
			for _, cookie := range cookies {
				if cookie.Name == sessionCookie && !tc.addSession {
					continue
				}
				req.AddCookie(cookie)
				if cookie.Name == csrfCookie {
					csrf = cookie.Value
				}
			}
			if tc.header == "match" {
				req.Header.Set(csrfHeader, csrf)
			} else if tc.header != "" {
				req.Header.Set(csrfHeader, tc.header)
			}
			if got := perform(engine, req).Code; got != tc.want {
				t.Errorf("status=%d, want %d", got, tc.want)
			}
		})
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	cookies := sessionRequest(testRouter(), localOrigin, "").Result().Cookies()
	if len(cookies) != 2 {
		t.Fatal("expected two cookies")
	}
	for _, cookie := range cookies {
		if cookie.HttpOnly != (cookie.Name == sessionCookie) || cookie.SameSite != http.SameSiteStrictMode ||
			cookie.Path != "/" || cookie.Domain != "" || cookie.Secure || cookie.Value == "" {
			t.Errorf("invalid attributes for %s", cookie.Name)
		}
	}
}

func TestSessionValueNotDisclosed(t *testing.T) {
	res := sessionRequest(testRouter(), "", "")
	var session string
	var sessionCount int
	for _, cookie := range res.Result().Cookies() {
		if cookie.Name == sessionCookie {
			session = cookie.Value
			sessionCount++
		}
	}
	if sessionCount != 1 || session == "" {
		t.Fatal("expected exactly one session issuance")
	}
	for name, lines := range res.Header() {
		for _, line := range lines {
			if name == "Set-Cookie" && strings.HasPrefix(line, sessionCookie+"=") {
				continue
			}
			if strings.Contains(line, session) {
				t.Fatal("session value appeared outside its issuing cookie")
			}
		}
	}
	var body map[string]string
	if json.Unmarshal(res.Body.Bytes(), &body) != nil || len(body) != 1 ||
		body["csrf"] == "" || body["csrf"] == session || strings.Contains(res.Body.String(), session) {
		t.Fatal("session material appeared in the body or invalid CSRF shape")
	}
}

func TestReservedPaths(t *testing.T) {
	engine := testRouter()
	for _, path := range []string{"/.git/config", "/.env", "/api/unknown", "/%2e%2e/index.html", "/assets/absent.js"} {
		t.Run(path, func(t *testing.T) {
			res := perform(engine, request(http.MethodGet, path))
			if res.Code != http.StatusNotFound || strings.Contains(res.Body.String(), `id="app"`) {
				t.Fatal("reserved path reached SPA fallback")
			}
		})
	}
	res := perform(engine, request(http.MethodGet, "/healthz"))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"ok"`) {
		t.Fatal("health did not win over SPA fallback")
	}
}

func TestMutationHandlerNotReachedWhenDBDown(t *testing.T) {
	engine := New(8080, func(context.Context) service.Health { return service.DatabaseDown() }, nil)
	executed := false
	engine.POST("/api/test", func(c *gin.Context) { executed = true })
	issued := sessionRequest(engine, localOrigin, "")
	req := request(http.MethodPost, "/api/test")
	req.Header.Set("Origin", localOrigin)
	for _, cookie := range issued.Result().Cookies() {
		req.AddCookie(cookie)
		if cookie.Name == csrfCookie {
			req.Header.Set(csrfHeader, cookie.Value)
		}
	}
	res := perform(engine, req)
	if executed || res.Code != http.StatusServiceUnavailable || !strings.Contains(res.Body.String(), "E_DB_UNAVAILABLE") {
		t.Fatal("database outage did not stop the mutating handler")
	}
}
