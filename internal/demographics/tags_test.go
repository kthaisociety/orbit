package demographics

import (
	"encoding/json"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

func tagged(names ...string) lumaservice.Member {
	m := lumaservice.Member{Tags: []lumaservice.Tag{}}
	for i, n := range names {
		m.Tags = append(m.Tags, lumaservice.Tag{ID: "tag-" + string(rune('a'+i)), Name: n})
	}
	return m
}

func category(t *testing.T, n Normalized, key string) Category {
	t.Helper()
	for _, c := range n.Categories {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no category %q", key)
	return Category{}
}

func TestSummarizeTagsCountsMembersPerValue(t *testing.T) {
	members := []lumaservice.Member{
		tagged("Field: AI / Data", "Field: Computer Science / Software", "University: KTH",
			"Graduation: 2027", "Gender: Female", "Interest: NLP", "Interest: Robotics"),
		tagged("Field: AI / Data", "University: KTH", "University: SU", "Graduation: 2028",
			"Gender: Male", "Interest: NLP"),
		tagged(MissingRegistrationData),
		tagged(),
	}

	got := SummarizeTags(members)

	assert.Equal(t, "luma_tags", got.Source)
	assert.Equal(t, []ValueShare{
		{Value: "AI / Data", Count: 2, Percentage: 50},
		{Value: "Computer Science / Software", Count: 1, Percentage: 25},
	}, category(t, got, "field").Values)
	assert.Equal(t, Share{Count: 2, Percentage: 50}, category(t, got, "field").Members)
	assert.Equal(t, []ValueShare{
		{Value: "KTH", Count: 2, Percentage: 50},
		{Value: "SU", Count: 1, Percentage: 25},
	}, category(t, got, "university").Values, "multi-university members count once per university")
	assert.Equal(t, []ValueShare{
		{Value: "NLP", Count: 2, Percentage: 50},
		{Value: "Robotics", Count: 1, Percentage: 25},
	}, category(t, got, "interest").Values)
}

func TestSummarizeTagsPercentagesUseAllMembers(t *testing.T) {
	// Three members, one untagged and one historical: the denominator is still 3.
	members := []lumaservice.Member{
		tagged("Interest: NLP", "Interest: Robotics", "Interest: Vision"),
		tagged(MissingRegistrationData),
		tagged(),
	}

	interest := category(t, SummarizeTags(members), "interest")

	for _, v := range interest.Values {
		assert.Equal(t, 33.3, v.Percentage, v.Value)
	}
	sum := 0.0
	for _, v := range interest.Values {
		sum += v.Percentage
	}
	assert.InDelta(t, 99.9, sum, 0.01, "multi-valued shares are of members, not of selections")

	many := category(t, SummarizeTags([]lumaservice.Member{tagged("Interest: NLP", "Interest: Robotics")}), "interest")
	assert.Equal(t, 200.0, many.Values[0].Percentage+many.Values[1].Percentage, "multi-valued shares may sum past 100%")
}

func TestSummarizeTagsDeduplicates(t *testing.T) {
	members := []lumaservice.Member{
		tagged("Field: AI / Data", "Field: AI / Data", " Field:  AI / Data ", "Gender: Female", "Gender: Female"),
	}

	got := SummarizeTags(members)

	assert.Equal(t, []ValueShare{{Value: "AI / Data", Count: 1, Percentage: 100}}, category(t, got, "field").Values)
	assert.Equal(t, []ValueShare{{Value: "Female", Count: 1, Percentage: 100}}, category(t, got, "gender").Values)
}

func TestSummarizeTagsCoverage(t *testing.T) {
	members := []lumaservice.Member{
		tagged("Field: AI / Data", "Gender: Female"),
		tagged(MissingRegistrationData),
		tagged(MissingRegistrationData, "Event Submitter"),
		tagged(),                  // not synced
		tagged("Event Submitter"), // only unmanaged tags: still not synced
		tagged(MissingRegistrationData, "Gender: Male"),
		tagged("Profile: Something new"),
		tagged("Field:", "Interest: NLP"),
	}

	got := SummarizeTags(members).Coverage

	assert.Equal(t, Coverage{
		ManagedTagged:           Share{Count: 6, Percentage: 75},
		DemographicProfile:      Share{Count: 3, Percentage: 37.5},
		MissingRegistrationData: Share{Count: 3, Percentage: 37.5},
		Untagged:                Share{Count: 2, Percentage: 25},
		ConflictingProfile:      1,
		UnrecognizedTags:        2,
	}, got)
}

func TestSummarizeTagsHistoricalMembersAreNotUntagged(t *testing.T) {
	got := SummarizeTags([]lumaservice.Member{tagged(MissingRegistrationData)})

	assert.Equal(t, Share{Count: 1, Percentage: 100}, got.Coverage.MissingRegistrationData)
	assert.Equal(t, Share{Count: 1, Percentage: 100}, got.Coverage.ManagedTagged)
	assert.Equal(t, Share{Count: 0, Percentage: 0}, got.Coverage.Untagged)
	assert.Equal(t, Share{Count: 0, Percentage: 0}, got.Coverage.DemographicProfile)
	for _, c := range got.Categories {
		assert.Empty(t, c.Values, c.Key)
	}
}

func TestSummarizeTagsIgnoresUnmanagedAndUnknownTags(t *testing.T) {
	got := SummarizeTags([]lumaservice.Member{
		tagged("Event Submitter", "Programme: Degree Programme in Computer Science", "field: lowercase", "Fields: AI"),
	})

	for _, c := range got.Categories {
		assert.Empty(t, c.Values, c.Key)
	}
	assert.Equal(t, 0, got.Coverage.ManagedTagged.Count)
	assert.Equal(t, 1, got.Coverage.Untagged.Count)
}

func TestSummarizeTagsCountsUnexpectedValuesAsTheyAre(t *testing.T) {
	// Values come from the sync's taxonomy; this package passes them through rather than validating.
	got := SummarizeTags([]lumaservice.Member{tagged("Gender: Prefer not to say", "Graduation: Unknown")})

	assert.Equal(t, []ValueShare{{Value: "Prefer not to say", Count: 1, Percentage: 100}}, category(t, got, "gender").Values)
	assert.Equal(t, []ValueShare{{Value: "Unknown", Count: 1, Percentage: 100}}, category(t, got, "graduation").Values)
}

func TestSummarizeTagsNoMembers(t *testing.T) {
	got := SummarizeTags(nil)

	assert.Equal(t, Coverage{}, got.Coverage)
	require.Len(t, got.Categories, 5)
	for _, c := range got.Categories {
		assert.Equal(t, []ValueShare{}, c.Values, "empty categories are present, with an empty list")
	}
	body, err := json.Marshal(got)
	require.NoError(t, err, "no NaN percentages")
	assert.Contains(t, string(body), `"values":[]`)
}

func TestSummarizeTagsOrdering(t *testing.T) {
	var members []lumaservice.Member
	add := func(n int, names ...string) {
		for range n {
			members = append(members, tagged(names...))
		}
	}
	add(3, "Graduation: 2030", "Interest: B")
	add(1, "Graduation: 2026", "Interest: A")
	add(2, "Graduation: Alumni", "Interest: C")
	add(1, "Graduation: 2028", "Interest: D")

	got := SummarizeTags(members)

	keys := []string{}
	for _, c := range got.Categories {
		keys = append(keys, c.Key)
	}
	assert.Equal(t, []string{"field", "university", "graduation", "gender", "interest"}, keys)
	assert.Equal(t, []string{"Alumni", "2026", "2028", "2030"}, valueNames(category(t, got, "graduation")),
		"graduation is chronological")
	assert.Equal(t, []string{"B", "C", "A", "D"}, valueNames(category(t, got, "interest")),
		"others by count, ties alphabetical")

	// The same members in any order give the same output.
	for range 5 {
		shuffled := append([]lumaservice.Member(nil), members...)
		rand.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		assert.Equal(t, got, SummarizeTags(shuffled))
	}
}

func valueNames(c Category) []string {
	names := []string{}
	for _, v := range c.Values {
		names = append(names, v.Value)
	}
	return names
}
