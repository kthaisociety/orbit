package auth_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/database"
	"github.com/kthaisociety/orbit/internal/database/databasetest"
)

func newSessions(t *testing.T, db *gorm.DB, seed string) *auth.Sessions {
	t.Helper()
	key := []byte((seed + strings.Repeat("-", 32))[:32])
	s, err := auth.NewSessions(db, publicURL, key, "google https://accounts.google.com test-client")
	require.NoError(t, err)
	return s
}

// addUser gives email access, as an admin would on the Access page.
func addUser(t *testing.T, db *gorm.DB, email string, role auth.Role) {
	t.Helper()
	require.NoError(t, db.Exec("INSERT INTO users (email, role, added_by) VALUES (?, ?, 'test') ON CONFLICT (email) DO NOTHING", email, role).Error)
}

// start signs sess in, adding its user first if they're not in the users table yet.
func start(t *testing.T, s *auth.Sessions, db *gorm.DB, r *http.Request, sess auth.Session) *http.Cookie {
	t.Helper()
	addUser(t, db, sess.Email, auth.RoleViewer)
	w := httptest.NewRecorder()
	_, err := s.Start(w, r, sess)
	require.NoError(t, err)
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

	c := start(t, s, db, withCookie(nil), alice)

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
	c := start(t, s, db, withCookie(nil), alice)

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
	c := start(t, s, db, withCookie(nil), alice)

	s.SetNow(func() time.Time { return time.Now().Add(auth.SessionTTL + time.Minute) })

	_, err := s.Lookup(withCookie(c))
	assert.Error(t, err)
}

func TestSigningInAgainReplacesTheBrowsersSession(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	first := start(t, s, db, withCookie(nil), alice)

	second := start(t, s, db, withCookie(first), auth.Session{Subject: "u-bob", Email: "bob@kthais.com"})

	_, err := s.Lookup(withCookie(first))
	assert.Error(t, err, "no session fixation: the first token is gone")
	got, err := s.Lookup(withCookie(second))
	require.NoError(t, err)
	assert.Equal(t, "bob@kthais.com", got.Email)
}

func TestForgedSessionCookies(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	start(t, s, db, withCookie(nil), alice)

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
	c := start(t, newSessions(t, db, "old secret"), db, withCookie(nil), alice)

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
	c := start(t, google, db, withCookie(nil), alice)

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
	c := start(t, s, db, withCookie(nil), alice)
	require.NoError(t, db.Exec("UPDATE sessions SET provider = ''").Error)

	_, err := s.Lookup(withCookie(c))

	assert.Error(t, err)
}

func TestSessionsNeedAProvider(t *testing.T) {
	_, err := auth.NewSessions(nil, publicURL, []byte("0123456789abcdef0123456789abcdef"), "")
	assert.Error(t, err)
}

func TestSignInNeedsAUsersRow(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	w := httptest.NewRecorder()

	_, err := s.Start(w, withCookie(nil), auth.Session{Subject: "u-eve", Email: "eve@kthais.com"})

	assert.ErrorIs(t, err, auth.ErrNotAUser, "being in the domain isn't enough")
	assert.Empty(t, w.Result().Cookies())
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	assert.Zero(t, n)
}

func TestSignInRecordsNameSubjectAndLastSignIn(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	addUser(t, db, "alice@kthais.com", auth.RoleOperator)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return at })

	u, err := s.Start(httptest.NewRecorder(), withCookie(nil), auth.Session{Subject: "u-alice", Email: "Alice@KTHAIS.com", Name: "Alice"})

	require.NoError(t, err)
	assert.Equal(t, auth.RoleOperator, u.Role)
	assert.Equal(t, "alice@kthais.com", u.Email, "matched case-insensitively")
	var row struct {
		Name, Subject string
		LastSignInAt  time.Time
	}
	require.NoError(t, db.Raw("SELECT name, subject, last_sign_in_at FROM users").Scan(&row).Error)
	assert.Equal(t, "Alice", row.Name)
	assert.Equal(t, "u-alice", row.Subject)
	assert.True(t, at.Equal(row.LastSignInAt))
	var events int64
	require.NoError(t, db.Raw("SELECT count(*) FROM access_events").Scan(&events).Error)
	assert.Zero(t, events, "signing in isn't an audit event")
}

