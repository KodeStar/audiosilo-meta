package portraits

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/format"
	"github.com/kodestar/audiosilo-meta/internal/testpack"
	"github.com/kodestar/audiosilo-meta/pkg/check"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
	"github.com/kodestar/audiosilo-meta/pkg/redirects"
)

func purl(style, slug string) string {
	return "https://assets.fanart.tv/people/" + style + "/" + slug + ".webp?v=bf88609d"
}

func approved(id, style string, updated int64) Row {
	return Row{ID: id, Name: id, Style: style, Status: StatusApproved, SHA8: "bf88609d", URL: purl(style, id), Updated: updated}
}

func removed(id, style string, updated int64) Row {
	return Row{ID: id, Name: id, Style: style, Status: StatusRemoved, Updated: updated}
}

// seed writes a valid core tree: three authors of one work, the first already
// carrying a flat portrait, and a tombstone retiring terry-pratchet onto
// terry-pratchett.
func seed(t *testing.T) string {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	tp := testpack.WithFields(t, testpack.PersonJSON(t, "terry-pratchett", "Terry Pratchett"),
		map[string]any{"portraits": map[string]string{"flat": purl("flat", "terry-pratchett")}})
	testpack.Seed(t, data, map[string]string{
		"people/te/terry-pratchett.json": tp,
		"people/ne/neil-gaiman.json":     testpack.PersonJSON(t, "neil-gaiman", "Neil Gaiman"),
		"people/st/stephen-baxter.json":  testpack.PersonJSON(t, "stephen-baxter", "Stephen Baxter"),
		"works/go/good-omens/work.json": testpack.WorkJSON(t, "good-omens", "Good Omens",
			testpack.WithAuthors("terry-pratchett", "neil-gaiman", "stephen-baxter")),
		"works/go/good-omens/recordings/r.json": testpack.RecJSON(t, "r", "good-omens", testpack.WithNarrators("neil-gaiman")),
	})
	reds := model.NewRedirects()
	reds[model.RedirectPeople]["terry-pratchet"] = "terry-pratchett"
	if err := redirects.Write(data, reds); err != nil {
		t.Fatal(err)
	}
	assertClean(t, data)
	return data
}

// assertClean is the gate the importer must keep green: metacheck and metafmt --check.
func assertClean(t *testing.T, data string) {
	t.Helper()
	if res := check.LoadProfile(data, pack.ProfileCore); len(res.Problems) > 0 {
		t.Fatalf("metacheck problems: %v", res.Problems)
	}
	rep, err := format.CheckProfile(data, pack.ProfileCore)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Clean() {
		t.Fatalf("metafmt --check: %v", rep.Lines())
	}
}

// portraitsOf reads a person's portraits from the tree.
func portraitsOf(t *testing.T, data, id string) map[string]string {
	t.Helper()
	var p struct {
		Portraits map[string]string `json:"portraits"`
	}
	testpack.Read(t, data, "people/"+id[:2]+"/"+id+".json", &p)
	return p.Portraits
}

// pages is a Source over fixed pages, keyed by cursor ("" is the first), that
// records the requests it was asked.
type pages struct {
	byCursor map[string]Page
	asked    []string
}

func (p *pages) Page(_ context.Context, date int64, cursor string) (Page, error) {
	p.asked = append(p.asked, cursor)
	return p.byCursor[cursor], nil
}

func one(rows ...Row) *pages { return &pages{byCursor: map[string]Page{"": {People: rows}}} }

func runOK(t *testing.T, data string, src Source, start State, opts Options) (Summary, State) {
	t.Helper()
	opts.DataDir, opts.Profile = data, pack.ProfileCore
	sum, next, err := Run(context.Background(), src, start, opts)
	if err != nil {
		t.Fatal(err)
	}
	return sum, next
}

