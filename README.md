# growth-portal

**Orbit**, the KTHAIS growth team's internal platform. The repository, module, API and configuration keep
the name growth-portal; the [Orbit design system](docs/design/ORBIT_DESIGN_SYSTEM.md) covers the frontend.

Dashboards for the KTHAIS growth team: who is in the Luma "Community" tier, broken down by their
registration answers (graduation year, areas of interest, …). A proof of concept: until identity-service
is live, a dev user stands in for sign-in ([PCR 0006](docs/pcr/0006-simulated-sign-in-until-identity-service.md)).
People sign in with Google until identity-service is live ([ADR 0006](docs/adr/0006-sign-in-with-google-until-identity-service.md)),
through identity-service after that ([ADR 0004](docs/adr/0004-sign-in-through-identity-service.md)); either way only those
on Orbit's allowlist get in. The dev user remains for local development only.

One repo, one image: a Go server serves the JSON API under `/api` and the frontend (Vite + React, embedded
in the binary) on every other path. Member data comes from [luma-service](../luma-service).

## Running locally

Needs Go 1.26, Node 24 and Docker, plus luma-service running locally.

```sh
# 1. luma-service, in ../luma-service (see its README): listens on 127.0.0.1:8001
# 2. this app's database and config
docker compose up -d                      # Postgres on 127.0.0.1:5435
cp .env.example .env                      # LUMA_SERVICE_SECRET = luma-service's
# 3. the backend
go run ./cmd/server                       # 127.0.0.1:8000
# 4. the frontend, with hot reload
cd frontend && npm install && npm run dev      # http://127.0.0.1:5173, /api proxied to 8000
```

Or build the frontend once (`cd frontend && npm run build`) and open http://127.0.0.1:8000: the Go server
serves it, as in production.

## Tests

```sh
make test             # both halves; run `npm install` in frontend/ first
make test-backend     # go vet, go test -race ./...; database tests need `docker compose up -d`
make test-frontend    # lint, Vitest, build, in frontend/
```

## Database

The schema is SQL files in `internal/database/migrations/`, applied by the server at startup
([PCR 0007](docs/pcr/0007-sql-migrations.md)).

## API

| Route | Returns |
|---|---|
| `GET /api/health` | `{"service":"growth-portal","status":"healthy"}`, or 503 if the database is unreachable |
| `GET /auth/login`, `GET /auth/callback`, `POST /auth/logout` | sign-in with the configured provider, and sign-out ([ADR 0004](docs/adr/0004-sign-in-through-identity-service.md), [0006](docs/adr/0006-sign-in-with-google-until-identity-service.md)) |
| `GET /auth/provider` | public: `{"provider":"google","domain":"kthais.com"}`, for the sign-in page |
| `GET /api/me` | the signed-in user: `{"sub":"…","email":"…","name":"…","can_sync":false}`; 401 if no one is, 403 if not on the allowlist |
| `GET /api/community/sync` | the latest Refresh data run and `last_succeeded_at` ([ADR 0005](docs/adr/0005-refresh-data-keeps-tags-in-line.md)): counts and tag names only |
| `POST /api/community/sync` | starts Refresh data (only `ORBIT_SYNC_EMAILS`; needs the `X-Orbit-Request` header): 202, or 409 while one runs |
| `GET /api/community/demographics` | `{"member_count":N,"questions":[…],"normalized":{…}}`: aggregates only, see below |

`questions` is the answer-based view, unchanged:
`[{"question_id":"…","label":"…","answered":n,"values":[{"value":"2027","count":12}]}]`.
`normalized` is the tag-based view ([ADR 0003](docs/adr/0003-demographics-from-managed-tags.md)); every
`percentage` is of all `member_count` approved members, so multi-valued categories can sum past 100:

```json
{"source":"luma_tags",
 "coverage":{"managed_tagged":{"count":N,"percentage":p},"demographic_profile":{…},
             "missing_registration_data":{…},"untagged":{…},"conflicting_profile":n,"unrecognized_tags":n},
 "categories":[{"key":"field","label":"Field of study","multi_valued":true,"members":{"count":n,"percentage":p},
                "values":[{"value":"AI / Data","count":n,"percentage":p}]}, …]}
```

Categories are always `field`, `university`, `graduation`, `gender`, `interest`, in that order. Values
are by count, most first; graduation is chronological (`Alumni` first).

## Configuration

All from env, read by the Go server ([PCR 0001](docs/pcr/0001-config-from-env.md)); see `.env.example`.

| Variable | Secret | |
|---|---|---|
| `APP_ENV` | no | `local`, `staging` or `production`; unset is `production` |
| `DATABASE_URL` | yes | Postgres connection string |
| `LUMA_SERVICE_URL` | no | luma-service's base URL |
| `LUMA_SERVICE_SECRET` | yes | luma-service's shared secret |
| `LUMA_SERVICE_WRITE_SECRET` | yes | luma-service's write secret, for tag writes; required with `SYNC_MODE=apply`, must differ from the above |
| `SYNC_MODE` | no | `dry-run` (default): Refresh data plans and records changes without writing; `apply` writes them |
| `SYNC_MAX_REMOVALS` | no | a run removing more tag assignments than this is blocked; default `100`, `0` for no limit |
| `PUBLIC_URL` | no | Orbit's origin, e.g. `https://orbit.kthais.com`; required outside local |
| `OIDC_PROVIDER` | no | `google` (until identity-service is live) or `identity-service`; required outside local |
| `OIDC_ISSUER` | no | with `google`, `https://accounts.google.com` (the default, and the only value accepted outside local); with `identity-service`, e.g. `https://identity-staging.kthais.com` |
| `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | yes | Orbit's OAuth client with the provider, one per environment; changing it signs everyone out |
| `SESSION_ENCRYPTION_KEY` | yes | 32 random bytes, base64 (`openssl rand -base64 32`); signs sign-in flow cookies and encrypts stored ID tokens; required with OIDC, one per environment |
| `ORBIT_ALLOWED_EMAILS` | no | who may use Orbit, comma-separated; empty lets nobody in. Deployed: in `deployments`' `project.yaml`, changed by reviewed PR |
| `ORBIT_SYNC_EMAILS` | no | who may also refresh the Luma tags; must be a subset of the above. Deployed: as above |
| `SIGN_IN_DOMAIN` | no | e.g. `kthais.com`: emails must be in this domain; with `google`, also the Workspace (`hd`) accounts must belong to. Set it wherever Orbit runs with Google |
| `DEV_USER_EMAIL` | no | local development only: signs every request in as this user; refused unless `APP_ENV=local`, a loopback `HOST` and no OIDC client |
| `HOST`, `PORT` | no | default all interfaces, `8000` |

## Delivery

Like every KTHAIS app ([infrastructure/docs/app-delivery.md](https://github.com/kthaisociety/infrastructure/blob/main/docs/app-delivery.md)):
PRs need a Conventional Commit title; every merge to `main` builds `ghcr.io/kthaisociety/orbit:sha-<7>`
and deploys it to staging; merging the release PR releases `X.Y.Z` for production. Frontend and backend
share one version.

## Docs

- [`CONTEXT.md`](CONTEXT.md): vocabulary
- [`docs/adr/`](docs/adr/): decisions about one part of the code
- [`docs/pcr/`](docs/pcr/): conventions for the whole project
