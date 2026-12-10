// Package access manages who may use Orbit and with which role (docs/adr/0009): the users table and its
// audit log, access_events. Sign-in and per-request checks read the same table, in internal/auth.
package access

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/internal/auth"
)

type User struct {
	ID           string     `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Role         auth.Role  `json:"role"`
	AddedBy      string     `json:"added_by"`
	CreatedAt    time.Time  `json:"created_at"`
	LastSignInAt *time.Time `json:"last_sign_in_at"`
}

type Event struct {
	ID          int64      `json:"id"`
	At          time.Time  `json:"at"`
	Actor       string     `json:"actor"`
	Action      string     `json:"action"`
	TargetEmail string     `json:"target_email"`
	OldRole     *auth.Role `json:"old_role"`
	NewRole     *auth.Role `json:"new_role"`
}

const (
	ActionUserAdded            = "user_added"
	ActionRoleChanged          = "role_changed"
	ActionUserRemoved          = "user_removed"
	ActionAdminHandedOver      = "admin_handed_over"
	ActionAdminAppointed       = "admin_appointed"
	ActionAdminAppointedForced = "admin_appointed_forced"
)

// ActorCLI is the actor of changes made with `orbit appoint-admin`.
const ActorCLI = "cli"

var ErrNotFound = errors.New("user not found")

type Kind int

const (
	Invalid   Kind = iota // 400
	Forbidden             // 403
	Conflict              // 409
)

// Error is a refusal the API passes on: Msg is safe to show.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func refuse(k Kind, format string, args ...any) error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, args...)}
}

type Store struct {
	db     *gorm.DB
	domain string
	now    func() time.Time
}

// NewStore: with a domain, only addresses in it can be given access.
func NewStore(db *gorm.DB, domain string) *Store {
	return &Store{db: db, domain: strings.ToLower(strings.TrimSpace(domain)), now: time.Now}
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// NormalizeEmail returns a bare, lower-case address in the store's domain, or an Invalid error.
func (s *Store) NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email || len(email) > 254 || strings.Count(email, "@") != 1 || !printableASCII(email) {
		return "", refuse(Invalid, "enter an email address, like name@%s", s.exampleDomain())
	}
	if !auth.InDomain(email, s.domain) {
		return "", refuse(Invalid, "only %s addresses can be given access", s.domain)
	}
	return email, nil
}

// printableASCII: Workspace addresses are ASCII, and Go's and Postgres's lower() agree only on ASCII.
func printableASCII(s string) bool {
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}

func (s *Store) exampleDomain() string {
	if s.domain == "" {
		return "kthais.com"
	}
	return s.domain
}

func checkRole(r auth.Role) error {
	if !r.Valid() {
		return refuse(Invalid, "role must be viewer, operator or admin")
	}
	return nil
}

const userColumns = "id, email, name, role, added_by, created_at, last_sign_in_at"

func (s *Store) List(ctx context.Context) ([]User, error) {
	var users []User
	err := s.db.WithContext(ctx).Raw("SELECT " + userColumns + " FROM users ORDER BY email").Scan(&users).Error
	return users, err
}

// Events are the most recent first.
func (s *Store) Events(ctx context.Context, limit int) ([]Event, error) {
	var events []Event
	err := s.db.WithContext(ctx).Raw(`SELECT id, at, actor, action, target_email, old_role, new_role
		FROM access_events ORDER BY at DESC, id DESC LIMIT ?`, limit).Scan(&events).Error
	return events, err
}

// adminLock is the advisory lock every change to access takes until its transaction ends, so changes
// take turns and each sees the ones before it. Locking rows alone isn't enough: a change waiting on a row
// wouldn't see a user another change has just made admin.
const adminLock = 0x6f72626974616363 // "orbitacc"

func lockAccess(tx *gorm.DB) error {
	return tx.Exec("SELECT pg_advisory_xact_lock(?)", adminLock).Error
}

// asAdmin runs change in a transaction holding the lock, after checking again, inside it, that actor is
// still an admin. The middleware's check came earlier, outside the lock: a concurrent hand-over, demotion
// or removal may have ended it since.
func (s *Store) asAdmin(ctx context.Context, actor auth.User, change func(tx *gorm.DB, me User) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAccess(tx); err != nil {
			return err
		}
		me, err := userByID(tx, actor.ID)
		if errors.Is(err, ErrNotFound) || (err == nil && me.Role != auth.RoleAdmin) {
			return refuse(Forbidden, "only admins can manage access")
		}
		if err != nil {
			return err
		}
		return change(tx, me)
	})
}

func userByID(tx *gorm.DB, id string) (User, error) {
	if !uuidPattern.MatchString(id) {
		return User{}, ErrNotFound
	}
	var u User
	res := tx.Raw("SELECT "+userColumns+" FROM users WHERE id = ?", id).Scan(&u)
	if res.Error != nil {
		return User{}, res.Error
	}
	if res.RowsAffected == 0 {
		return User{}, ErrNotFound
	}
	return u, nil
}

func countAdmins(tx *gorm.DB) (int64, error) {
	var n int64
	err := tx.Raw("SELECT count(*) FROM users WHERE role = 'admin'").Scan(&n).Error
	return n, err
}

// keepAnAdmin refuses taking admin away from u if u is the last one. Callers hold the lock.
func keepAnAdmin(tx *gorm.DB, u User) error {
	if u.Role != auth.RoleAdmin {
		return nil
	}
	n, err := countAdmins(tx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return refuse(Conflict, "Orbit needs at least one admin")
	}
	return nil
}

func record(tx *gorm.DB, actor, action, target string, oldRole, newRole *auth.Role) error {
	return tx.Exec(`INSERT INTO access_events (actor, action, target_email, old_role, new_role) VALUES (?, ?, ?, ?, ?)`,
		actor, action, target, oldRole, newRole).Error
}

func rolePtr(r auth.Role) *auth.Role { return &r }

// Add gives someone access before they've signed in.
func (s *Store) Add(ctx context.Context, actor auth.User, email string, role auth.Role) (User, error) {
	email, err := s.NormalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	if err := checkRole(role); err != nil {
		return User{}, err
	}
	var u User
	err = s.asAdmin(ctx, actor, func(tx *gorm.DB, me User) error {
		res := tx.Raw(`INSERT INTO users (email, role, added_by) VALUES (?, ?, ?)
			ON CONFLICT (email) DO NOTHING RETURNING `+userColumns, email, role, me.Email).Scan(&u)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return refuse(Conflict, "%s already has access", email)
		}
		return record(tx, me.Email, ActionUserAdded, email, nil, rolePtr(role))
	})
	return u, err
}

// ChangeRole changes someone else's role. Admins change their own only by handing over.
func (s *Store) ChangeRole(ctx context.Context, actor auth.User, id string, role auth.Role) (User, error) {
	if err := checkRole(role); err != nil {
		return User{}, err
	}
	var u User
	err := s.asAdmin(ctx, actor, func(tx *gorm.DB, me User) error {
		target, err := userByID(tx, id)
		if err != nil {
			return err
		}
		if target.ID == me.ID {
			return refuse(Invalid, "you can't change your own role: hand admin over to someone instead")
		}
		u = target
		if target.Role == role {
			return nil
		}
		if role != auth.RoleAdmin {
			if err := keepAnAdmin(tx, target); err != nil {
				return err
			}
		}
		if err := tx.Raw("UPDATE users SET role = ? WHERE id = ? RETURNING "+userColumns, role, id).Scan(&u).Error; err != nil {
			return err
		}
		return record(tx, me.Email, ActionRoleChanged, target.Email, rolePtr(target.Role), rolePtr(role))
	})
	return u, err
}

// Remove revokes someone's access: their row goes, and with it, by the foreign key, their sessions.
func (s *Store) Remove(ctx context.Context, actor auth.User, id string) error {
	return s.asAdmin(ctx, actor, func(tx *gorm.DB, me User) error {
		target, err := userByID(tx, id)
		if err != nil {
			return err
		}
		if target.ID == me.ID {
			return refuse(Invalid, "you can't remove yourself: hand admin over to someone first")
		}
		if err := keepAnAdmin(tx, target); err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM users WHERE id = ?", id).Error; err != nil {
			return err
		}
		return record(tx, me.Email, ActionUserRemoved, target.Email, rolePtr(target.Role), nil)
	})
}

// HandOver makes the user `to` an admin and the acting admin `stepDownTo`, in one transaction, so Orbit
// never goes without an admin. It returns the acting admin as they are now.
func (s *Store) HandOver(ctx context.Context, actor auth.User, to string, stepDownTo auth.Role) (User, error) {
	if stepDownTo != auth.RoleOperator && stepDownTo != auth.RoleViewer {
		return User{}, refuse(Invalid, "you can step down to operator or viewer")
	}
	var after User
	err := s.asAdmin(ctx, actor, func(tx *gorm.DB, me User) error {
		next, err := userByID(tx, to)
		if err != nil {
			return err
		}
		if next.ID == me.ID {
			return refuse(Invalid, "pick someone else to hand admin over to")
		}
		if next.Role != auth.RoleAdmin {
			if err := tx.Exec("UPDATE users SET role = 'admin' WHERE id = ?", next.ID).Error; err != nil {
				return err
			}
		}
		if err := record(tx, me.Email, ActionAdminHandedOver, next.Email, rolePtr(next.Role), rolePtr(auth.RoleAdmin)); err != nil {
			return err
		}
		if err := tx.Raw("UPDATE users SET role = ? WHERE id = ? RETURNING "+userColumns, stepDownTo, me.ID).Scan(&after).Error; err != nil {
			return err
		}
		return record(tx, me.Email, ActionRoleChanged, me.Email, rolePtr(auth.RoleAdmin), rolePtr(stepDownTo))
	})
	return after, err
}

// AppointAdmin makes someone an admin from outside the app, for `orbit appoint-admin` (docs/adr/0009):
// the first admin of an environment, added if need be. While Orbit has an admin it refuses, since admins
// hand over in the app; force appoints anyway, to recover when no admin is left who can. force also
// clears the email's subject binding, so an admin whose Google account was recreated can sign in again.
func (s *Store) AppointAdmin(ctx context.Context, email string, force bool) (User, error) {
	email, err := s.NormalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	var u User
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockAccess(tx); err != nil {
			return err
		}
		var admins []string
		if err := tx.Raw("SELECT email FROM users WHERE role = 'admin' ORDER BY email").Scan(&admins).Error; err != nil {
			return err
		}
		if slices.Contains(admins, email) && !force {
			return tx.Raw("SELECT "+userColumns+" FROM users WHERE email = ?", email).Scan(&u).Error
		}
		if len(admins) > 0 && !force {
			return refuse(Conflict, "Orbit already has an admin: they hand over on the Access page (-force is for recovery only)")
		}
		var old struct{ Role *auth.Role }
		if err := tx.Raw("SELECT role FROM users WHERE email = ?", email).Scan(&old).Error; err != nil {
			return err
		}
		res := tx.Raw(`INSERT INTO users (email, role, added_by) VALUES (?, 'admin', ?)
			ON CONFLICT (email) DO UPDATE SET role = 'admin', subject = NULL, subject_issuer = NULL
			RETURNING `+userColumns, email, ActorCLI).Scan(&u)
		if res.Error != nil {
			return res.Error
		}
		action := ActionAdminAppointed
		if len(admins) > 0 {
			action = ActionAdminAppointedForced
		}
		return record(tx, ActorCLI, action, email, old.Role, rolePtr(auth.RoleAdmin))
	})
	return u, err
}

// LegacyAllowlists are 1.0.0's ORBIT_ALLOWED_EMAILS (everyone with access) and ORBIT_SYNC_EMAILS
// (operators and admins), as the users table has them now: what to set before rolling back to 1.0.0, so
// the rollback grants exactly today's access (docs/adr/0009).
func (s *Store) LegacyAllowlists(ctx context.Context) (allowed, sync []string, err error) {
	users, err := s.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	allowed, sync = []string{}, []string{}
	for _, u := range users {
		allowed = append(allowed, u.Email)
		if u.Role.AtLeast(auth.RoleOperator) {
			sync = append(sync, u.Email)
		}
	}
	return allowed, sync, nil
}
