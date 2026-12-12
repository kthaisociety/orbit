package access_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/orbit/internal/access"
	"github.com/kthaisociety/orbit/internal/auth"
	"github.com/kthaisociety/orbit/internal/database/databasetest"
)

var ctx = context.Background()

func newStore(t *testing.T) (*access.Store, *gorm.DB) {
	t.Helper()
	db := databasetest.Open(t)
	return access.NewStore(db, "kthais.com"), db
}

// actor is how the API hands a signed-in user to the store: the middleware's view, which may be stale.
func actor(u access.User) auth.User {
	return auth.User{ID: u.ID, Email: u.Email, Role: u.Role}
}

func appoint(t *testing.T, s *access.Store, email string) access.User {
	t.Helper()
	u, err := s.AppointAdmin(ctx, email, true)
	require.NoError(t, err)
	return u
}

func add(t *testing.T, s *access.Store, by access.User, email string, role auth.Role) access.User {
	t.Helper()
	u, err := s.Add(ctx, actor(by), email, role)
	require.NoError(t, err)
	return u
}

// notARefusal is kind's answer for an error that isn't an *access.Error: a database error.
const notARefusal access.Kind = -1

func kind(err error) access.Kind {
	var e *access.Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return notARefusal
}

func roleOf(t *testing.T, db *gorm.DB, id string) auth.Role {
	t.Helper()
	var role string
	require.NoError(t, db.Raw("SELECT role FROM users WHERE id = ?", id).Scan(&role).Error)
	return auth.Role(role)
}

func admins(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM users WHERE role = 'admin'").Scan(&n).Error)
	return n
}

func events(t *testing.T, s *access.Store) []access.Event {
	t.Helper()
	ev, err := s.Events(ctx, 200)
	require.NoError(t, err)
	return ev
}

func TestTheFirstAdminIsAppointed(t *testing.T) {
	s, _ := newStore(t)

	u, err := s.AppointAdmin(ctx, " Sam@KTHAIS.com ", false)

	require.NoError(t, err)
	assert.Equal(t, "sam@kthais.com", u.Email)
	assert.Equal(t, auth.RoleAdmin, u.Role)
	assert.Equal(t, access.ActorCLI, u.AddedBy)
	ev := events(t, s)
	require.Len(t, ev, 1)
	assert.Equal(t, access.ActionAdminAppointed, ev[0].Action)
	assert.Equal(t, access.ActorCLI, ev[0].Actor)
	assert.Nil(t, ev[0].OldRole)
}

func TestAppointingRefusesWhileThereIsAnAdmin(t *testing.T) {
	s, db := newStore(t)
	first := appoint(t, s, "first@kthais.com")

	_, err := s.AppointAdmin(ctx, "second@kthais.com", false)
	assert.Equal(t, access.Conflict, kind(err))

	again, err := s.AppointAdmin(ctx, "first@kthais.com", false)
	require.NoError(t, err, "appointing an admin again is a no-op")
	assert.Equal(t, first.ID, again.ID)
	assert.Len(t, events(t, s), 1)
	assert.EqualValues(t, 1, admins(t, db))
}

func TestForceRecoversAndIsAudited(t *testing.T) {
	s, db := newStore(t)
	admin := appoint(t, s, "first@kthais.com")
	op := add(t, s, admin, "op@kthais.com", auth.RoleOperator)

	u, err := s.AppointAdmin(ctx, "op@kthais.com", true)

	require.NoError(t, err)
	assert.Equal(t, op.ID, u.ID, "an existing user is promoted, not re-created")
	assert.Equal(t, "first@kthais.com", u.AddedBy)
	assert.EqualValues(t, 2, admins(t, db))
	ev := events(t, s)
	assert.Equal(t, access.ActionAdminAppointedForced, ev[0].Action)
	require.NotNil(t, ev[0].OldRole)
	assert.Equal(t, auth.RoleOperator, *ev[0].OldRole)
}