func TestTheRoleIsReadOnEveryLookup(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, db, withCookie(nil), alice)

	require.NoError(t, db.Exec("UPDATE users SET role = 'admin' WHERE email = ?", alice.Email).Error)
	got, err := s.Lookup(withCookie(c))

	require.NoError(t, err)
	assert.Equal(t, auth.RoleAdmin, got.User.Role)
	assert.NotEmpty(t, got.User.ID)
}

func TestRemovingAUserEndsTheirSessions(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, db, withCookie(nil), alice)
	other := start(t, s, db, withCookie(nil), auth.Session{Subject: "u-bob", Email: "bob@kthais.com"})

	require.NoError(t, db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error)

	_, err := s.Lookup(withCookie(c))
	assert.Error(t, err)
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sessions WHERE email = ?", alice.Email).Scan(&n).Error)
	assert.Zero(t, n, "deleted with the user, not just hidden")
	_, err = s.Lookup(withCookie(other))
	assert.NoError(t, err, "others stay signed in")
}

func TestAddingARemovedUserBackDoesNotRestoreOldSessions(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, db, withCookie(nil), alice)
	require.NoError(t, db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error)

	addUser(t, db, alice.Email, auth.RoleAdmin)

	_, err := s.Lookup(withCookie(c))
	assert.Error(t, err, "the old cookie stays dead: re-adding makes a new user, who must sign in again")
}

