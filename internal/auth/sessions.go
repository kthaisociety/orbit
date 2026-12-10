package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

// SessionTTL matches identity-service's own browser session (12 hours).
const SessionTTL = 12 * time.Hour

const sessionCookie = "orbit_session"

type Session struct {
	Subject string
	Email   string
	Name    string
	// IDToken is kept only as identity-service's logout hint: encrypted at rest, deleted with the session.
	IDToken   string
	ExpiresAt time.Time
	// User is who the session belongs to, as the users table says now; set by Lookup.
	User User
}

// Sessions: the cookie holds a random token and the table only its SHA-256, so a leaked table can't be
// replayed as cookies.
type Sessions struct {
	db       *gorm.DB
	provider string
	// issuer is the provider and issuer from provider: the namespace a user's subject is bound in.
	issuer string
	cookie cookieKind
	aead   cipher.AEAD
	now    func() time.Time
}

func NewSessions(db *gorm.DB, publicURL string, masterKey []byte, provider string) (*Sessions, error) {
	if provider == "" {
		return nil, errors.New("sessions need the provider they're for")
	}
	if len(masterKey) != KeySize {
		return nil, fmt.Errorf("session encryption key: %d bytes, want %d", len(masterKey), KeySize)
	}
	block, err := aes.NewCipher(DeriveKey(masterKey, "session tokens"))
	if err != nil {
		return nil, fmt.Errorf("session key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sessions{db: db, provider: provider, issuer: issuerOf(provider), cookie: cookieKindFor(publicURL), aead: aead, now: time.Now}, nil
}

// issuerOf drops the client from a session key (OIDCConfig.SessionKey: provider, issuer, client): a
// subject is unique per issuer, whichever of its clients asked.
func issuerOf(provider string) string {
	if f := strings.Fields(provider); len(f) >= 2 {
		return f[0] + " " + f[1]
	}
	return provider
}

const KeySize = 32

// DeriveKey gives each purpose (flow cookies, ID tokens) its own key from SESSION_ENCRYPTION_KEY.
func DeriveKey(masterKey []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("orbit/" + purpose))
	return mac.Sum(nil)
}

// ErrSubjectMismatch is an email whose user is bound to another subject of the same issuer.
var ErrSubjectMismatch = errors.New("signed in with another account for this email")

// Start signs in someone the provider vouched for, if the users table has them (ErrNotAUser if not) and
// their subject matches the one bound at first sign-in (ErrSubjectMismatch if not), and replaces any
// session the browser had, against session fixation.
//
// The user row is updated, and so locked, first, in the same transaction that inserts the session: a
// removal running at the same time either commits first, and this finds no user, or waits for this to
// commit and then deletes the new session with the user (sessions.user_id cascades). Either way a removed
// user never keeps a session. Locking the user row before any session row keeps the order a removal
// uses (user, then its sessions), so the two can't deadlock.
func (s *Sessions) Start(w http.ResponseWriter, r *http.Request, sess Session) (User, error) {
	token := randomBytes()
	sealed, err := s.seal(sess.IDToken)
	if err != nil {
		return User{}, err
	}
	email := strings.ToLower(strings.TrimSpace(sess.Email))
	now := s.now()
	var u User
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var row struct{ ID, Name, Role string }
		res := tx.Raw(`UPDATE users SET name = CASE WHEN ? <> '' THEN ? ELSE name END, subject = ?, subject_issuer = ?, last_sign_in_at = ?
			WHERE email = ? AND (subject IS NULL OR subject_issuer IS DISTINCT FROM ? OR subject = ?)
			RETURNING id, name, role`, sess.Name, sess.Name, sess.Subject, s.issuer, now, email, s.issuer, sess.Subject).Scan(&row)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var exists bool
			if err := tx.Raw("SELECT EXISTS (SELECT 1 FROM users WHERE email = ?)", email).Scan(&exists).Error; err != nil {
				return err
			}
			if exists {
				return ErrSubjectMismatch
			}
			return ErrNotAUser
		}
		u = User{ID: row.ID, Subject: sess.Subject, Email: email, Name: row.Name, Role: Role(row.Role)}
		if err := tx.Exec("DELETE FROM sessions WHERE expires_at < ?", now).Error; err != nil {
			return err
		}
		if old, ok := s.token(r); ok {
			if err := tx.Exec("DELETE FROM sessions WHERE token_hash = decode(?, 'hex')", hashToken(old)).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`INSERT INTO sessions (token_hash, subject, email, name, id_token, provider, created_at, expires_at, user_id)
			VALUES (decode(?, 'hex'), ?, ?, ?, ?, ?, ?, ?, ?)`,
			hashToken(token), sess.Subject, email, sess.Name, sealed, s.provider, now, now.Add(SessionTTL), row.ID).Error
	})
	if errors.Is(err, ErrNotAUser) || errors.Is(err, ErrSubjectMismatch) {
		return User{}, err
	}
	if err != nil {
		return User{}, fmt.Errorf("starting session: %w", err)
	}
	http.SetCookie(w, s.cookie.new(sessionCookie, base64.RawURLEncoding.EncodeToString(token), SessionTTL))
	return u, nil
}