func TestAppointingChecksTheAddress(t *testing.T) {
	s, db := newStore(t)
	for _, bad := range []string{"", "nobody", "a@gmail.com", "a@kthais.com.evil.example", "Sam <sam@kthais.com>", "a@b@kthais.com", "\u00c5sa@kthais.com", "a b@kthais.com"} {
		_, err := s.AppointAdmin(ctx, bad, true)
		assert.Equal(t, access.Invalid, kind(err), "%q", bad)
	}
	assert.Zero(t, admins(t, db))
}

func TestTwoFirstAppointmentsAtOnce(t *testing.T) {
	for range 5 {
		s, db := newStore(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, email := range []string{"a@kthais.com", "b@kthais.com"} {
			wg.Go(func() { _, errs[i] = s.AppointAdmin(ctx, email, false) })
		}
		wg.Wait()

		assert.EqualValues(t, 1, admins(t, db), "exactly one becomes the first admin")
		assert.True(t, (errs[0] == nil) != (errs[1] == nil), "one succeeds, one is refused: %v", errs)
	}
}

func TestAdminsAddChangeAndRemoveUsers(t *testing.T) {
	s, db := newStore(t)
	admin := appoint(t, s, "admin@kthais.com")

	v := add(t, s, admin, "Viewer@kthais.com", auth.RoleViewer)
	assert.Equal(t, "viewer@kthais.com", v.Email)
	assert.Equal(t, "admin@kthais.com", v.AddedBy)
	assert.Nil(t, v.LastSignInAt, "not signed in yet")

	_, err := s.Add(ctx, actor(admin), "VIEWER@kthais.com", auth.RoleOperator)
	assert.Equal(t, access.Conflict, kind(err), "one user per address, whatever the case")

	changed, err := s.ChangeRole(ctx, actor(admin), v.ID, auth.RoleOperator)
	require.NoError(t, err)
	assert.Equal(t, auth.RoleOperator, changed.Role)

	_, err = s.ChangeRole(ctx, actor(admin), v.ID, auth.RoleOperator)
	require.NoError(t, err, "no change is fine, and isn't audited")

	require.NoError(t, s.Remove(ctx, actor(admin), v.ID))
	assert.ErrorIs(t, s.Remove(ctx, actor(admin), v.ID), access.ErrNotFound)

	users, err := s.List(ctx)
	require.NoError(t, err)
	assert.Len(t, users, 1)

	ev := events(t, s)
	require.Len(t, ev, 4)
	assert.Equal(t, []string{access.ActionUserRemoved, access.ActionRoleChanged, access.ActionUserAdded, access.ActionAdminAppointed},
		[]string{ev[0].Action, ev[1].Action, ev[2].Action, ev[3].Action}, "newest first")
	for _, e := range ev[:3] {
		assert.Equal(t, "admin@kthais.com", e.Actor)
		assert.Equal(t, "viewer@kthais.com", e.TargetEmail, "the audit keeps the email after the user is gone")
	}
	assert.Equal(t, auth.RoleViewer, *ev[1].OldRole)
	assert.Equal(t, auth.RoleOperator, *ev[1].NewRole)
	assert.Equal(t, auth.RoleOperator, *ev[0].OldRole)
	assert.Nil(t, ev[0].NewRole)
	_ = db
}

func TestInputIsChecked(t *testing.T) {
	s, _ := newStore(t)
	admin := appoint(t, s, "admin@kthais.com")
	v := add(t, s, admin, "v@kthais.com", auth.RoleViewer)

	for _, role := range []auth.Role{"", "owner", "Admin", "superadmin"} {
		_, err := s.Add(ctx, actor(admin), "new@kthais.com", role)
		assert.Equal(t, access.Invalid, kind(err), "add as %q", role)
		_, err = s.ChangeRole(ctx, actor(admin), v.ID, role)
		assert.Equal(t, access.Invalid, kind(err), "change to %q", role)
	}
	_, err := s.Add(ctx, actor(admin), "someone@gmail.com", auth.RoleViewer)
	assert.Equal(t, access.Invalid, kind(err), "outside the domain")
	for _, id := range []string{"", "1", "not-a-uuid", "00000000-0000-0000-0000-000000000000", "'; DROP TABLE users; --"} {
		_, err := s.ChangeRole(ctx, actor(admin), id, auth.RoleViewer)
		assert.ErrorIs(t, err, access.ErrNotFound, "%q", id)
		assert.ErrorIs(t, s.Remove(ctx, actor(admin), id), access.ErrNotFound, "%q", id)
	}
	assert.Len(t, events(t, s), 2, "refusals change nothing and record nothing")
}

func TestOnlyAdminsChangeAccess(t *testing.T) {
	s, db := newStore(t)
	admin := appoint(t, s, "admin@kthais.com")
	op := add(t, s, admin, "op@kthais.com", auth.RoleOperator)
	v := add(t, s, admin, "v@kthais.com", auth.RoleViewer)

	for _, who := range []access.User{op, v} {
		// Even claiming to be an admin: the store reads the role itself.
		claim := actor(who)
		claim.Role = auth.RoleAdmin
		_, err := s.Add(ctx, claim, "new@kthais.com", auth.RoleAdmin)
		assert.Equal(t, access.Forbidden, kind(err))
		_, err = s.ChangeRole(ctx, claim, who.ID, auth.RoleAdmin)
		assert.Equal(t, access.Forbidden, kind(err), "no promoting yourself")
		assert.Equal(t, access.Forbidden, kind(s.Remove(ctx, claim, admin.ID)))
		_, err = s.HandOver(ctx, claim, who.ID, auth.RoleViewer)
		assert.Equal(t, access.Forbidden, kind(err))
	}
	assert.Equal(t, auth.RoleOperator, roleOf(t, db, op.ID))
	assert.EqualValues(t, 1, admins(t, db))
}

func TestAnAdminDemotedOrRemovedMeanwhileIsRefused(t *testing.T) {
	s, _ := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	b := add(t, s, a, "b@kthais.com", auth.RoleAdmin)
	staleB := actor(b) // what B's request saw before A's change

	_, err := s.ChangeRole(ctx, actor(a), b.ID, auth.RoleViewer)
	require.NoError(t, err)
	_, err = s.Add(ctx, staleB, "new@kthais.com", auth.RoleAdmin)
	assert.Equal(t, access.Forbidden, kind(err), "rechecked inside the transaction")

	require.NoError(t, s.Remove(ctx, actor(a), b.ID))
	_, err = s.Add(ctx, staleB, "new@kthais.com", auth.RoleViewer)
	assert.Equal(t, access.Forbidden, kind(err))
}

func TestAdminsChangeThemselvesOnlyByHandingOver(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	b := add(t, s, a, "b@kthais.com", auth.RoleAdmin)

	_, err := s.ChangeRole(ctx, actor(a), a.ID, auth.RoleViewer)
	assert.Equal(t, access.Invalid, kind(err), "even with another admin left")
	assert.Equal(t, access.Invalid, kind(s.Remove(ctx, actor(a), a.ID)))
	assert.Equal(t, auth.RoleAdmin, roleOf(t, db, a.ID))

	// Another admin may demote or remove them.
	_, err = s.ChangeRole(ctx, actor(b), a.ID, auth.RoleOperator)
	require.NoError(t, err)
}

func TestTheLastAdminStays(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	b := add(t, s, a, "b@kthais.com", auth.RoleAdmin)

	require.NoError(t, s.Remove(ctx, actor(a), b.ID))
	assert.EqualValues(t, 1, admins(t, db))

	// With one admin left, only they could take it away, and acting on yourself is refused. (keepAnAdmin
	// in the store backs this up, in case that rule ever changes.)
	_, err := s.ChangeRole(ctx, actor(a), a.ID, auth.RoleViewer)
	assert.Error(t, err)
	assert.EqualValues(t, 1, admins(t, db))
}

func TestAnAdminHandsOver(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	v := add(t, s, a, "v@kthais.com", auth.RoleViewer)

	after, err := s.HandOver(ctx, actor(a), v.ID, auth.RoleOperator)

	require.NoError(t, err)
	assert.Equal(t, auth.RoleOperator, after.Role)
	assert.Equal(t, auth.RoleAdmin, roleOf(t, db, v.ID))
	assert.EqualValues(t, 1, admins(t, db), "never none, never an extra one")
	ev := events(t, s)
	assert.Equal(t, access.ActionRoleChanged, ev[0].Action)
	assert.Equal(t, "a@kthais.com", ev[0].TargetEmail)
	assert.Equal(t, access.ActionAdminHandedOver, ev[1].Action)
	assert.Equal(t, "v@kthais.com", ev[1].TargetEmail)
	assert.Equal(t, auth.RoleViewer, *ev[1].OldRole)
}

func TestHandingOverNeedsSomeoneElseAndAStepDownRole(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	v := add(t, s, a, "v@kthais.com", auth.RoleViewer)

	_, err := s.HandOver(ctx, actor(a), a.ID, auth.RoleViewer)
	assert.Equal(t, access.Invalid, kind(err))
	for _, r := range []auth.Role{auth.RoleAdmin, "", "owner"} {
		_, err = s.HandOver(ctx, actor(a), v.ID, r)
		assert.Equal(t, access.Invalid, kind(err), "%q", r)
	}
	_, err = s.HandOver(ctx, actor(a), "00000000-0000-0000-0000-000000000000", auth.RoleViewer)
	assert.ErrorIs(t, err, access.ErrNotFound)
	assert.Equal(t, auth.RoleAdmin, roleOf(t, db, a.ID))
	assert.Equal(t, auth.RoleViewer, roleOf(t, db, v.ID))
}

func TestRemovingAUserDeletesTheirSessions(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	v := add(t, s, a, "v@kthais.com", auth.RoleViewer)
	require.NoError(t, db.Exec(`INSERT INTO sessions (token_hash, subject, email, provider, expires_at, user_id)
		VALUES (decode(repeat('cd', 32), 'hex'), 's', 'v@kthais.com', 'p', now() + interval '1 hour', ?)`, v.ID).Error)

	require.NoError(t, s.Remove(ctx, actor(a), v.ID))

	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	assert.Zero(t, n)
}

// Two admins acting on each other at once: the lock makes them take turns, and the second, rechecked
// inside its transaction, is no longer an admin. Orbit is never left without one.
func TestConcurrentAdminChangesKeepAnAdmin(t *testing.T) {
	type op func(s *access.Store, me, other access.User) error
	demote := func(s *access.Store, me, other access.User) error {
		_, err := s.ChangeRole(ctx, actor(me), other.ID, auth.RoleViewer)
		return err
	}
	remove := func(s *access.Store, me, other access.User) error { return s.Remove(ctx, actor(me), other.ID) }
	handOver := func(s *access.Store, me, other access.User) error {
		// Hand over to a third person: each admin steps down, so both at once would leave only them.
		var third access.User
		users, err := s.List(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			if u.Email == "c@kthais.com" {
				third = u
			}
		}
		_, err = s.HandOver(ctx, actor(me), third.ID, auth.RoleOperator)
		return err
	}
	for name, ops := range map[string][2]op{
		"both demote":            {demote, demote},
		"both remove":            {remove, remove},
		"demote and remove":      {demote, remove},
		"hand-over and demote":   {handOver, demote},
		"hand-over and remove":   {handOver, remove},
		"both hand over (third)": {handOver, handOver},
	} {
		t.Run(name, func(t *testing.T) {
			for range 5 {
				s, db := newStore(t)
				a := appoint(t, s, "a@kthais.com")
				b := add(t, s, a, "b@kthais.com", auth.RoleAdmin)
				add(t, s, a, "c@kthais.com", auth.RoleViewer)

				var wg sync.WaitGroup
				errs := make([]error, 2)
				start := make(chan struct{})
				wg.Go(func() { <-start; errs[0] = ops[0](s, a, b) })
				wg.Go(func() { <-start; errs[1] = ops[1](s, b, a) })
				close(start)
				wg.Wait()

				assert.GreaterOrEqual(t, admins(t, db), int64(1), "errors: %v", errs)
				ok := 0
				for _, err := range errs {
					if err == nil {
						ok++
					} else {
						assert.NotEqual(t, notARefusal, kind(err), "a refusal, not a database error: %v", err)
					}
				}
				// Without a hand-over, the second to run is no longer an admin. With one, both can succeed (the
				// admin role went to c), which is fine: the invariant is that someone is still admin.
				if name == "both demote" || name == "both remove" || name == "demote and remove" {
					assert.Equal(t, 1, ok, "exactly one wins: %v", errs)
				}
				var logged int64
				require.NoError(t, db.Raw("SELECT count(*) FROM access_events WHERE actor <> 'cli' AND action <> 'user_added'").Scan(&logged).Error)
				assert.Positive(t, logged)
			}
		})
	}
}

// A change and its audit event commit together or not at all.
func TestAuditIsAtomicWithTheChange(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	v := add(t, s, a, "v@kthais.com", auth.RoleViewer)
	// Make the next audit insert fail: the change must roll back with it.
	require.NoError(t, db.Exec(`ALTER TABLE access_events ADD CONSTRAINT no_more CHECK (action <> 'role_changed') NOT VALID`).Error)

	_, err := s.ChangeRole(ctx, actor(a), v.ID, auth.RoleOperator)

	require.Error(t, err)
	assert.Equal(t, notARefusal, kind(err), "a database error, which the API reports as a 500")
	assert.Equal(t, auth.RoleViewer, roleOf(t, db, v.ID), "the role change rolled back")
}

func TestTheAuditLogIsAppendOnly(t *testing.T) {
	s, db := newStore(t)
	appoint(t, s, "a@kthais.com")

	for _, stmt := range []string{
		"UPDATE access_events SET actor = 'someone else'",
		"DELETE FROM access_events",
		"TRUNCATE access_events",
	} {
		assert.Error(t, db.Exec(stmt).Error, stmt)
	}
	ev := events(t, s)
	require.Len(t, ev, 1)
	assert.Equal(t, access.ActorCLI, ev[0].Actor)
}

func TestAddingARemovedUserBackStartsAfresh(t *testing.T) {
	s, _ := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	v := add(t, s, a, "v@kthais.com", auth.RoleOperator)
	require.NoError(t, s.Remove(ctx, actor(a), v.ID))

	back := add(t, s, a, "v@kthais.com", auth.RoleViewer)

	assert.NotEqual(t, v.ID, back.ID, "a new user, so nothing tied to the old ID (sessions) comes back")
	assert.Equal(t, auth.RoleViewer, back.Role)
}

func TestForceClearsTheSubjectBinding(t *testing.T) {
	s, db := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	require.NoError(t, db.Exec("UPDATE users SET subject = 'old', subject_issuer = 'google https://accounts.google.com' WHERE id = ?", a.ID).Error)

	_, err := s.AppointAdmin(ctx, "a@kthais.com", false)
	require.NoError(t, err)
	var subject *string
	require.NoError(t, db.Raw("SELECT subject FROM users WHERE id = ?", a.ID).Scan(&subject).Error)
	require.NotNil(t, subject, "without -force, a no-op")

	u, err := s.AppointAdmin(ctx, "a@kthais.com", true)
	require.NoError(t, err)
	assert.Equal(t, a.ID, u.ID)
	require.NoError(t, db.Raw("SELECT subject FROM users WHERE id = ?", a.ID).Scan(&subject).Error)
	assert.Nil(t, subject, "the next sign-in binds again")
	assert.Equal(t, access.ActionAdminAppointedForced, events(t, s)[0].Action, "and it's audited")
	assert.EqualValues(t, 1, admins(t, db))
}

func TestLegacyAllowlistsMatchTodaysAccess(t *testing.T) {
	s, _ := newStore(t)
	a := appoint(t, s, "a@kthais.com")
	add(t, s, a, "op@kthais.com", auth.RoleOperator)
	add(t, s, a, "v@kthais.com", auth.RoleViewer)
	gone := add(t, s, a, "gone@kthais.com", auth.RoleOperator)
	require.NoError(t, s.Remove(ctx, actor(a), gone.ID))

	allowed, sync, err := s.LegacyAllowlists(ctx)

	require.NoError(t, err)
	assert.Equal(t, []string{"a@kthais.com", "op@kthais.com", "v@kthais.com"}, allowed, "a removed user isn't restored by a rollback")
	assert.Equal(t, []string{"a@kthais.com", "op@kthais.com"}, sync)
}
