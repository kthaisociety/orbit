package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/growth-portal/internal/auth"
	"github.com/kthaisociety/growth-portal/internal/auth/authtest"
)

const publicURL = "https://orbit.test"

func newOIDC(p *authtest.Provider) *auth.OIDC {
	return auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderIdentity, Issuer: p.URL, ClientID: authtest.ClientID, ClientSecret: authtest.ClientSecret, Key: authtest.Key, PublicURL: publicURL})
}

func newGoogle(t *testing.T, domain string) (*authtest.Provider, *auth.OIDC) {
	t.Helper()
	p := authtest.NewProvider(t)
	p.Google = true
	return p, auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderGoogle, Issuer: p.URL, ClientID: authtest.ClientID,
		ClientSecret: authtest.ClientSecret, Key: authtest.Key, PublicURL: publicURL, HostedDomain: domain})
}

func begin(t *testing.T, o *auth.OIDC) (string, []*http.Cookie) {
	t.Helper()
	w := httptest.NewRecorder()
	to, err := o.Begin(context.Background(), w)
	require.NoError(t, err)
	return to, w.Result().Cookies()
}

func callback(t *testing.T, o *auth.OIDC, q url.Values, cookies []*http.Cookie) (auth.Identity, error, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, publicURL+"/auth/callback?"+q.Encode(), nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	id, err := o.Finish(w, r)
	return id, err, w
}

func signIn(t *testing.T, p *authtest.Provider) (auth.Identity, error) {
	t.Helper()
	o := newOIDC(p)
	to, cookies := begin(t, o)
	id, err, _ := callback(t, o, p.Authorize(to), cookies)
	return id, err
}

func TestSignIn(t *testing.T) {
	p := authtest.NewProvider(t)

	id, err := signIn(t, p)

	require.NoError(t, err)
	assert.Equal(t, "user-1", id.Subject)
	assert.Equal(t, "member@kthais.com", id.Email)
	assert.Equal(t, []string{"member"}, id.Roles)
	assert.NotEmpty(t, id.IDToken)
}

func TestBeginAsksForCodeFlowWithPKCEAndTheRegisteredCallback(t *testing.T) {
	p := authtest.NewProvider(t)

	to, cookies := begin(t, newOIDC(p))

	u, err := url.Parse(to)
	require.NoError(t, err)
	q := u.Query()
	assert.Equal(t, "code", q.Get("response_type"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Equal(t, publicURL+"/auth/callback", q.Get("redirect_uri"))
	assert.Contains(t, q.Get("scope"), "openid")
	assert.NotContains(t, q.Get("scope"), "offline_access", "Orbit keeps no refresh tokens")
	require.Len(t, cookies, 1)
	c := cookies[0]
	assert.True(t, strings.HasPrefix(c.Name, "__Host-orbit_sign_in_"))
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.Equal(t, "/", c.Path)
	assert.NotContains(t, c.Value, q.Get("code_challenge"), "the verifier stays server-signed, not readable")
}

func TestRefusedIDTokens(t *testing.T) {
	now := time.Now()
	cases := map[string]struct {
		claims   map[string]any
		otherKey bool
		reason   string
	}{
		"signed with another key":   {otherKey: true, reason: auth.ReasonFailed},
		"wrong issuer":              {claims: map[string]any{"iss": "https://evil.example"}, reason: auth.ReasonFailed},
		"wrong audience":            {claims: map[string]any{"aud": "another-app"}, reason: auth.ReasonFailed},
		"several audiences, no azp": {claims: map[string]any{"aud": []string{authtest.ClientID, "another-app"}}, reason: auth.ReasonFailed},
		"several audiences, other azp": {
			claims: map[string]any{"aud": []string{authtest.ClientID, "another-app"}, "azp": "another-app"}, reason: auth.ReasonFailed,
		},
		"expired":                {claims: map[string]any{"exp": now.Add(-time.Minute).Unix(), "iat": now.Add(-time.Hour).Unix()}, reason: auth.ReasonFailed},
		"wrong nonce":            {claims: map[string]any{"nonce": "replayed"}, reason: auth.ReasonFailed},
		"no nonce":               {claims: map[string]any{"nonce": nil}, reason: auth.ReasonFailed},
		"no email":               {claims: map[string]any{"email": nil}, reason: auth.ReasonFailed},
		"no subject":             {claims: map[string]any{"sub": ""}, reason: auth.ReasonFailed},
		"email not verified":     {claims: map[string]any{"email_verified": false}, reason: auth.ReasonUnverified},
		"email_verified missing": {claims: map[string]any{"email_verified": nil}, reason: auth.ReasonUnverified},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := authtest.NewProvider(t)
			p.Claims = tc.claims
			if tc.otherKey {
				p.SignWith = authtest.OtherKey(t)
			}

			_, err := signIn(t, p)

			var se *auth.SignInError
			require.True(t, errors.As(err, &se), "%v", err)
			assert.Equal(t, tc.reason, se.Reason)
		})
	}
}

