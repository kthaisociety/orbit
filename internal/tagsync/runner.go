package tagsync

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
	"github.com/kthaisociety/growth-portal/internal/tagging"
)

type Source interface {
	CommunityMembers(ctx context.Context) ([]lumaservice.Member, error)
	ContactTags(ctx context.Context) ([]lumaservice.ContactTag, error)
}

// Writer is nil in dry-run mode.
type Writer interface {
	ApplyTag(ctx context.Context, tagID string, userIDs []string) (lumaservice.TagChange, error)
	UnapplyTag(ctx context.Context, tagID string, userIDs []string) (lumaservice.TagChange, error)
}

type Config struct {
	Mode        string
	MaxRemovals int
}

type Runner struct {
	store    *Store
	taxonomy *tagging.Taxonomy
	source   Source
	writer   Writer
	cfg      Config
	// base is cancelled on shutdown: a run then stops before its next write.
	base context.Context
	// Copied at construction, so background goroutines never read a variable a test may change.
	heartbeat, pause, timeout time.Duration
}

var (
	// Well under Luma's 200 requests a minute.
	batchPause = 350 * time.Millisecond
	runTimeout = 15 * time.Minute
)

func NewRunner(base context.Context, store *Store, taxonomy *tagging.Taxonomy, source Source, writer Writer, cfg Config) *Runner {
	return &Runner{store: store, taxonomy: taxonomy, source: source, writer: writer, cfg: cfg, base: base,
		heartbeat: heartbeatEvery, pause: batchPause, timeout: runTimeout}
}

func (r *Runner) Mode() string { return r.cfg.Mode }

func (r *Runner) Latest(ctx context.Context) (*Run, error) { return r.store.Latest(ctx) }

func (r *Runner) LastSucceeded(ctx context.Context) (*Run, error) { return r.store.LastSucceeded(ctx) }

func (r *Runner) Start(ctx context.Context, startedBy string) (int64, error) {
	id, err := r.store.Start(ctx, r.cfg.Mode, startedBy)
	if err != nil {
		return 0, err
	}
	go r.run(id)
	return id, nil
}

func (r *Runner) Wait(ctx context.Context, startedBy string) (int64, error) {
	id, err := r.store.Start(ctx, r.cfg.Mode, startedBy)
	if err != nil {
		return 0, err
	}
	r.run(id)
	return id, nil
}

func (r *Runner) run(id int64) {
	ctx, cancel := context.WithTimeout(r.base, r.timeout)
	defer cancel()

	// The heartbeat runs on its own, so a slow call (Luma rate limiting) can't make the run look stale.
	// If it finds the run taken over, the run stops before its next write.
	lost := make(chan struct{})
	go func() {
		t := time.NewTicker(r.heartbeat)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := r.store.Heartbeat(ctx, id); errors.Is(err, errLost) {
					close(lost)
					cancel()
					return
				}
			}
		}
	}()

	status, remaining, msg := r.do(ctx, id)
	select {
	case <-lost:
		log.Printf("tag sync %d: taken over by another start; this instance stopped", id)
		return
	default:
	}
	if errors.Is(ctx.Err(), context.Canceled) && status != StatusSucceeded {
		status, msg = StatusInterrupted, "Orbit stopped during the run: "+msg
	}
	if err := r.store.finish(id, status, remaining, msg); err != nil {
		log.Printf("tag sync %d: recording %s: %v", id, status, err)
	}
	log.Printf("tag sync %d: %s %s", id, status, msg)
}

