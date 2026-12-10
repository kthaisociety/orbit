# 0004. Sign in through identity-service; access by allowlist

Status: Proposed. Until identity-service is live, Orbit signs in with Google directly: see
[0006](0006-sign-in-with-google-until-identity-service.md). Everything here applies to both, except the
provider-specific parts 0006 lists. Access by allowlist is superseded by
[0009](0009-users-and-roles-in-orbit.md): users and roles in Orbit's database.

## Context
Until now every request was signed in as a simulated dev user (PCR 0006), which protects nothing.
identity-service is every KTHAIS app's OIDC provider (its ADR 0004). Its tokens say who someone is and
carry `roles` (`user`, `member`, `admin`), but anyone with a Google account can sign in, and there is no
Growth team role or group.

## Decision
- **Sign-in:** Orbit is an OIDC client of identity-service, using the authorization code flow with PKCE
  S256, run from the backend with `coreos/go-oidc` and `x/oauth2` (as Lucid does).
  - `GET /auth/login` sets a signed flow cookie (state, nonce, verifier; 10 minutes, one per sign-in).
  - `GET /auth/callback` checks the state and verifies the ID token: signature, issuer, audience,
    authorized party, expiry, nonce, and `email_verified`.
  - Orbit asks for no `offline_access` and keeps no refresh tokens.
- **Authorization:** two allowlists, checked on every request, not only at sign-in.
  - `ORBIT_ALLOWED_EMAILS` may use Orbit.
  - `ORBIT_SYNC_EMAILS`, which must be a subset, may also refresh the Luma tags.
  - Empty lists let nobody in. `SIGN_IN_DOMAIN` can also require the organisation's domain.
  - A refused account gets no session, and its identity session is ended, so the next sign-in can pick
    another account.
  - The `roles` claim isn't used: none of its values means "Growth team".
- **Sessions:** a 32-byte random token in a `__Host-orbit_session` cookie (HttpOnly, Secure,
  SameSite=Lax), stored as its SHA-256 in Postgres.
  - Sessions last 12 hours, like identity's own. Signing in replaces the browser's old session.
- **The stored ID token:** identity requires `id_token_hint` to end its session on logout, and it can't
  be rebuilt, so the session row keeps it. It's AES-GCM encrypted and deleted with the session.
  - identity accepts an expired hint (`ValidateEndSessionRequest`), so the 12-hour session outliving
    the 1-hour token is fine.
  - Without the hint, signing out would leave the identity session alive, and the next sign-in would be
    silent.
- **Logout:** `POST /auth/logout` deletes the session, then the browser goes to identity's
  `end_session`.
- **Cross-site requests:** every state-changing request needs the `X-Orbit-Request` header, plus an
  `Origin` equal to `PUBLIC_URL`, or `Sec-Fetch-Site: same-origin` when there's no `Origin`. This is on
  top of SameSite=Lax.
- **Keys:** `SESSION_ENCRYPTION_KEY` (32 random bytes, base64) is Orbit's own secret, separate from the
  OIDC client secret so each rotates on its own. Two keys are derived from it with HMAC-SHA256, one per
  purpose: the flow cookie's signing key and the ID-token encryption key.
  - Rotating it cancels sign-ins in progress and makes stored hints unreadable. Sessions stay; sign-out
    then ends only Orbit's session.
- **The dev user** (PCR 0006) stays for laptops only. The server refuses to start with
  `DEV_USER_EMAIL` unless `APP_ENV=local`, `HOST` is loopback, and no OIDC client is set. An unset
  `APP_ENV` means `production`.
- **The public health check** says only healthy or unhealthy; the cause goes to the log.

## Consequences
- Who may use Orbit is in `deployments`' `project.yaml`, not OpenBao: it decides who sees member data,
  so every change is a reviewed PR. The lists aren't secret, since signing in still needs a kthais.com
  account.
- Orbit starts without identity being reachable: discovery happens at the first sign-in.
- Each environment needs its own identity client. Production can't sign in until identity production
  runs.
- When identity offers a Growth group or app role, it replaces the allowlists. The policy check is the
  only place that changes.
