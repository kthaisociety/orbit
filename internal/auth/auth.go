// Package auth decides who is signed in and what they may do (docs/adr/0004, 0006). Being signed in
// isn't enough: Policy decides who may use Orbit, and empty allowlists let nobody in.
package auth

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

type User struct {
	Subject string `json:"sub"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	CanSync bool   `json:"can_sync"`
}

const userKey = "auth.user"

func Current(c *gin.Context) User {
	return c.MustGet(userKey).(User)
}

// Policy is an allowlist for access, a stricter one for sync, and optionally an organisation domain.
// Emails are compared lowercased.
type Policy struct {
	allowed []string
	sync    []string
	domain  string
}

func NewPolicy(allowed, sync []string, domain string) Policy {
	norm := func(in []string) []string {
		out := make([]string, 0, len(in))
		for _, e := range in {
			out = append(out, strings.ToLower(strings.TrimSpace(e)))
		}
		return out
	}
	return Policy{allowed: norm(allowed), sync: norm(sync), domain: strings.ToLower(strings.TrimSpace(domain))}
}

func (p Policy) Allows(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !p.inDomain(email) {
		return false
	}
	return slices.Contains(p.allowed, email)
}

// CanSync implies Allows: syncing is never granted without access.
func (p Policy) CanSync(email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	return p.Allows(email) && slices.Contains(p.sync, email)
}

func (p Policy) inDomain(email string) bool {
	if p.domain == "" {
		return true
	}
	return strings.HasSuffix(email, "@"+p.domain)
}

type Guard struct {
	sessions *Sessions
	dev      *User
	policy   Policy
}

func NewGuard(sessions *Sessions, policy Policy) *Guard {
	return &Guard{sessions: sessions, policy: policy}
}

// NewDevGuard signs every request in as dev, still subject to policy. Config allows it only locally.
func NewDevGuard(dev *User, policy Policy) *Guard {
	return &Guard{dev: dev, policy: policy}
}

func (g *Guard) Sessions() *Sessions { return g.sessions }

func (g *Guard) Policy() Policy { return g.policy }

var errNoUser = errors.New("not signed in")

func (g *Guard) userOf(r *http.Request) (User, error) {
	if g.sessions == nil {
		if g.dev == nil {
			return User{}, errNoUser
		}
		return *g.dev, nil
	}
	s, err := g.sessions.Lookup(r)
	if err != nil {
		return User{}, err
	}
	return User{Subject: s.Subject, Email: s.Email, Name: s.Name}, nil
}

// RequireUser checks Policy on every request, not only at sign-in, so removing someone from the
// allowlist takes effect at the next deploy without waiting for their session to end.
func (g *Guard) RequireUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		u, err := g.userOf(c.Request)
		switch {
		case errors.Is(err, errNoUser):
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "sign-in required"})
			return
		case err != nil:
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if !g.policy.Allows(u.Email) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "not allowed", "email": u.Email})
			return
		}
		u.CanSync = g.policy.CanSync(u.Email)
		c.Set(userKey, u)
		c.Next()
	}
}

func RequireSync() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !Current(c).CanSync {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "not allowed to refresh data"})
			return
		}
		c.Next()
	}
}
