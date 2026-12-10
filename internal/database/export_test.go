package database

// MigrateFS exposes migrate to the database_test package.
var MigrateFS = migrate

// MigrateDownToFS exposes migrateDownTo, and Migrations the embedded files, for the upgrade and rollback
// tests.
var (
	MigrateDownToFS = migrateDownTo
	Migrations      = migrations
)
