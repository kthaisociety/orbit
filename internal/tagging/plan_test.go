package tagging

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

func member(id string, interests []string, tags ...string) lumaservice.Member {
	m := lumaservice.Member{UserID: id}
	if interests != nil {
		m.Answers = []lumaservice.Answer{{QuestionID: "gnkczeuz", Label: "Areas of interest", Type: "select", Values: interests}}
	}
	for _, t := range tags {
		m.Tags = append(m.Tags, lumaservice.Tag{ID: "id-" + t, Name: t})
	}
	return m
}

func defs(names ...string) []Definition {
	out := make([]Definition, len(names))
	for i, n := range names {
		out[i] = Definition{ID: "id-" + n, Name: n}
	}
	return out
}

var allDefs = defs("Interest: NLP", "Interest: Robotics", "Interest: Vision", MissingRegistrationData, "Event Submitter")

func TestPlanAddsAndRemoves(t *testing.T) {
	tx := taxonomy(t)
	members := []lumaservice.Member{
		member("u1", []string{"NLP", "Robotics"}, "Interest: NLP"),         // gains Robotics
		member("u2", []string{"NLP"}, "Interest: NLP", "Interest: Vision"), // loses Vision
		member("u3", []string{"Vision"}, "Interest: Vision"),               // in sync
		member("u4", nil), // gains the Profile marker
		member("u5", []string{"Robotics"}, MissingRegistrationData), // loses the marker, gains Robotics
	}

	p := tx.MakePlan(members, allDefs, 0)

	require.Empty(t, p.Blocked)
	assert.Equal(t, []Change{
		{TagID: "id-Interest: Robotics", TagName: "Interest: Robotics", UserIDs: []string{"u1", "u5"}},
		{TagID: "id-" + MissingRegistrationData, TagName: MissingRegistrationData, UserIDs: []string{"u4"}},
	}, p.Additions)
	assert.Equal(t, []Change{
		{TagID: "id-Interest: Vision", TagName: "Interest: Vision", UserIDs: []string{"u2"}},
		{TagID: "id-" + MissingRegistrationData, TagName: MissingRegistrationData, UserIDs: []string{"u5"}},
	}, p.Removals)
	assert.Equal(t, 3, p.Added())
	assert.Equal(t, 2, p.Removed())
	assert.Equal(t, 5, p.Members)
}

func TestPlanNeverTouchesUnmanagedTags(t *testing.T) {
	tx := taxonomy(t)
	members := []lumaservice.Member{
		member("u1", []string{"NLP"}, "Interest: NLP", "Event Submitter", "VIP"),
		member("u2", nil, MissingRegistrationData, "Event Submitter"),
	}

	p := tx.MakePlan(members, append(allDefs, defs("VIP", "field: lowercase")...), 0)

	assert.Empty(t, p.Blocked)
	assert.True(t, p.InSync(), "Event Submitter and VIP stay, and aren't wanted either")
}

func TestPlanRemovesManagedTagsNobodyShouldHave(t *testing.T) {
	tx := taxonomy(t)
	members := []lumaservice.Member{member("u1", []string{"NLP"}, "Interest: NLP", "Profile: Old marker")}

	p := tx.MakePlan(members, append(allDefs, defs("Profile: Old marker")...), 0)

	require.Len(t, p.Removals, 1)
	assert.Equal(t, "Profile: Old marker", p.Removals[0].TagName)
}

func TestPlanIsIdempotent(t *testing.T) {
	tx := taxonomy(t)
	before := []lumaservice.Member{
		member("u1", []string{"NLP", "Robotics"}, "Interest: Vision"),
		member("u2", nil, "Interest: NLP"),
	}
	p := tx.MakePlan(before, allDefs, 0)

	after := apply(before, p)
	again := tx.MakePlan(after, allDefs, 0)

	assert.True(t, again.InSync(), "%+v", again)
}

func apply(members []lumaservice.Member, p Plan) []lumaservice.Member {
	out := make([]lumaservice.Member, len(members))
	for i, m := range members {
		tags := map[string]bool{}
		for _, t := range m.Tags {
			tags[t.Name] = true
		}
		for _, c := range p.Removals {
			for _, id := range c.UserIDs {
				if id == m.UserID {
					delete(tags, c.TagName)
				}
			}
		}
		for _, c := range p.Additions {
			for _, id := range c.UserIDs {
				if id == m.UserID {
					tags[c.TagName] = true
				}
			}
		}
		m.Tags = nil
		for name := range tags {
			m.Tags = append(m.Tags, lumaservice.Tag{ID: "id-" + name, Name: name})
		}
		out[i] = m
	}
	return out
}

func TestPlanBlocksOnAMissingDefinition(t *testing.T) {
	tx := taxonomy(t)

	p := tx.MakePlan([]lumaservice.Member{member("u1", []string{"Quantum Basket Weaving"})}, allDefs, 0)

	assert.Equal(t, []string{BlockMissingTag + ": Interest: Quantum Basket Weaving"}, p.Blocked)
}

func TestPlanBlocksOnADefinitionDifferingOnlyInCase(t *testing.T) {
	tx := taxonomy(t)

	p := tx.MakePlan([]lumaservice.Member{member("u1", []string{"NLP"})}, defs("Interest: nlp", MissingRegistrationData), 0)

	assert.Equal(t, []string{BlockCaseMismatch + ": Interest: NLP"}, p.Blocked)
}

func TestPlanBlocksOnDuplicateDefinitions(t *testing.T) {
	tx := taxonomy(t)
	d := append(allDefs, Definition{ID: "other-id", Name: "Interest: NLP"})

	p := tx.MakePlan([]lumaservice.Member{member("u1", []string{"NLP"})}, d, 0)

	assert.Equal(t, []string{BlockDuplicateTag + ": Interest: NLP"}, p.Blocked)
	for _, c := range append(p.Additions, p.Removals...) {
		assert.NotEqual(t, "Interest: NLP", c.TagName, "an ambiguous tag is never written")
	}
}

func TestPlanBlocksOnAMemberWithoutAUserID(t *testing.T) {
	tx := taxonomy(t)

	p := tx.MakePlan([]lumaservice.Member{member("", []string{"NLP"}), member("u2", []string{"NLP"})}, allDefs, 0)

	assert.Equal(t, []string{BlockMissingUserID + ": 1"}, p.Blocked)
}

func TestPlanBlocksTooManyRemovals(t *testing.T) {
	tx := taxonomy(t)
	members := []lumaservice.Member{
		member("u1", []string{"NLP"}, "Interest: NLP", "Interest: Vision", "Interest: Robotics"),
	}

	assert.Empty(t, tx.MakePlan(members, allDefs, 2).Blocked)
	assert.Equal(t, []string{BlockTooManyRemovals + ": 2 > 1"}, tx.MakePlan(members, allDefs, 1).Blocked)
}

func TestPlanIgnoresSurroundingSpacesInTagNames(t *testing.T) {
	tx := taxonomy(t)
	m := member("u1", []string{"NLP"})
	m.Tags = []lumaservice.Tag{{ID: "id-Interest: NLP", Name: " Interest: NLP "}}

	p := tx.MakePlan([]lumaservice.Member{m}, defs(" Interest: NLP", MissingRegistrationData), 0)

	assert.Empty(t, p.Blocked)
	assert.True(t, p.InSync())
}

func TestPlanWithNoMembers(t *testing.T) {
	p := taxonomy(t).MakePlan(nil, allDefs, 0)

	assert.Empty(t, p.Blocked)
	assert.True(t, p.InSync())
	assert.Zero(t, p.Members)
}
