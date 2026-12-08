// Package config reads every setting from the environment, once, at boot.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/kthaisociety/growth-portal/internal/auth"
)

const (
	EnvLocal      = "local"
	EnvStaging    = "staging"
	EnvProduction = "production"
)

type Config struct {
	// AppEnv unset means production, so a forgotten setting can never switch on the dev user.
	AppEnv string

	// Host is the bind address. Empty binds all interfaces, which the container needs. Set it to
	// 127.0.0.1 for local dev: a dev machine with a public IP exposes anything bound to 0.0.0.0.
	Host string
	Port string

	PublicURL string

	// DatabaseURL is a Postgres connection string, e.g.
	// postgres://growth:growth@127.0.0.1:5435/growth?sslmode=disable.
	DatabaseURL string

	// LumaServiceURL is luma-service's base URL, no trailing slash, e.g.
	// http://<luma-service app name>:8000 on dokploy-network.
	LumaServiceURL string
	// LumaServiceSecret is sent as X-Service-Secret; luma-service's LUMA_SERVICE_SECRET.
	LumaServiceSecret string
	// LumaServiceWriteSecret is separate from the read secret, and only handed to the client in apply mode.
	LumaServiceWriteSecret string

	// SyncMode dry-run (the default) writes nothing.
	SyncMode        string
	SyncMaxRemovals int

	OIDCProvider     string
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	// SessionEncryptionKey is independent of the client secret, so each can be rotated on its own.
	SessionEncryptionKey string

	// Empty lists mean nobody: access is never granted by default.
	AllowedEmails []string
	SyncEmails    []string
	SignInDomain  string

	// DevUserEmail signs every request in as this user; Validate refuses it outside local.
	DevUserEmail string
}

func Load() *Config {
	c := load()
	if c.OIDCProvider == auth.ProviderGoogle && c.OIDCIssuer == "" {
		c.OIDCIssuer = auth.GoogleIssuer
	}
	return c
}

func load() *Config {
	return &Config{
		AppEnv:                 appEnv(),
		Host:                   getEnv("HOST", ""),
		Port:                   getEnv("PORT", "8000"),
		PublicURL:              strings.TrimSuffix(strings.TrimSpace(getEnv("PUBLIC_URL", "")), "/"),
		DatabaseURL:            getEnv("DATABASE_URL", ""),
		LumaServiceURL:         strings.TrimSuffix(getEnv("LUMA_SERVICE_URL", ""), "/"),
		LumaServiceSecret:      getEnv("LUMA_SERVICE_SECRET", ""),
		LumaServiceWriteSecret: getEnv("LUMA_SERVICE_WRITE_SECRET", ""),
		SyncMode:               syncMode(),
		SyncMaxRemovals:        intEnv("SYNC_MAX_REMOVALS", 100),
		OIDCProvider:           strings.ToLower(strings.TrimSpace(getEnv("OIDC_PROVIDER", ""))),
		OIDCIssuer:             strings.TrimSuffix(strings.TrimSpace(getEnv("OIDC_ISSUER", "")), "/"),
		OIDCClientID:           strings.TrimSpace(getEnv("OIDC_CLIENT_ID", "")),
		OIDCClientSecret:       strings.TrimSpace(getEnv("OIDC_CLIENT_SECRET", "")),
		SessionEncryptionKey:   strings.TrimSpace(getEnv("SESSION_ENCRYPTION_KEY", "")),
		AllowedEmails:          emailList(getEnv("ORBIT_ALLOWED_EMAILS", "")),
		SyncEmails:             emailList(getEnv("ORBIT_SYNC_EMAILS", "")),
		SignInDomain:           strings.ToLower(strings.TrimPrefix(strings.TrimSpace(getEnv("SIGN_IN_DOMAIN", "")), "@")),
		DevUserEmail:           strings.TrimSpace(getEnv("DEV_USER_EMAIL", "")),
	}
}

func (c *Config) DevUser() *auth.User {
	if c.DevUserEmail == "" {
		return nil
	}
	return &auth.User{Subject: "dev", Email: strings.ToLower(c.DevUserEmail), Name: "Dev User"}
}

func (c *Config) OIDCEnabled() bool {
	return c.OIDCProvider != "" || c.OIDCIssuer != "" || c.OIDCClientID != "" || c.OIDCClientSecret != ""
}

func (c *Config) HostedDomain() string {
	if c.OIDCProvider == auth.ProviderGoogle {
		return c.SignInDomain
	}
	return ""
}

func (c *Config) SessionKey() ([]byte, error) {
	raw := c.SessionEncryptionKey
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if key, err := enc.DecodeString(raw); err == nil {
			if len(key) != 32 {
				return nil, fmt.Errorf("SESSION_ENCRYPTION_KEY must be 32 bytes, base64-encoded (openssl rand -base64 32); it decodes to %d", len(key))
			}
			return key, nil
		}
	}
	return nil, errors.New("SESSION_ENCRYPTION_KEY must be base64 (openssl rand -base64 32)")
}

func (c *Config) Policy() auth.Policy {
	return auth.NewPolicy(c.AllowedEmails, c.SyncEmails, c.SignInDomain)
}

