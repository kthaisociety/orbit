package database_test

import (
	"context"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/internal/database"
	"github.com/kthaisociety/orbit/internal/database/databasetest"
)

func TestMigrationsApplyToAnEmptyDatabaseAndRerunAsANoOp(t *testing.T) {
	db := databasetest.Open(t)

	require.NoError(t, database.Migrate(context.Background(), db))
}

// The real migrations folder can be empty, which skips goose entirely, so this runs a fixture.
func TestMigrateRunsSQLOnceAndSkipsItOnRerun(t *testing.T) {
	db := databasetest.OpenEmpty(t)
	fixture := fstest.MapFS{
		"00001_create_widgets.sql": {Data: []byte(`-- +goose Up
CREATE TABLE widgets (id integer PRIMARY KEY);

-- +goose Down
DROP TABLE widgets;
`)},
	}

	require.NoError(t, database.MigrateFS(context.Background(), db, fixture))
	require.True(t, db.Migrator().HasTable("widgets"))

	// A rerun that applied the file again would fail on CREATE TABLE.
	require.NoError(t, database.MigrateFS(context.Background(), db, fixture))
}

// upTo is the embedded migrations up to version, as an older release ships them.
func upTo(t *testing.T, version int) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	entries, err := fs.ReadDir(database.Migrations, "migrations")
	require.NoError(t, err)
	for _, e := range entries {
		n, err := strconv.Atoi(strings.SplitN(e.Name(), "_", 2)[0])
		if err != nil || n > version {
			continue
		}
		data, err := fs.ReadFile(database.Migrations, "migrations/"+e.Name())
		require.NoError(t, err)
		fsys[e.Name()] = &fstest.MapFile{Data: data}
	}
	return fsys
}

// v1Session is Orbit 1.0.0's own INSERT (internal/auth/sessions.go at v1.0.0).
func v1Session(db *gorm.DB, hash byte) error {
	return db.Exec(`INSERT INTO sessions (token_hash, subject, email, name, id_token, provider, created_at, expires_at)
		VALUES (decode(repeat(?, 32), 'hex'), 's', 'admin@kthais.com', '', NULL, 'google', now(), now() + interval '12 hours')`,
		fmt.Sprintf("%02x", hash)).Error
}

func count(t *testing.T, db *gorm.DB, query string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw(query).Scan(&n).Error)
	return n
}

// Upgrading from 1.0.0, then rolling back to it the documented way (docs/adr/0009), then forward again.
func TestUpgradeFromV1AndRollBack(t *testing.T) {
	ctx := context.Background()
	db := databasetest.OpenEmpty(t)

	// 1.0.0 running, with a signed-in user.
	require.NoError(t, database.MigrateFS(ctx, db, upTo(t, 3)))
	require.NoError(t, v1Session(db, 0x01))

	// Upgrade: every 1.0.0 session ends; nobody has access until appoint-admin.
	require.NoError(t, database.Migrate(ctx, db))
	assert.Zero(t, count(t, db, "SELECT count(*) FROM sessions"))
	assert.Zero(t, count(t, db, "SELECT count(*) FROM users"))
	require.NoError(t, db.Exec("INSERT INTO users (email, role, added_by) VALUES ('admin@kthais.com', 'admin', 'cli')").Error)
	require.NoError(t, db.Exec("INSERT INTO access_events (actor, action, target_email, new_role) VALUES ('cli', 'admin_appointed', 'admin@kthais.com', 'admin')").Error)

	// Why redeploying 1.0.0 alone isn't enough: its sessions have no user_id.
	assert.ErrorContains(t, v1Session(db, 0x02), "user_id")

	// Rollback step 1, from the new image: ./orbit migrate-down-to 5.
	require.NoError(t, database.MigrateDownTo(ctx, db, 5))
	assert.False(t, db.Migrator().HasColumn("sessions", "user_id"))
	assert.EqualValues(t, 1, count(t, db, "SELECT count(*) FROM users"), "users are kept for rolling forward")
	assert.EqualValues(t, 1, count(t, db, "SELECT count(*) FROM access_events"), "and so is the audit log")

	// Step 2, 1.0.0 starts: its migrations (1-3) run as a no-op beside 4 and 5, and it can sign people in.
	require.NoError(t, database.MigrateFS(ctx, db, upTo(t, 3)))
	require.NoError(t, v1Session(db, 0x03))

	// Rolling forward again: 1.0.0's sessions end, access is as it was.
	require.NoError(t, database.Migrate(ctx, db))
	assert.Zero(t, count(t, db, "SELECT count(*) FROM sessions"))
	assert.EqualValues(t, 1, count(t, db, "SELECT count(*) FROM users WHERE role = 'admin'"))
}

func TestMigrateDownToRefusesBelowV1(t *testing.T) {
	db := databasetest.Open(t)

	assert.Error(t, database.MigrateDownTo(context.Background(), db, 2))
	assert.True(t, db.Migrator().HasTable("tag_sync_runs"))
}
