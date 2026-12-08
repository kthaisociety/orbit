package tagsync

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/kthaisociety/growth-portal/internal/database/databasetest"
	"github.com/kthaisociety/growth-portal/internal/lumaservice"
	"github.com/kthaisociety/growth-portal/internal/tagging"
)

// fakeLuma applies writes to its members, as Luma would, so a run can be verified. failOn fails the nth.
type fakeLuma struct {
	mu      sync.Mutex
	members []lumaservice.Member
	defs    []lumaservice.ContactTag
	writes  []string
	failOn  int
	err     error
	readErr error
	block   chan struct{} // when set, every write waits on it
}

func (f *fakeLuma) CommunityMembers(context.Context) ([]lumaservice.Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]lumaservice.Member, len(f.members))
	for i, m := range f.members {
		m.Tags = append([]lumaservice.Tag(nil), m.Tags...)
		out[i] = m
	}
	return out, f.readErr
}

func (f *fakeLuma) ContactTags(context.Context) ([]lumaservice.ContactTag, error) {
	return f.defs, f.readErr
}

func (f *fakeLuma) name(id string) string {
	for _, d := range f.defs {
		if d.ID == id {
			return d.Name
		}
	}
	return ""
}

func (f *fakeLuma) change(ctx context.Context, op, tagID string, ids []string) (lumaservice.TagChange, error) {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return lumaservice.TagChange{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, fmt.Sprintf("%s %s %d", op, f.name(tagID), len(ids)))
	if f.failOn > 0 && len(f.writes) == f.failOn {
		return lumaservice.TagChange{}, f.err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	for i, m := range f.members {
		if !want[m.UserID] {
			continue
		}
		var tags []lumaservice.Tag
		has := false
		for _, t := range m.Tags {
			if t.ID == tagID {
				has = true
				if op == "unapply" {
					continue
				}
			}
			tags = append(tags, t)
		}
		if op == "apply" && !has {
			tags = append(tags, lumaservice.Tag{ID: tagID, Name: f.name(tagID)})
		}
		f.members[i].Tags = tags
	}
	return lumaservice.TagChange{Changed: len(ids)}, nil
}

func (f *fakeLuma) ApplyTag(ctx context.Context, tagID string, ids []string) (lumaservice.TagChange, error) {
	return f.change(ctx, "apply", tagID, ids)
}

func (f *fakeLuma) UnapplyTag(ctx context.Context, tagID string, ids []string) (lumaservice.TagChange, error) {
	return f.change(ctx, "unapply", tagID, ids)
}

func interests(id string, values []string, tags ...string) lumaservice.Member {
	m := lumaservice.Member{UserID: id, Answers: []lumaservice.Answer{{Label: "Areas of interest", Values: values}}}
	for _, t := range tags {
		m.Tags = append(m.Tags, lumaservice.Tag{ID: "id-" + t, Name: t})
	}
	return m
}

func newLuma() *fakeLuma {
	f := &fakeLuma{}
	for _, n := range []string{"Interest: NLP", "Interest: Robotics", "Interest: Vision", tagging.MissingRegistrationData, "Event Submitter"} {
		f.defs = append(f.defs, lumaservice.ContactTag{ID: "id-" + n, Name: n})
	}
	f.members = []lumaservice.Member{
		interests("u1", []string{"NLP", "Robotics"}, "Interest: NLP", "Event Submitter"),
		interests("u2", []string{"NLP"}, "Interest: Vision"),
		interests("u3", []string{"Vision"}, "Interest: Vision"),
	}
	return f
}

func newRunner(t *testing.T, db *gorm.DB, f *fakeLuma, mode, instance string) *Runner {
	t.Helper()
	tx, err := tagging.Load()
	require.NoError(t, err)
	var w Writer
	if mode == ModeApply {
		w = f
	}
	return NewRunner(context.Background(), NewStore(db, instance), tx, f, w, Config{Mode: mode, MaxRemovals: 100})
}

func fast(t *testing.T) {
	t.Helper()
	p := batchPause
	batchPause = 0
	t.Cleanup(func() { batchPause = p })
}

func get(t *testing.T, r *Runner, id int64) *Run {
	t.Helper()
	run, err := r.store.Get(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, run)
	return run
}

func TestDryRunPlansAndWritesNothing(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	r := newRunner(t, db, f, ModeDryRun, "a")

	id, err := r.Wait(context.Background(), "syncer@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusDryRun, run.Status)
	assert.Equal(t, 3, *run.Members)
	assert.Equal(t, 2, *run.PlannedAdditions)
	assert.Equal(t, 1, *run.PlannedRemovals)
	assert.Equal(t, map[string]Tag{"Interest: NLP": {Add: 1}, "Interest: Robotics": {Add: 1}, "Interest: Vision": {Remove: 1}}, run.Plan)
	assert.Empty(t, f.writes, "dry-run never writes")
	assert.NotNil(t, run.FinishedAt)
}

func TestApplyWritesAddsFirstVerifiesAndIsIdempotent(t *testing.T) {
	fast(t)
	db := databasetest.Open(t)
	f := newLuma()
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "syncer@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	require.Equal(t, StatusSucceeded, run.Status, "%v", run.Error)
	assert.Equal(t, 0, *run.RemainingChanges)
	assert.Equal(t, 2, run.AppliedAdditions)
	assert.Equal(t, 1, run.AppliedRemovals)
	assert.Equal(t, []string{"apply Interest: NLP 1", "apply Interest: Robotics 1", "unapply Interest: Vision 1"}, f.writes)
	assert.Contains(t, f.members[0].Tags, lumaservice.Tag{ID: "id-Event Submitter", Name: "Event Submitter"}, "unmanaged tags stay")

	f.writes = nil
	id2, err := r.Wait(context.Background(), "syncer@kthais.com")
	require.NoError(t, err)
	assert.Equal(t, StatusSucceeded, get(t, r, id2).Status)
	assert.Empty(t, f.writes)

	last, err := r.store.LastSucceeded(context.Background())
	require.NoError(t, err)
	assert.Equal(t, id2, last.ID)
}

func TestApplyBatchesOf100(t *testing.T) {
	fast(t)
	db := databasetest.Open(t)
	f := newLuma()
	f.members = nil
	for i := range 250 {
		f.members = append(f.members, interests(fmt.Sprintf("u%03d", i), []string{"NLP"}))
	}
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	assert.Equal(t, []string{"apply Interest: NLP 100", "apply Interest: NLP 100", "apply Interest: NLP 50"}, f.writes)
	run := get(t, r, id)
	assert.Equal(t, 3, run.ProgressTotal)
	assert.Equal(t, 3, run.ProgressDone)
}

func TestPartialFailureStopsAndARerunFinishes(t *testing.T) {
	fast(t)
	db := databasetest.Open(t)
	f := newLuma()
	f.failOn, f.err = 2, fmt.Errorf("%w: status 503: rate limited for usr-secret", lumaservice.ErrRateLimited)
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusPartial, run.Status)
	require.NotNil(t, run.Error)
	assert.Contains(t, *run.Error, "rate limiting")
	assert.NotContains(t, *run.Error, "usr-secret", "no member IDs in the stored message")
	assert.Equal(t, []string{"apply Interest: NLP 1", "apply Interest: Robotics 1"}, f.writes, "stops at the first failure: no removals")

	f.failOn, f.writes = 0, nil
	id2, err := r.Wait(context.Background(), "s@kthais.com")
	require.NoError(t, err)
	assert.Equal(t, StatusSucceeded, get(t, r, id2).Status)
	assert.Equal(t, []string{"apply Interest: Robotics 1", "unapply Interest: Vision 1"}, f.writes, "only what's left")
}

func TestFailureBeforeAnyWriteIsFailed(t *testing.T) {
	fast(t)
	db := databasetest.Open(t)
	f := newLuma()
	f.failOn, f.err = 1, fmt.Errorf("%w: status 403", lumaservice.ErrWritesDisabled)
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusFailed, run.Status)
	assert.Contains(t, *run.Error, "LUMA_TAG_WRITES_ENABLED")
}

