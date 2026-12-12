package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/auth/authtest"
	"github.com/kthaisociety/orbit/internal/database/databasetest"
)

const orbitURL = "https://orbit.test"

type signInApp struct {
	t        *testing.T
	router   *gin.Engine
	provider *authtest.Provider
	db       *gorm.DB
}

// users are who an admin has given access, by email.
type users map[string]auth.Role

func newSignInApp(t *testing.T, db *gorm.DB, u users) *signInApp {
	return newProviderApp(t, db, u, auth.ProviderIdentity, "")
}

func newProviderApp(t *testing.T, db *gorm.DB, u users, provider, domain string) *signInApp {
	t.Helper()
	p := authtest.NewProvider(t)
	p.Google = provider == auth.ProviderGoogle
	return newAppWith(t, db, u, provider, domain, p)
}

// signInDomain is SIGN_IN_DOMAIN in these apps.
const signInDomain = "kthais.com"

// newAppWith reuses provider p, so the app is the same provider and client as before: a redeploy.
func newAppWith(t *testing.T, db *gorm.DB, u users, provider, domain string, p *authtest.Provider) *signInApp {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if db == nil {
		db = databasetest.Open(t)
	}
	for email, role := range u {
		require.NoError(t, db.Exec("INSERT INTO users (email, role, added_by) VALUES (?, ?, 'test') ON CONFLICT (email) DO UPDATE SET role = EXCLUDED.role", email, role).Error)
	}
	cfg := auth.OIDCConfig{Provider: provider, Issuer: p.URL, ClientID: authtest.ClientID, ClientSecret: authtest.ClientSecret,
		Key: authtest.Key, PublicURL: orbitURL, HostedDomain: domain}
	sessions, err := auth.NewSessions(db, orbitURL, authtest.Key, cfg.SessionKey())
	require.NoError(t, err)
	oidc := auth.NewOIDC(cfg)
	r := NewRouter(Deps{
		Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
		Guard: auth.NewGuard(sessions, signInDomain), OIDC: oidc, PublicURL: orbitURL, Access: access.NewStore(db, signInDomain),
	})
	return &signInApp{t: t, router: r, provider: p, db: db}
}

type browser struct {
	app     *signInApp
	cookies map[string]*http.Cookie
}

func (a *signInApp) browser() *browser { return &browser{app: a, cookies: map[string]*http.Cookie{}} }

func (b *browser) do(req *http.Request) *httptest.ResponseRecorder {
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	b.app.router.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c
		}
	}
	return w
}

func (b *browser) get(path string) *httptest.ResponseRecorder {
	return b.do(httptest.NewRequest(http.MethodGet, orbitURL+path, nil))
}

func (b *browser) post(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, orbitURL+path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", orbitURL)
	req.Header.Set(auth.CSRFHeader, "1")
	return b.do(req)
}

func (b *browser) signIn() *httptest.ResponseRecorder {
	b.app.t.Helper()
	w := b.get("/auth/login")
	require.Equal(b.app.t, http.StatusFound, w.Code)
	q := b.app.provider.Authorize(w.Header().Get("Location"))
	return b.get("/auth/callback?" + q.Encode())
}

func (b *browser) notice() string {
	if c, ok := b.cookies["orbit_sign_in_notice"]; ok {
		return c.Value
	}
	return ""
}

var allowMember = users{"member@kthais.com": auth.RoleViewer}

func TestSignInThroughIdentity(t *testing.T) {
	app := newSignInApp(t, nil, users{"member@kthais.com": auth.RoleOperator})
	b := app.browser()

	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code, "signed out first")

	w := b.signIn()

	require.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/", w.Header().Get("Location"))
	assert.Contains(t, b.cookies, "__Host-orbit_session")
	assert.Empty(t, b.notice())
	me := b.get("/api/me")
	require.Equal(t, http.StatusOK, me.Code)
	assertMe(t, me, "member@kthais.com", auth.RoleOperator)
	assert.Equal(t, http.StatusOK, b.get("/api/community/demographics").Code)
}

