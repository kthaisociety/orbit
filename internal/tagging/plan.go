package tagging

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

type Definition struct {
	ID   string
	Name string
}

type Change struct {
	TagID   string
	TagName string
	UserIDs []string
}

// Plan: when Blocked isn't empty, nothing may be written.
type Plan struct {
	Members   int
	Additions []Change
	Removals  []Change
	Blocked   []string
}

func (p Plan) Added() int   { return count(p.Additions) }
func (p Plan) Removed() int { return count(p.Removals) }

func (p Plan) InSync() bool { return len(p.Additions) == 0 && len(p.Removals) == 0 }

func count(cs []Change) int {
	n := 0
	for _, c := range cs {
		n += len(c.UserIDs)
	}
	return n
}

// Each blocking reason stops the sync before any write.
const (
	BlockMissingUserID   = "members without a user ID"
	BlockMissingTag      = "tag definitions missing in Luma"
	BlockCaseMismatch    = "tag definitions that differ only in letter case"
	BlockDuplicateTag    = "duplicate tag definitions"
	BlockTooManyRemovals = "more removals than SYNC_MAX_REMOVALS"
)

// MakePlan follows sync_member_tags.py's main(): the population is every approved member given
// (unsubscribed ones included), only managed tags are compared, and a missing definition blocks. Tag
// definitions are never created.
//
// Two deliberate differences, both stricter. Python's existence check ignores letter case but its
// comparison doesn't, so a definition differing only in case would silently never be added; here that
// blocks. Duplicate definitions block too, as the right ID can't be chosen.
func (t *Taxonomy) MakePlan(members []lumaservice.Member, definitions []Definition, maxRemovals int) Plan {
	plan := Plan{Members: len(members)}
	block := func(reason string, details []string) {
		slices.Sort(details)
		details = slices.Compact(details)
		if len(details) > 0 {
			reason += ": " + strings.Join(details, ", ")
		}
		plan.Blocked = append(plan.Blocked, reason)
	}

	missingIDs := 0
	desired := map[string]map[string]bool{} // tag name → user IDs
	current := map[string]map[string]bool{} // tag name → user IDs, managed tags only
	for _, m := range members {
		if m.UserID == "" {
			missingIDs++
			continue
		}
		for _, name := range t.BuildTags(m.Answers) {
			add(desired, name, m.UserID)
		}
		for _, tag := range m.Tags {
			add(current, strings.TrimSpace(tag.Name), m.UserID)
		}
	}
	if missingIDs > 0 {
		block(BlockMissingUserID, []string{fmt.Sprint(missingIDs)})
	}

	byName := map[string][]Definition{}
	byFold := map[string][]string{}
	for _, d := range definitions {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		byName[name] = append(byName[name], Definition{ID: d.ID, Name: name})
		byFold[strings.ToLower(name)] = append(byFold[strings.ToLower(name)], name)
	}

	var missing, caseOnly, duplicates []string
	for name := range desired {
		if _, ok := byName[name]; ok {
			continue
		}
		if len(byFold[strings.ToLower(name)]) > 0 {
			caseOnly = append(caseOnly, name)
		} else {
			missing = append(missing, name)
		}
	}
	for name, ds := range byName {
		if IsManaged(name) && len(ds) > 1 {
			duplicates = append(duplicates, name)
		}
	}
	if len(missing) > 0 {
		block(BlockMissingTag, missing)
	}
	if len(caseOnly) > 0 {
		block(BlockCaseMismatch, caseOnly)
	}
	if len(duplicates) > 0 {
		block(BlockDuplicateTag, duplicates)
	}

	for name, ds := range byName {
		if !IsManaged(name) || len(ds) != 1 {
			continue
		}
		if ids := minus(desired[name], current[name]); len(ids) > 0 {
			plan.Additions = append(plan.Additions, Change{TagID: ds[0].ID, TagName: name, UserIDs: ids})
		}
		if ids := minus(current[name], desired[name]); len(ids) > 0 {
			plan.Removals = append(plan.Removals, Change{TagID: ds[0].ID, TagName: name, UserIDs: ids})
		}
	}
	byTag := func(a, b Change) int { return cmp.Compare(a.TagName, b.TagName) }
	slices.SortFunc(plan.Additions, byTag)
	slices.SortFunc(plan.Removals, byTag)

	if maxRemovals > 0 && plan.Removed() > maxRemovals {
		block(BlockTooManyRemovals, []string{fmt.Sprintf("%d > %d", plan.Removed(), maxRemovals)})
	}
	return plan
}

func add(m map[string]map[string]bool, key, id string) {
	if m[key] == nil {
		m[key] = map[string]bool{}
	}
	m[key][id] = true
}

func minus(a, b map[string]bool) []string {
	var out []string
	for id := range a {
		if !b[id] {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