func TestLumaServiceDownFailsTheRun(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	f.readErr = &lumaservice.StatusError{Path: "/v1/community/members", Status: 502, Body: "usr-x"}
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusFailed, run.Status)
	assert.Equal(t, "loading members: luma-service answered 502 on /v1/community/members", *run.Error)
}

func TestBlockedRunWritesNothing(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	f.members = append(f.members, interests("u9", []string{"Unknown Interest"}))
	r := newRunner(t, db, f, ModeApply, "a")

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusBlocked, run.Status)
	assert.Contains(t, *run.Error, "Interest: Unknown Interest")
	assert.Empty(t, f.writes)
}

func TestVerificationMismatchIsPartial(t *testing.T) {
	fast(t)
	db := databasetest.Open(t)
	f := &lyingLuma{fakeLuma: newLuma()}
	tx, err := tagging.Load()
	require.NoError(t, err)
	r := NewRunner(context.Background(), NewStore(db, "a"), tx, f, f, Config{Mode: ModeApply})

	id, err := r.Wait(context.Background(), "s@kthais.com")

	require.NoError(t, err)
	run := get(t, r, id)
	assert.Equal(t, StatusPartial, run.Status)
	assert.Equal(t, 3, *run.RemainingChanges)
}

// lyingLuma accepts writes but changes nothing.
type lyingLuma struct{ *fakeLuma }

func (l *lyingLuma) ApplyTag(context.Context, string, []string) (lumaservice.TagChange, error) {
	return lumaservice.TagChange{Changed: 1}, nil
}

func (l *lyingLuma) UnapplyTag(context.Context, string, []string) (lumaservice.TagChange, error) {
	return lumaservice.TagChange{Changed: 1}, nil
}

