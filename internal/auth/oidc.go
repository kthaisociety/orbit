package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Providers (docs/adr/0006). The flow, token checks, sessions and allowlists are the same for both.
const (
	ProviderGoogle   = "google"
	ProviderIdentity = "identity-service"
)

const GoogleIssuer = "https://accounts.google.com"

type OIDCConfig struct {
	Provider     string
	Issuer       string
	ClientID     string
	ClientSecret string
	// Key is SESSION_ENCRYPTION_KEY, not derived from the client secret, so each rotates on its own.
	Key       []byte
	PublicURL string
	// HostedDomain, with Google, is the Workspace accounts must belong to. Checked on the ID token's hd
	// claim; a gmail.com account has none and is refused.
	HostedDomain string
}

// SessionKey is stored with each session; one made with another provider or client isn't accepted, so
// switching either signs everyone out.
func (c OIDCConfig) SessionKey() string { return c.Provider + " " + c.Issuer + " " + c.ClientID }

// endsSessions: identity-service ends its own session on logout, given the ID token as a hint. Google
// has no end_session_endpoint, so signing out of Orbit doesn't sign anyone out of Google.
func (c OIDCConfig) endsSessions() bool { return c.Provider == ProviderIdentity }

func (c OIDCConfig) redirectURL() string   { return c.PublicURL + "/auth/callback" }
func (c OIDCConfig) postLogoutURL() string { return c.PublicURL + "/" }

// OIDC runs the authorization code flow with PKCE. A signed cookie per sign-in holds its state, nonce
// and verifier, so two tabs don't interfere. Discovery is read on first use, not at startup, so Orbit
// starts even while the provider is down.
type OIDC struct {
	cfg    OIDCConfig
	key    []byte
	cookie cookieKind
	client *http.Client

	mu       sync.Mutex
	provider *oidcProvider
}

type oidcProvider struct {
	oauth      oauth2.Config
	verifier   *oidc.IDTokenVerifier
	endSession string
}

var providerTimeout = 15 * time.Second

const (
	flowCookie = "orbit_sign_in"
	flowTTL    = 10 * time.Minute
)

func NewOIDC(cfg OIDCConfig) *OIDC {
	return &OIDC{
		cfg:    cfg,
		key:    DeriveKey(cfg.Key, "sign-in flow"),
		cookie: cookieKindFor(cfg.PublicURL),
		client: &http.Client{Timeout: providerTimeout},
	}
}

func (o *OIDC) load(ctx context.Context) (*oidcProvider, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider != nil {
		return o.provider, nil
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, o.client), providerTimeout)
	defer cancel()
	p, err := oidc.NewProvider(ctx, o.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc provider %s: %w", o.cfg.Issuer, err)
	}
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	_ = p.Claims(&extra)
	o.provider = &oidcProvider{
		oauth: oauth2.Config{
			ClientID:     o.cfg.ClientID,
			ClientSecret: o.cfg.ClientSecret,
			Endpoint:     p.Endpoint(),
			RedirectURL:  o.cfg.redirectURL(),
			// No offline_access: Orbit keeps no refresh tokens.
			Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier:   p.VerifierContext(oidc.ClientContext(context.Background(), o.client), &oidc.Config{ClientID: o.cfg.ClientID}),
		endSession: extra.EndSession,
	}
	return o.provider, nil
}

// SignInError: Reason is safe to show; the wrapped error, which can hold claims, is for the log only.
type SignInError struct {
	Reason string
	Err    error
}

func (e *SignInError) Error() string { return e.Reason + ": " + e.Err.Error() }
func (e *SignInError) Unwrap() error { return e.Err }

const (
	ReasonFailed     = "failed"
	ReasonUnverified = "unverified"
	ReasonDomain     = "domain"
)

type flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Expires  int64  `json:"e"`
}

// flowCookieName uses part of the state to tell sign-ins apart; takeFlow still checks all of it.
func flowCookieName(state string) string {
	if len(state) > 16 {
		state = state[:16]
	}
	return flowCookie + "_" + state
}

func (o *OIDC) Begin(ctx context.Context, w http.ResponseWriter) (string, error) {
	p, err := o.load(ctx)
	if err != nil {
		return "", err
	}
	f := flow{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Expires: time.Now().Add(flowTTL).Unix()}
	writeFlow(w, o.cookie, o.key, f)
	opts := []oauth2.AuthCodeOption{oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)}
	if o.cfg.Provider == ProviderGoogle {
		// After "no access", someone with several accounts can pick another.
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "select_account"))
		if o.cfg.HostedDomain != "" {
			// Only filters Google's page; Finish checks the claim.
			opts = append(opts, oauth2.SetAuthURLParam("hd", o.cfg.HostedDomain))
		}
	}
	return p.oauth.AuthCodeURL(f.State, opts...), nil
}

func (o *OIDC) Provider() string { return o.cfg.Provider }

func (o *OIDC) HostedDomain() string { return o.cfg.HostedDomain }

func (o *OIDC) SessionKey() string { return o.cfg.SessionKey() }

// Identity: IDToken is set only for a provider that ends its session on logout.
type Identity struct {
	Subject string
	Email   string
	Name    string
	Roles   []string
	IDToken string
}

