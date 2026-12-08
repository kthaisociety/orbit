package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/kthaisociety/growth-portal/internal/auth"
	"github.com/kthaisociety/growth-portal/internal/tagsync"
)

type Sync interface {
	Mode() string
	Start(ctx context.Context, startedBy string) (int64, error)
	Latest(ctx context.Context) (*tagsync.Run, error)
	LastSucceeded(ctx context.Context) (*tagsync.Run, error)
}

// syncStatus carries counts and tag names only, never member IDs.
type syncStatus struct {
	Mode          string       `json:"mode"`
	Latest        *tagsync.Run `json:"latest"`
	LastSucceeded *time.Time   `json:"last_succeeded_at"`
}

func status(s Sync) gin.HandlerFunc {
	return func(c *gin.Context) {
		latest, err := s.Latest(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "loading sync status failed"})
			return
		}
		out := syncStatus{Mode: s.Mode(), Latest: latest}
		last, err := s.LastSucceeded(c.Request.Context())
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "loading sync status failed"})
			return
		}
		if last != nil {
			out.LastSucceeded = last.FinishedAt
		}
		c.JSON(http.StatusOK, out)
	}
}

func startSync(s Sync) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := s.Start(c.Request.Context(), auth.Current(c).Email)
		if errors.Is(err, tagsync.ErrAlreadyRunning) {
			c.JSON(http.StatusConflict, gin.H{"error": "a refresh is already running"})
			return
		}
		if err != nil {
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "starting the refresh failed"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"id": id, "mode": s.Mode()})
	}
}

// syncRoutes: anyone allowed in may read the status; starting a run needs ORBIT_SYNC_EMAILS.
func syncRoutes(g *gin.RouterGroup, s Sync) {
	if s == nil {
		return
	}
	g.GET("/community/sync", status(s))
	g.POST("/community/sync", auth.RequireSync(), startSync(s))
}
