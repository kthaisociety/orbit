package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
)

// These go through real sign-in, sessions, CSRF checks and Postgres: the whole path a browser takes.

func (a *signInApp) signInAs(email string) *browser {
	a.t.Helper()
	a.provider.Claims = map[string]any{"email": email, "sub": "sub-" + email, "name": strings.Split(email, "@")[0]}
	b := a.browser()
	b.signIn()
	require.Equal(a.t, http.StatusOK, b.get("/api/me").Code, "%s signed in", email)
	return b
}

// send is a same-origin fetch from Orbit's own page, unless headers say otherwise.
func (b *browser) send(method, path, body string, headers ...map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, orbitURL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", orbitURL)
	req.Header.Set(auth.CSRFHeader, "1")
	for _, h := range headers {
		for k, v := range h {
			if v == "" {
				req.Header.Del(k)
			} else {
				req.Header.Set(k, v)
			}
		}
	}
	return b.do(req)
}

func decodeAs[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &v), w.Body.String())
	return v
}

func userID(t *testing.T, a *signInApp, email string) string {
	t.Helper()
	var id string
	require.NoError(t, a.db.Raw("SELECT id FROM users WHERE email = ?", email).Scan(&id).Error)
	require.NotEmpty(t, id)
	return id
}

func accessApp(t *testing.T) *signInApp {
	return newSignInApp(t, nil, users{"admin@kthais.com": auth.RoleAdmin, "op@kthais.com": auth.RoleOperator, "viewer@kthais.com": auth.RoleViewer})
}

func TestOnlyAdminsReachAccessManagement(t *testing.T) {
	app := accessApp(t)
	target := userID(t, app, "viewer@kthais.com")
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/access/users", ""},
		{http.MethodPost, "/api/access/users", `{"email":"new@kthais.com","role":"admin"}`},
		{http.MethodPatch, "/api/access/users/" + target, `{"role":"admin"}`},
		{http.MethodDelete, "/api/access/users/" + target, ""},
		{http.MethodPost, "/api/access/hand-over", `{"to":"` + target + `","step_down_to":"viewer"}`},
		{http.MethodGet, "/api/access/events", ""},
	}

	signedOut := app.browser()
	for _, r := range routes {
		assert.Equal(t, http.StatusUnauthorized, signedOut.send(r.method, r.path, r.body).Code, "signed out: %s %s", r.method, r.path)
	}
	for _, email := range []string{"op@kthais.com", "viewer@kthais.com"} {
		b := app.signInAs(email)
		for _, r := range routes {
			assert.Equal(t, http.StatusForbidden, b.send(r.method, r.path, r.body).Code, "%s: %s %s", email, r.method, r.path)
		}
	}
	var n int64
	require.NoError(t, app.db.Raw("SELECT count(*) FROM access_events").Scan(&n).Error)
	assert.Zero(t, n, "nothing changed")
}