func (s *Sessions) End(w http.ResponseWriter, r *http.Request) (*Session, error) {
	http.SetCookie(w, s.cookie.clear(sessionCookie))
	token, ok := s.token(r)
	if !ok {
		return nil, nil
	}
	sess, err := s.lookupToken(r, token)
	if err != nil && !errors.Is(err, errNoUser) {
		return nil, err
	}
	if err := s.db.WithContext(r.Context()).Exec("DELETE FROM sessions WHERE token_hash = decode(?, 'hex')", hashToken(token)).Error; err != nil {
		return nil, fmt.Errorf("ending session: %w", err)
	}
	if errors.Is(err, errNoUser) {
		return nil, nil
	}
	return sess, nil
}

func (s *Sessions) Lookup(r *http.Request) (*Session, error) {
	token, ok := s.token(r)
	if !ok {
		return nil, errNoUser
	}
	return s.lookupToken(r, token)
}

// lookupToken joins the session to its user, so the role is the users table's at this moment.
func (s *Sessions) lookupToken(r *http.Request, token []byte) (*Session, error) {
	var row struct {
		Subject, Name       string
		IDToken             []byte
		ExpiresAt           time.Time
		UserID, Email, Role string
		UserName            string
	}
	res := s.db.WithContext(r.Context()).Raw(`SELECT s.subject, s.name, s.id_token, s.expires_at,
			u.id AS user_id, u.email, u.role, u.name AS user_name
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = decode(?, 'hex') AND s.expires_at > ? AND s.provider = ?`, hashToken(token), s.now(), s.provider).Scan(&row)
	if res.Error != nil {
		return nil, fmt.Errorf("looking up session: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, errNoUser
	}
	idToken, err := s.open(row.IDToken)
	if err != nil {
		// After a key rotation the session stands; only identity's logout loses its hint.
		idToken = ""
	}
	name := row.UserName
	if name == "" {
		name = row.Name
	}
	return &Session{
		Subject: row.Subject, Email: row.Email, Name: name, IDToken: idToken, ExpiresAt: row.ExpiresAt,
		User: User{ID: row.UserID, Subject: row.Subject, Email: row.Email, Name: name, Role: Role(row.Role)},
	}, nil
}

func (s *Sessions) token(r *http.Request) ([]byte, bool) {
	c, err := r.Cookie(s.cookie.name(sessionCookie))
	if err != nil {
		return nil, false
	}
	token, err := base64.RawURLEncoding.DecodeString(c.Value)
	return token, err == nil && len(token) == 32
}

func (s *Sessions) seal(plain string) ([]byte, error) {
	if plain == "" {
		return nil, nil
	}
	nonce := randomBytes()[:s.aead.NonceSize()]
	return s.aead.Seal(nonce, nonce, []byte(plain), []byte("id_token")), nil
}

func (s *Sessions) open(sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("sealed value too short")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte("id_token"))
	return string(plain), err
}

func hashToken(token []byte) string {
	sum := sha256.Sum256(token)
	return hex.EncodeToString(sum[:])
}

// cookieKind: HttpOnly, SameSite=Lax, and on https Secure with the __Host- prefix, so only this exact
// origin can set them.
type cookieKind struct{ secure bool }

func cookieKindFor(publicURL string) cookieKind {
	return cookieKind{secure: strings.HasPrefix(publicURL, "https://")}
}

func (k cookieKind) name(base string) string {
	if k.secure {
		return "__Host-" + base
	}
	return base
}

func (k cookieKind) new(base, value string, ttl time.Duration) *http.Cookie {
	return &http.Cookie{
		Name: k.name(base), Value: value, Path: "/", MaxAge: int(ttl.Seconds()),
		HttpOnly: true, Secure: k.secure, SameSite: http.SameSiteLaxMode,
	}
}

func (k cookieKind) clear(base string) *http.Cookie {
	c := k.new(base, "", 0)
	c.MaxAge = -1
	return c
}