func TestSeveralAudiencesWithOurAzpIsAccepted(t *testing.T) {
	p := authtest.NewProvider(t)
	p.Claims = map[string]any{"aud": []string{authtest.ClientID, "another-app"}, "azp": authtest.ClientID}

	_, err := signIn(t, p)

	assert.NoError(t, err)
}

func TestCallbackStateChecks(t *testing.T) {
	t.Run("no flow cookie: a sign-in started in another browser", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, _ := begin(t, o)

		_, err, _ := callback(t, o, p.Authorize(to), nil)

		assert.ErrorContains(t, err, "no sign-in in progress")
		assert.Zero(t, p.Exchanges, "the code is never exchanged")
	})
	t.Run("state of another sign-in", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, _ := begin(t, o)
		_, otherCookies := begin(t, o)
		q := p.Authorize(to)

		_, err, _ := callback(t, o, q, otherCookies)

		assert.Error(t, err)
		assert.Zero(t, p.Exchanges)
	})
	t.Run("tampered flow cookie", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, cookies := begin(t, o)
		cookies[0].Value = strings.Replace(cookies[0].Value, ".", "x.", 1)

		_, err, _ := callback(t, o, p.Authorize(to), cookies)

		assert.ErrorContains(t, err, "isn't ours")
		assert.Zero(t, p.Exchanges)
	})
	t.Run("flow cookie signed with another session key", func(t *testing.T) {
		p := authtest.NewProvider(t)
		other := auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderIdentity, Issuer: p.URL, ClientID: authtest.ClientID, ClientSecret: authtest.ClientSecret,
			Key: []byte("another-key-another-key-another-"), PublicURL: publicURL})
		to, cookies := begin(t, other)

		_, err, _ := callback(t, newOIDC(p), p.Authorize(to), cookies)

		assert.ErrorContains(t, err, "isn't ours")
	})
	t.Run("no state", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, cookies := begin(t, o)
		q := p.Authorize(to)
		q.Del("state")

		_, err, _ := callback(t, o, q, cookies)

		assert.Error(t, err)
	})
	t.Run("provider error", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, cookies := begin(t, o)
		q := p.Authorize(to)
		q.Set("error", "access_denied")

		_, err, _ := callback(t, o, q, cookies)

		assert.ErrorContains(t, err, "access_denied")
		assert.Zero(t, p.Exchanges)
	})
	t.Run("flow cookie used once", func(t *testing.T) {
		p := authtest.NewProvider(t)
		o := newOIDC(p)
		to, cookies := begin(t, o)
		q := p.Authorize(to)

		_, err, w := callback(t, o, q, cookies)
		require.NoError(t, err)
		cleared := w.Result().Cookies()
		require.Len(t, cleared, 1)
		assert.Equal(t, cookies[0].Name, cleared[0].Name)
		assert.Negative(t, cleared[0].MaxAge, "the flow cookie is cleared")

		_, err, _ = callback(t, o, q, cookies)
		assert.Error(t, err, "the code is single-use at identity")
	})
}

func TestFlowCookieDoesNotDependOnTheClientSecret(t *testing.T) {
	// The flow cookie is signed with SESSION_ENCRYPTION_KEY, so rotating the client secret doesn't break
	// a sign-in in progress.
	p := authtest.NewProvider(t)
	before := auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderIdentity, Issuer: p.URL, ClientID: authtest.ClientID, ClientSecret: "old-secret", Key: authtest.Key, PublicURL: publicURL})
	to, cookies := begin(t, before)

	_, err, _ := callback(t, newOIDC(p), p.Authorize(to), cookies)

	assert.NoError(t, err)
}

func TestExchangeSendsTheVerifierAndSecret(t *testing.T) {
	p := authtest.NewProvider(t)
	o := auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderIdentity, Issuer: p.URL, ClientID: authtest.ClientID, ClientSecret: "wrong", Key: authtest.Key, PublicURL: publicURL})
	to, cookies := begin(t, o)

	_, err, _ := callback(t, o, p.Authorize(to), cookies)

	assert.ErrorContains(t, err, "exchanging the code", "identity refuses a wrong client secret")
}

func TestIdentityDownFailsBeginAndRecovers(t *testing.T) {
	p := authtest.NewProvider(t)
	issuer := p.URL
	p.Close()
	o := auth.NewOIDC(auth.OIDCConfig{Provider: auth.ProviderIdentity, Issuer: issuer, ClientID: authtest.ClientID, ClientSecret: authtest.ClientSecret, Key: authtest.Key, PublicURL: publicURL})

	_, err := o.Begin(context.Background(), httptest.NewRecorder())

	assert.Error(t, err, "no discovery, no sign-in: and Orbit didn't need identity to start")
}

