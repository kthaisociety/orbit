package tagging

import (
	"slices"
	"strings"

	"github.com/kthaisociety/growth-portal/internal/lumaservice"
)

// As in Python: University, Gender and Interest are matched by label only; Graduation and Programme by
// ID or label.
const (
	ProgrammeQuestionID  = "imcjrjsp"
	GraduationQuestionID = "3sktiffj"
)

// ManagedPrefixes: any other tag (e.g. "Event Submitter") is never touched.
var ManagedPrefixes = []string{"University:", "Graduation:", "Field:", "Gender:", "Interest:", "Profile:"}

const MissingRegistrationData = "Profile: Missing registration data"

// IsManaged is case-sensitive, like Python's str.startswith.
func IsManaged(name string) bool {
	for _, p := range ManagedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// answer is Python's get_answer: the first match wins, even if it's empty.
func answer(answers []lumaservice.Answer, questionID, label string) ([]string, bool) {
	for _, a := range answers {
		if questionID != "" && a.QuestionID == questionID {
			return a.Values, true
		}
		if label != "" && strings.ToLower(strings.TrimSpace(a.Label)) == strings.ToLower(label) {
			return a.Values, true
		}
	}
	return nil, false
}

func asList(values []string) []string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// scalar copies Python's str(raw) on an answer it treats as one value. With several values (never seen)
// that's the list's repr, which matches no programme and, as a graduation tag, has no definition, so the
// sync blocks exactly as Python's does.
func scalar(values []string) (string, bool) {
	switch len(values) {
	case 0:
		return "", false
	case 1:
		return strings.TrimSpace(values[0]), true
	default:
		quoted := make([]string, len(values))
		for i, v := range values {
			quoted[i] = "'" + v + "'"
		}
		return "[" + strings.Join(quoted, ", ") + "]", true
	}
}

func (t *Taxonomy) canonicalProgramme(answers []lumaservice.Answer) (string, bool) {
	values, _ := answer(answers, ProgrammeQuestionID, "Programme")
	raw, ok := scalar(values)
	if !ok {
		return "", false
	}
	if canonical, ok := t.oldToCanonical[raw]; ok {
		return canonical, true
	}
	if _, ok := t.fields[raw]; ok {
		return raw, true
	}
	return "", false
}

func (t *Taxonomy) BuildTags(answers []lumaservice.Answer) []string {
	var tags []string

	values, _ := answer(answers, "", "University")
	for _, v := range asList(values) {
		tags = append(tags, "University: "+v)
	}

	values, _ = answer(answers, GraduationQuestionID, "Expected graduation year")
	if graduation, ok := scalar(values); ok {
		if strings.ToLower(graduation) == "already graduated" {
			tags = append(tags, "Graduation: Alumni")
		} else {
			tags = append(tags, "Graduation: "+graduation)
		}
	}

	if programme, ok := t.canonicalProgramme(answers); ok {
		for _, f := range t.fields[programme] {
			tags = append(tags, "Field: "+f)
		}
	}

	values, _ = answer(answers, "", "Gender")
	for _, v := range asList(values) {
		tags = append(tags, "Gender: "+v)
	}

	values, _ = answer(answers, "", "Areas of interest")
	for _, v := range asList(values) {
		tags = append(tags, "Interest: "+v)
	}

	if len(tags) == 0 {
		tags = append(tags, MissingRegistrationData)
	}
	slices.Sort(tags)
	return slices.Compact(tags)
}