func TestRunSetsReplacesRemovesAndDropsEmpty(t *testing.T) {
	data := seed(t)
	replaced := Row{ID: "terry-pratchett", Name: "Terry Pratchett", Style: "flat", Status: StatusApproved,
		URL: "https://assets.fanart.tv/people/flat/terry-pratchett.webp?v=0123abcd", Updated: 3}
	sum, _ := runOK(t, data, one(
		approved("neil-gaiman", "painted", 1),
		approved("neil-gaiman", "engraved", 2),
		replaced,
		approved("stephen-baxter", "flat", 4),
		removed("stephen-baxter", "flat", 5), // set and removed in one batch: no change
	), State{}, Options{})
	if got := portraitsOf(t, data, "neil-gaiman"); len(got) != 2 || got["painted"] != purl("painted", "neil-gaiman") || got["engraved"] != purl("engraved", "neil-gaiman") {
		t.Errorf("neil-gaiman portraits = %v", got)
	}
	if got := portraitsOf(t, data, "terry-pratchett"); got["flat"] != replaced.URL {
		t.Errorf("terry-pratchett flat = %q, want the replacement", got["flat"])
	}
	if got := portraitsOf(t, data, "stephen-baxter"); got != nil {
		t.Errorf("stephen-baxter portraits = %v, want none", got)
	}
	if !slices.Equal(sum.PeopleChanged, []string{"neil-gaiman", "terry-pratchett"}) || sum.StylesSet != 3 || sum.StylesRemoved != 0 {
		t.Errorf("summary = %+v", sum)
	}
	assertClean(t, data)

	// Removing the last style drops the object (the schema refuses an empty one);
	// a rejected row removes like a removed one.
	sum, _ = runOK(t, data, one(
		Row{ID: "terry-pratchett", Style: "flat", Status: StatusRejected, Updated: 6},
		removed("neil-gaiman", "painted", 7),
	), State{}, Options{})
	if got := portraitsOf(t, data, "terry-pratchett"); got != nil {
		t.Errorf("terry-pratchett portraits = %v, want the field dropped", got)
	}
	if got := portraitsOf(t, data, "neil-gaiman"); len(got) != 1 || got["engraved"] == "" {
		t.Errorf("neil-gaiman portraits = %v, want engraved alone", got)
	}
	if sum.StylesRemoved != 2 || sum.StylesSet != 0 || len(sum.PeopleChanged) != 2 {
		t.Errorf("summary = %+v", sum)
	}
	assertClean(t, data)
	raw, _ := testpack.Raw(t, data, "people/te/terry-pratchett.json")
	if strings.Contains(string(raw), "portraits") {
		t.Errorf("terry-pratchett still names portraits: %s", raw)
	}
}

func TestRunFollowsRedirectsAndSkipsUnknownIDs(t *testing.T) {
	data := seed(t)
	retired := approved("terry-pratchet", "painted", 1) // uploaded under the retired slug
	sum, _ := runOK(t, data, one(
		retired,
		approved("nobody-here", "flat", 2),
		Row{ID: "neil-gaiman", Style: "sketch", Status: StatusApproved, URL: purl("flat", "neil-gaiman"), Updated: 3},
		Row{ID: "neil-gaiman", Style: "flat", Status: StatusApproved, URL: purl("painted", "neil-gaiman"), Updated: 4},
		Row{ID: "neil-gaiman", Style: "flat", Status: StatusApproved, URL: purl("flat", "stephen-baxter"), Updated: 5},
		Row{ID: "neil-gaiman", Style: "flat", Status: StatusApproved, Updated: 6},
		Row{ID: "neil-gaiman", Style: "flat", Status: StatusPending, URL: purl("flat", "neil-gaiman"), Updated: 7},
	), State{}, Options{})
	if got := portraitsOf(t, data, "terry-pratchett"); got["painted"] != retired.URL {
		t.Errorf("terry-pratchett painted = %q, want the retired slug's URL landed on the survivor", got["painted"])
	}
	if got := portraitsOf(t, data, "neil-gaiman"); got != nil {
		t.Errorf("neil-gaiman portraits = %v, want every bad row skipped and the pending one ignored", got)
	}
	if testpack.Exists(t, data, "people/no/nobody-here.json") {
		t.Error("an unknown id created a person")
	}
	var reasons []string
	for _, s := range sum.Skipped {
		reasons = append(reasons, s.ID+": "+s.Reason)
	}
	for _, want := range []string{"nobody-here: no such person", `unknown style "sketch"`, "is a painted portrait",
		`names person "stephen-baxter", which is neither "neil-gaiman"`, "approved without a url"} {
		if !slices.ContainsFunc(reasons, func(r string) bool { return strings.Contains(r, want) }) {
			t.Errorf("skipped %q, want one naming %q", reasons, want)
		}
	}
	if len(sum.Skipped) != 5 {
		t.Errorf("skipped %d rows, want 5: %q", len(sum.Skipped), reasons)
	}
	assertClean(t, data)
}