// assertMe checks /api/me's answer: who, their role, and what it lets them do.
func assertMe(t *testing.T, w *httptest.ResponseRecorder, email string, role auth.Role) {
	t.Helper()
	var me struct {
		ID, Sub, Email, Name, Role string
		CanSync                    bool `json:"can_sync"`
		CanManageAccess            bool `json:"can_manage_access"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &me))
	assert.NotEmpty(t, me.ID)
	assert.Equal(t, "user-1", me.Sub)
	assert.Equal(t, email, me.Email)
	assert.Equal(t, string(role), me.Role)
	assert.Equal(t, role != auth.RoleViewer, me.CanSync)
	assert.Equal(t, role == auth.RoleAdmin, me.CanManageAccess)
}

func TestSignInWithoutAccess(t *testing.T) {
	app := newSignInApp(t, nil, users{"someone.else@kthais.com": auth.RoleAdmin})
	b := app.browser()

	w := b.signIn()

	require.Equal(t, http.StatusFound, w.Code)
	to, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/end_session", to.Path, "identity's session ends too, so another account can be picked")
	assert.NotEmpty(t, to.Query().Get("id_token_hint"))
	assert.NotContains(t, b.cookies, "__Host-orbit_session", "no session for a refused account")
	assert.Equal(t, "not-allowed", b.notice())
	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code)
	var n int64
	require.NoError(t, app.db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	assert.Zero(t, n)
}

func TestSignInWithNoUsersLetsNobodyIn(t *testing.T) {
	b := newSignInApp(t, nil, nil).browser()

	b.signIn()

	assert.Equal(t, "not-allowed", b.notice())
	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code)
}

func TestSignInOutsideTheOrganisationDomain(t *testing.T) {
	// Even with a row for them (the store wouldn't add one; the database is checked anyway).
	app := newSignInApp(t, nil, users{"member@gmail.com": auth.RoleAdmin})
	app.provider.Claims = map[string]any{"email": "member@gmail.com"}
	b := app.browser()

	b.signIn()

	assert.Equal(t, "not-allowed", b.notice())
	assert.NotContains(t, b.cookies, "__Host-orbit_session")
}

func TestSignInWithAnUnverifiedEmail(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	app.provider.Claims = map[string]any{"email_verified": false}
	b := app.browser()

	w := b.signIn()

	assert.Equal(t, "/", w.Header().Get("Location"))
	assert.Equal(t, "unverified", b.notice())
	assert.NotContains(t, b.cookies, "__Host-orbit_session")
}

func TestFailedSignInsSayOnlyFailed(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	app.provider.SignWith = authtest.OtherKey(t)
	b := app.browser()

	w := b.signIn()

	assert.Equal(t, "/", w.Header().Get("Location"))
	assert.Equal(t, "failed", b.notice())
	assert.NotContains(t, w.Body.String(), "verifying", "no internal detail reaches the browser")
}

func TestRemovingSomeoneEndsTheirAccessAtOnce(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	b := app.browser()
	b.signIn()
	require.Equal(t, http.StatusOK, b.get("/api/me").Code)

	require.NoError(t, app.db.Exec("DELETE FROM users WHERE email = 'member@kthais.com'").Error)

	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code, "their session went with them")
	assert.Equal(t, http.StatusUnauthorized, b.get("/api/community/demographics").Code)
}

func TestARoleChangeAppliesToTheNextRequest(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	b := app.browser()
	b.signIn()
	assertMe(t, b.get("/api/me"), "member@kthais.com", auth.RoleViewer)

	require.NoError(t, app.db.Exec("UPDATE users SET role = 'admin' WHERE email = 'member@kthais.com'").Error)
	assertMe(t, b.get("/api/me"), "member@kthais.com", auth.RoleAdmin)

	require.NoError(t, app.db.Exec("UPDATE users SET role = 'viewer' WHERE email = 'member@kthais.com'").Error)
	assertMe(t, b.get("/api/me"), "member@kthais.com", auth.RoleViewer)
	assert.Equal(t, http.StatusForbidden, b.get("/api/access/users").Code)
}

func TestTheDatabaseFailingFailsClosed(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	b := app.browser()
	b.signIn()
	require.NoError(t, app.db.Exec("ALTER TABLE users RENAME TO users_gone").Error)

	w := b.get("/api/me")

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "users_gone", "no database detail reaches the browser")
}

func TestSignOut(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	b := app.browser()
	b.signIn()
	cookie := *b.cookies["__Host-orbit_session"]

	w := b.post("/auth/logout")

	require.Equal(t, http.StatusOK, w.Code)
	var body struct{ Redirect string }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	to, err := url.Parse(body.Redirect)
	require.NoError(t, err)
	assert.Equal(t, "/end_session", to.Path)
	assert.NotEmpty(t, to.Query().Get("id_token_hint"), "identity requires the hint to end its own session")
	assert.Equal(t, orbitURL+"/", to.Query().Get("post_logout_redirect_uri"))
	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code)

	replay := httptest.NewRequest(http.MethodGet, orbitURL+"/api/me", nil)
	replay.AddCookie(&cookie)
	rw := httptest.NewRecorder()
	app.router.ServeHTTP(rw, replay)
	assert.Equal(t, http.StatusUnauthorized, rw.Code)
}

func TestSignOutIsProtectedFromOtherSites(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	b := app.browser()
	b.signIn()

	for name, req := range map[string]*http.Request{
		"GET":                     httptest.NewRequest(http.MethodGet, orbitURL+"/auth/logout", nil),
		"form post from evil":     withHeaders(http.MethodPost, "/auth/logout", map[string]string{"Origin": "https://evil.example", "Content-Type": "application/x-www-form-urlencoded"}),
		"fetch without header":    withHeaders(http.MethodPost, "/auth/logout", map[string]string{"Origin": orbitURL}),
		"header from other site":  withHeaders(http.MethodPost, "/auth/logout", map[string]string{"Origin": "https://evil.example", auth.CSRFHeader: "1"}),
		"no provenance":           withHeaders(http.MethodPost, "/auth/logout", map[string]string{auth.CSRFHeader: "1"}),
		"sibling kthais.com site": withHeaders(http.MethodPost, "/auth/logout", map[string]string{"Origin": "https://lucid.kthais.com", auth.CSRFHeader: "1"}),
	} {
		t.Run(name, func(t *testing.T) {
			w := b.do(req)
			assert.NotEqual(t, http.StatusOK, w.Code)
			assert.Equal(t, http.StatusOK, b.get("/api/me").Code, "still signed in")
		})
	}
}

func withHeaders(method, path string, h map[string]string) *http.Request {
	req := httptest.NewRequest(method, orbitURL+path, nil)
	for k, v := range h {
		req.Header.Set(k, v)
	}
	return req
}

func TestAuthResponsesAreNotCached(t *testing.T) {
	b := newSignInApp(t, nil, allowMember).browser()

	assert.Equal(t, "no-store", b.get("/auth/login").Header().Get("Cache-Control"))
	assert.Equal(t, "no-store", b.get("/api/me").Header().Get("Cache-Control"))
}

func TestGoogleSignInThroughOrbit(t *testing.T) {
	app := newProviderApp(t, nil, users{"member@kthais.com": auth.RoleOperator}, auth.ProviderGoogle, "kthais.com")
	app.provider.Claims = map[string]any{"hd": "kthais.com"}
	b := app.browser()

	w := b.signIn()

	require.Equal(t, "/", w.Header().Get("Location"))
	me := b.get("/api/me")
	require.Equal(t, http.StatusOK, me.Code)
	assertMe(t, me, "member@kthais.com", auth.RoleOperator)
	var stored bool
	require.NoError(t, app.db.Raw("SELECT id_token IS NOT NULL FROM sessions").Scan(&stored).Error)
	assert.False(t, stored, "no ID token stored with Google: logout doesn't use one")
}

func TestGoogleAccountOutsideTheWorkspace(t *testing.T) {
	app := newProviderApp(t, nil, users{"member@gmail.com": auth.RoleViewer}, auth.ProviderGoogle, "kthais.com")
	app.provider.Claims = map[string]any{"email": "member@gmail.com"}
	b := app.browser()

	w := b.signIn()

	assert.Equal(t, "/", w.Header().Get("Location"))
	assert.Equal(t, "domain", b.notice())
	assert.NotContains(t, b.cookies, "__Host-orbit_session")
}

func TestGoogleWithoutAccessGoesBackToTheSignInPage(t *testing.T) {
	app := newProviderApp(t, nil, users{"someone.else@kthais.com": auth.RoleViewer}, auth.ProviderGoogle, "kthais.com")
	app.provider.Claims = map[string]any{"hd": "kthais.com"}
	b := app.browser()

	w := b.signIn()

	assert.Equal(t, "/", w.Header().Get("Location"), "no logout endpoint to visit: the account picker lets them choose another")
	assert.Equal(t, "not-allowed", b.notice())
	assert.NotContains(t, b.cookies, "__Host-orbit_session")
}

func TestGoogleSignOut(t *testing.T) {
	app := newProviderApp(t, nil, allowMember, auth.ProviderGoogle, "kthais.com")
	app.provider.Claims = map[string]any{"hd": "kthais.com"}
	b := app.browser()
	b.signIn()

	w := b.post("/auth/logout")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"redirect":"/"}`, w.Body.String(), "Orbit's session ends; Google's isn't Orbit's to end")
	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code)
	assert.Equal(t, http.StatusForbidden, b.do(withHeaders(http.MethodPost, "/auth/logout", map[string]string{"Origin": "https://evil.example", auth.CSRFHeader: "1"})).Code)
}

