package auth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// CSRFHeader must be on every state-changing request. Browsers only let a page set a custom header on
// a cross-origin request after a CORS preflight, which Orbit never allows, so a form or script on
// another site can't send it.
const CSRFHeader = "X-Orbit-Request"

// SameOrigin protects state-changing requests from CSRF on top of SameSite=Lax, which still lets
// sibling kthais.com sites through: the CSRFHeader is required, and Origin must be Orbit's (or, without
// Origin, Sec-Fetch-Site same-origin). A request with neither is refused; every supported browser sends
// one.
func SameOrigin(publicURL string) gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		if c.GetHeader(CSRFHeader) == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-site request refused"})
			return
		}
		want := publicURL
		if want == "" {
			scheme := "http"
			if c.Request.TLS != nil {
				scheme = "https"
			}
			want = scheme + "://" + c.Request.Host
		}
		if origin := c.GetHeader("Origin"); origin != "" {
			if !sameOrigin(origin, want) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-site request refused"})
				return
			}
		} else if c.GetHeader("Sec-Fetch-Site") != "same-origin" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-site request refused"})
			return
		}
		c.Next()
	}
}

func sameOrigin(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// SecurityHeaders: no MIME sniffing, no framing (clickjacking), and no caching of the API or sign-in.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("Referrer-Policy", "same-origin")
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/auth/") {
			h.Set("Cache-Control", "no-store")
		}
		c.Next()
	}
}
