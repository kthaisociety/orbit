# 0009. Users and roles live in Orbit's database; the first admin is appointed once

Status: Accepted. Supersedes the allowlists in 0004 (and the access parts of 0005 and 0006).

## Context
Access was two env allowlists (`ORBIT_ALLOWED_EMAILS`, `ORBIT_SYNC_EMAILS`) in `deployments`. Changing who
may use Orbit meant a reviewed PR and a redeploy, and only Platform could merge it. Lucid had the same
problem with `ADMIN_EMAILS` and moved to a team table, a one-time `appoint-admin` command and in-app
hand-over (Lucid ADRs 0003, 0005). Orbit follows it, with three roles and an audit log.

## Decision
- **Users:** the `users` table is who may use Orbit: one row per lower-cased, ASCII email, with one role.
  Admins add people before their first sign-in. Being in `SIGN_IN_DOMAIN` (or signing in with a
  kthais.com Google account) admits nobody by itself.
- **Identity binding:** sign-in still needs a verified email from a token that passed the issuer,
  audience, `azp`, nonce and (with Google) `hd` checks (ADR 0006).
  - The first sign-in binds the user's subject (`sub`) and its issuer. After that, the same issuer must
    present the same subject for that email. A recreated Google account reusing the address is refused
    ("no access"), and logged as `subject-mismatch`.
  - Removing and re-adding the user clears the binding, and so does `appoint-admin -force` for admins.
  - Moving to another issuer (identity-service) binds afresh.
- **Roles**, each including the ones before it:
  - `viewer`: the dashboard and the sync status.
  - `operator`: also Refresh data (`POST /api/community/sync`).
  - `admin`: also access management (`/api/access/*`). Several admins are allowed; there is always at
    least one.
- **Checked on every request:** the session is joined to its user on every request, so a role change
  applies to the next request, and a database error is a 500, never a pass.
- **Revoking deletes:** removing someone deletes their row, and `sessions.user_id ... ON DELETE CASCADE`
  deletes their sessions with it. Re-adding them makes a new row with a new ID, so no old session comes
  back. A role change keeps sessions (the next request sees the new role).
- **Admins don't change themselves:** they can't demote or remove themselves. They hand over instead:
  in one transaction they make someone an admin and step down to operator or viewer.
- **Concurrency:** every access change takes one transaction-scoped advisory lock, then re-reads the
  acting admin's role inside it. Middleware checked earlier, outside the lock, and may be stale. So two
  admins acting on each other take turns, the second is no longer an admin, and the last admin can't be
  removed.
  - Sign-in updates the user row (name, subject, `last_sign_in_at`) and inserts the session in one
    transaction. A removal running at the same time either commits first, and sign-in finds no user, or
    waits on the row lock and then cascades the new session away.