func (r *Runner) do(ctx context.Context, id int64) (string, *int, string) {
	if err := r.store.phase(ctx, id, "fetching"); err != nil {
		return StatusFailed, nil, describe(err)
	}
	plan, err := r.plan(ctx)
	if err != nil {
		return StatusFailed, nil, "loading members: " + describe(err)
	}
	summary := map[string]Tag{}
	for _, c := range plan.Additions {
		t := summary[c.TagName]
		t.Add = len(c.UserIDs)
		summary[c.TagName] = t
	}
	for _, c := range plan.Removals {
		t := summary[c.TagName]
		t.Remove = len(c.UserIDs)
		summary[c.TagName] = t
	}
	total := batches(plan.Additions) + batches(plan.Removals)
	if err := r.store.planned(ctx, id, plan.Members, plan.Added(), plan.Removed(), total, summary); err != nil {
		return StatusFailed, nil, describe(err)
	}
	if len(plan.Blocked) > 0 {
		return StatusBlocked, nil, strings.Join(plan.Blocked, "; ")
	}
	if r.cfg.Mode != ModeApply || r.writer == nil {
		return StatusDryRun, nil, ""
	}
	if plan.InSync() {
		zero := 0
		return StatusSucceeded, &zero, ""
	}

	// Additions first, then removals (docs/adr/0005): a run that stops partway leaves members with
	// a tag too many, never with none, and the next run removes the extra.
	if err := r.store.phase(ctx, id, "applying"); err != nil {
		return StatusFailed, nil, describe(err)
	}
	added, removed, done := 0, 0, 0
	write := func(changes []tagging.Change, fn func(context.Context, string, []string) (lumaservice.TagChange, error), counter *int) error {
		for _, c := range changes {
			for start := 0; start < len(c.UserIDs); start += lumaservice.MaxTagBatch {
				if err := ctx.Err(); err != nil {
					return err
				}
				batch := c.UserIDs[start:min(start+lumaservice.MaxTagBatch, len(c.UserIDs))]
				res, err := fn(ctx, c.TagID, batch)
				if err != nil {
					return fmt.Errorf("%s: %w", c.TagName, err)
				}
				*counter += res.Changed
				done++
				if err := r.store.progress(ctx, id, added, removed, done); err != nil {
					return err
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(r.pause):
				}
			}
		}
		return nil
	}
	if err := write(plan.Additions, r.writer.ApplyTag, &added); err != nil {
		return stopped(added, removed, err)
	}
	if err := r.store.phase(ctx, id, "removing"); err != nil {
		return StatusFailed, nil, describe(err)
	}
	if err := write(plan.Removals, r.writer.UnapplyTag, &removed); err != nil {
		return stopped(added, removed, err)
	}

	if err := r.store.phase(ctx, id, "verifying"); err != nil {
		return StatusFailed, nil, describe(err)
	}
	after, err := r.plan(ctx)
	if err != nil {
		return StatusPartial, nil, "written, but verifying failed: " + describe(err)
	}
	remaining := after.Added() + after.Removed()
	if remaining > 0 || len(after.Blocked) > 0 {
		return StatusPartial, &remaining, fmt.Sprintf("%d changes still needed after writing", remaining)
	}
	return StatusSucceeded, &remaining, ""
}

func (r *Runner) plan(ctx context.Context) (tagging.Plan, error) {
	members, err := r.source.CommunityMembers(ctx)
	if err != nil {
		return tagging.Plan{}, err
	}
	tags, err := r.source.ContactTags(ctx)
	if err != nil {
		return tagging.Plan{}, err
	}
	defs := make([]tagging.Definition, len(tags))
	for i, t := range tags {
		defs[i] = tagging.Definition{ID: t.ID, Name: t.Name}
	}
	return r.taxonomy.MakePlan(members, defs, r.cfg.MaxRemovals), nil
}

func batches(cs []tagging.Change) int {
	n := 0
	for _, c := range cs {
		n += (len(c.UserIDs) + lumaservice.MaxTagBatch - 1) / lumaservice.MaxTagBatch
	}
	return n
}

func stopped(added, removed int, err error) (string, *int, string) {
	msg := describe(err)
	if added+removed == 0 && !errors.Is(err, context.Canceled) {
		return StatusFailed, nil, msg
	}
	return StatusPartial, nil, fmt.Sprintf("stopped after %d added and %d removed: %s", added, removed, msg)
}

// describe keeps luma-service's response bodies (which can name Luma user IDs) out of stored messages.
func describe(err error) string {
	var se *lumaservice.StatusError
	switch {
	case errors.Is(err, lumaservice.ErrRateLimited):
		return "Luma is rate limiting; try again in a minute"
	case errors.Is(err, lumaservice.ErrWritesDisabled):
		return "tag writes are switched off in luma-service (LUMA_TAG_WRITES_ENABLED)"
	case errors.Is(err, errLost):
		return errLost.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &se):
		return fmt.Sprintf("luma-service answered %d on %s", se.Status, se.Path)
	}
	prefix, _, _ := strings.Cut(err.Error(), ":")
	if tag, _, ok := strings.Cut(err.Error(), ": luma-service"); ok && tagging.IsManaged(tag) {
		return tag + ": luma-service unreachable"
	}
	if strings.HasPrefix(prefix, "luma-service") {
		return "luma-service unreachable"
	}
	return "internal error"
}
