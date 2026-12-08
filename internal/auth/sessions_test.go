package auth_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/growth-portal/internal/auth"
	"github.com/kthaisociety/growth-portal/internal/database/databasetest"
)

func newSessions(t *testing.T, db *gorm.DB, seed string) *auth.Sessions {
	t.Helper()
	key := []byte((seed + strings.Repeat("-", 32))[:32])
	s, err := auth.NewSessions(db, publicURL, key, "google https://accounts.google.com test-client")
	require.NoError(t, err)
	return s
}

func start(t *testing.T, s *auth.Sessions, r *http.Request, sess auth.Session) *http.Cookie {
	t.Helper()
	w := httptest.NewRecorder()
	require.NoError(t, s.Start(w, r, sess))
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	return cookies[0]
}

func withCookie(c *http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, publicURL+"/api/me", nil)
	if c != nil {
		r.AddCookie(c)
	}
	return r
}

var alice = auth.Session{Subject: "u-alice", Email: "alice@kthais.com", Name: "Alice", IDToken: "header.payload-with-alice@kthais.com.signature"}

func TestSessionLifecycle(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")

	c := start(t, s, withCookie(nil), alice)

	assert.Equal(t, "__Host-orbit_session", c.Name)
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.Equal(t, "/", c.Path)
	assert.Empty(t, c.Domain, "host-only")
	assert.Equal(t, int(auth.SessionTTL.Seconds()), c.MaxAge)

	got, err := s.Lookup(withCookie(c))
	require.NoError(t, err)
	assert.Equal(t, alice.Email, got.Email)
	assert.Equal(t, alice.IDToken, got.IDToken)

	w := httptest.NewRecorder()
	ended, err := s.End(w, withCookie(c))
	require.NoError(t, err)
	require.NotNil(t, ended)
	assert.Equal(t, alice.IDToken, ended.IDToken, "logout gets the hint for identity")
	assert.Negative(t, w.Result().Cookies()[0].MaxAge, "the cookie is cleared")

	_, err = s.Lookup(withCookie(c))
	assert.Error(t, err, "the old cookie no longer signs in")
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	assert.Zero(t, n)
}

func TestSessionStoresOnlyHashesAndCiphertext(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, withCookie(nil), alice)

	var row struct {
		TokenHash []byte
		IDToken   []byte
	}
	require.NoError(t, db.Raw("SELECT token_hash, id_token FROM sessions").Scan(&row).Error)

	assert.Len(t, row.TokenHash, 32)
	assert.NotContains(t, string(row.TokenHash), c.Value)
	assert.NotEmpty(t, row.IDToken)
	assert.False(t, bytes.Contains(row.IDToken, []byte("alice@kthais.com")), "the ID token is encrypted at rest")
}

func TestSessionExpires(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, withCookie(nil), alice)

	s.SetNow(func() time.Time { return time.Now().Add(auth.SessionTTL + time.Minute) })

	_, err := s.Lookup(withCookie(c))
	assert.Error(t, err)
}

func TestSigningInAgainReplacesTheBrowsersSession(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	first := start(t, s, withCookie(nil), alice)

	second := start(t, s, withCookie(first), auth.Session{Subject: "u-bob", Email: "bob@kthais.com"})

	_, err := s.Lookup(withCookie(first))
	assert.Error(t, err, "no session fixation: the first token is gone")
	got, err := s.Lookup(withCookie(second))
	require.NoError(t, err)
	assert.Equal(t, "bob@kthais.com", got.Email)
}

func TestForgedSessionCookies(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	start(t, s, withCookie(nil), alice)

	for name, c := range map[string]*http.Cookie{
		"random token":            {Name: "__Host-orbit_session", Value: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		"too short":               {Name: "__Host-orbit_session", Value: "abc"},
		"not base64":              {Name: "__Host-orbit_session", Value: "%%%"},
		"without the host prefix": {Name: "orbit_session", Value: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Lookup(withCookie(c))
			assert.Error(t, err)
		})
	}
}

func TestSessionKeyMustBe32Bytes(t *testing.T) {
	for _, n := range []int{0, 16, 31, 33, 64} {
		_, err := auth.NewSessions(nil, publicURL, make([]byte, n), "google")
		assert.Error(t, err, "%d bytes", n)
	}
}

func TestANewKeyKeepsSessionsButLosesTheHint(t *testing.T) {
	db := databasetest.Open(t)
	c := start(t, newSessions(t, db, "old secret"), withCookie(nil), alice)

	got, err := newSessions(t, db, "rotated secret").Lookup(withCookie(c))

	require.NoError(t, err)
	assert.Equal(t, alice.Email, got.Email)
	assert.Empty(t, got.IDToken)
}

func TestEndWithoutASession(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")

	ended, err := s.End(httptest.NewRecorder(), withCookie(nil))

	assert.NoError(t, err)
	assert.Nil(t, ended)
}

func TestSwitchingProviderOrClientEndsSessions(t *testing.T) {
	db := databasetest.Open(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	google, err := auth.NewSessions(db, publicURL, key, "google https://accounts.google.com client-a")
	require.NoError(t, err)
	c := start(t, google, withCookie(nil), alice)

	for name, provider := range map[string]string{
		"to identity-service": "identity-service https://identity.kthais.com orbit",
		"to a new client":     "google https://accounts.google.com client-b",
	} {
		t.Run(name, func(t *testing.T) {
			other, err := auth.NewSessions(db, publicURL, key, provider)
			require.NoError(t, err)
			_, err = other.Lookup(withCookie(c))
			assert.Error(t, err, "a session made with another provider or client isn't accepted")
		})
	}
	_, err = google.Lookup(withCookie(c))
	assert.NoError(t, err, "the same provider and client still accept it")
}

func TestSessionsFromBeforeProvidersWereRecordedEnd(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, withCookie(nil), alice)
	require.NoError(t, db.Exec("UPDATE sessions SET provider = ''").Error)

	_, err := s.Lookup(withCookie(c))

	assert.Error(t, err)
}

func TestSessionsNeedAProvider(t *testing.T) {
	_, err := auth.NewSessions(nil, publicURL, []byte("0123456789abcdef0123456789abcdef"), "")
	assert.Error(t, err)
}