func (c *Config) Validate() error {
	var problems []string
	var missing []string
	require := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, name)
		}
	}
	require("DATABASE_URL", c.DatabaseURL)
	require("LUMA_SERVICE_URL", c.LumaServiceURL)
	require("LUMA_SERVICE_SECRET", c.LumaServiceSecret)

	switch c.AppEnv {
	case EnvLocal, EnvStaging, EnvProduction:
	default:
		problems = append(problems, fmt.Sprintf("APP_ENV must be local, staging or production, not %q", c.AppEnv))
	}

	// The dev user signs in everyone who can reach the server, so it's only for a laptop: local,
	// bound to loopback, and never next to real sign-in.
	if c.DevUserEmail != "" {
		switch {
		case c.AppEnv != EnvLocal:
			problems = append(problems, "DEV_USER_EMAIL is only allowed with APP_ENV=local")
		case !isLoopback(c.Host):
			problems = append(problems, "DEV_USER_EMAIL needs HOST to be a loopback address, e.g. 127.0.0.1")
		case c.OIDCEnabled():
			problems = append(problems, "DEV_USER_EMAIL can't be set together with an OIDC client: use one or the other")
		}
	}

	if c.OIDCEnabled() || c.AppEnv != EnvLocal {
		require("OIDC_PROVIDER", c.OIDCProvider)
		switch c.OIDCProvider {
		case "":
		case auth.ProviderGoogle:
			// Only a local test may point "google" at another issuer (a fake).
			if c.OIDCIssuer != auth.GoogleIssuer && c.AppEnv != EnvLocal {
				problems = append(problems, "with OIDC_PROVIDER=google, OIDC_ISSUER must be "+auth.GoogleIssuer+" (or unset)")
			}
		case auth.ProviderIdentity:
		default:
			problems = append(problems, fmt.Sprintf("OIDC_PROVIDER must be google or identity-service, not %q", c.OIDCProvider))
		}
		require("OIDC_ISSUER", c.OIDCIssuer)
		require("OIDC_CLIENT_ID", c.OIDCClientID)
		require("OIDC_CLIENT_SECRET", c.OIDCClientSecret)
		require("PUBLIC_URL", c.PublicURL)
		require("SESSION_ENCRYPTION_KEY", c.SessionEncryptionKey)
		if c.SessionEncryptionKey != "" {
			if _, err := c.SessionKey(); err != nil {
				problems = append(problems, err.Error())
			}
		}
		if c.PublicURL != "" {
			if err := checkOrigin("PUBLIC_URL", c.PublicURL, c.AppEnv == EnvLocal); err != nil {
				problems = append(problems, err.Error())
			}
		}
		if c.OIDCIssuer != "" {
			if err := checkOrigin("OIDC_ISSUER", c.OIDCIssuer, c.AppEnv == EnvLocal); err != nil {
				problems = append(problems, err.Error())
			}
		}
	}

	switch c.SyncMode {
	case "dry-run":
	case "apply":
		if strings.TrimSpace(c.LumaServiceWriteSecret) == "" {
			problems = append(problems, "SYNC_MODE=apply needs LUMA_SERVICE_WRITE_SECRET")
		}
	default:
		problems = append(problems, fmt.Sprintf("SYNC_MODE must be dry-run or apply, not %q", c.SyncMode))
	}
	if c.SyncMaxRemovals < 0 {
		problems = append(problems, "SYNC_MAX_REMOVALS must be a number, 0 or more")
	}
	if c.LumaServiceWriteSecret != "" && c.LumaServiceWriteSecret == c.LumaServiceSecret {
		problems = append(problems, "LUMA_SERVICE_WRITE_SECRET must differ from LUMA_SERVICE_SECRET")
	}

	for _, e := range append(slices.Clone(c.AllowedEmails), c.SyncEmails...) {
		if !strings.Contains(e, "@") {
			problems = append(problems, fmt.Sprintf("%q in ORBIT_ALLOWED_EMAILS or ORBIT_SYNC_EMAILS isn't an email address", e))
		}
	}
	// The lists can't disagree about a person: sync implies access.
	for _, e := range c.SyncEmails {
		if !slices.Contains(c.AllowedEmails, e) {
			problems = append(problems, fmt.Sprintf("%s is in ORBIT_SYNC_EMAILS but not in ORBIT_ALLOWED_EMAILS", e))
		}
	}

	if len(missing) > 0 {
		slices.Sort(missing)
		problems = append([]string{"missing required environment variables: " + strings.Join(missing, ", ")}, problems...)
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// checkOrigin allows plain http only on a loopback host, and only locally.
func checkOrigin(name, raw string, local bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s must be an origin such as https://orbit.kthais.com", name)
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && local && isLoopback(u.Hostname()):
		return nil
	default:
		return fmt.Errorf("%s must use https (http only on localhost with APP_ENV=local)", name)
	}
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func emailList(raw string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		e := strings.ToLower(strings.TrimSpace(f))
		if e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.Sort(out)
	return out
}

// syncMode: unset or empty is dry-run, the safe choice.
func syncMode() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("SYNC_MODE"))); v != "" {
		return v
	}
	return "dry-run"
}

// intEnv returns -1 for a value that isn't a number, which Validate refuses.
func intEnv(key string, fallback int) int {
	raw := strings.TrimSpace(getEnv(key, ""))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// appEnv: unset or empty is production, the safe choice.
func appEnv() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))); v != "" {
		return v
	}
	return EnvProduction
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
