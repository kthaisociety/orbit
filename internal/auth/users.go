package auth

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// DBDirectory reads the users table that internal/access manages.
type DBDirectory struct{ db *gorm.DB }

func NewDirectory(db *gorm.DB) *DBDirectory { return &DBDirectory{db: db} }

func (d *DBDirectory) UserByEmail(ctx context.Context, email string) (*User, error) {
	var row struct{ ID, Email, Name, Role string }
	res := d.db.WithContext(ctx).Raw("SELECT id, email, name, role FROM users WHERE email = ?",
		strings.ToLower(strings.TrimSpace(email))).Scan(&row)
	if res.Error != nil {
		return nil, fmt.Errorf("looking up user: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &User{ID: row.ID, Email: row.Email, Name: row.Name, Role: Role(row.Role)}, nil
}
