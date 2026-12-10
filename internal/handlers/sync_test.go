package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/tagsync"
)

type fakeSync struct {
	started   []string
	busy      bool
	latest    *tagsync.Run
	succeeded *tagsync.Run
}

func (f *fakeSync) Mode() string { return tagsync.ModeDryRun }

func (f *fakeSync) Start(_ context.Context, by string) (int64, error) {
	if f.busy {
		return 0, tagsync.ErrAlreadyRunning
	}
	f.started = append(f.started, by)
	return 7, nil
}

func (f *fakeSync) Latest(context.Context) (*tagsync.Run, error)        { return f.latest, nil }
func (f *fakeSync) LastSucceeded(context.Context) (*tagsync.Run, error) { return f.succeeded, nil }

const syncOrigin = "https://orbit.test"

func syncRouter(s Sync, canSync bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	role := auth.RoleViewer
	if canSync {
		role = auth.RoleOperator
	}
	guard := auth.NewDevGuard(devUser, directory{devUser.Email: role}, "")
	return NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
		Guard: guard, PublicURL: syncOrigin, Sync: s})
}

func postSync(r http.Handler, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, syncOrigin+"/api/community/sync", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

var sameOriginFetch = map[string]string{"Origin": syncOrigin, auth.CSRFHeader: "1"}

func TestStartSync(t *testing.T) {
	s := &fakeSync{}

	w := postSync(syncRouter(s, true), sameOriginFetch)

	require.Equal(t, http.StatusAccepted, w.Code)
	assert.JSONEq(t, `{"id":7,"mode":"dry-run"}`, w.Body.String())
	assert.Equal(t, []string{devUser.Email}, s.started, "who started it is recorded")
}

func TestViewersCantStartSync(t *testing.T) {
	s := &fakeSync{}

	w := postSync(syncRouter(s, false), sameOriginFetch)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, s.started)
}

func TestOperatorsAndAdminsStartSync(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
		s := &fakeSync{}
		r := NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
			Guard: auth.NewDevGuard(devUser, directory{devUser.Email: role}, ""), PublicURL: syncOrigin, Sync: s})

		assert.Equal(t, http.StatusAccepted, postSync(r, sameOriginFetch).Code, role)
	}
}

func TestStartSyncIsProtectedFromOtherSites(t *testing.T) {
	for name, h := range map[string]map[string]string{
		"no custom header":        {"Origin": syncOrigin},
		"other site":              {"Origin": "https://evil.example", auth.CSRFHeader: "1"},
		"sibling kthais.com site": {"Origin": "https://lucid.kthais.com", auth.CSRFHeader: "1"},
		"no provenance":           {auth.CSRFHeader: "1"},
		"cross-site fetch":        {"Sec-Fetch-Site": "cross-site", auth.CSRFHeader: "1"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &fakeSync{}
			w := postSync(syncRouter(s, true), h)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.Empty(t, s.started)
		})
	}
}

func TestStartSyncWhileOneRuns(t *testing.T) {
	w := postSync(syncRouter(&fakeSync{busy: true}, true), sameOriginFetch)

	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "already running")
}

func TestSyncStatusIsReadableByEveryoneAllowedIn(t *testing.T) {
	done := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	three := 3
	s := &fakeSync{
		latest: &tagsync.Run{ID: 7, Mode: "apply", Status: "running", Phase: "applying", PlannedAdditions: &three,
			Plan: map[string]tagsync.Tag{"Interest: NLP": {Add: 3}}},
		succeeded: &tagsync.Run{ID: 6, Status: "succeeded", FinishedAt: &done},
	}

	w := get(syncRouter(s, false), "/api/community/sync")

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Mode   string
		Latest struct {
			Status string
			Phase  string
			Plan   map[string]tagsync.Tag
		}
		LastSucceeded time.Time `json:"last_succeeded_at"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "dry-run", body.Mode)
	assert.Equal(t, "applying", body.Latest.Phase)
	assert.Equal(t, 3, body.Latest.Plan["Interest: NLP"].Add)
	assert.Equal(t, done, body.LastSucceeded)
	assert.NotContains(t, w.Body.String(), "started_by", "who ran it isn't shown")
}

func TestSyncStatusBeforeAnyRun(t *testing.T) {
	w := get(syncRouter(&fakeSync{}, false), "/api/community/sync")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"mode":"dry-run","latest":null,"last_succeeded_at":null}`, w.Body.String())
}

func TestSyncNeedsSignIn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
		Guard: auth.NewDevGuard(nil, directory{}, ""), PublicURL: syncOrigin, Sync: &fakeSync{}})

	assert.Equal(t, http.StatusUnauthorized, get(r, "/api/community/sync").Code)
	assert.Equal(t, http.StatusUnauthorized, postSync(r, sameOriginFetch).Code)
}

func TestDemographicsNeverStartsASync(t *testing.T) {
	s := &fakeSync{}

	get(syncRouter(s, true), "/api/community/demographics")

	assert.Empty(t, s.started, "loading the dashboard is read-only")
}
