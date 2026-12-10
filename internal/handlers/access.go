package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
)

// accessRoutes are admin-only (docs/adr/0009). The middleware's role check keeps others out early; the
// store checks again inside each change's transaction, which is what holds under concurrent changes.
func accessRoutes(g *gin.RouterGroup, store *access.Store) {
	if store == nil {
		return
	}
	a := g.Group("/access", auth.RequireRole(auth.RoleAdmin))
	a.GET("/users", noQuery(), func(c *gin.Context) {
		users, err := store.List(c.Request.Context())
		if err != nil {
			accessError(c, err)
			return
		}
		if users == nil {
			users = []access.User{}
		}
		c.JSON(http.StatusOK, users)
	})
	a.POST("/users", noQuery(), func(c *gin.Context) {
		var in struct {
			Email *string    `json:"email"`
			Role  *auth.Role `json:"role"`
		}
		if !decodeStrict(c, &in) {
			return
		}
		if in.Email == nil || in.Role == nil {
			badRequest(c, "email and role are required")
			return
		}
		u, err := store.Add(c.Request.Context(), auth.Current(c), *in.Email, *in.Role)
		if err != nil {
			accessError(c, err)
			return
		}
		c.JSON(http.StatusCreated, u)
	})
	a.PATCH("/users/:id", noQuery(), func(c *gin.Context) {
		var in struct {
			Role *auth.Role `json:"role"`
		}
		if !decodeStrict(c, &in) {
			return
		}
		if in.Role == nil {
			badRequest(c, "role is required")
			return
		}
		u, err := store.ChangeRole(c.Request.Context(), auth.Current(c), c.Param("id"), *in.Role)
		if err != nil {
			accessError(c, err)
			return
		}
		c.JSON(http.StatusOK, u)
	})
	a.DELETE("/users/:id", noQuery(), func(c *gin.Context) {
		if err := store.Remove(c.Request.Context(), auth.Current(c), c.Param("id")); err != nil {
			accessError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	a.POST("/hand-over", noQuery(), func(c *gin.Context) {
		var in struct {
			To         *string    `json:"to"`
			StepDownTo *auth.Role `json:"step_down_to"`
		}
		if !decodeStrict(c, &in) {
			return
		}
		if in.To == nil || in.StepDownTo == nil {
			badRequest(c, "to and step_down_to are required")
			return
		}
		u, err := store.HandOver(c.Request.Context(), auth.Current(c), *in.To, *in.StepDownTo)
		if err != nil {
			accessError(c, err)
			return
		}
		c.JSON(http.StatusOK, u)
	})
	a.GET("/events", func(c *gin.Context) {
		limit := 50
		for key, values := range c.Request.URL.Query() {
			n, err := strconv.Atoi(values[0])
			if key != "limit" || len(values) != 1 || err != nil || n < 1 || n > 200 {
				badRequest(c, "the only parameter is limit, from 1 to 200")
				return
			}
			limit = n
		}
		events, err := store.Events(c.Request.Context(), limit)
		if err != nil {
			accessError(c, err)
			return
		}
		if events == nil {
			events = []access.Event{}
		}
		c.JSON(http.StatusOK, events)
	})
}

func noQuery() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" {
			badRequest(c, "unexpected query parameters")
			return
		}
		c.Next()
	}
}

const maxAccessBody = 4 << 10

// decodeStrict reads exactly one JSON object with only the fields dst names, so a request can't slip in
// fields (added_by, subject, …) that a later change might start honouring.
func decodeStrict(c *gin.Context, dst any) bool {
	if mt, _, err := mime.ParseMediaType(c.GetHeader("Content-Type")); err != nil || mt != "application/json" {
		c.AbortWithStatusJSON(http.StatusUnsupportedMediaType, gin.H{"error": "send JSON"})
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxAccessBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		badRequest(c, fmt.Sprintf("invalid request: %s", describeJSONError(err)))
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		badRequest(c, "invalid request: one JSON object only")
		return false
	}
	return true
}

func describeJSONError(err error) string {
	var typeErr *json.UnmarshalTypeError
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &typeErr):
		return typeErr.Field + " has the wrong type"
	case errors.As(err, &maxErr):
		return "too large"
	case errors.Is(err, io.EOF):
		return "empty body"
	}
	// encoding/json's own messages name only the field or the syntax problem, never values.
	return err.Error()
}

func badRequest(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": msg})
}

func accessError(c *gin.Context, err error) {
	var refused *access.Error
	switch {
	case errors.Is(err, access.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "no such user"})
	case errors.As(err, &refused):
		status := map[access.Kind]int{access.Invalid: http.StatusBadRequest, access.Forbidden: http.StatusForbidden,
			access.Conflict: http.StatusConflict}[refused.Kind]
		c.JSON(status, gin.H{"error": refused.Msg})
	default:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "changing access failed"})
	}
}
