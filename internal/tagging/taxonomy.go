// Package tagging is a port of luma-member-tagging's sync_member_tags.py, which stays the behavioural
// reference (docs/adr/0005). The CSVs in data/ are that project's mappings, copied unchanged and pinned
// by checksum in the tests: change the taxonomy by replacing them, never by editing logic here.
package tagging

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

//go:embed data/programme_taxonomy.csv
var programmeTaxonomyCSV []byte

//go:embed data/old_to_canonical.csv
var oldToCanonicalCSV []byte

// Taxonomy is many to many: a field has many programmes, and a programme can have several fields.
type Taxonomy struct {
	oldToCanonical map[string]string
	fields         map[string][]string
}

func Load() (*Taxonomy, error) {
	return Parse(programmeTaxonomyCSV, oldToCanonicalCSV)
}

// Parse matches Python's load_taxonomy and load_old_mapping exactly, including a later duplicate row
// replacing an earlier one.
func Parse(taxonomyCSV, oldCSV []byte) (*Taxonomy, error) {
	t := &Taxonomy{oldToCanonical: map[string]string{}, fields: map[string][]string{}}
	err := readCSV(taxonomyCSV, []string{"canonical_programme", "fields"}, func(row map[string]string) {
		programme := strings.TrimSpace(row["canonical_programme"])
		var fields []string
		for _, f := range strings.Split(row["fields"], "|") {
			if f = strings.TrimSpace(f); f != "" {
				fields = append(fields, f)
			}
		}
		t.fields[programme] = fields
	})
	if err != nil {
		return nil, fmt.Errorf("programme_taxonomy.csv: %w", err)
	}
	err = readCSV(oldCSV, []string{"old_programme", "canonical_programme"}, func(row map[string]string) {
		old := strings.TrimSpace(row["old_programme"])
		canonical := strings.TrimSpace(row["canonical_programme"])
		if old != "" && canonical != "" {
			t.oldToCanonical[old] = canonical
		}
	})
	if err != nil {
		return nil, fmt.Errorf("old_to_canonical.csv: %w", err)
	}
	return t, nil
}

func (t *Taxonomy) Fields() []string {
	seen := map[string]bool{}
	var out []string
	for _, fs := range t.fields {
		for _, f := range fs {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	return out
}

func readCSV(data []byte, required []string, fn func(map[string]string)) error {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return err
	}
	for _, name := range required {
		found := false
		for _, h := range header {
			found = found || h == name
		}
		if !found {
			return fmt.Errorf("no %q column", name)
		}
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		row := make(map[string]string, len(header))
		for i, h := range header {
			if i < len(rec) {
				row[h] = rec[i]
			}
		}
		fn(row)
	}
}
