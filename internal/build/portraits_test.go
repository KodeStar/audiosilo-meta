package build

import (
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

	rows, err := db.Query(`SELECT person_id, style, url FROM person_portraits ORDER BY person_id, style`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var id, style, url string
		if err := rows.Scan(&id, &style, &url); err != nil {
			t.Fatal(err)
		}
		got = append(got, id+" "+style+" "+url)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"franz-kafka engraved https://assets.fanart.tv/people/engraved/franz-kafka.webp?v=0123abcd",
		"franz-kafka flat https://assets.fanart.tv/people/flat/franz-kafka.webp?v=bf88609d",
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("person_portraits rows = %q, want %q", got, want)
	}
}