// A removal and a sign-in at the same moment: whichever order Postgres puts them in, no session survives.
func TestRemovalRacingASignInLeavesNoSession(t *testing.T) {
	t.Run("the removal commits first", func(t *testing.T) {
		db := databasetest.Open(t)
		s := newSessions(t, db, "secret")
		addUser(t, db, alice.Email, auth.RoleViewer)

		tx := db.Begin()
		require.NoError(t, tx.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error)
		done := make(chan error, 1)
		go func() {
			_, err := s.Start(httptest.NewRecorder(), withCookie(nil), alice)
			done <- err
		}()
		select {
		case err := <-done:
			t.Fatalf("sign-in didn't wait for the removal: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		require.NoError(t, tx.Commit().Error)

		assert.ErrorIs(t, <-done, auth.ErrNotAUser)
		assertNoSessions(t, db)
	})
	t.Run("the sign-in commits first", func(t *testing.T) {
		db := databasetest.Open(t)
		s := newSessions(t, db, "secret")
		c := start(t, s, db, withCookie(nil), alice)

		require.NoError(t, db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error)

		_, err := s.Lookup(withCookie(c))
		assert.Error(t, err)
		assertNoSessions(t, db)
	})
	t.Run("the sign-in holds the user row while the removal waits", func(t *testing.T) {
		db := databasetest.Open(t)
		addUser(t, db, alice.Email, auth.RoleViewer)

		// Stand in for a sign-in that has updated the user row but not committed yet.
		tx := db.Begin()
		require.NoError(t, tx.Exec("UPDATE users SET last_sign_in_at = now() WHERE email = ?", alice.Email).Error)
		removed := make(chan error, 1)
		go func() { removed <- db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error }()
		time.Sleep(200 * time.Millisecond)
		var id string
		require.NoError(t, tx.Raw("SELECT id FROM users WHERE email = ?", alice.Email).Scan(&id).Error)
		require.NoError(t, tx.Exec(`INSERT INTO sessions (token_hash, subject, email, provider, expires_at, user_id)
			VALUES (decode(repeat('ab', 32), 'hex'), 's', ?, 'p', now() + interval '1 hour', ?)`, alice.Email, id).Error)
		require.NoError(t, tx.Commit().Error)

		require.NoError(t, <-removed)
		assertNoSessions(t, db)
	})
}

func assertNoSessions(t *testing.T, db *gorm.DB) {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	assert.Zero(t, n)
}

func TestALookupFailingFailsClosed(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, db, withCookie(nil), alice)
	require.NoError(t, db.Exec("ALTER TABLE users RENAME TO users_gone").Error)

	got, err := s.Lookup(withCookie(c))

	assert.Error(t, err)
	assert.Nil(t, got)
	assert.NotErrorIs(t, err, auth.ErrNotAUser)
}

func TestTheFirstSignInBindsTheSubject(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	start(t, s, db, withCookie(nil), alice)

	t.Run("the same subject signs in again", func(t *testing.T) {
		_, err := s.Start(httptest.NewRecorder(), withCookie(nil), alice)
		assert.NoError(t, err)
	})
	t.Run("another subject of the same issuer is refused", func(t *testing.T) {
		// A recreated Google account reusing the address, say.
		w := httptest.NewRecorder()
		_, err := s.Start(w, withCookie(nil), auth.Session{Subject: "u-someone-else", Email: "ALICE@kthais.com"})
		assert.ErrorIs(t, err, auth.ErrSubjectMismatch)
		assert.Empty(t, w.Result().Cookies())
		var subject string
		require.NoError(t, db.Raw("SELECT subject FROM users WHERE email = ?", alice.Email).Scan(&subject).Error)
		assert.Equal(t, alice.Subject, subject, "the binding isn't overwritten")
	})
	t.Run("another client of the same issuer still needs the same subject", func(t *testing.T) {
		other, err := auth.NewSessions(db, publicURL, []byte("0123456789abcdef0123456789abcdef"), "google https://accounts.google.com another-client")
		require.NoError(t, err)
		_, err = other.Start(httptest.NewRecorder(), withCookie(nil), auth.Session{Subject: "u-someone-else", Email: alice.Email})
		assert.ErrorIs(t, err, auth.ErrSubjectMismatch)
	})
	t.Run("a new issuer binds afresh", func(t *testing.T) {
		identity, err := auth.NewSessions(db, publicURL, []byte("0123456789abcdef0123456789abcdef"), "identity-service https://identity.kthais.com orbit")
		require.NoError(t, err)
		_, err = identity.Start(httptest.NewRecorder(), withCookie(nil), auth.Session{Subject: "id-alice", Email: alice.Email})
		require.NoError(t, err)
		_, err = identity.Start(httptest.NewRecorder(), withCookie(nil), auth.Session{Subject: "id-mallory", Email: alice.Email})
		assert.ErrorIs(t, err, auth.ErrSubjectMismatch, "and is then bound to that issuer's subject")
	})
	t.Run("removing and re-adding the user clears the binding", func(t *testing.T) {
		require.NoError(t, db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error)
		addUser(t, db, alice.Email, auth.RoleViewer)
		_, err := s.Start(httptest.NewRecorder(), withCookie(nil), auth.Session{Subject: "u-new-alice", Email: alice.Email})
		assert.NoError(t, err)
	})
}

// Sign-in locks the user row before any session row, as a removal does, so racing ones never deadlock:
// each ends with a refusal or a session the removal then deletes, never a database error.
func TestSignInAndRemovalAtOnceDoNotDeadlock(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	for i := range 20 {
		addUser(t, db, alice.Email, auth.RoleViewer)
		// An expired session of hers: sign-in deletes it, the removal cascades to it.
		require.NoError(t, db.Exec(`INSERT INTO sessions (token_hash, subject, email, provider, expires_at, user_id)
			SELECT decode(repeat(?, 32), 'hex'), 's', email, 'p', now() - interval '1 hour', id FROM users WHERE email = ?`,
			fmt.Sprintf("%02x", i), alice.Email).Error)
		signIn, removal := make(chan error, 1), make(chan error, 1)
		go func() {
			_, err := s.Start(httptest.NewRecorder(), withCookie(nil), alice)
			signIn <- err
		}()
		go func() { removal <- db.Exec("DELETE FROM users WHERE email = ?", alice.Email).Error }()
		require.NoError(t, <-removal)
		if err := <-signIn; err != nil {
			require.ErrorIs(t, err, auth.ErrNotAUser)
		}
		assertNoSessions(t, db)
	}
}

// Between `migrate-down-to 5` and switching to 1.0.0 the new server still runs: with sessions.user_id gone
// it must refuse, not let anyone through.
func TestAfterTheRollbackMigrationTheNewServerFailsClosed(t *testing.T) {
	db := databasetest.Open(t)
	s := newSessions(t, db, "secret")
	c := start(t, s, db, withCookie(nil), alice)

	require.NoError(t, database.MigrateDownTo(context.Background(), db, 5))

	got, err := s.Lookup(withCookie(c))
	assert.Error(t, err)
	assert.Nil(t, got)
	_, err = s.Start(httptest.NewRecorder(), withCookie(nil), alice)
	assert.Error(t, err)
	assert.NotErrorIs(t, err, auth.ErrNotAUser, "a database error: the guard answers 500")
}
