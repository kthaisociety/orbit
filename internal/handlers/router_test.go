package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/lumaservice"
)

type fakeMembers struct {
	members []lumaservice.Member
	err     error
}

func (f fakeMembers) CommunityMembers(context.Context) ([]lumaservice.Member, error) {
	return f.members, f.err
}

var builtUI = fstest.MapFS{
	"index.html":      {Data: []byte("<!doctype html><title>Orbit</title>")},
	"assets/app-1.js": {Data: []byte("console.log(1)")},
	"favicon.svg":     {Data: []byte("<svg/>")},
	".gitkeep":        {Data: nil},
}

var devUser = &auth.User{Subject: "dev", Email: "dev@kthais.com", Name: "Dev User"}

// directory stands in for the users table where a test needs no database.
type directory map[string]auth.Role

func (d directory) UserByEmail(_ context.Context, email string) (*auth.User, error) {
	role, ok := d[email]
	if !ok {
		return nil, nil
	}
	return &auth.User{ID: "00000000-0000-4000-8000-000000000001", Email: email, Role: role}, nil
}

// newTestRouter signs every request in as the dev user, a viewer.
func newTestRouter(m Members, dist fstest.MapFS) *gin.Engine {
	gin.SetMode(gin.TestMode)
	guard := auth.NewDevGuard(devUser, directory{devUser.Email: auth.RoleViewer}, "")
	return NewRouter(Deps{Members: m, PingDB: func(context.Context) error { return nil }, Frontend: dist, Guard: guard})
}

func get(r http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestDemographicsReturnsAggregatesOnly(t *testing.T) {
	r := newTestRouter(fakeMembers{members: []lumaservice.Member{
		{Answers: []lumaservice.Answer{{QuestionID: "year", Label: "Graduation year", Type: "select", Values: []string{"2027"}}}},
	}}, builtUI)

	w := get(r, "/api/community/demographics")

	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, float64(1), body["member_count"])
	assert.NotContains(t, body, "members")
}

func TestDemographicsReturnsTagAggregatesWithoutPersonalData(t *testing.T) {
	r := newTestRouter(fakeMembers{members: []lumaservice.Member{
		{
			UserID:  "SENTINEL-usr-id",
			Answers: []lumaservice.Answer{{QuestionID: "bio", Label: "About you", Type: "text", Values: []string{"SENTINEL-free-text"}}},
			Tags: []lumaservice.Tag{
				{ID: "SENTINEL-tag-id", Name: "Field: AI / Data"},
				{ID: "t2", Name: "Interest: NLP"},
				{ID: "t3", Name: "Event Submitter"},
			},
		},
		{Tags: []lumaservice.Tag{{ID: "t4", Name: "Profile: Missing registration data"}}},
		{},
	}}, builtUI)

	w := get(r, "/api/community/demographics")

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		MemberCount int `json:"member_count"`
		Normalized  struct {
			Source   string `json:"source"`
			Coverage struct {
				ManagedTagged           struct{ Count int } `json:"managed_tagged"`
				MissingRegistrationData struct{ Count int } `json:"missing_registration_data"`
				Untagged                struct{ Count int } `json:"untagged"`
			} `json:"coverage"`
			Categories []struct {
				Key    string `json:"key"`
				Values []struct {
					Value      string  `json:"value"`
					Count      int     `json:"count"`
					Percentage float64 `json:"percentage"`
				} `json:"values"`
			} `json:"categories"`
		} `json:"normalized"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, 3, body.MemberCount)
	assert.Equal(t, "luma_tags", body.Normalized.Source)
	assert.Equal(t, 2, body.Normalized.Coverage.ManagedTagged.Count)
	assert.Equal(t, 1, body.Normalized.Coverage.MissingRegistrationData.Count)
	assert.Equal(t, 1, body.Normalized.Coverage.Untagged.Count)
	require.Equal(t, "field", body.Normalized.Categories[0].Key)
	assert.Equal(t, "AI / Data", body.Normalized.Categories[0].Values[0].Value)
	assert.Equal(t, 33.3, body.Normalized.Categories[0].Values[0].Percentage)

	raw := w.Body.String()
	for _, leak := range []string{"SENTINEL", "Event Submitter", `"members":[`, `"tags"`, `"answers"`} {
		assert.NotContains(t, raw, leak)
	}
}

func TestDemographicsUpstreamFailureIsABadGateway(t *testing.T) {
	w := get(newTestRouter(fakeMembers{err: errors.New("secret detail")}, builtUI), "/api/community/demographics")

	assert.Equal(t, http.StatusBadGateway, w.Code)
	assert.NotContains(t, w.Body.String(), "secret detail")
}

func TestMeIsTheSignedInUser(t *testing.T) {
	w := get(newTestRouter(fakeMembers{}, builtUI), "/api/me")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"id":"00000000-0000-4000-8000-000000000001","sub":"dev","email":"dev@kthais.com","name":"Dev User",
		"role":"viewer","can_sync":false,"can_manage_access":false}`, w.Body.String())
}

func TestWithoutADevUserOnlyHealthAnswers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewRouter(Deps{Members: fakeMembers{}, PingDB: func(context.Context) error { return nil }, Frontend: builtUI,
		Guard: auth.NewDevGuard(nil, directory{}, "")})

	assert.Equal(t, http.StatusOK, get(r, "/api/health").Code)
	assert.Equal(t, http.StatusUnauthorized, get(r, "/api/me").Code)
	assert.Equal(t, http.StatusUnauthorized, get(r, "/api/community/demographics").Code)
	assert.Equal(t, http.StatusOK, get(r, "/").Code)
}

func TestHealthDoesNotLeakTheCause(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewRouter(Deps{Members: fakeMembers{}, Frontend: builtUI, Guard: auth.NewDevGuard(nil, directory{}, ""),
		PingDB: func(context.Context) error {
			return errors.New("dial tcp 10.0.3.7:5432: password authentication failed for user orbit")
		}})

	w := get(r, "/api/health")

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.JSONEq(t, `{"service":"orbit","status":"unhealthy"}`, w.Body.String())
}

func TestUnknownAuthPathsAreJSON404s(t *testing.T) {
	w := get(newTestRouter(fakeMembers{}, builtUI), "/auth/nope")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "not found")
}

func TestFrontendRouting(t *testing.T) {
	r := newTestRouter(fakeMembers{}, builtUI)

	tests := []struct {
		path     string
		status   int
		contains string
	}{
		{"/", http.StatusOK, "Orbit"},
		{"/dashboards/interests", http.StatusOK, "Orbit"}, // client-side route
		{"/assets/app-1.js", http.StatusOK, "console.log"},
		{"/favicon.svg", http.StatusOK, "<svg/>"},
		{"/api/nope", http.StatusNotFound, "not found"},
		{"/api/health", http.StatusOK, "healthy"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			w := get(r, tt.path)
			assert.Equal(t, tt.status, w.Code)
			assert.Contains(t, w.Body.String(), tt.contains)
		})
	}
}

func TestAssetsAreCachedAndIndexIsNot(t *testing.T) {
	r := newTestRouter(fakeMembers{}, builtUI)

	assert.Contains(t, get(r, "/assets/app-1.js").Header().Get("Cache-Control"), "immutable")
	assert.Equal(t, "no-cache", get(r, "/").Header().Get("Cache-Control"))
}

func TestFrontendNotBuilt(t *testing.T) {
	r := newTestRouter(fakeMembers{}, fstest.MapFS{".gitkeep": {}})

	w := get(r, "/")

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "frontend not built")
}
