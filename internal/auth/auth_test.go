package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/kthaisociety/growth-portal/internal/auth"
)

func TestPolicyFailsClosed(t *testing.T) {
	empty := auth.NewPolicy(nil, nil, "")
	assert.False(t, empty.Allows("anyone@kthais.com"), "an empty allowlist lets nobody in")
	assert.False(t, empty.CanSync("anyone@kthais.com"))
	assert.False(t, empty.Allows(""))
}

func TestPolicyAllowlists(t *testing.T) {
	p := auth.NewPolicy([]string{"Viewer@KTHAIS.com", "syncer@kthais.com"}, []string{"syncer@kthais.com", "outsider@kthais.com"}, "")

	assert.True(t, p.Allows("viewer@kthais.com"), "compared lowercased")
	assert.True(t, p.Allows(" VIEWER@kthais.com "))
	assert.False(t, p.CanSync("viewer@kthais.com"))
	assert.True(t, p.CanSync("syncer@kthais.com"))
	assert.False(t, p.Allows("stranger@kthais.com"))
	assert.False(t, p.CanSync("outsider@kthais.com"), "sync needs access too")
	assert.False(t, p.Allows("viewer@kthais.com.evil.example"))
}

func TestPolicyDomain(t *testing.T) {
	p := auth.NewPolicy([]string{"member@kthais.com", "member@gmail.com"}, nil, "kthais.com")

	assert.True(t, p.Allows("member@kthais.com"))
	assert.False(t, p.Allows("member@gmail.com"), "listed, but outside the organisation's domain")
	assert.False(t, auth.NewPolicy([]string{"a@notkthais.com"}, nil, "kthais.com").Allows("a@notkthais.com"))
}

func guarded(g *auth.Guard) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/me", g.RequireUser(), func(c *gin.Context) { c.JSON(http.StatusOK, auth.Current(c)) })
	r.POST("/sync", g.RequireUser(), auth.RequireSync(), func(c *gin.Context) { c.Status(http.StatusAccepted) })
	return r
}

func TestDevGuard(t *testing.T) {
	dev := &auth.User{Subject: "dev", Email: "dev@kthais.com"}
	allowed := auth.NewPolicy([]string{"dev@kthais.com"}, nil, "")

	t.Run("no dev user: 401", func(t *testing.T) {
		w := httptest.NewRecorder()
		guarded(auth.NewDevGuard(nil, allowed)).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/me", nil))
		assert.Equal(t, http.StatusUnauthorized, w.Code)
	})
	t.Run("dev user still needs the allowlist", func(t *testing.T) {
		w := httptest.NewRecorder()
		guarded(auth.NewDevGuard(dev, auth.NewPolicy(nil, nil, ""))).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/me", nil))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
	t.Run("allowed dev user, without sync", func(t *testing.T) {
		r := guarded(auth.NewDevGuard(dev, allowed))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/me", nil))
		assert.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, `{"sub":"dev","email":"dev@kthais.com","name":"","can_sync":false}`, w.Body.String())

		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/sync", nil))
		assert.Equal(t, http.StatusForbidden, w.Code)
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
