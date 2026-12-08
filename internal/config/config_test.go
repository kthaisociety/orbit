package config

import (
	"encoding/base64"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/growth-portal/internal/auth"
)

func deployed(t *testing.T, env string) {
	t.Helper()
	for k, v := range map[string]string{
		"APP_ENV":             env,
		"DATABASE_URL":        "postgres://x",
		"LUMA_SERVICE_URL":    "http://luma",
		"LUMA_SERVICE_SECRET": "s",
		"PUBLIC_URL":          "https://orbit-staging.kthais.com",
		"OIDC_PROVIDER":       "identity-service",
		"OIDC_ISSUER":         "https://identity-staging.kthais.com",
		"OIDC_CLIENT_ID":      "growth-portal-staging",
		"OIDC_CLIENT_SECRET":  "secret",
		// openssl rand -base64 32 (a fixed test value)
		"SESSION_ENCRYPTION_KEY":    "q83vEjRWeJq7zN4P0O1Qk2l3m4n5o6p7q8r9s0t1u2s=",
		"ORBIT_ALLOWED_EMAILS":      "a@kthais.com, B@kthais.com",
		"ORBIT_SYNC_EMAILS":         "b@kthais.com",
		"SIGN_IN_DOMAIN":            "kthais.com",
		"SYNC_MODE":                 "",
		"SYNC_MAX_REMOVALS":         "",
		"LUMA_SERVICE_WRITE_SECRET": "",
		"DEV_USER_EMAIL":            "",
		"HOST":                      "",
	} {
		t.Setenv(k, v)
	}
}

