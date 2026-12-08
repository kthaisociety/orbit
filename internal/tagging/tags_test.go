package tagging

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

func taxonomy(t *testing.T) *Taxonomy {
	t.Helper()
	tx, err := Load()
	require.NoError(t, err)
	return tx
}

// TestBuildTagsMatchesPython feeds the Go port what luma-service gives for each synthetic member, and
// expects exactly the tags Python's build_tags gave for Luma's raw answers. Regenerate the reference
// with testdata/make_python_reference.py when sync_member_tags.py changes.
func TestBuildTagsMatchesPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/python_reference.json")
	require.NoError(t, err)
	var ref struct {
		Source string `json:"source_sha256"`
		Cases  []struct {
			Name    string               `json:"name"`
			Answers []lumaservice.Answer `json:"answers"`
			Tags    []string             `json:"tags"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &ref))
	require.NotEmpty(t, ref.Cases)
	assert.Equal(t, "7421f6b2390cff991c74f9b3f9e2a5dcafc14f41b1dbeb26bc6854d43a770665", ref.Source,
		"the reference was made from the reviewed sync_member_tags.py")

	tx := taxonomy(t)
	for _, c := range ref.Cases {
		t.Run(c.Name, func(t *testing.T) {
			assert.Equal(t, c.Tags, tx.BuildTags(c.Answers))
		})
	}
}

// TestPythonReferenceIsCurrent fails when the Python script changed after the reference was made, if
// it's next to this repo (it is locally, not in CI).
func TestPythonReferenceIsCurrent(t *testing.T) {
	src, err := os.ReadFile("../../../luma-member-tagging/src/sync_member_tags.py")
	if err != nil {
		t.Skip("luma-member-tagging isn't next to this repo")
	}
	sum := sha256.Sum256(src)
	assert.Equal(t, "7421f6b2390cff991c74f9b3f9e2a5dcafc14f41b1dbeb26bc6854d43a770665", hex.EncodeToString(sum[:]),
		"sync_member_tags.py changed: review the change, port it, and rerun testdata/make_python_reference.py")
}

func TestEmbeddedTaxonomyIsTheReviewedCopy(t *testing.T) {
	for file, want := range map[string]string{
		"data/programme_taxonomy.csv": "64679385ec38a4e81db0d4eba826d05872c42e92acb63d9ab4ceff13197ea7e7",
		"data/old_to_canonical.csv":   "0f5284cd2d75710053e7581be139e6928f6eb2e5f3f9e66fb695978193e3c1c1",
	} {
		b, err := os.ReadFile(file)
		require.NoError(t, err)
		sum := sha256.Sum256(b)
		assert.Equal(t, want, hex.EncodeToString(sum[:]), file)
	}
	tx := taxonomy(t)
	assert.Len(t, tx.fields, 245)
	assert.Len(t, tx.oldToCanonical, 68)
	assert.Len(t, tx.Fields(), 20)
	for old, canonical := range tx.oldToCanonical {
		_, ok := tx.fields[canonical]
		assert.True(t, ok, "%q maps to %q, which isn't in the taxonomy", old, canonical)
	}
}

func TestParseFollowsPythonsCSVRules(t *testing.T) {
	tx, err := Parse(
		[]byte("canonical_programme,fields\n  P1 , A | B ||  \nP2,\nP1,C\n"),
		[]byte("old_programme,member_count,canonical_programme,mapping_status,notes\n Old ,3, P1 ,EXACT,\nBlank,1,,REVIEW,\n,2,P2,X,\n"),
	)
	require.NoError(t, err)

	assert.Equal(t, []string{"C"}, tx.fields["P1"], "stripped; a later row replaces an earlier one")
	assert.Empty(t, tx.fields["P2"])
	assert.Equal(t, map[string]string{"Old": "P1"}, tx.oldToCanonical, "rows with an empty name are dropped")
}

func TestParseRejectsMissingColumns(t *testing.T) {
	_, err := Parse([]byte("programme,fields\n"), []byte("old_programme,canonical_programme\n"))
	assert.ErrorContains(t, err, "canonical_programme")
}

func TestIsManaged(t *testing.T) {
	for _, name := range []string{"Field: AI / Data", "University: KTH", "Graduation: 2027", "Gender: Male", "Interest: NLP", "Profile: Missing registration data", "Profile: anything"} {
		assert.True(t, IsManaged(name), name)
	}
	for _, name := range []string{"Event Submitter", "field: lowercase", "Programme: X", "Fields: AI", " Field: leading space", ""} {
		assert.False(t, IsManaged(name), name)
	}
}

func TestBuildTagsIsDeterministic(t *testing.T) {
	tx := taxonomy(t)
	answers := []lumaservice.Answer{{Label: "Areas of interest", Values: []string{"B", "A", "B", "C"}}}

	got := tx.BuildTags(answers)

	assert.Equal(t, []string{"Interest: A", "Interest: B", "Interest: C"}, got)
	assert.True(t, strings.HasPrefix(tx.BuildTags(nil)[0], "Profile:"))
}
