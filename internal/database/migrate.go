package database

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
)

// migrations holds the schema as goose SQL files (docs/pcr/0007). .gitkeep keeps the directory, and so
// the embed, valid before the first migration exists.
//
//go:embed all:migrations
var migrations embed.FS

// Migrate applies the migrations that haven't run yet. A Postgres advisory lock keeps two instances
// starting at once from migrating together.
func Migrate(ctx context.Context, db *gorm.DB) error {
	fsys, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	return migrate(ctx, db, fsys)
}

// MigrateDownTo reverts migrations above version, newest first, for a rollback (docs/adr/0009). It
// refuses to go below 3, Orbit 1.0.0's schema: lower would delete its sessions and sync history.
func MigrateDownTo(ctx context.Context, db *gorm.DB, version int64) error {
	if version < 3 {
		return fmt.Errorf("refusing to migrate below version 3 (Orbit 1.0.0's schema), not %d", version)
	}
	fsys, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	return migrateDownTo(ctx, db, fsys, version)
}

func migrateDownTo(ctx context.Context, db *gorm.DB, fsys fs.FS, version int64) error {
	p, err := provider(db, fsys)
	if err != nil {
		return err
	}
	results, err := p.DownTo(ctx, version)
	for _, r := range results {
		log.Printf("reverted %s in %s", r.Source.Path, r.Duration)
	}
	if err != nil {
		return fmt.Errorf("reverting migrations: %w", err)
	}
	return nil
}

func provider(db *gorm.DB, fsys fs.FS) (*goose.Provider, error) {
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, sqlDB, fsys, goose.WithSessionLocker(locker))
}

// migrate applies the goose SQL files in fsys. Tests call it with fixture migrations, since the real
// ones may not exist yet.
func migrate(ctx context.Context, db *gorm.DB, fsys fs.FS) error {
	p, err := provider(db, fsys)
	if errors.Is(err, goose.ErrNoMigrations) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("loading migrations: %w", err)
	}
	results, err := p.Up(ctx)
	for _, r := range results {
		log.Printf("migrated %s in %s", r.Source.Path, r.Duration)
	}
	if err != nil {
		return fmt.Errorf("migrating: %w", err)
	}
	return nil
}
