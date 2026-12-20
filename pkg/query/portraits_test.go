package query

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/artifacttest"
	"github.com/kodestar/audiosilo-meta/pkg/model"
)

const (
	portraitFlatURL     = "https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=bf88609d"
	portraitEngravedURL = "https://assets.fanart.tv/people/engraved/terry-pratchett.webp?v=0123abcd"
)

func portraitCatalog() *model.Catalog {
	return &model.Catalog{
		People: []*model.Person{
			{ID: "terry-pratchett", Name: "Terry Pratchett", License: "CC0-1.0", Sources: []model.Source{{Type: model.SourceUser}},
				Portraits: &model.PersonPortraits{Flat: portraitFlatURL, Engraved: portraitEngravedURL}},
			{ID: "stephen-briggs", Name: "Stephen Briggs", License: "CC0-1.0", Sources: []model.Source{{Type: model.SourceUser}}},
		},
		Works: []*model.Work{{
			ID: "mort", Title: "Mort", Authors: []string{"terry-pratchett"}, Language: "en", License: "CC0-1.0",
			Sources: []model.Source{{Type: model.SourceUser}},
			Recordings: []*model.Recording{{
				ID: "stephen-briggs", Work: "mort", Narrators: []string{"stephen-briggs"}, Language: "en", License: "CC0-1.0",
				Sources: []model.Source{{Type: model.SourceUser}},
			}},
		}},
	}
}

func personPortraitsOf(t *testing.T, base, id string) any {
	t.Helper()
	code, person := artifacttest.GetJSON(t, base, "/api/v1/people/"+id)
	if code != http.StatusOK {
		t.Fatalf("GET person %s = %d %v", id, code, person)
	}
	return person["portraits"]
}

func TestPortraitsOnPersonDetail(t *testing.T) {
	_, ts := serveDB(t, artifacttest.Build(t, portraitCatalog()), HandlerOptions{})
	want := map[string]any{"flat": portraitFlatURL, "engraved": portraitEngravedURL}
	if got := personPortraitsOf(t, ts.URL, "terry-pratchett"); !reflect.DeepEqual(got, want) {
		t.Errorf("portraits = %v, want %v", got, want)
	}
	if got := personPortraitsOf(t, ts.URL, "stephen-briggs"); got != nil {
		t.Errorf("a person stating no portrait has portraits %v, want the field omitted", got)
	}
}

func TestPortraitsOnAnOlderArtifact(t *testing.T) {
	path := artifacttest.Altered(t, portraitCatalog(), 14, "DROP TABLE person_portraits")
	if got := personPortraitsOf(t, downgradedServer(t, path).URL, "terry-pratchett"); got != nil {
		t.Errorf("portraits on a v14 artifact = %v, want none", got)
	}
}

func TestOpenRefusesAFalsePortraitsClaim(t *testing.T) {
	path := artifacttest.Altered(t, portraitCatalog(), 15, "DROP TABLE person_portraits")
	db, err := Open(path, "")
	if err == nil {
		_ = db.Close()
		t.Fatal("Open accepted a version 15 artifact without the person_portraits table")
	}
	if !strings.Contains(err.Error(), "person_portraits table") {
		t.Errorf("error = %v, want it to name the portraits claim", err)
	}
}