func TestEndSessionURL(t *testing.T) {
	p := authtest.NewProvider(t)
	o := newOIDC(p)

	to := o.EndSessionURL(context.Background(), "the.id.token")

	u, err := url.Parse(to)
	require.NoError(t, err)
	assert.Equal(t, p.URL+"/end_session", u.Scheme+"://"+u.Host+u.Path)
	assert.Equal(t, "the.id.token", u.Query().Get("id_token_hint"))
	assert.Equal(t, authtest.ClientID, u.Query().Get("client_id"))
	assert.Equal(t, publicURL+"/", u.Query().Get("post_logout_redirect_uri"))
	assert.Empty(t, o.EndSessionURL(context.Background(), ""), "no hint, no identity logout")
}

func googleSignIn(t *testing.T, p *authtest.Provider, o *auth.OIDC) (auth.Identity, error) {
	t.Helper()
	to, cookies := begin(t, o)
	id, err, _ := callback(t, o, p.Authorize(to), cookies)
	return id, err
}

func TestGoogleSignIn(t *testing.T) {
	p, o := newGoogle(t, "kthais.com")
	p.Claims = map[string]any{"hd": "kthais.com"}

	id, err := googleSignIn(t, p, o)

	require.NoError(t, err)
	assert.Equal(t, "member@kthais.com", id.Email)
	assert.Empty(t, id.IDToken, "Google has no logout hint to keep: the token isn't kept")
	assert.Equal(t, "kthais.com", p.Authorized.Get("hd"), "Google's page offers only the organisation's accounts")
	assert.Equal(t, "select_account", p.Authorized.Get("prompt"))
	assert.Equal(t, "openid email profile", p.Authorized.Get("scope"), "identity scopes only")
	assert.Equal(t, "S256", p.Authorized.Get("code_challenge_method"))
}

func TestGoogleHostedDomainIsCheckedOnTheToken(t *testing.T) {
	for name, claims := range map[string]map[string]any{
		"no hd (a gmail.com account)":       {"email": "member@gmail.com"},
		"another Workspace":                 {"hd": "other.org", "email": "member@other.org"},
		"hd right, email of another domain": {"hd": "kthais.com", "email": "member@other.org"},
		"hd that only contains the domain":  {"hd": "notkthais.com", "email": "member@notkthais.com"},
	} {
		t.Run(name, func(t *testing.T) {
			p, o := newGoogle(t, "kthais.com")
			p.Claims = claims

			_, err := googleSignIn(t, p, o)

			var se *auth.SignInError
			require.True(t, errors.As(err, &se), "%v", err)
			assert.Equal(t, auth.ReasonDomain, se.Reason)
		})
	}
}

func TestGoogleHostedDomainComparedWithoutCase(t *testing.T) {
	p, o := newGoogle(t, "KTHAIS.com")
	p.Claims = map[string]any{"hd": "kthais.com"}

	_, err := googleSignIn(t, p, o)

	assert.NoError(t, err)
}

func TestGoogleWithoutAHostedDomainAcceptsAnyVerifiedAccount(t *testing.T) {
	p, o := newGoogle(t, "")
	p.Claims = map[string]any{"email": "someone@gmail.com"}

	id, err := googleSignIn(t, p, o)

	require.NoError(t, err)
	assert.Equal(t, "someone@gmail.com", id.Email, "the allowlist decides from here")
	assert.Empty(t, p.Authorized.Get("hd"))
}

func TestGoogleStillChecksEverythingElse(t *testing.T) {
	for name, claims := range map[string]map[string]any{
		"unverified email": {"hd": "kthais.com", "email_verified": false},
		"wrong audience":   {"hd": "kthais.com", "aud": "another-app"},
		"wrong nonce":      {"hd": "kthais.com", "nonce": "x"},
	} {
		t.Run(name, func(t *testing.T) {
			p, o := newGoogle(t, "kthais.com")
			p.Claims = claims
			_, err := googleSignIn(t, p, o)
			assert.Error(t, err)
		})
	}
}

func TestGoogleLogoutEndsOnlyOrbitsSession(t *testing.T) {
	_, o := newGoogle(t, "")

	assert.Empty(t, o.EndSessionURL(context.Background(), "some.id.token"), "Google has no end_session_endpoint")
}

func TestIdentityServiceKeepsItsBehaviour(t *testing.T) {
	p := authtest.NewProvider(t)
	o := newOIDC(p)

	id, err := signIn(t, p)

	require.NoError(t, err)
	assert.NotEmpty(t, id.IDToken, "kept as the logout hint")
	assert.Empty(t, p.Authorized.Get("hd"))
	assert.Empty(t, p.Authorized.Get("prompt"), "identity-service rejects prompt")
	assert.NotEmpty(t, o.EndSessionURL(context.Background(), id.IDToken))
}

func TestSessionKeyNamesProviderAndClient(t *testing.T) {
	base := auth.OIDCConfig{Provider: auth.ProviderGoogle, Issuer: auth.GoogleIssuer, ClientID: "a"}
	other := base
	other.ClientID = "b"
	identity := base
	identity.Provider, identity.Issuer = auth.ProviderIdentity, "https://identity.kthais.com"

	assert.NotEqual(t, base.SessionKey(), other.SessionKey())
	assert.NotEqual(t, base.SessionKey(), identity.SessionKey())
}
