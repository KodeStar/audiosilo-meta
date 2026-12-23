// Package persondesc is metapersondesc's business logic: it lists the people who
// have no description yet (List) and applies a directory of written ones to the
// people family (Apply). PEOPLE-DESCRIPTIONS.md is the rule for what a description
// says and the process around the two; scripts/people-descriptions gathers the
// sources and writes the texts between them.
//
// Apply sets a person's `description` and adds the page its facts came from to
// `sources`, and nothing else. It creates no record: an id no record holds (after
// data/redirects.json) is skipped and reported, as is a text pkg/check would refuse
// (model.PersonDescriptionProblems, the same rule). A person who already has a
// description keeps it unless Replace is set, so a run is idempotent and a stopped
// batch is continued by running it again.
//
// It writes through the same path as every other writer: pkg/pack's Store, a
// read-modify-write of the raw entry through internal/rawentry (every other byte of
// the record is carried through) and a canonical render at Flush.
package persondesc

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/rawentry"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
	"github.com/kodestar/audiosilo-meta/pkg/redirects"
)

// Page is one person's entry in pages.json, the input of
// scripts/people-descriptions: List writes the name and a Wikidata id the record
// states, and a maintainer adds the pages tied to that person. The keys are the
// scripts' contract, and every one is always present: they index Q and Pages.
type Page struct {
	Name string `json:"name"`
	// Q holds Wikidata ids: the first one's Wikipedia article is a source.
	Q []string `json:"q"`
	// Pages are URLs about this person; Identity is a note on how they are tied to
	// the audiobook work.
	Pages    []string `json:"pages"`
	Identity string   `json:"identity"`
}

// List returns the people with no description, by id: those with a portrait, or
// everyone when all is set.
func List(dataDir string, profile pack.Profile, all bool) (map[string]Page, error) {
	store, err := pack.OpenForProfile(dataDir, profile, pack.FamilyPeople)
	if err != nil {
		return nil, err
	}
	pages := map[string]Page{}
	for _, ref := range store.Tree(pack.FamilyPeople).Packs() {
		file, err := store.Pack(ref)
		if err != nil {
			return nil, err
		}
		for _, id := range file.Slugs() {
			raw, _ := file.Get(id)
			var p model.Person
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, fmt.Errorf("person %q: %w", id, err)
			}
			if p.Description != "" || (p.Portraits.Empty() && !all) {
				continue
			}
			page := Page{Name: p.Name, Q: []string{}, Pages: []string{}}
			if p.Xref != nil && p.Xref.Wikidata != "" {
				page.Q = append(page.Q, p.Xref.Wikidata)
			}
			pages[id] = page
		}
	}
	return pages, nil
}

// The statuses write.py gives a person. Only StatusOK carries a text to apply.
const (
	StatusOK     = "ok"
	StatusNone   = "none"   // the sources do not say who this is
	StatusFailed = "failed" // every draft broke a rule
)

// draft is one out/<id>.json. The other members write.py records (the reason, the
// rounds, a failed draft's problems) are for the person reading them.
type draft struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Description string `json:"description"`
	SourceURL   string `json:"source_url"`
}

// Options configures an Apply.
type Options struct {
	DataDir string
	Profile pack.Profile
	// From is the directory of <id>.json files to apply.
	From string
	// Date is the added source's imported_at (YYYY-MM-DD); empty is today, UTC.
	Date string
	// Replace overwrites a description a person already has.
	Replace bool
	// LimitPeople caps how many people one run changes (0 = no cap), so a batch is
	// a pull request somebody can read.
	LimitPeople int
	// DryRun plans and reports without writing anything.
	DryRun bool
}

// Skip is one file that was not applied, and why.
type Skip struct{ ID, Reason string }

// Summary is what a run did.
type Summary struct {
	// Changed are the record ids whose description was set, in the order applied.
	Changed []string
	// Replaced is how many of Changed had another description before.
	Replaced int
	// Held counts the texts left alone because the person already has a
	// description (the same one, under Replace).
	Held int
	// NotWritten counts the people the writer has no text for (StatusNone and
	// StatusFailed).
	NotWritten int
	Skipped    []Skip
	// Limited reports that the run stopped at LimitPeople with texts left.
	Limited bool
	// Files are the pack files written (empty on a dry run).
	Files []string
}