func (o *OIDC) Finish(w http.ResponseWriter, r *http.Request) (Identity, error) {
	q := r.URL.Query()
	f, err := takeFlow(w, r, o.cookie, o.key)
	if err != nil {
		return Identity{}, &SignInError{ReasonFailed, err}
	}
	if e := q.Get("error"); e != "" {
		return Identity{}, &SignInError{ReasonFailed, fmt.Errorf("provider: %s", e)}
	}
	p, err := o.load(r.Context())
	if err != nil {
		return Identity{}, &SignInError{ReasonFailed, err}
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(r.Context(), o.client), providerTimeout)
	defer cancel()

	token, err := p.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return Identity{}, &SignInError{ReasonFailed, fmt.Errorf("exchanging the code: %w", err)}
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, &SignInError{ReasonFailed, errors.New("no id_token in the token response")}
	}
	idToken, err := p.verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, &SignInError{ReasonFailed, fmt.Errorf("verifying the id_token: %w", err)}
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(f.Nonce)) != 1 {
		return Identity{}, &SignInError{ReasonFailed, errors.New("nonce doesn't match")}
	}
	var claims struct {
		Email         string   `json:"email"`
		EmailVerified bool     `json:"email_verified"`
		Name          string   `json:"name"`
		Roles         []string `json:"roles"`
		AuthorizedBy  string   `json:"azp"`
		HostedDomain  string   `json:"hd"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, &SignInError{ReasonFailed, fmt.Errorf("reading claims: %w", err)}
	}
	// With several audiences, the token must have been issued to us (OIDC Core 3.1.3.7).
	if len(idToken.Audience) > 1 && claims.AuthorizedBy != o.cfg.ClientID {
		return Identity{}, &SignInError{ReasonFailed, errors.New("token not issued to this client")}
	}
	if !slices.Contains(idToken.Audience, o.cfg.ClientID) {
		return Identity{}, &SignInError{ReasonFailed, errors.New("token not for this client")}
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if idToken.Subject == "" || email == "" {
		return Identity{}, &SignInError{ReasonFailed, errors.New("token has no subject or email")}
	}
	if !claims.EmailVerified {
		return Identity{}, &SignInError{ReasonUnverified, errors.New("email isn't verified")}
	}
	if o.cfg.Provider == ProviderGoogle && o.cfg.HostedDomain != "" {
		// The hd parameter can be removed from the URL by anyone; the claim is what decides.
		if !strings.EqualFold(claims.HostedDomain, o.cfg.HostedDomain) || !strings.HasSuffix(email, "@"+strings.ToLower(o.cfg.HostedDomain)) {
			return Identity{}, &SignInError{ReasonDomain, errors.New("not an account of the organisation's Google Workspace")}
		}
	}
	id := Identity{Subject: idToken.Subject, Email: email, Name: claims.Name, Roles: claims.Roles}
	if o.cfg.endsSessions() {
		// Only kept where logout needs it as the hint.
		id.IDToken = raw
	}
	return id, nil
}

// EndSessionURL is empty with Google: signing out then ends only Orbit's session.
func (o *OIDC) EndSessionURL(ctx context.Context, idToken string) string {
	if idToken == "" || !o.cfg.endsSessions() {
		return ""
	}
	p, err := o.load(ctx)
	if err != nil || p.endSession == "" {
		return ""
	}
	u, err := url.Parse(p.endSession)
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set("id_token_hint", idToken)
	q.Set("client_id", o.cfg.ClientID)
	q.Set("post_logout_redirect_uri", o.cfg.postLogoutURL())
	u.RawQuery = q.Encode()
	return u.String()
}

func writeFlow(w http.ResponseWriter, cookie cookieKind, key []byte, f flow) {
	payload, _ := json.Marshal(f)
	value := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(sign(key, payload))
	http.SetCookie(w, cookie.new(flowCookieName(f.State), value, flowTTL))
}

func takeFlow(w http.ResponseWriter, r *http.Request, cookie cookieKind, key []byte) (flow, error) {
	state := r.URL.Query().Get("state")
	var f flow
	if state == "" {
		return f, errors.New("no state")
	}
	name := flowCookieName(state)
	http.SetCookie(w, cookie.clear(name))
	c, err := r.Cookie(cookie.name(name))
	if err != nil {
		return f, errors.New("no sign-in in progress in this browser")
	}
	payload64, sig64, ok := strings.Cut(c.Value, ".")
	payload, err1 := base64.RawURLEncoding.DecodeString(payload64)
	sig, err2 := base64.RawURLEncoding.DecodeString(sig64)
	if !ok || err1 != nil || err2 != nil || !hmac.Equal(sig, sign(key, payload)) {
		return f, errors.New("the sign-in cookie isn't ours")
	}
	if err := json.Unmarshal(payload, &f); err != nil {
		return f, err
	}
	if time.Now().Unix() > f.Expires {
		return f, errors.New("the sign-in took too long")
	}
	if subtle.ConstantTimeCompare([]byte(state), []byte(f.State)) != 1 {
		return f, errors.New("state doesn't match")
	}
	return f, nil
}

func sign(key, payload []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(payload)
	return mac.Sum(nil)
}

func randomBytes() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return b
}

func randomString() string { return base64.RawURLEncoding.EncodeToString(randomBytes()) }