func local(t *testing.T) {
	t.Helper()
	deployed(t, EnvLocal)
	for _, k := range []string{"PUBLIC_URL", "OIDC_PROVIDER", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "SESSION_ENCRYPTION_KEY"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOST", "127.0.0.1")
	t.Setenv("DEV_USER_EMAIL", "dev@kthais.com")
}

func TestDeployedConfigIsValid(t *testing.T) {
	for _, env := range []string{EnvStaging, EnvProduction} {
		deployed(t, env)
		c := Load()
		require.NoError(t, c.Validate(), env)
		assert.Nil(t, c.DevUser())
		assert.True(t, c.OIDCEnabled())
		assert.Equal(t, []string{"a@kthais.com", "b@kthais.com"}, c.AllowedEmails, "lowercased, sorted")
		assert.Equal(t, []string{"b@kthais.com"}, c.SyncEmails)
	}
}

func TestAppEnvDefaultsToProduction(t *testing.T) {
	local(t)
	t.Setenv("APP_ENV", "")

	c := Load()

	assert.Equal(t, EnvProduction, c.AppEnv, "empty APP_ENV is production")
	assert.ErrorContains(t, c.Validate(), "DEV_USER_EMAIL is only allowed with APP_ENV=local",
		"so a forgotten APP_ENV can't switch on the dev user")

	require.NoError(t, os.Unsetenv("APP_ENV"))
	assert.Equal(t, EnvProduction, Load().AppEnv, "unset APP_ENV is production")
}

func TestUnknownAppEnvIsRefused(t *testing.T) {
	deployed(t, "prod")

	assert.ErrorContains(t, Load().Validate(), "APP_ENV must be")
}

func TestDevUserIsOnlyForLocal(t *testing.T) {
	t.Run("local, loopback, no OIDC: allowed", func(t *testing.T) {
		local(t)
		c := Load()
		require.NoError(t, c.Validate())
		require.NotNil(t, c.DevUser())
		assert.Equal(t, "dev@kthais.com", c.DevUser().Email)
	})
	for _, env := range []string{EnvStaging, EnvProduction} {
		t.Run("refused in "+env, func(t *testing.T) {
			deployed(t, env)
			t.Setenv("DEV_USER_EMAIL", "dev@kthais.com")
			assert.ErrorContains(t, Load().Validate(), "DEV_USER_EMAIL is only allowed with APP_ENV=local")
		})
	}
	t.Run("refused when bound to every interface", func(t *testing.T) {
		local(t)
		t.Setenv("HOST", "")
		assert.ErrorContains(t, Load().Validate(), "loopback")
	})
	t.Run("refused on a public address", func(t *testing.T) {
		local(t)
		t.Setenv("HOST", "0.0.0.0")
		assert.ErrorContains(t, Load().Validate(), "loopback")
	})
	t.Run("refused next to an OIDC client", func(t *testing.T) {
		local(t)
		t.Setenv("OIDC_ISSUER", "http://127.0.0.1:8010")
		t.Setenv("OIDC_CLIENT_ID", "local")
		t.Setenv("OIDC_CLIENT_SECRET", "s")
		t.Setenv("PUBLIC_URL", "http://127.0.0.1:8000")
		assert.ErrorContains(t, Load().Validate(), "can't be set together")
	})
}

func TestDeployedNeedsRealSignIn(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("OIDC_CLIENT_SECRET", "")
	t.Setenv("PUBLIC_URL", "")

	err := Load().Validate()

	assert.ErrorContains(t, err, "OIDC_CLIENT_SECRET")
	assert.ErrorContains(t, err, "PUBLIC_URL")
}

func TestDeployedOriginsMustBeHTTPS(t *testing.T) {
	deployed(t, EnvStaging)
	t.Setenv("PUBLIC_URL", "http://orbit-staging.kthais.com")
	t.Setenv("OIDC_ISSUER", "http://identity-staging.kthais.com")

	err := Load().Validate()

	assert.ErrorContains(t, err, "PUBLIC_URL must use https")
	assert.ErrorContains(t, err, "OIDC_ISSUER must use https")
}

func TestPublicURLMustBeAnOrigin(t *testing.T) {
	deployed(t, EnvStaging)
	t.Setenv("PUBLIC_URL", "https://orbit-staging.kthais.com/app?x=1")

	assert.ErrorContains(t, Load().Validate(), "must be an origin")
}

func TestLocalOIDCMayUseHTTPOnLoopback(t *testing.T) {
	deployed(t, EnvLocal)
	t.Setenv("PUBLIC_URL", "http://127.0.0.1:8000")
	t.Setenv("OIDC_ISSUER", "http://localhost:8010")

	assert.NoError(t, Load().Validate())
}

func TestEmptyAllowlistsAreValidButGrantNothing(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("ORBIT_ALLOWED_EMAILS", "")
	t.Setenv("ORBIT_SYNC_EMAILS", "")

	c := Load()
	require.NoError(t, c.Validate(), "starting without a list is fine: it lets nobody in")
	assert.False(t, c.Policy().Allows("a@kthais.com"))
}

func TestSyncEmailsMustAlsoBeAllowed(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("ORBIT_SYNC_EMAILS", "c@kthais.com")

	assert.ErrorContains(t, Load().Validate(), "c@kthais.com is in ORBIT_SYNC_EMAILS but not in ORBIT_ALLOWED_EMAILS")
}

func TestMalformedEmails(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("ORBIT_ALLOWED_EMAILS", "a@kthais.com,not-an-email")

	assert.ErrorContains(t, Load().Validate(), `"not-an-email"`)
}

func TestPolicyUsesTheDomain(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("ORBIT_ALLOWED_EMAILS", "a@kthais.com,a@gmail.com")
	t.Setenv("SIGN_IN_DOMAIN", "@KTHAIS.com")

	p := Load().Policy()

	assert.True(t, p.Allows("a@kthais.com"))
	assert.False(t, p.Allows("a@gmail.com"))
}

func TestSessionEncryptionKey(t *testing.T) {
	t.Run("required with OIDC", func(t *testing.T) {
		deployed(t, EnvProduction)
		t.Setenv("SESSION_ENCRYPTION_KEY", "")
		assert.ErrorContains(t, Load().Validate(), "SESSION_ENCRYPTION_KEY")
	})
	t.Run("not needed for the dev user", func(t *testing.T) {
		local(t)
		assert.NoError(t, Load().Validate())
	})
	for name, value := range map[string]string{
		"too short":  "c2hvcnQ=",
		"too long":   "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWYwMTIzNDU2Nzg5YWJjZGVm",
		"not base64": "not base64 at all!!",
	} {
		t.Run("refused: "+name, func(t *testing.T) {
			deployed(t, EnvStaging)
			t.Setenv("SESSION_ENCRYPTION_KEY", value)
			assert.ErrorContains(t, Load().Validate(), "SESSION_ENCRYPTION_KEY must be")
		})
	}
	t.Run("standard and URL-safe base64, padded or not", func(t *testing.T) {
		key := []byte("0123456789abcdef0123456789abcdef")
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			deployed(t, EnvStaging)
			t.Setenv("SESSION_ENCRYPTION_KEY", enc.EncodeToString(key))
			c := Load()
			require.NoError(t, c.Validate())
			got, err := c.SessionKey()
			require.NoError(t, err)
			assert.Equal(t, key, got)
		}
	})
}

