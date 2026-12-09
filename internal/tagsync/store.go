// Package tagsync runs Refresh data (docs/adr/0005). tag_sync_runs also ensures only one run at a time
// across every instance.
package tagsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

const (
	ModeDryRun = "dry-run"
	ModeApply  = "apply"
)

const (
	StatusRunning     = "running"
	StatusSucceeded   = "succeeded"
	StatusDryRun      = "dry_run"
	StatusBlocked     = "blocked"
	StatusPartial     = "partial"
	StatusFailed      = "failed"
	StatusInterrupted = "interrupted"
)

// StaleAfter must be well over heartbeatEvery: only a run whose heartbeat is older may be taken over.
var (
	StaleAfter     = 2 * time.Minute
	heartbeatEvery = 15 * time.Second
)

var ErrAlreadyRunning = errors.New("a sync is already running")

var errLost = errors.New("the run was taken over: its heartbeat went stale")

type Run struct {
	ID               int64          `json:"id"`
	Mode             string         `json:"mode"`
	Status           string         `json:"status"`
	Phase            string         `json:"phase"`
	StartedAt        time.Time      `json:"started_at"`
	FinishedAt       *time.Time     `json:"finished_at"`
	Members          *int           `json:"members"`
	PlannedAdditions *int           `json:"planned_additions"`
	PlannedRemovals  *int           `json:"planned_removals"`
	AppliedAdditions int            `json:"applied_additions"`
	AppliedRemovals  int            `json:"applied_removals"`
	RemainingChanges *int           `json:"remaining_changes"`
	ProgressDone     int            `json:"progress_done"`
	ProgressTotal    int            `json:"progress_total"`
	Plan             map[string]Tag `json:"plan" gorm:"-"`
	Error            *string        `json:"error"`
}

// Tag holds counts only: no member IDs are stored or shown.
type Tag struct {
	Add    int `json:"add"`
	Remove int `json:"remove"`
}

// Store uses the database's now() for every time, so instances with skewed clocks agree on staleness.
type Store struct {
	db       *gorm.DB
	instance string
}

func NewStore(db *gorm.DB, instance string) *Store { return &Store{db: db, instance: instance} }

// lockKey serializes starts, so two can't both take over the same stale run.
const lockKey = 0x6f72626974 // "orbit"

// Start marks a run interrupted only when its heartbeat is stale (its instance died). A healthy run on
// another instance is never touched: Start returns ErrAlreadyRunning.
func (s *Store) Start(ctx context.Context, mode, startedBy string) (int64, error) {
	var id int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", lockKey).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE tag_sync_runs SET status = ?, finished_at = now(), error = ?
			WHERE status = ? AND heartbeat_at < now() - make_interval(secs => ?)`,
			StatusInterrupted, "the instance running it stopped", StatusRunning, StaleAfter.Seconds()).Error; err != nil {
			return err
		}
		return tx.Raw(`INSERT INTO tag_sync_runs (mode, status, started_by, instance_id) VALUES (?, ?, ?, ?) RETURNING id`,
			mode, StatusRunning, startedBy, s.instance).Scan(&id).Error
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, ErrAlreadyRunning
	}
	if err != nil {
		return 0, fmt.Errorf("starting sync run: %w", err)
	}
	return id, nil
}

// update only touches a run this instance still owns, so a taken-over instance can't overwrite it.
func (s *Store) update(ctx context.Context, id int64, set string, args ...any) error {
	args = append(args, id, StatusRunning, s.instance)
	res := s.db.WithContext(ctx).Exec("UPDATE tag_sync_runs SET heartbeat_at = now(), "+set+
		" WHERE id = ? AND status = ? AND instance_id = ?", args...)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errLost
	}
	return nil
}

func (s *Store) Heartbeat(ctx context.Context, id int64) error {
	return s.update(ctx, id, "phase = phase")
}

func (s *Store) phase(ctx context.Context, id int64, phase string) error {
	return s.update(ctx, id, "phase = ?", phase)
}

func (s *Store) planned(ctx context.Context, id int64, members, add, remove, total int, plan map[string]Tag) error {
	b, _ := json.Marshal(plan)
	return s.update(ctx, id, "members = ?, planned_additions = ?, planned_removals = ?, progress_total = ?, plan = ?",
		members, add, remove, total, string(b))
}

func (s *Store) progress(ctx context.Context, id int64, added, removed, done int) error {
	return s.update(ctx, id, "applied_additions = ?, applied_removals = ?, progress_done = ?", added, removed, done)
}

// finish uses its own context, so a run cancelled by shutdown still records how it ended.
func (s *Store) finish(id int64, status string, remaining *int, errMsg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var e any
	if errMsg != "" {
		e = truncate(errMsg, 500)
	}
	return s.update(ctx, id, "status = ?, phase = 'done', finished_at = now(), remaining_changes = ?, error = ?", status, remaining, e)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

const runColumns = `id, mode, status, phase, started_at, finished_at, members, planned_additions, planned_removals,
	applied_additions, applied_removals, remaining_changes, progress_done, progress_total, plan, error`

type runRow struct {
	Run
	PlanJSON []byte `gorm:"column:plan"`
}

func (s *Store) one(ctx context.Context, where string, args ...any) (*Run, error) {
	var rows []runRow
	err := s.db.WithContext(ctx).Raw("SELECT "+runColumns+" FROM tag_sync_runs "+where+" ORDER BY started_at DESC, id DESC LIMIT 1", args...).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	r := rows[0].Run
	if len(rows[0].PlanJSON) > 0 {
		_ = json.Unmarshal(rows[0].PlanJSON, &r.Plan)
	}
	return &r, nil
}

func (s *Store) Latest(ctx context.Context) (*Run, error) { return s.one(ctx, "") }

func (s *Store) Get(ctx context.Context, id int64) (*Run, error) {
	return s.one(ctx, "WHERE id = ?", id)
}

func (s *Store) LastSucceeded(ctx context.Context) (*Run, error) {
	return s.one(ctx, "WHERE status = ?", StatusSucceeded)
}