- **The first admin:** `./orbit appoint-admin [-force] EMAIL`, run once from the same image after
  deploying.
  - It refuses while Orbit has an admin. `-force` is for recovery, when no admin is left who can hand
    over (or the only admin's account was recreated): it also clears that email's subject binding.
  - Run again for someone already admin, it does nothing; every appointment that changes anything is
    audited.
  - Nothing runs at startup and no config names admins, so nothing can restore a revoked admin.
- **Audit:** every access change writes an `access_events` row in the same transaction: actor (an
  admin's email, or `cli`), action, target email, old and new role. If the event can't be written, the
  change rolls back. Sign-ins aren't events; `last_sign_in_at` records them. Admins see the last 50 on
  the Access page.
- **What the audit log's protection guarantees:** triggers refuse `UPDATE`, `DELETE` and `TRUNCATE`, so
  no application code path, bug or SQL mistake through Orbit can alter or empty it. It's not tamper-proof
  against someone holding Orbit's database credentials: the owning role can drop the triggers or the
  table. Migration 00005's Down drops it, and the rollback below never runs that Down. Entries hold staff
  emails, and are kept indefinitely.
- **Requests are strict:** writes take exactly one JSON object with only the documented fields
  (anything else is a 400), at most 4 KiB, and `Content-Type: application/json`. Query parameters are
  refused except `limit` on events. CSRF protection is unchanged (`X-Orbit-Request` plus `Origin`, ADR
  0004).
- **The old allowlists:** `ORBIT_ALLOWED_EMAILS` and `ORBIT_SYNC_EMAILS` grant nothing. If set, the
  server logs a warning at startup.
- **A Refresh data run already going** when its starter loses operator or admin finishes: permission is
  checked when a run starts, not during it. A run can't be stopped mid-way without leaving tags half
  applied (ADR 0005); it records who started it, and the next start is checked again.
- **Dev user:** locally, `DEV_USER_EMAIL` still needs a users row. Run `go run ./cmd/server appoint-admin
  dev@kthais.com` once.
- **identity-service later:** roles stay Orbit's, matched by email. Identity's `roles` claim is unused
  (as in Lucid ADR 0003). Switching provider signs everyone out (ADR 0006) but keeps every user and role.

## Deploying (from 1.0.0)
How releases reach each environment today:
- **Staging:** every merge to `main` deploys to staging automatically (`build.yml`).
- **Production:** production runs the image pinned in `deployments`' `projects/orbit/release.yaml`.
  Merging the release PR only tags the image (`release.yml`); production changes when that pin does.
  The unmerged `ci: deploy every release to production` branch would change this, deploying on every
  release. Don't merge it before this release is in production, or production locks everyone out the
  moment the release PR merges.

Migrations 00004 (`users`), 00005 (`access_events`) and 00006 (`sessions.user_id`) run when the new
server starts. 00006 deletes every session. Until an admin is appointed nobody can use Orbit: a
coordinated interruption of a few minutes, failing closed. A 1.0.0 instance still running beside the new
one (a rolling deploy) can't create sessions after 00006, and its existing ones are gone: it answers 401
until stopped. Nothing is let in; there's no need to drain it first.

1. **Book Platform before merging the feature PR**: the merge deploys to staging straight away.
2. **Staging**, right after its deploy:
   - Platform runs `./orbit appoint-admin <your email>` in the app container (Dokploy: the app's
     terminal, `/app`). It prints `… is an admin`.
   - Check, signed in, then with a second account:
     - Access lists you as admin.
     - A person added as viewer signs in and can't start Refresh data or open Access.
     - A role change applies on their next click.
     - Removing them signs them out at once.
     - Hand-over and back work.
     - Recent changes shows each step.
   - Rehearse the rollback below on staging if time allows.
3. **Production**, at an agreed time with Platform on hand:
   - Merge the release PR, then change production's pin in `release.yaml` (by Platform).
   - Straight after the deploy, Platform runs `./orbit appoint-admin sreenija@kthais.com`.
   - Sreenija signs in and adds `nitin@kthais.com` as an operator.
4. **Later**, a `deployments` PR removes `ORBIT_ALLOWED_EMAILS` and `ORBIT_SYNC_EMAILS` from
   `projects/orbit/project.yaml`, once rollback is no longer needed (the warning shows until then).

## Rollback to 1.0.0
**Why version 5 is enough:** 1.0.0 uses only `sessions` (its columns from 00001 and 00003) and
`tag_sync_runs`.
- 00004 and 00005 only add tables it never reads.
- The one incompatible change is 00006's `sessions.user_id NOT NULL`: 1.0.0's `INSERT INTO sessions`
  doesn't set it, so every sign-in fails. Redeploying 1.0.0 alone locks everyone out.
- Reverting 00006 removes the column (and its foreign key).
- 1.0.0's migrator then finds its own migrations 1–3 applied, and goose ignores applied versions it
  doesn't know (4, 5), so it starts.
- This is tested: `TestUpgradeFromV1AndRollBack` runs 1.0.0's own SQL, and it was checked once by hand
  with the real 1.0.0 binary and its own `Sessions.Start`.

**Authorization comes back from env.** 1.0.0 lets in whoever its allowlists name, and `deployments`
may still name someone an admin has since removed, or as a syncer someone demoted. So the allowlists are
reconciled with the users table first.

1. **Freeze access changes.** No one uses the Access page until the rollback is done.
2. **Get today's access**, from the running new container: `./orbit print-allowlists`. It prints
   `ORBIT_ALLOWED_EMAILS: …` (everyone with access) and `ORBIT_SYNC_EMAILS: …` (operators and admins),
   read-only.
3. **Set exactly those values** in `projects/orbit/project.yaml` by `deployments` PR, and merge it
   before 1.0.0 starts: 1.0.0 reads them at boot.
   - If they're empty, 1.0.0 lets nobody in. That's the safe failure, not a reason to keep old values.
4. **Revert 00006**: `./orbit migrate-down-to 5`, in the new container, straight before switching
   images. It deletes sessions and drops `sessions.user_id`. `users` and `access_events` stay.
   - From then on the new server answers 500 to signed-in requests (it fails closed).
   - If it restarts before the switch, it applies 00006 again (harmless, it only deletes sessions):
     run step 4 again.
   - If 1.0.0 was already deployed without this step, 1.0.0's image doesn't have the command. Run the
     new image once instead, against the same `DATABASE_URL`: `./orbit migrate-down-to 5`.
5. **Deploy 1.0.0**: change production's pin back to 1.0.0. People sign in again.
6. **To roll forward**, redeploy the new release.
   - 00006 runs again and ends 1.0.0's sessions. Users, roles and audit are as they were at step 2.
   - Allowlist changes made while 1.0.0 ran aren't carried over: redo them on the Access page.
   - `appoint-admin` isn't needed again.

`migrate-down-to` refuses anything below 3: that would delete 1.0.0's own data. Never revert 00005 or 00004
in production; `pg_dump -t users -t access_events` first if there's any reason to.

## Consequences
- Changing who may use Orbit, or their role, is a click by an admin, not a PR to `deployments`.
- Recovery needs someone who can run a command in the app container: Platform.
- The access lock serialises all access changes, which is fine at this scale. It's an advisory lock,
  so it never blocks sign-ins or sessions.
- Where this differs from Lucid:
  - Three roles, with permissions enforced by the API.
  - An audit log.
  - The acting admin is rechecked inside the lock, where Lucid checks only before its transaction.
  - Admins can't change their own role at all, even with another admin left.
  - No name, title or team fields: the name comes from sign-in.
