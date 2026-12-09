package lumaservice

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommunityMembersSendsTheSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/community/members", r.URL.Path)
		assert.Equal(t, "s3cret", r.Header.Get("X-Service-Secret"))
		_, _ = w.Write([]byte(`{"tier_id":"t","members":[{"id":"c1","email":"a@example.com","created_at":"2026-09-01T10:00:00Z",
			"answers":[{"question_id":"q1","label":"Graduation year","type":"select","values":["2027"]}]}]}`))
	}))
	defer srv.Close()

	members, err := New(srv.URL, "s3cret").CommunityMembers(context.Background())

	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.Equal(t, []string{"2027"}, members[0].Answers[0].Values)
}

func TestCommunityMembersDecodesTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tier_id":"t","members":[
			{"id":"c1","answers":[],"tags":[{"id":"tag-1","name":"Field: AI / Data"},{"id":"tag-2","name":"Gender: Female"}]},
			{"id":"c2","answers":[],"tags":[]},
			{"id":"c3","answers":[]}]}`))
	}))
	defer srv.Close()

	members, err := New(srv.URL, "s3cret").CommunityMembers(context.Background())

	require.NoError(t, err)
	require.Len(t, members, 3)
	assert.Equal(t, []Tag{{ID: "tag-1", Name: "Field: AI / Data"}, {ID: "tag-2", Name: "Gender: Female"}}, members[0].Tags)
	assert.Empty(t, members[1].Tags)
	assert.Empty(t, members[2].Tags, "an older luma-service without tags decodes as untagged")
}

func TestCommunityMembersNon200IsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	_, err := New(srv.URL, "wrong").CommunityMembers(context.Background())

	assert.ErrorContains(t, err, "status 401")
}

func TestTagCallsAndTheWriteSecret(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "s3cret", r.Header.Get("X-Service-Secret"))
		switch r.URL.Path {
		case "/v1/contact-tags":
			assert.Empty(t, r.Header.Get("X-Service-Write-Secret"), "reads never send the write secret")
			_, _ = w.Write([]byte(`{"tags":[{"id":"tag-1","name":"Interest: NLP"}]}`))
		case "/v1/contact-tags/apply", "/v1/contact-tags/unapply":
			body, _ := io.ReadAll(r.Body)
			seen = append(seen, r.URL.Path+" "+r.Header.Get("X-Service-Write-Secret")+" "+string(body))
			_, _ = w.Write([]byte(`{"changed":2,"skipped":0}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "s3cret")
	w := c.WithWriteSecret("w-secret")

	tags, err := c.ContactTags(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []ContactTag{{ID: "tag-1", Name: "Interest: NLP"}}, tags)
	change, err := w.ApplyTag(context.Background(), "tag-1", []string{"usr-a", "usr-b"})
	require.NoError(t, err)
	assert.Equal(t, TagChange{Changed: 2}, change)
	_, err = w.UnapplyTag(context.Background(), "tag-1", []string{"usr-a"})
	require.NoError(t, err)

	assert.Equal(t, []string{
		`/v1/contact-tags/apply w-secret {"tag_id":"tag-1","user_ids":["usr-a","usr-b"]}`,
		`/v1/contact-tags/unapply w-secret {"tag_id":"tag-1","user_ids":["usr-a"]}`,
	}, seen)
	_, err = c.ApplyTag(context.Background(), "tag-1", nil)
	assert.Error(t, err, "an empty batch never leaves Orbit")
}

func TestTagErrorsAreTyped(t *testing.T) {
	for code, want := range map[int]error{http.StatusServiceUnavailable: ErrRateLimited, http.StatusForbidden: ErrWritesDisabled} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		_, err := New(srv.URL, "s").WithWriteSecret("w").ApplyTag(context.Background(), "tag-1", []string{"usr-a"})
		srv.Close()
		assert.ErrorIs(t, err, want, "%d", code)
		var se *StatusError
		assert.ErrorAs(t, err, &se)
	}
}

func TestMembersDecodeTheUserID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"members":[{"id":"c1","user_id":"usr-1","email":"a@example.com","name":"A","answers":[],"tags":[]}]}`))
	}))
	defer srv.Close()

	members, err := New(srv.URL, "s").CommunityMembers(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "usr-1", members[0].UserID)
}
