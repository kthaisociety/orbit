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
}

// Sessions: the cookie holds a random token and the table only its SHA-256, so a leaked table can't be
// replayed as cookies.
type Sessions struct {
	db       *gorm.DB
	provider string
	cookie   cookieKind
	aead     cipher.AEAD
	now      func() time.Time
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
	return &Sessions{db: db, provider: provider, cookie: cookieKindFor(publicURL), aead: aead, now: time.Now}, nil
}

const KeySize = 32

// DeriveKey gives each purpose (flow cookies, ID tokens) its own key from SESSION_ENCRYPTION_KEY.
func DeriveKey(masterKey []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("orbit/" + purpose))
	return mac.Sum(nil)
}

// Start replaces any session the browser had, against session fixation.
func (s *Sessions) Start(w http.ResponseWriter, r *http.Request, sess Session) error {
	token := randomBytes()
	sealed, err := s.seal(sess.IDToken)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM sessions WHERE expires_at < ?", now).Error; err != nil {
			return err
		}
		if old, ok := s.token(r); ok {
			if err := tx.Exec("DELETE FROM sessions WHERE token_hash = decode(?, 'hex')", hashToken(old)).Error; err != nil {
				return err
			}
		}
		return tx.Exec(`INSERT INTO sessions (token_hash, subject, email, name, id_token, provider, created_at, expires_at)
			VALUES (decode(?, 'hex'), ?, ?, ?, ?, ?, ?, ?)`,
			hashToken(token), sess.Subject, sess.Email, sess.Name, sealed, s.provider, now, now.Add(SessionTTL)).Error
	})
	if err != nil {
		return fmt.Errorf("starting session: %w", err)
	}
	http.SetCookie(w, s.cookie.new(sessionCookie, base64.RawURLEncoding.EncodeToString(token), SessionTTL))
	return nil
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

func (s *Sessions) lookupToken(r *http.Request, token []byte) (*Session, error) {
	var row struct {
		Subject, Email, Name string
		IDToken              []byte
		ExpiresAt            time.Time
	}
	res := s.db.WithContext(r.Context()).Raw(`SELECT subject, email, name, id_token, expires_at FROM sessions
		WHERE token_hash = decode(?, 'hex') AND expires_at > ? AND provider = ?`, hashToken(token), s.now(), s.provider).Scan(&row)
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
	return &Session{Subject: row.Subject, Email: row.Email, Name: row.Name, IDToken: idToken, ExpiresAt: row.ExpiresAt}, nil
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
