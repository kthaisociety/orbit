package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
)

// Every API route, found from the router itself, so a route added later without the guard fails here.
// Public: health only. Everything else answers 401 to a direct request with no session, before any
// handler runs (the store here has no database, so reaching a handler would panic).
func TestEveryAPIRouteNeedsSignIn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
		Guard: auth.NewDevGuard(nil, directory{}, ""), PublicURL: orbitURL, Sync: &fakeSync{}, Access: access.NewStore(nil, "")})

	checked := 0
	for _, route := range r.Routes() {
		if !strings.HasPrefix(route.Path, "/api/") || route.Path == "/api/health" {
			continue
		}
		path := strings.ReplaceAll(route.Path, ":id", "00000000-0000-4000-8000-000000000001")
		req := httptest.NewRequest(route.Method, orbitURL+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", orbitURL)
		req.Header.Set(auth.CSRFHeader, "1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code, "%s %s", route.Method, route.Path)
		checked++
	}
	assert.GreaterOrEqual(t, checked, 10, "the access, sync, me and demographics routes")
}

// The role each API route needs, for each role: what a direct request gets, past the frontend. Handlers
// aren't reached by those refused, so the stores need no database here.
func TestRoleBoundariesForDirectRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	needs := map[string]auth.Role{
		"GET /api/me": auth.RoleViewer, "GET /api/community/demographics": auth.RoleViewer,
		"GET /api/community/sync": auth.RoleViewer, "POST /api/community/sync": auth.RoleOperator,
		"GET /api/access/users": auth.RoleAdmin, "POST /api/access/users": auth.RoleAdmin,
		"PATCH /api/access/users/:id": auth.RoleAdmin, "DELETE /api/access/users/:id": auth.RoleAdmin,
		"POST /api/access/hand-over": auth.RoleAdmin, "GET /api/access/events": auth.RoleAdmin,
	}
	for _, role := range auth.Roles {
		r := NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
			Guard: auth.NewDevGuard(devUser, directory{devUser.Email: role}, ""), PublicURL: orbitURL, Sync: &fakeSync{},
			Access: access.NewStore(nil, "")})
		seen := 0
		for _, route := range r.Routes() {
			if !strings.HasPrefix(route.Path, "/api/") || route.Path == "/api/health" {
				continue
			}
			key := route.Method + " " + route.Path
			min, ok := needs[key]
			if !assert.True(t, ok, "%s has no expected role in this test: add it", key) {
				continue
			}
			seen++
			if role.AtLeast(min) {
				continue // allowed: the handler tests cover what it does
			}
			req := httptest.NewRequest(route.Method, orbitURL+strings.ReplaceAll(route.Path, ":id", "00000000-0000-4000-8000-000000000001"), strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", orbitURL)
			req.Header.Set(auth.CSRFHeader, "1")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, http.StatusForbidden, w.Code, "%s as %s", key, role)
		}
		assert.Equal(t, len(needs), seen, "every listed route exists")
	}
}
