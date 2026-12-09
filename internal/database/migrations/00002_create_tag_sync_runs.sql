-- Tag sync runs (docs/adr/0005): one row per Refresh data. Holds counts and tag names only, never member
-- IDs or answers. started_by is the Orbit user (Growth team), for the audit trail.
--
-- At most one run is 'running', across every instance: the partial unique index refuses a second.
-- heartbeat_at is kept fresh by the instance doing the run; a 'running' row whose heartbeat is stale
-- belonged to an instance that died, and the next start marks it 'interrupted'.

-- +goose Up
CREATE TABLE tag_sync_runs (
    id                bigserial PRIMARY KEY,
    mode              text NOT NULL CHECK (mode IN ('dry-run', 'apply')),
    status            text NOT NULL CHECK (status IN ('running', 'succeeded', 'dry_run', 'blocked', 'partial', 'failed', 'interrupted')),
    phase             text NOT NULL DEFAULT 'starting',
    started_by        text NOT NULL,
    instance_id       text NOT NULL,
    started_at        timestamptz NOT NULL DEFAULT now(),
    heartbeat_at      timestamptz NOT NULL DEFAULT now(),
    finished_at       timestamptz,
    members           integer,
    planned_additions integer,
    planned_removals  integer,
    applied_additions integer NOT NULL DEFAULT 0,
    applied_removals  integer NOT NULL DEFAULT 0,
    remaining_changes integer,
    progress_done     integer NOT NULL DEFAULT 0,
    progress_total    integer NOT NULL DEFAULT 0,
    plan              jsonb,
    error             text,
    CHECK ((status = 'running') = (finished_at IS NULL))
);

CREATE UNIQUE INDEX tag_sync_runs_one_running ON tag_sync_runs ((true)) WHERE status = 'running';
CREATE INDEX tag_sync_runs_started_at ON tag_sync_runs (started_at DESC);

-- +goose Down
DROP TABLE tag_sync_runs;
