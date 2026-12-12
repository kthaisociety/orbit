package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/kthaisociety/orbit/internal/auth"
)

func TestRolesIncludeTheOnesBefore(t *testing.T) {
	assert.True(t, auth.RoleAdmin.AtLeast(auth.RoleOperator))
	assert.True(t, auth.RoleAdmin.AtLeast(auth.RoleViewer))
	assert.True(t, auth.RoleOperator.AtLeast(auth.RoleViewer))
	assert.False(t, auth.RoleOperator.AtLeast(auth.RoleAdmin))
	assert.False(t, auth.RoleViewer.AtLeast(auth.RoleOperator))
	for _, bad := range []auth.Role{"", "Admin", "owner", "admin "} {
		assert.False(t, bad.Valid(), "%q", bad)
		assert.False(t, bad.AtLeast(auth.RoleViewer), "an unknown role grants nothing: %q", bad)
	}
}

func TestInDomain(t *testing.T) {
	assert.True(t, auth.InDomain("a@kthais.com", "kthais.com"))
	assert.True(t, auth.InDomain("A@KTHAIS.com", "kthais.com"))
	assert.True(t, auth.InDomain("a@gmail.com", ""), "no domain configured")
	assert.False(t, auth.InDomain("a@gmail.com", "kthais.com"))
	assert.False(t, auth.InDomain("a@notkthais.com", "kthais.com"))
	assert.False(t, auth.InDomain("a@kthais.com.evil.example", "kthais.com"))
}

type directory struct {
	users map[string]auth.User
	err   error
}

func (d directory) UserByEmail(_ context.Context, email string) (*auth.User, error) {
	if d.err != nil {
		return nil, d.err
	}
	if u, ok := d.users[email]; ok {
		return &u, nil
	}
	return nil, nil
}

func guarded(g *auth.Guard) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/me", g.RequireUser(), func(c *gin.Context) { c.JSON(http.StatusOK, auth.Current(c)) })
	r.POST("/sync", g.RequireUser(), auth.RequireRole(auth.RoleOperator), func(c *gin.Context) { c.Status(http.StatusAccepted) })
	r.POST("/admin", g.RequireUser(), auth.RequireRole(auth.RoleAdmin), func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func serve(r http.Handler, method, path string) int {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w.Code
}

func TestDevGuard(t *testing.T) {
	dev := &auth.User{Subject: "dev", Email: "dev@kthais.com", Name: "Dev User"}
	with := func(role auth.Role) directory {
		return directory{users: map[string]auth.User{"dev@kthais.com": {ID: "u1", Email: "dev@kthais.com", Role: role}}}
	}

	t.Run("no dev user: 401", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, serve(guarded(auth.NewDevGuard(nil, with(auth.RoleAdmin), "")), http.MethodGet, "/me"))
	})
	t.Run("the dev user still needs a users row", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, serve(guarded(auth.NewDevGuard(dev, directory{}, "")), http.MethodGet, "/me"))
	})
	t.Run("the dev user's role decides", func(t *testing.T) {
		r := guarded(auth.NewDevGuard(dev, with(auth.RoleViewer), ""))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/me", nil))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"ID":"u1","Subject":"dev","Email":"dev@kthais.com","Name":"Dev User","Role":"viewer"}`, w.Body.String())
		assert.Equal(t, http.StatusForbidden, serve(r, http.MethodPost, "/sync"))

		r = guarded(auth.NewDevGuard(dev, with(auth.RoleOperator), ""))
		assert.Equal(t, http.StatusAccepted, serve(r, http.MethodPost, "/sync"))
		assert.Equal(t, http.StatusForbidden, serve(r, http.MethodPost, "/admin"))

		r = guarded(auth.NewDevGuard(dev, with(auth.RoleAdmin), ""))
		assert.Equal(t, http.StatusOK, serve(r, http.MethodPost, "/admin"))
	})
	t.Run("an unknown role in the database grants nothing", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, serve(guarded(auth.NewDevGuard(dev, with("superuser"), "")), http.MethodGet, "/me"))
	})
	t.Run("outside the domain: 403", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, serve(guarded(auth.NewDevGuard(dev, with(auth.RoleAdmin), "example.org")), http.MethodGet, "/me"))
	})
	t.Run("the database failing fails closed", func(t *testing.T) {
		r := guarded(auth.NewDevGuard(dev, directory{err: errors.New("connection refused")}, ""))
		assert.Equal(t, http.StatusInternalServerError, serve(r, http.MethodGet, "/me"))
		assert.Equal(t, http.StatusInternalServerError, serve(r, http.MethodPost, "/admin"))
	})
}

func csrfRouter(publicURL string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(auth.SameOrigin(publicURL))
	r.Any("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func TestSameOrigin(t *testing.T) {
	const origin = "https://orbit.kthais.com"
	cases := []struct {
		name    string
		method  string
		headers map[string]string
		want    int
	}{
		{"GET needs nothing", http.MethodGet, nil, http.StatusOK},
		{"same-origin POST", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": origin}, http.StatusOK},
		{"origin compared without case", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": "https://ORBIT.kthais.com"}, http.StatusOK},
		{"no Origin, same-origin fetch", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		{"no custom header", http.MethodPost, map[string]string{"Origin": origin}, http.StatusForbidden},
		{"other site", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"sibling subdomain", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": "https://lucid.kthais.com"}, http.StatusForbidden},
		{"http downgrade", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": "http://orbit.kthais.com"}, http.StatusForbidden},
		{"null origin", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Origin": "null"}, http.StatusForbidden},
		{"no Origin, same-site", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"no Origin, cross-site", http.MethodPost, map[string]string{auth.CSRFHeader: "1", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"no provenance at all", http.MethodPost, map[string]string{auth.CSRFHeader: "1"}, http.StatusForbidden},
		{"DELETE is protected too", http.MethodDelete, map[string]string{"Origin": origin}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, origin+"/x", nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			csrfRouter(origin).ServeHTTP(w, req)
			assert.Equal(t, tc.want, w.Code)
		})
	}
}

func TestSameOriginLocallyUsesTheHost(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:5173/x", nil)
	req.Header.Set(auth.CSRFHeader, "1")
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	w := httptest.NewRecorder()

	csrfRouter("").ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestSecurityHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(auth.SecurityHeaders())
	r.GET("/api/x", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Empty(t, w.Header().Get("Cache-Control"), "the frontend keeps its own caching")
}
