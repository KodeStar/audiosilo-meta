package build

import (
	"slices"
	"testing"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// TestBuildPortraits: a person's portrait URLs land in the schema_version 15
// person_portraits table, one row per stated style, and a person stating none
// has no rows.
func TestBuildPortraits(t *testing.T) {
	cat := librivoxCatalog()
	cat.People[0].Portraits = &model.PersonPortraits{
		Flat:     "https://assets.fanart.tv/people/flat/franz-kafka.webp?v=bf88609d",
		Engraved: "https://assets.fanart.tv/people/engraved/franz-kafka.webp?v=0123abcd",
	}
	db := buildDB(t, cat)

	got := triples(t, db, `SELECT person_id, style, url FROM person_portraits ORDER BY person_id, style`)
	want := [][3]string{
		{"franz-kafka", "engraved", "https://assets.fanart.tv/people/engraved/franz-kafka.webp?v=0123abcd"},
		{"franz-kafka", "flat", "https://assets.fanart.tv/people/flat/franz-kafka.webp?v=bf88609d"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("person_portraits rows = %q, want %q", got, want)
	}
}