// TestRunRetiredSlugRowsSpeakForTheirOwnImage: after a merge-people fold
// fanart.tv can file a style under both the survivor's slug and the retired one.
// The survivor's own portrait outranks the retired slug's approval, and a removal
// deletes a style only when the URL held is the removed row's own.
func TestRunRetiredSlugRowsSpeakForTheirOwnImage(t *testing.T) {
	data := seed(t) // terry-pratchett holds its own flat; terry-pratchet retires onto it
	own := purl("flat", "terry-pratchett")
	sum, _ := runOK(t, data, one(
		approved("terry-pratchet", "flat", 1),
		removed("terry-pratchet", "flat", 2),
		approved("terry-pratchet", "painted", 3), // fills a style the survivor lacks
		removed("terry-pratchett", "painted", 4), // the survivor's own painted, which it does not hold
	), State{}, Options{})
	got := portraitsOf(t, data, "terry-pratchett")
	if got["flat"] != own {
		t.Errorf("flat = %q, want the survivor's own %q kept", got["flat"], own)
	}
	if got["painted"] != purl("painted", "terry-pratchet") {
		t.Errorf("painted = %q, want the retired slug's portrait kept", got["painted"])
	}
	if len(sum.Skipped) != 3 {
		t.Errorf("skipped %+v, want the three rows that speak for another slug's image", sum.Skipped)
	}
	assertClean(t, data)

	// The retired slug's own removal does delete what it filed.
	runOK(t, data, one(removed("terry-pratchet", "painted", 5)), State{}, Options{})
	if got := portraitsOf(t, data, "terry-pratchett"); got["painted"] != "" || got["flat"] != own {
		t.Errorf("portraits = %v, want the retired slug's painted removed and the own flat kept", got)
	}
	assertClean(t, data)
}

// TestRunRefusesASelfNamingCursor: a page naming its own cursor as the next one
// would be read forever.
// TestRunRefusesACursorCycle: a page naming itself, or an earlier page, as the
// next one is refused rather than followed forever.
func TestRunRefusesACursorCycle(t *testing.T) {
	data := seed(t)
	for name, src := range map[string]*pages{
		"self": {byCursor: map[string]Page{
			"":   {People: []Row{approved("neil-gaiman", "flat", 1)}, NextCursor: "c1"},
			"c1": {People: []Row{approved("neil-gaiman", "painted", 2)}, NextCursor: "c1"},
		}},
		"two pages": {byCursor: map[string]Page{
			"":   {People: []Row{approved("neil-gaiman", "flat", 1)}, NextCursor: "c1"},
			"c1": {People: []Row{approved("neil-gaiman", "painted", 2)}, NextCursor: "c2"},
			"c2": {People: []Row{approved("neil-gaiman", "engraved", 3)}, NextCursor: "c1"},
		}},
	} {
		_, _, err := Run(context.Background(), src, State{}, Options{DataDir: data, Profile: pack.ProfileCore})
		if err == nil || !strings.Contains(err.Error(), "already read") {
			t.Errorf("%s: err = %v, want the cursor cycle refused", name, err)
		}
	}
}

func TestRunIsIdempotent(t *testing.T) {
	data := seed(t)
	feed := one(approved("neil-gaiman", "flat", 1), approved("terry-pratchett", "flat", 2), removed("stephen-baxter", "painted", 3))
	runOK(t, data, feed, State{}, Options{})
	before := testpack.Snapshot(t, data)
	sum, _ := runOK(t, data, feed, State{}, Options{})
	if len(sum.PeopleChanged) != 0 || sum.StylesSet != 0 || sum.StylesRemoved != 0 || len(sum.Files) != 0 {
		t.Errorf("a re-run changed something: %+v", sum)
	}
	if after := testpack.Snapshot(t, data); !maps.Equal(before, after) {
		t.Error("a re-run rewrote the tree")
	}
}

func TestRunPagesTheCursorAndResumesAtTheLimit(t *testing.T) {
	data := seed(t)
	src := &pages{byCursor: map[string]Page{
		"":   {People: []Row{approved("neil-gaiman", "flat", 10), approved("neil-gaiman", "painted", 11)}, NextCursor: "c2"},
		"c2": {People: []Row{approved("stephen-baxter", "flat", 12), approved("terry-pratchett", "painted", 13)}, NextCursor: "c3"},
		"c3": {People: []Row{approved("terry-pratchett", "engraved", 14)}},
	}}

	// A cap of one person: the second person's row is where the batch stops, and the
	// state points at the page it stopped in.
	sum, next := runOK(t, data, src, State{Date: 5}, Options{LimitPeople: 1})
	if !sum.Limited || !slices.Equal(sum.PeopleChanged, []string{"neil-gaiman"}) || sum.StylesSet != 2 {
		t.Errorf("first batch = %+v", sum)
	}
	if next != (State{Date: 5, Cursor: "c2"}) {
		t.Errorf("first batch next = %+v, want the page it stopped in", next)
	}
	if got := portraitsOf(t, data, "stephen-baxter"); got != nil {
		t.Errorf("stephen-baxter changed past the cap: %v", got)
	}

	// The next batch re-reads c2 and drains the feed; the next date is the newest
	// row read.
	src.asked = nil
	sum, next = runOK(t, data, src, next, Options{LimitPeople: 5})
	if sum.Limited || !slices.Equal(sum.PeopleChanged, []string{"stephen-baxter", "terry-pratchett"}) || sum.StylesSet != 3 {
		t.Errorf("second batch = %+v", sum)
	}
	if !slices.Equal(src.asked, []string{"c2", "c3"}) {
		t.Errorf("second batch asked cursors %q, want c2 then c3", src.asked)
	}
	if next != (State{Date: 14}) {
		t.Errorf("drained next = %+v, want date 14 and no cursor", next)
	}
	assertClean(t, data)
}