func TestSyncSettings(t *testing.T) {
	t.Run("dry-run by default, 100 removals", func(t *testing.T) {
		deployed(t, EnvProduction)
		c := Load()
		require.NoError(t, c.Validate())
		assert.Equal(t, "dry-run", c.SyncMode)
		assert.Equal(t, 100, c.SyncMaxRemovals)
	})
	t.Run("apply needs the write secret", func(t *testing.T) {
		deployed(t, EnvProduction)
		t.Setenv("SYNC_MODE", "apply")
		assert.ErrorContains(t, Load().Validate(), "SYNC_MODE=apply needs LUMA_SERVICE_WRITE_SECRET")
		t.Setenv("LUMA_SERVICE_WRITE_SECRET", "w")
		assert.NoError(t, Load().Validate())
	})
	t.Run("write secret must differ from the read secret", func(t *testing.T) {
		deployed(t, EnvProduction)
		t.Setenv("LUMA_SERVICE_WRITE_SECRET", "s")
		assert.ErrorContains(t, Load().Validate(), "must differ")
	})
	t.Run("unknown mode", func(t *testing.T) {
		deployed(t, EnvProduction)
		t.Setenv("SYNC_MODE", "yes")
		assert.ErrorContains(t, Load().Validate(), "SYNC_MODE must be dry-run or apply")
	})
	for _, v := range []string{"-1", "lots", "1.5"} {
		t.Run("bad SYNC_MAX_REMOVALS "+v, func(t *testing.T) {
			deployed(t, EnvProduction)
			t.Setenv("SYNC_MAX_REMOVALS", v)
			assert.ErrorContains(t, Load().Validate(), "SYNC_MAX_REMOVALS")
		})
	}
}

func google(t *testing.T, env string) {
	t.Helper()
	deployed(t, env)
	t.Setenv("OIDC_PROVIDER", "google")
	t.Setenv("OIDC_ISSUER", "")
	t.Setenv("OIDC_CLIENT_ID", "123-abc.apps.googleusercontent.com")
}

func TestGoogleProvider(t *testing.T) {
	t.Run("issuer defaults to Google", func(t *testing.T) {
		google(t, EnvProduction)
		c := Load()
		require.NoError(t, c.Validate())
		assert.Equal(t, auth.GoogleIssuer, c.OIDCIssuer)
		assert.Equal(t, "kthais.com", c.HostedDomain(), "SIGN_IN_DOMAIN is Google's hosted domain")
	})
	t.Run("Google's issuer written out is fine", func(t *testing.T) {
		google(t, EnvStaging)
		t.Setenv("OIDC_ISSUER", "https://accounts.google.com/")
		assert.NoError(t, Load().Validate())
	})
	t.Run("another issuer is refused outside local", func(t *testing.T) {
		google(t, EnvProduction)
		t.Setenv("OIDC_ISSUER", "https://evil.example")
		assert.ErrorContains(t, Load().Validate(), "OIDC_ISSUER must be https://accounts.google.com")
	})
	t.Run("a local fake issuer is allowed", func(t *testing.T) {
		google(t, EnvLocal)
		t.Setenv("OIDC_ISSUER", "http://127.0.0.1:9999")
		t.Setenv("PUBLIC_URL", "http://127.0.0.1:8000")
		assert.NoError(t, Load().Validate())
	})
	t.Run("without SIGN_IN_DOMAIN, no hosted domain", func(t *testing.T) {
		google(t, EnvProduction)
		t.Setenv("SIGN_IN_DOMAIN", "")
		c := Load()
		require.NoError(t, c.Validate())
		assert.Empty(t, c.HostedDomain())
	})
	t.Run("identity-service has no hosted domain", func(t *testing.T) {
		deployed(t, EnvProduction)
		assert.Empty(t, Load().HostedDomain())
	})
}

func TestProviderIsRequiredAndChecked(t *testing.T) {
	deployed(t, EnvProduction)
	t.Setenv("OIDC_PROVIDER", "")
	assert.ErrorContains(t, Load().Validate(), "OIDC_PROVIDER")

	t.Setenv("OIDC_PROVIDER", "okta")
	assert.ErrorContains(t, Load().Validate(), `OIDC_PROVIDER must be google or identity-service, not "okta"`)
}

func TestDevUserRefusedNextToGoogle(t *testing.T) {
	local(t)
	t.Setenv("OIDC_PROVIDER", "google")

	assert.ErrorContains(t, Load().Validate(), "can't be set together")
}
