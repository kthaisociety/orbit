package handlers

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/kthaisociety/orbit/internal/auth"
)

// noticeCookie holds only a reason word (never an error or claim), so the page may read it.
const noticeCookie = "orbit_sign_in_notice"

func setNotice(c *gin.Context, secure bool, reason string) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: noticeCookie, Value: reason, Path: "/", MaxAge: int((5 * time.Minute).Seconds()),
		Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

func authRoutes(r *gin.Engine, d Deps) {
	g := r.Group("/auth")
	// Public: it names the provider and domain, nothing about anyone.
	g.GET("/provider", func(c *gin.Context) {
		if d.OIDC == nil {
			c.JSON(http.StatusOK, gin.H{"provider": "dev"})
			return
		}
		body := gin.H{"provider": d.OIDC.Provider()}
		if hd := d.OIDC.HostedDomain(); hd != "" {
			body["domain"] = hd
		}
		c.JSON(http.StatusOK, body)
	})
	if d.OIDC == nil {
		g.GET("/login", func(c *gin.Context) { c.Redirect(http.StatusFound, "/") })
		g.POST("/logout", auth.SameOrigin(d.PublicURL), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"redirect": "/"})
		})
		return
	}
	secure := strings.HasPrefix(d.PublicURL, "https://")
	sessions := d.Guard.Sessions()
	domain := d.Guard.Domain()

	// notAllowed ends identity's session too, or the next sign-in silently picks the same account. With
	// Google there's no such endpoint; its account picker does the job.
	notAllowed := func(c *gin.Context, idToken, why string) {
		log.Printf("sign-in refused: %s", why)
		setNotice(c, secure, "not-allowed")
		to := d.OIDC.EndSessionURL(c.Request.Context(), idToken)
		if to == "" {
			to = "/"
		}
		c.Redirect(http.StatusFound, to)
	}

	g.GET("/login", func(c *gin.Context) {
		to, err := d.OIDC.Begin(c.Request.Context(), c.Writer)
		if err != nil {
			log.Printf("sign-in: identity unavailable: %v", err)
			setNotice(c, secure, auth.ReasonFailed)
			c.Redirect(http.StatusFound, "/")
			return
		}
		c.Redirect(http.StatusFound, to)
	})

	g.GET("/callback", func(c *gin.Context) {
		id, err := d.OIDC.Finish(c.Writer, c.Request)
		if err != nil {
			reason := auth.ReasonFailed
			var se *auth.SignInError
			if errors.As(err, &se) {
				reason = se.Reason
			}
			// The reason only: the error can hold claims and provider responses.
			log.Printf("sign-in refused: %s", reason)
			setNotice(c, secure, reason)
			c.Redirect(http.StatusFound, "/")
			return
		}
		// Only people an admin (or appoint-admin) added get in: being in the domain isn't enough.
		if !auth.InDomain(id.Email, domain) {
			notAllowed(c, id.IDToken, "not-allowed")
			return
		}
		_, err = sessions.Start(c.Writer, c.Request, auth.Session{Subject: id.Subject, Email: id.Email, Name: id.Name, IDToken: id.IDToken})
		switch {
		case errors.Is(err, auth.ErrNotAUser):
			notAllowed(c, id.IDToken, "not-allowed")
			return
		case errors.Is(err, auth.ErrSubjectMismatch):
			// Logged distinctly (still without the email) for whoever investigates; the page says only no access.
			notAllowed(c, id.IDToken, "subject-mismatch")
			return
		}
		if err != nil {
			_ = c.Error(err)
			setNotice(c, secure, auth.ReasonFailed)
			c.Redirect(http.StatusFound, "/")
			return
		}
		c.Redirect(http.StatusFound, "/")
	})

	// POST and CSRF-protected: a GET logout could be triggered by any page's <img>.
	g.POST("/logout", auth.SameOrigin(d.PublicURL), func(c *gin.Context) {
		s, err := sessions.End(c.Writer, c.Request)
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "signing out failed"})
			return
		}
		to := "/"
		if s != nil {
			if u := d.OIDC.EndSessionURL(c.Request.Context(), s.IDToken); u != "" {
				to = u
			}
		}
		c.JSON(http.StatusOK, gin.H{"redirect": to})
	})
}
