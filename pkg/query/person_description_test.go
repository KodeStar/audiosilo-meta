package query

import (
	"net/http"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/artifacttest"
)

func TestDescriptionOnPersonDetail(t *testing.T) {
	const text = "Terry Pratchett (1948–2015) was an English author of comic fantasy."
	cat := portraitCatalog()
	cat.People[0].Description = text
	_, ts := serveDB(t, artifacttest.Build(t, cat), HandlerOptions{})
	// A nil is a missing key: the field is omitted for a person without one.
	for id, want := range map[string]any{"terry-pratchett": text, "stephen-briggs": nil} {
		code, person := artifacttest.GetJSON(t, ts.URL, "/api/v1/people/"+id)
		if code != http.StatusOK {
			t.Fatalf("GET person %s = %d %v", id, code, person)
		}
		if got, present := person["description"]; got != want || present != (want != nil) {
			t.Errorf("%s: description = %v (present %v), want %v", id, got, present, want)
		}
	}
}
