# 0006. Sign in with Google until identity-service is live

Status: Proposed; the allowlists it mentions superseded by 0009

## Context
ADR 0004 signs people in through identity-service. Its production environment depends on IT-92 and the
shared integration requirements, with no date. Orbit's first deployment shouldn't wait for it. Lucid
faced the same choice and signs in with Google directly, with its own OAuth client (Lucid ADR 0004).

## Decision
- **One sign-in, two providers:** `OIDC_PROVIDER` is `google` or `identity-service`. The flow and every
  check are the same: authorization code with PKCE S256, signed flow cookie, state, nonce, signature,
  issuer, audience, authorized party, expiry, `email_verified`. So are sessions, encryption, CSRF
  protection and the allowlists. The provider changes only what follows.
- **Google:**
  - The issuer is `https://accounts.google.com`, and outside local nothing else is accepted.
  - Orbit asks for `openid email profile`: the name is shown in the account menu, and nothing else is
    requested.
  - `prompt=select_account`, so someone with several accounts can pick another after "no access".
- **Organisation accounts:** with Google, `SIGN_IN_DOMAIN` (e.g. `kthais.com`) is also the hosted
  domain.
  - Sign-in sends `hd`, so Google's page offers only those accounts. That's only a hint, and anyone can
    remove it from the URL.
  - The ID token's `hd` claim must equal the domain, and so must the email's domain. A gmail.com account
    has no `hd` and is refused with its own message.
  - The allowlists apply on top.
- **Logout:** Google has no `end_session_endpoint`. Signing out ends Orbit's session only; the person
  stays signed in to Google, which isn't Orbit's to end.
  - So with Google the ID token isn't stored at all. identity-service keeps its behaviour from ADR 0004:
    the token is kept, encrypted, as the logout hint.
- **Switching provider signs everyone out:** each session records the provider, issuer and client it
  was made with, and only those are accepted. Moving to identity-service, or to a new Google client,
  ends every session; existing sessions end when the migration runs.
- **The sign-in page** asks `GET /auth/provider` (public: provider and domain only) and names it:
  "Sign in with Google", "Use your kthais.com Google account."
- **Clients:** one Google OAuth client per environment, each with only its own callback. All
  credentials come from env; none is in the repo.

## Consequences
- Like Lucid, this departs from identity-service's ADR 0002 (only identity holds Google credentials)
  until identity is live. Moving over is config: `OIDC_PROVIDER=identity-service`, its issuer and client.
  Everyone signs in again once, and the Google clients are then deleted.
- `SIGN_IN_DOMAIN` should be set wherever Orbit runs with Google; without it, any verified Google
  account passes the provider check and only the allowlist stands in the way.
- Google user IDs (`sub`) differ from identity-service's. Orbit keys nothing on them (the allowlists
  are emails), so nothing needs migrating.