func TestSwitchingProviderSignsEveryoneOut(t *testing.T) {
	db := databasetest.Open(t)
	google := newProviderApp(t, db, allowMember, auth.ProviderGoogle, "kthais.com")
	google.provider.Claims = map[string]any{"hd": "kthais.com"}
	b := google.browser()
	b.signIn()
	require.Equal(t, http.StatusOK, b.get("/api/me").Code)

	// The next deploy signs in with identity-service instead, same database.
	b.app = newProviderApp(t, db, allowMember, auth.ProviderIdentity, "")

	assert.Equal(t, http.StatusUnauthorized, b.get("/api/me").Code)
}

func TestProviderEndpoint(t *testing.T) {
	for _, tc := range []struct{ provider, domain, want string }{
		{auth.ProviderGoogle, "kthais.com", `{"provider":"google","domain":"kthais.com"}`},
		{auth.ProviderGoogle, "", `{"provider":"google"}`},
		{auth.ProviderIdentity, "", `{"provider":"identity-service"}`},
	} {
		b := newProviderApp(t, nil, allowMember, tc.provider, tc.domain).browser()
		w := b.get("/auth/provider")
		require.Equal(t, http.StatusOK, w.Code)
		assert.JSONEq(t, tc.want, w.Body.String())
	}
	assert.JSONEq(t, `{"provider":"dev"}`, get(newTestRouter(fakeMembers{}, builtUI), "/auth/provider").Body.String())
}

func TestAnotherAccountForTheSameEmailIsRefused(t *testing.T) {
	app := newSignInApp(t, nil, allowMember)
	first := app.browser()
	first.signIn()
	require.Equal(t, http.StatusOK, first.get("/api/me").Code)

	app.provider.Claims = map[string]any{"sub": "user-2"}
	b := app.browser()
	b.signIn()

	assert.Equal(t, "not-allowed", b.notice())
	assert.NotContains(t, b.cookies, "__Host-orbit_session")
	assert.Equal(t, http.StatusOK, first.get("/api/me").Code, "the bound account is unaffected")
}