func TestRunDryRunWritesNothing(t *testing.T) {
	data := seed(t)
	before := testpack.Snapshot(t, data)
	sum, _ := runOK(t, data, one(approved("neil-gaiman", "flat", 1)), State{}, Options{DryRun: true})
	if !slices.Equal(sum.PeopleChanged, []string{"neil-gaiman"}) || len(sum.Files) != 0 {
		t.Errorf("dry run summary = %+v", sum)
	}
	if after := testpack.Snapshot(t, data); !maps.Equal(before, after) {
		t.Error("a dry run wrote to the tree")
	}
}

// TestFeedRequest: the HTTP source sends the API key, the date and the cursor, and
// decodes the contract's response.
func TestFeedRequest(t *testing.T) {
	var gotKey, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/people/latest" {
			http.NotFound(w, r)
			return
		}
		gotKey, gotQuery = r.Header.Get("Api-Key"), r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{
			"people":      []map[string]any{{"id": "neil-gaiman", "name": "Neil Gaiman", "style": "flat", "status": "approved", "sha8": "bf88609d", "url": purl("flat", "neil-gaiman"), "updated": 7}},
			"next_cursor": "abc",
		})
	}))
	defer srv.Close()
	page, err := Feed{Base: srv.URL, APIKey: "k"}.Page(context.Background(), 42, "c 1")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "k" || gotQuery != "cursor=c+1&date=42" {
		t.Errorf("request key %q query %q", gotKey, gotQuery)
	}
	want := approved("neil-gaiman", "flat", 7)
	want.Name = "Neil Gaiman"
	if len(page.People) != 1 || page.People[0] != want || page.NextCursor != "abc" {
		t.Errorf("page = %+v", page)
	}
	if _, err := (Feed{Base: srv.URL + "/missing"}).Page(context.Background(), 0, ""); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a 404 = %v, want an error naming the status", err)
	}
	if last, err := parsePage([]byte(`{"people":[],"next_cursor":null}`)); err != nil || last.NextCursor != "" {
		t.Errorf("the last page = %+v %v, want no cursor", last, err)
	}
}

// TestFeedUpdatedIsAString: fanart.tv's API sends `updated` as a string of unix
// seconds, which the row reads as a number; a row without one fails the page.
func TestFeedUpdatedIsAString(t *testing.T) {
	page, err := parsePage([]byte(`{"people":[{"id":"neil-gaiman","name":"Neil Gaiman","style":"flat","status":"removed","sha8":"bf88609d","updated":"1797760800"}],"next_cursor":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Row{ID: "neil-gaiman", Name: "Neil Gaiman", Style: "flat", Status: StatusRemoved, SHA8: "bf88609d", Updated: 1797760800}); len(page.People) != 1 || page.People[0] != want {
		t.Errorf("page = %+v, want %+v", page.People, want)
	}
	for _, bad := range []string{`"updated":"soon"`, `"updated":null`, `"style":"flat"`} {
		if _, err := parsePage([]byte(`{"people":[{"id":"neil-gaiman",` + bad + `}]}`)); err == nil {
			t.Errorf("a row with %s decoded", bad)
		}
	}
}

// TestFromFile: a saved response is one page, its cursor dropped.
func TestFromFile(t *testing.T) {
	data := seed(t)
	path := filepath.Join(t.TempDir(), "feed.json")
	body := `{"people":[{"id":"neil-gaiman","name":"Neil Gaiman","style":"engraved","status":"approved","sha8":"bf88609d","url":"` +
		purl("engraved", "neil-gaiman") + `","updated":9}],"next_cursor":"more"}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum, next := runOK(t, data, src, State{}, Options{})
	if !slices.Equal(sum.PeopleChanged, []string{"neil-gaiman"}) || next != (State{Date: 9}) {
		t.Errorf("from-file run = %+v, next %+v", sum, next)
	}
	assertClean(t, data)
}

func TestStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if got, err := ReadState(path); got != (State{}) || err != nil {
		t.Fatalf("a missing state = %+v %v, want the zero state", got, err)
	}
	want := State{Date: 1766188800, Cursor: "c2"}
	if err := WriteState(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadState(path)
	if err != nil || got != want {
		t.Errorf("state = %+v %v, want %+v", got, err, want)
	}
}
