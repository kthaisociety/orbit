package demographics

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

// Tag values are already normalized by the tagging sync, so they're counted as they are: this package
// classifies nothing.
const (
	profilePrefix           = "Profile:"
	MissingRegistrationData = "Profile: Missing registration data"
)

var categories = []struct {
	key, label, prefix string
	multiValued        bool
}{
	{"field", "Field of study", "Field:", true},
	{"university", "University", "University:", true},
	{"graduation", "Graduation year", "Graduation:", false},
	{"gender", "Gender", "Gender:", false},
	{"interest", "Areas of interest", "Interest:", true},
}

// Normalized: every percentage is of all approved members, not of those with a value.
type Normalized struct {
	Source     string     `json:"source"`
	Coverage   Coverage   `json:"coverage"`
	Categories []Category `json:"categories"`
}

type Coverage struct {
	ManagedTagged           Share `json:"managed_tagged"`
	DemographicProfile      Share `json:"demographic_profile"`
	MissingRegistrationData Share `json:"missing_registration_data"`
	// Untagged (not yet synced) is deliberately separate from missing registration data.
	Untagged           Share `json:"untagged"`
	ConflictingProfile int   `json:"conflicting_profile"`
	UnrecognizedTags   int   `json:"unrecognized_tags"`
}

type Share struct {
	Count      int     `json:"count"`
	Percentage float64 `json:"percentage"`
}

type Category struct {
	Key         string       `json:"key"`
	Label       string       `json:"label"`
	MultiValued bool         `json:"multi_valued"`
	Members     Share        `json:"members"`
	Values      []ValueShare `json:"values"`
}

type ValueShare struct {
	Value      string  `json:"value"`
	Count      int     `json:"count"`
	Percentage float64 `json:"percentage"`
}

// SummarizeTags counts a member once per value however often the tag repeats.
func SummarizeTags(members []lumaservice.Member) Normalized {
	total := len(members)
	valueCounts := make([]map[string]int, len(categories))
	categoryMembers := make([]int, len(categories))
	for i := range valueCounts {
		valueCounts[i] = map[string]int{}
	}
	var cov struct{ managed, demographic, missing, conflicting, unrecognized int }

	for _, m := range members {
		seen := make([]map[string]bool, len(categories))
		var managed, missing, unrecognized bool
		for _, t := range m.Tags {
			name := strings.TrimSpace(t.Name)
			if name == MissingRegistrationData {
				managed, missing = true, true
				continue
			}
			if strings.HasPrefix(name, profilePrefix) {
				managed, unrecognized = true, true
				continue
			}
			for i, c := range categories {
				rest, ok := strings.CutPrefix(name, c.prefix)
				if !ok {
					continue
				}
				managed = true
				value := strings.TrimSpace(rest)
				if value == "" {
					unrecognized = true
					break
				}
				if seen[i] == nil {
					seen[i] = map[string]bool{}
				}
				seen[i][value] = true
				break
			}
		}

		demographic := false
		for i, values := range seen {
			if len(values) == 0 {
				continue
			}
			demographic = true
			categoryMembers[i]++
			for v := range values {
				valueCounts[i][v]++
			}
		}
		if managed {
			cov.managed++
		}
		if demographic {
			cov.demographic++
		}
		if missing {
			cov.missing++
			if demographic {
				cov.conflicting++
			}
		}
		if unrecognized {
			cov.unrecognized++
		}
	}

	out := Normalized{
		Source: "luma_tags",
		Coverage: Coverage{
			ManagedTagged:           share(cov.managed, total),
			DemographicProfile:      share(cov.demographic, total),
			MissingRegistrationData: share(cov.missing, total),
			Untagged:                share(total-cov.managed, total),
			ConflictingProfile:      cov.conflicting,
			UnrecognizedTags:        cov.unrecognized,
		},
		Categories: make([]Category, 0, len(categories)),
	}
	for i, c := range categories {
		values := make([]ValueShare, 0, len(valueCounts[i]))
		for v, n := range valueCounts[i] {
			s := share(n, total)
			values = append(values, ValueShare{Value: v, Count: s.Count, Percentage: s.Percentage})
		}
		if c.key == "graduation" {
			slices.SortFunc(values, compareGraduation)
		} else {
			slices.SortFunc(values, func(a, b ValueShare) int {
				return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Value, b.Value))
			})
		}
		out.Categories = append(out.Categories, Category{
			Key:         c.key,
			Label:       c.label,
			MultiValued: c.multiValued,
			Members:     share(categoryMembers[i], total),
			Values:      values,
		})
	}
	return out
}

// share: no members means 0%, never NaN, which JSON can't encode.
func share(n, total int) Share {
	if total == 0 {
		return Share{Count: n}
	}
	return Share{Count: n, Percentage: math.Round(float64(n)*1000/float64(total)) / 10}
}

func compareGraduation(a, b ValueShare) int {
	rank := func(v string) (int, int) {
		if v == "Alumni" {
			return 0, 0
		}
		if year, err := strconv.Atoi(v); err == nil {
			return 1, year
		}
		return 2, 0
	}
	ra, ya := rank(a.Value)
	rb, yb := rank(b.Value)
	return cmp.Or(cmp.Compare(ra, rb), cmp.Compare(ya, yb), cmp.Compare(a.Value, b.Value))
}
