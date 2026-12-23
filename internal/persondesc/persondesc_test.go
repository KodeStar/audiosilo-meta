package persondesc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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

const (
	pratchett = "Terry Pratchett (1948–2015) was an English author of comic fantasy. He wrote the Discworld books."
	gaiman    = "Neil Gaiman (born 1960) is an English author of fantasy. He wrote Coraline and Stardust."
	baxter    = "Stephen Baxter (born 1957) is an English author of science fiction. He wrote the Xeelee books."
	held      = "Stephen Baxter is an English author of hard science fiction."
	page      = "https://example.com/about"
)

func flat(id string) map[string]string {
	return map[string]string{"flat": "https://assets.fanart.tv/people/flat/" + id + ".webp?v=bf88609d"}
}

// seed writes a valid core tree of three authors: terry-pratchett with a portrait,
// neil-gaiman without one (and a Wikidata id), stephen-baxter with a portrait and a
// description, plus a tombstone retiring terry-pratchet onto terry-pratchett.
func seed(t *testing.T) string {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	with := func(id, name string, fields map[string]any) string {
		return testpack.WithFields(t, testpack.PersonJSON(t, id, name), fields)
	}
	testpack.Seed(t, data, map[string]string{
		"people/te/terry-pratchett.json": with("terry-pratchett", "Terry Pratchett", map[string]any{"portraits": flat("terry-pratchett"), "birth_year": 1948}),
		"people/ne/neil-gaiman.json":     with("neil-gaiman", "Neil Gaiman", map[string]any{"xref": map[string]string{"wikidata": "Q210059"}}),
		"people/st/stephen-baxter.json":  with("stephen-baxter", "Stephen Baxter", map[string]any{"portraits": flat("stephen-baxter"), "description": held}),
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

// assertClean is the gate a batch must keep green: metacheck and metafmt --check.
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

func readPerson(t *testing.T, data, id string) model.Person {
	t.Helper()
	var p model.Person
	testpack.Read(t, data, "people/"+id[:2]+"/"+id+".json", &p)
	return p
}

func ok(id, text string) map[string]any {
	return map[string]any{"id": id, "status": StatusOK, "description": text, "source_url": page, "rounds": 1}
}

// outDir writes a directory of write.py results.
func outDir(t *testing.T, results ...map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	for _, r := range results {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, r["id"].(string)+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func apply(t *testing.T, data, from string, opts Options) Summary {
	t.Helper()
	opts.DataDir, opts.Profile, opts.From = data, pack.ProfileCore, from
	if opts.Date == "" {
		opts.Date = "2026-12-23"
	}
	sum, err := Apply(opts)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func TestList(t *testing.T) {
	data := seed(t)
	tp := Page{Name: "Terry Pratchett", Q: []string{}, Pages: []string{}}
	for name, c := range map[string]struct {
		all  bool
		want map[string]Page
	}{
		"with a portrait": {false, map[string]Page{"terry-pratchett": tp}},
		"everyone": {true, map[string]Page{"terry-pratchett": tp,
			"neil-gaiman": {Name: "Neil Gaiman", Q: []string{"Q210059"}, Pages: []string{}}}},
	} {
		got, err := List(data, pack.ProfileCore, c.all)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: list = %v, want %v", name, got, c.want)
		}
	}
	// The scripts index "q" and "pages" of every person, so both are arrays always.
	b, err := json.Marshal(tp)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"Terry Pratchett","q":[],"pages":[],"identity":""}`; string(b) != want {
		t.Errorf("a page encodes as %s, want %s", b, want)
	}
}

func TestApplySetsTheDescriptionAndItsSource(t *testing.T) {
	data := seed(t)
	before := readPerson(t, data, "terry-pratchett")
	from := outDir(t, ok("terry-pratchett", pratchett))
	sum := apply(t, data, from, Options{})
	if !slices.Equal(sum.Changed, []string{"terry-pratchett"}) || len(sum.Files) != 1 || sum.Replaced+sum.Held+sum.NotWritten+len(sum.Skipped) != 0 {
		t.Errorf("summary = %+v", sum)
	}
	want := before
	want.Description = pratchett
	want.Sources = append(slices.Clone(before.Sources), model.Source{Type: model.SourceUser, Ref: page, ImportedAt: "2026-12-23"})
	if got := readPerson(t, data, "terry-pratchett"); !reflect.DeepEqual(got, want) {
		t.Errorf("record = %+v\nwant %+v", got, want)
	}
	assertClean(t, data)

	// Again, on another day, and with --replace: the same text changes nothing.
	snap := testpack.Snapshot(t, data)
	for _, opts := range []Options{{Date: "2027-01-01"}, {Date: "2027-01-01", Replace: true}} {
		if sum := apply(t, data, from, opts); len(sum.Changed) != 0 || sum.Held != 1 {
			t.Errorf("a second run = %+v", sum)
		}
	}
	if !reflect.DeepEqual(testpack.Snapshot(t, data), snap) {
		t.Error("a second run rewrote the tree")
	}
}

func TestApplyKeepsAnExistingDescriptionUnlessReplacing(t *testing.T) {
	data := seed(t)
	from := outDir(t, ok("stephen-baxter", baxter))
	if sum := apply(t, data, from, Options{}); len(sum.Changed) != 0 || sum.Held != 1 {
		t.Errorf("summary = %+v", sum)
	}
	if got := readPerson(t, data, "stephen-baxter").Description; got != held {
		t.Errorf("description = %q, want it kept", got)
	}
	if sum := apply(t, data, from, Options{Replace: true}); len(sum.Changed) != 1 || sum.Replaced != 1 {
		t.Errorf("replacing: summary = %+v", sum)
	}
	if got := readPerson(t, data, "stephen-baxter").Description; got != baxter {
		t.Errorf("description = %q, want it replaced", got)
	}
	// A rewrite from the same page on another day adds no second source.
	sources := readPerson(t, data, "stephen-baxter").Sources
	apply(t, data, outDir(t, ok("stephen-baxter", held)), Options{Replace: true, Date: "2027-01-01"})
	if got := readPerson(t, data, "stephen-baxter"); got.Description != held || !reflect.DeepEqual(got.Sources, sources) {
		t.Errorf("after a rewrite from the same page: %+v, want sources %+v", got, sources)
	}
	assertClean(t, data)
}

func TestApplyResolvesARedirect(t *testing.T) {
	data := seed(t)
	retired := ok("terry-pratchet", "Terry Pratchet was an English author of fantasy.")
	// Alone, the retired slug's text goes to the survivor.
	if sum := apply(t, data, outDir(t, retired), Options{DryRun: true}); !slices.Equal(sum.Changed, []string{"terry-pratchett"}) {
		t.Errorf("the retired slug alone = %+v", sum)
	}
	// With a text of its own, the survivor takes that one, though its file sorts
	// second; the other must not overwrite it, even under Replace.
	from := outDir(t, retired, ok("terry-pratchett", pratchett))
	sum := apply(t, data, from, Options{Replace: true})
	if !slices.Equal(sum.Changed, []string{"terry-pratchett"}) || len(sum.Skipped) != 1 || sum.Skipped[0].ID != "terry-pratchet" {
		t.Errorf("summary = %+v", sum)
	}
	if got := readPerson(t, data, "terry-pratchett").Description; got != pratchett {
		t.Errorf("description = %q", got)
	}
	// Nor in a second run, which finds the first text already in place.
	if sum := apply(t, data, from, Options{Replace: true}); len(sum.Changed) != 0 || sum.Held != 1 || len(sum.Skipped) != 1 {
		t.Errorf("a second run = %+v", sum)
	}
	if sum := apply(t, data, from, Options{}); len(sum.Changed) != 0 || sum.Held != 2 {
		t.Errorf("a second run without --replace = %+v", sum)
	}
	if testpack.Exists(t, data, "people/te/terry-pratchet.json") {
		t.Error("the retired slug came back as a record")
	}
	assertClean(t, data)
}

func TestApplySkips(t *testing.T) {
	data := seed(t)
	noSource, notWeb := ok("neil-gaiman", gaiman), ok("neil-gaiman", gaiman)
	delete(noSource, "source_url")
	notWeb["source_url"] = "their own site"
	for name, c := range map[string]struct {
		result map[string]any
		want   string // the reason; empty = counted as not written
	}{
		"nothing written":     {map[string]any{"id": "neil-gaiman", "status": StatusNone, "reason": "no page"}, ""},
		"a failed draft":      {map[string]any{"id": "neil-gaiman", "status": StatusFailed, "draft": gaiman, "problems": []string{"x"}}, ""},
		"an unknown status":   {map[string]any{"id": "neil-gaiman", "status": "maybe", "description": gaiman, "source_url": page}, `unknown status "maybe"`},
		"nobody by that id":   {ok("nobody-here", gaiman), "no such person"},
		"an id that is no id": {ok("Not A Slug", gaiman), "no such person"},
		"no source":           {noSource, `source_url "" is not a web page`},
		"a source not a URL":  {notWeb, "is not a web page"},
		"a text check refuses": {ok("neil-gaiman", gaiman+" See https://example.com."),
			`the description has a URL ("https://")`},
	} {
		t.Run(name, func(t *testing.T) {
			snap := testpack.Snapshot(t, data)
			sum := apply(t, data, outDir(t, c.result), Options{Replace: true})
			switch {
			case len(sum.Changed) != 0:
				t.Errorf("changed %v", sum.Changed)
			case c.want == "" && (sum.NotWritten != 1 || len(sum.Skipped) != 0):
				t.Errorf("summary = %+v, want one not written", sum)
			case c.want != "" && (len(sum.Skipped) != 1 || !strings.Contains(sum.Skipped[0].Reason, c.want)):
				t.Errorf("skipped = %+v, want %q", sum.Skipped, c.want)
			}
			if !reflect.DeepEqual(testpack.Snapshot(t, data), snap) {
				t.Error("the tree changed")
			}
		})
	}
}

func TestApplyLimitAndDryRun(t *testing.T) {
	data := seed(t)
	from := outDir(t, ok("neil-gaiman", gaiman), ok("stephen-baxter", baxter), ok("terry-pratchett", pratchett))
	snap := testpack.Snapshot(t, data)
	sum := apply(t, data, from, Options{DryRun: true})
	if !slices.Equal(sum.Changed, []string{"neil-gaiman", "terry-pratchett"}) || sum.Held != 1 || len(sum.Files) != 0 {
		t.Errorf("dry run = %+v", sum)
	}
	if !reflect.DeepEqual(testpack.Snapshot(t, data), snap) {
		t.Error("a dry run wrote the tree")
	}
	// Run again for the next batch, until nothing is left.
	for _, want := range []struct {
		changed []string
		limited bool
	}{{[]string{"neil-gaiman"}, true}, {[]string{"terry-pratchett"}, false}, {nil, false}} {
		sum := apply(t, data, from, Options{LimitPeople: 1})
		if !slices.Equal(sum.Changed, want.changed) || sum.Limited != want.limited {
			t.Errorf("batch = %+v, want %v (limited %v)", sum, want.changed, want.limited)
		}
	}
	assertClean(t, data)
}

func TestApplyRefusesADirectoryThatIsNotOne(t *testing.T) {
	data := seed(t)
	broken, misnamed := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "neil-gaiman.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(misnamed, "neil-gaiman.json"), []byte(`{"id":"terry-pratchett","status":"none"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, from := range map[string]string{
		"a missing directory": filepath.Join(broken, "gone"), "an empty one": t.TempDir(),
		"a broken file": broken, "a file named for somebody else": misnamed,
	} {
		if _, err := Apply(Options{DataDir: data, Profile: pack.ProfileCore, From: from}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