// Apply applies every file of opts.From, in file-name order.
func Apply(opts Options) (Summary, error) {
	drafts, err := readDrafts(opts.From)
	if err != nil {
		return Summary{}, err
	}
	store, err := pack.OpenForProfile(opts.DataDir, opts.Profile, pack.FamilyPeople)
	if err != nil {
		return Summary{}, err
	}
	reds, err := redirects.Load(opts.DataDir)
	if err != nil {
		return Summary{}, err
	}
	date := opts.Date
	if date == "" {
		date = time.Now().UTC().Format(time.DateOnly)
	}

	var sum Summary
	// applied holds the live ids this run has set: a retired slug and its survivor
	// can both have a file, and the second must not replace the first.
	applied := map[string]bool{}
	for _, d := range drafts {
		skip := func(reason string, args ...any) {
			sum.Skipped = append(sum.Skipped, Skip{ID: d.ID, Reason: fmt.Sprintf(reason, args...)})
		}
		switch d.Status {
		case StatusOK:
		case StatusNone, StatusFailed:
			sum.NotWritten++
			continue
		default:
			skip("unknown status %q", d.Status)
			continue
		}
		if problems := model.PersonDescriptionProblems(d.Description); len(problems) > 0 {
			skip("the description %s", strings.Join(problems, "; "))
			continue
		}
		if !webPage(d.SourceURL) {
			skip("source_url %q is not a web page", d.SourceURL)
			continue
		}
		id := reds.Live(model.RedirectPeople, d.ID)
		entry, err := person(store, id)
		if err != nil {
			return Summary{}, err
		}
		if entry == nil {
			if id != d.ID {
				skip("redirects to %q, which no record holds", id)
			} else {
				skip("no such person")
			}
			continue
		}
		if applied[id] {
			skip("another file of this run described %q", id)
			continue
		}
		held := entry.Str("description")
		if held != "" && (!opts.Replace || held == d.Description) {
			sum.Held++
			continue
		}
		if opts.LimitPeople > 0 && len(sum.Changed) >= opts.LimitPeople {
			sum.Limited = true
			break
		}

		entry.Set("description", d.Description)
		addSource(entry, model.Source{Type: model.SourceUser, Ref: d.SourceURL, ImportedAt: date})
		raw, err := entry.Raw()
		if err != nil {
			return Summary{}, fmt.Errorf("person %q: %w", id, err)
		}
		if err := store.Upsert(pack.FamilyPeople, id, raw); err != nil {
			return Summary{}, err
		}
		applied[id] = true
		sum.Changed = append(sum.Changed, id)
		if held != "" {
			sum.Replaced++
		}
	}
	if opts.DryRun || len(sum.Changed) == 0 {
		return sum, nil
	}
	w, err := store.Flush()
	if err != nil {
		return Summary{}, fmt.Errorf("write packs: %w", err)
	}
	sum.Files = w.Wrote
	return sum, nil
}

// readDrafts reads every .json file of dir, in name order. A file that does not
// parse, or that is named for another person than it describes, fails the run: the
// directory is one writer's output, so either means it is not what it is taken for.
func readDrafts(dir string) ([]draft, error) {
	entries, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		return nil, err
	}
	var drafts []draft
	for _, e := range entries {
		id, isJSON := strings.CutSuffix(e.Name(), ".json")
		if !isJSON || e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var d draft
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if d.ID != id {
			return nil, fmt.Errorf("%s: holds the id %q", path, d.ID)
		}
		drafts = append(drafts, d)
	}
	if len(drafts) == 0 {
		return nil, fmt.Errorf("%s holds no .json file", dir)
	}
	return drafts, nil
}

// person returns the record id's raw entry, or nil when no record holds the id.
func person(store *pack.Store, id string) (rawentry.Obj, error) {
	if !model.ValidSlug(id) {
		return nil, nil
	}
	raw, ok, err := store.Get(pack.FamilyPeople, id)
	if err != nil {
		return nil, fmt.Errorf("read person %q: %w", id, err)
	}
	if !ok {
		return nil, nil
	}
	entry, err := rawentry.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("person %q: %w", id, err)
	}
	return entry, nil
}

// addSource adds src to the record's sources unless one of its type already names
// the same page: the page is what the source states, so a second day's visit to it
// is not a second source (rawentry.UnionSources, which keeps both, is for importer
// runs).
func addSource(entry rawentry.Obj, src model.Source) {
	sources := entry.Sources()
	if slices.ContainsFunc(sources, func(s model.Source) bool { return s.Type == src.Type && s.Ref == src.Ref }) {
		return
	}
	entry.Set("sources", append(sources, src))
}

// webPage reports whether ref is an absolute http(s) URL.
func webPage(ref string) bool {
	u, err := url.Parse(ref)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