func TestOnlyOneRunAcrossInstances(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	f.block = make(chan struct{})
	a := newRunner(t, db, f, ModeApply, "instance-a")
	b := newRunner(t, db, f, ModeApply, "instance-b")

	id, err := a.Start(context.Background(), "s@kthais.com")
	require.NoError(t, err)
	waitFor(t, func() bool { return get(t, a, id).Phase == "applying" })

	_, err = b.Start(context.Background(), "s@kthais.com")
	assert.ErrorIs(t, err, ErrAlreadyRunning, "another instance can't start while a's run is healthy")
	_, err = a.Start(context.Background(), "s@kthais.com")
	assert.ErrorIs(t, err, ErrAlreadyRunning)
	assert.Equal(t, StatusRunning, get(t, a, id).Status, "b didn't mark a's healthy run interrupted")

	close(f.block)
	waitFor(t, func() bool { return get(t, a, id).Status != StatusRunning })
	assert.Equal(t, StatusSucceeded, get(t, a, id).Status)
	_, err = b.Start(context.Background(), "s@kthais.com")
	assert.NoError(t, err, "free again once it's done")
}

func TestConcurrentStartsOnlyOneWins(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	f.block = make(chan struct{})
	t.Cleanup(func() { close(f.block) })
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, busy := 0, 0
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := newRunner(t, db, f, ModeApply, fmt.Sprint("i", i)).Start(context.Background(), "s@kthais.com")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrAlreadyRunning):
				busy++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, wins)
	assert.Equal(t, 7, busy)
}

func TestAStaleRunIsTakenOverAndItsInstanceStops(t *testing.T) {
	stale, hb := StaleAfter, heartbeatEvery
	StaleAfter, heartbeatEvery = time.Second, 50*time.Millisecond
	t.Cleanup(func() { StaleAfter, heartbeatEvery = stale, hb })
	db := databasetest.Open(t)
	f := newLuma()
	f.block = make(chan struct{})
	t.Cleanup(func() { close(f.block) })
	a := newRunner(t, db, f, ModeApply, "instance-a")

	id, err := a.Start(context.Background(), "s@kthais.com")
	require.NoError(t, err)
	waitFor(t, func() bool { return get(t, a, id).Phase == "applying" })

	// While a's heartbeat runs, it isn't stale even after StaleAfter.
	time.Sleep(1500 * time.Millisecond)
	_, err = newRunner(t, db, f, ModeApply, "instance-b").Start(context.Background(), "s@kthais.com")
	assert.ErrorIs(t, err, ErrAlreadyRunning, "a heartbeating run is never taken over")

	// a's process dies: no more heartbeats. Simulate by aging it.
	require.NoError(t, db.Exec("UPDATE tag_sync_runs SET heartbeat_at = now() - interval '1 hour', instance_id = 'dead' WHERE id = ?", id).Error)
	id2, err := newRunner(t, db, f, ModeDryRun, "instance-b").Start(context.Background(), "s@kthais.com")
	require.NoError(t, err)

	old := get(t, a, id)
	assert.Equal(t, StatusInterrupted, old.Status)
	assert.NotEqual(t, id, id2)
}

func TestTakenOverRunStopsBeforeWriting(t *testing.T) {
	stale, hb := StaleAfter, heartbeatEvery
	StaleAfter, heartbeatEvery = time.Second, 30*time.Millisecond
	t.Cleanup(func() { StaleAfter, heartbeatEvery = stale, hb })
	db := databasetest.Open(t)
	f := newLuma()
	f.block = make(chan struct{})
	a := newRunner(t, db, f, ModeApply, "instance-a")
	id, err := a.Start(context.Background(), "s@kthais.com")
	require.NoError(t, err)
	waitFor(t, func() bool { return get(t, a, id).Phase == "applying" })

	// Another instance took it over (say a's heartbeats were blocked long enough).
	require.NoError(t, db.Exec("UPDATE tag_sync_runs SET status = 'interrupted', finished_at = now() WHERE id = ?", id).Error)
	time.Sleep(200 * time.Millisecond) // a's heartbeat notices and cancels
	close(f.block)
	time.Sleep(200 * time.Millisecond)

	f.mu.Lock()
	defer f.mu.Unlock()
	assert.Empty(t, f.writes, "a never wrote after losing the run")
	assert.Equal(t, StatusInterrupted, get(t, a, id).Status, "and didn't overwrite the status")
}

func TestShutdownInterruptsTheRun(t *testing.T) {
	db := databasetest.Open(t)
	f := newLuma()
	f.block = make(chan struct{})
	t.Cleanup(func() { close(f.block) })
	tx, err := tagging.Load()
	require.NoError(t, err)
	base, cancel := context.WithCancel(context.Background())
	r := NewRunner(base, NewStore(db, "a"), tx, f, f, Config{Mode: ModeApply})

	id, err := r.Start(context.Background(), "s@kthais.com")
	require.NoError(t, err)
	waitFor(t, func() bool { return get(t, r, id).Phase == "applying" })
	cancel()

	waitFor(t, func() bool { return get(t, r, id).Status != StatusRunning })
	assert.Equal(t, StatusInterrupted, get(t, r, id).Status)
}

func TestLatestAndNoRuns(t *testing.T) {
	db := databasetest.Open(t)
	s := NewStore(db, "a")

	latest, err := s.Latest(context.Background())
	require.NoError(t, err)
	assert.Nil(t, latest)
	last, err := s.LastSucceeded(context.Background())
	require.NoError(t, err)
	assert.Nil(t, last)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