func TestAnAdminManagesAccess(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")

	list := decodeAs[[]access.User](t, admin.get("/api/access/users"))
	require.Len(t, list, 3)
	assert.Equal(t, "admin@kthais.com", list[0].Email, "by email")
	assert.NotNil(t, list[0].LastSignInAt, "signed in just now")

	w := admin.send(http.MethodPost, "/api/access/users", `{"email":"New.Person@KTHAIS.com","role":"viewer"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	added := decodeAs[access.User](t, w)
	assert.Equal(t, "new.person@kthais.com", added.Email)
	assert.Equal(t, "admin@kthais.com", added.AddedBy)

	assert.Equal(t, http.StatusConflict, admin.send(http.MethodPost, "/api/access/users", `{"email":"new.person@kthais.com","role":"viewer"}`).Code)

	w = admin.send(http.MethodPatch, "/api/access/users/"+added.ID, `{"role":"operator"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, auth.RoleOperator, decodeAs[access.User](t, w).Role)

	// Pre-added, they can now sign in, with the role given.
	newcomer := app.signInAs("new.person@kthais.com")
	assert.Equal(t, "operator", decodeAs[map[string]any](t, newcomer.get("/api/me"))["role"])

	require.Equal(t, http.StatusNoContent, admin.send(http.MethodDelete, "/api/access/users/"+added.ID, "").Code)
	assert.Equal(t, http.StatusUnauthorized, newcomer.get("/api/me").Code, "removed: signed out at once")
	assert.Equal(t, http.StatusNotFound, admin.send(http.MethodDelete, "/api/access/users/"+added.ID, "").Code)

	events := decodeAs[[]access.Event](t, admin.get("/api/access/events?limit=10"))
	require.Len(t, events, 3)
	assert.Equal(t, access.ActionUserRemoved, events[0].Action)
	assert.Equal(t, "admin@kthais.com", events[0].Actor)
}

func TestARemovedUserAddedBackMustSignInAgain(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	viewer := app.signInAs("viewer@kthais.com")
	id := userID(t, app, "viewer@kthais.com")

	require.Equal(t, http.StatusNoContent, admin.send(http.MethodDelete, "/api/access/users/"+id, "").Code)
	require.Equal(t, http.StatusCreated, admin.send(http.MethodPost, "/api/access/users", `{"email":"viewer@kthais.com","role":"admin"}`).Code)

	assert.Equal(t, http.StatusUnauthorized, viewer.get("/api/me").Code, "the old session doesn't come back, let alone as admin")
}

func TestAdminsCantChangeOrRemoveThemselves(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	me := userID(t, app, "admin@kthais.com")

	w := admin.send(http.MethodPatch, "/api/access/users/"+me, `{"role":"viewer"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "hand admin over")
	assert.Equal(t, http.StatusBadRequest, admin.send(http.MethodDelete, "/api/access/users/"+me, "").Code)
	assert.Equal(t, "admin", decodeAs[map[string]any](t, admin.get("/api/me"))["role"])
}

func TestAnAdminHandsOverInTheApp(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	op := app.signInAs("op@kthais.com")

	w := admin.send(http.MethodPost, "/api/access/hand-over", `{"to":"`+userID(t, app, "op@kthais.com")+`","step_down_to":"operator"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, auth.RoleOperator, decodeAs[access.User](t, w).Role)
	assert.Equal(t, "operator", decodeAs[map[string]any](t, admin.get("/api/me"))["role"], "the very next request")
	assert.Equal(t, http.StatusForbidden, admin.get("/api/access/users").Code)
	assert.Equal(t, http.StatusOK, op.get("/api/access/users").Code, "the new admin")
}

func TestAccessRequestsAreStrict(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	viewer := userID(t, app, "viewer@kthais.com")

	for name, tc := range map[string]struct {
		method, path, body string
		headers            map[string]string
		status             int
	}{
		"unknown field":         {http.MethodPost, "/api/access/users", `{"email":"x@kthais.com","role":"viewer","added_by":"cli"}`, nil, http.StatusBadRequest},
		"unknown patch field":   {http.MethodPatch, "/api/access/users/" + viewer, `{"role":"viewer","email":"evil@kthais.com"}`, nil, http.StatusBadRequest},
		"missing role":          {http.MethodPost, "/api/access/users", `{"email":"x@kthais.com"}`, nil, http.StatusBadRequest},
		"null role":             {http.MethodPatch, "/api/access/users/" + viewer, `{"role":null}`, nil, http.StatusBadRequest},
		"unknown role":          {http.MethodPatch, "/api/access/users/" + viewer, `{"role":"owner"}`, nil, http.StatusBadRequest},
		"wrong type":            {http.MethodPost, "/api/access/users", `{"email":["x@kthais.com"],"role":"viewer"}`, nil, http.StatusBadRequest},
		"two objects":           {http.MethodPost, "/api/access/users", `{"email":"x@kthais.com","role":"viewer"}{"email":"y@kthais.com","role":"admin"}`, nil, http.StatusBadRequest},
		"not an object":         {http.MethodPost, "/api/access/users", `"x@kthais.com"`, nil, http.StatusBadRequest},
		"empty body":            {http.MethodPost, "/api/access/users", ``, nil, http.StatusBadRequest},
		"too large":             {http.MethodPost, "/api/access/users", `{"email":"` + strings.Repeat("a", 5000) + `@kthais.com","role":"viewer"}`, nil, http.StatusBadRequest},
		"not JSON":              {http.MethodPost, "/api/access/users", `email=x@kthais.com&role=admin`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		"outside the domain":    {http.MethodPost, "/api/access/users", `{"email":"x@gmail.com","role":"viewer"}`, nil, http.StatusBadRequest},
		"not an address":        {http.MethodPost, "/api/access/users", `{"email":"Someone <x@kthais.com>","role":"viewer"}`, nil, http.StatusBadRequest},
		"query on a write":      {http.MethodPost, "/api/access/users?role=admin", `{"email":"x@kthais.com","role":"viewer"}`, nil, http.StatusBadRequest},
		"bad id":                {http.MethodPatch, "/api/access/users/1%20OR%201=1", `{"role":"viewer"}`, nil, http.StatusNotFound},
		"hand over to admin":    {http.MethodPost, "/api/access/hand-over", `{"to":"` + viewer + `","step_down_to":"admin"}`, nil, http.StatusBadRequest},
		"hand over, extra":      {http.MethodPost, "/api/access/hand-over", `{"to":"` + viewer + `","step_down_to":"viewer","force":true}`, nil, http.StatusBadRequest},
		"events, unknown param": {http.MethodGet, "/api/access/events?actor=admin@kthais.com", "", nil, http.StatusBadRequest},
		"events, limit too big": {http.MethodGet, "/api/access/events?limit=100000", "", nil, http.StatusBadRequest},
		"events, limit twice":   {http.MethodGet, "/api/access/events?limit=1&limit=2", "", nil, http.StatusBadRequest},
		"users, a query":        {http.MethodGet, "/api/access/users?all=1", "", nil, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			w := admin.send(tc.method, tc.path, tc.body, tc.headers)
			assert.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}
	var n int64
	require.NoError(t, app.db.Raw("SELECT count(*) FROM access_events").Scan(&n).Error)
	assert.Zero(t, n, "nothing changed")
	assert.Equal(t, auth.RoleViewer, decodeAs[[]access.User](t, admin.get("/api/access/users"))[2].Role)
}

func TestAccessChangesAreProtectedFromOtherSites(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	viewer := userID(t, app, "viewer@kthais.com")

	for name, h := range map[string]map[string]string{
		"no custom header":        {auth.CSRFHeader: ""},
		"other site":              {"Origin": "https://evil.example"},
		"sibling kthais.com site": {"Origin": "https://lucid.kthais.com"},
		"no provenance":           {"Origin": ""},
		"cross-site fetch":        {"Origin": "", "Sec-Fetch-Site": "cross-site"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, r := range []struct{ method, path, body string }{
				{http.MethodPost, "/api/access/users", `{"email":"evil@kthais.com","role":"admin"}`},
				{http.MethodPatch, "/api/access/users/" + viewer, `{"role":"admin"}`},
				{http.MethodDelete, "/api/access/users/" + viewer, ""},
				{http.MethodPost, "/api/access/hand-over", `{"to":"` + viewer + `","step_down_to":"viewer"}`},
			} {
				assert.Equal(t, http.StatusForbidden, admin.send(r.method, r.path, r.body, h).Code, "%s %s", r.method, r.path)
			}
		})
	}
	assert.Len(t, decodeAs[[]access.User](t, admin.get("/api/access/users")), 3)
	assert.Equal(t, "admin", decodeAs[map[string]any](t, admin.get("/api/me"))["role"])
}

func TestAccessErrorsDoNotLeakDetail(t *testing.T) {
	app := accessApp(t)
	admin := app.signInAs("admin@kthais.com")
	// Break the audit log, so the change fails inside its transaction.
	require.NoError(t, app.db.Exec("ALTER TABLE access_events RENAME TO access_events_gone").Error)

	w := admin.send(http.MethodPost, "/api/access/users", `{"email":"x@kthais.com","role":"viewer"}`)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"changing access failed"}`, w.Body.String())
	var n int64
	require.NoError(t, app.db.Raw("SELECT count(*) FROM users WHERE email = 'x@kthais.com'").Scan(&n).Error)
	assert.Zero(t, n, "no change without its audit event")
}
