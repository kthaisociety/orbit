// Package auth decides who is signed in and what they may do (docs/adr/0004, 0006, 0009). Being signed in
// isn't enough: only people in Orbit's users table get in, and their role there is read on every request.
package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Role is what someone may do in Orbit (docs/adr/0009). Each includes the ones before it.
type Role string

const (
	RoleViewer   Role = "viewer"   // the dashboard
	RoleOperator Role = "operator" // also Refresh data
	RoleAdmin    Role = "admin"    // also access management
)

var Roles = []Role{RoleViewer, RoleOperator, RoleAdmin}

func (r Role) rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleAdmin:
		return 3
	}
	return 0
}

func (r Role) Valid() bool { return r.rank() > 0 }

// AtLeast is false for any unknown role, so a bad value grants nothing.
func (r Role) AtLeast(min Role) bool { return r.Valid() && r.rank() >= min.rank() }

// User is the signed-in person: identity from sign-in, ID and Role from the users table.
type User struct {
	ID      string
	Subject string
	Email   string
	Name    string
	Role    Role
}

const userKey = "auth.user"

func Current(c *gin.Context) User {
	return c.MustGet(userKey).(User)
}

// Directory finds a user by email, nil if there's none. The dev guard uses it in place of a session.
type Directory interface {
	UserByEmail(ctx context.Context, email string) (*User, error)
}

// InDomain is true when domain is empty or email is in it.
func InDomain(email, domain string) bool {
	domain = strings.ToLower(strings.TrimSpace(domain))
	return domain == "" || strings.HasSuffix(strings.ToLower(email), "@"+domain)
}

type Guard struct {
	sessions *Sessions
	dev      *User
	dir      Directory
	domain   string
}

func NewGuard(sessions *Sessions, domain string) *Guard {
	return &Guard{sessions: sessions, domain: domain}
}

// NewDevGuard signs every request in as dev, who still needs a row in the users table (dir) for a role.
// Config allows it only locally.
func NewDevGuard(dev *User, dir Directory, domain string) *Guard {
	return &Guard{dev: dev, dir: dir, domain: domain}
}

func (g *Guard) Sessions() *Sessions { return g.sessions }

func (g *Guard) Domain() string { return g.domain }

var (
	errNoUser = errors.New("not signed in")
	// ErrNotAUser is someone signed in with the provider but not in the users table.
	ErrNotAUser = errors.New("not an Orbit user")
)

func (g *Guard) userOf(r *http.Request) (User, error) {
	if g.sessions == nil {
		if g.dev == nil || g.dir == nil {
			return User{}, errNoUser
		}
		u, err := g.dir.UserByEmail(r.Context(), g.dev.Email)
		if err != nil {
			return User{}, err
		}
		if u == nil {
			return User{Email: g.dev.Email}, ErrNotAUser
		}
		u.Subject = g.dev.Subject
		if u.Name == "" {
			u.Name = g.dev.Name
		}
		return *u, nil
	}
	s, err := g.sessions.Lookup(r)
	if err != nil {
		return User{}, err
	}
	return s.User, nil
}

// RequireUser reads the user's role from the database on every request, so a role change or removal
// applies to the very next one. Any database error is a 500: it never lets the request through.
func (g *Guard) RequireUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		u, err := g.userOf(c.Request)
		switch {
		case errors.Is(err, errNoUser):
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "sign-in required"})
			return
		case errors.Is(err, ErrNotAUser):
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "not allowed", "email": u.Email})
			return
		case err != nil:
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if !u.Role.Valid() || !InDomain(u.Email, g.domain) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "not allowed", "email": u.Email})
			return
		}
		c.Set(userKey, u)
		c.Next()
	}
}

// RequireRole goes after RequireUser.
func RequireRole(min Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !Current(c).Role.AtLeast(min) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "your role doesn't allow this"})
			return
		}
		c.Next()
	}
}
