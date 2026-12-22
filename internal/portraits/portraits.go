// Package portraits is metaportraits' business logic: it applies fanart.tv's
// people-portrait feed to the people family, setting and removing a person's
// `portraits` URLs (model.PersonPortraits) and nothing else.
//
// THE FEED is `GET https://webservice.fanart.tv/v3/people/latest?date=<unix>[&cursor=]`
// (Feed below), each page a list of (person id, style, status, url) rows and a
// next_cursor. The feed sends every row updated at or after `date`, ordered by
// (updated, id, style), so a date names a point in it that drops no later row
// (Run resumes on that). A row is applied in feed order:
//
//   - approved: portraits[style] = url;
//   - removed or rejected: the style is deleted, and portraits with it once empty
//     (the schema's minProperties refuses an empty object);
//   - pending: nothing (the portrait is not live on fanart.tv yet).
//
// A row's id is the slug the portrait was uploaded under, so it is resolved
// through data/redirects.json first (one lookup, model.Redirects.Live): a
// merged-away person's portrait lands on the survivor, with the URL unchanged -
// which is exactly what pkg/check's checkPortraits accepts. A row speaks only for
// the image its own slug filed: a retired slug's approval never replaces the
// survivor's own portrait of that style (merge-people's rule), and a removal
// deletes a style only when the URL held is that slug's. An id that resolves to
// no record is SKIPPED and reported, never created: a portrait is a reference
// added to a person this catalogue already holds, not evidence that one exists.
// So is a row this catalogue's rules would refuse (an unknown style, a URL off
// the pattern, naming another style or another person), since writing it would
// turn the tree red.
//
// It is IDEMPOTENT: a row restating what the record already says changes nothing,
// so re-reading rows (which resuming relies on, see Run) is harmless to the tree,
// and the summary counts the NET change per person (a style set and removed
// within one batch is no change).
//
// It writes through the same path as every other writer: pkg/pack's Store
// (read-modify-write of the raw entry through internal/rawentry, so every other
// byte of the record is carried through untouched) and a canonical render at
// Flush, so metacheck and metafmt --check stay clean.
package portraits

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/kodestar/audiosilo-meta/internal/rawentry"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
	"github.com/kodestar/audiosilo-meta/pkg/redirects"
)

// Feed row statuses.
const (
	StatusApproved = "approved"
	StatusRemoved  = "removed"
	StatusRejected = "rejected"
	StatusPending  = "pending"
)

// Row is one feed row: one style of one person's portrait.
type Row struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Style   string `json:"style"`
	Status  string `json:"status"`
	SHA8    string `json:"sha8"`
	URL     string `json:"url,omitempty"`
	Updated int64  `json:"updated"`
}

// Page is one feed response. NextCursor is empty on the last page (the feed's
// null decodes as "").
type Page struct {
	People     []Row  `json:"people"`
	NextCursor string `json:"next_cursor"`
}

// Source yields feed pages: Feed over HTTP, or a saved response (FileSource).
type Source interface {
	Page(ctx context.Context, date int64, cursor string) (Page, error)
}

// State is where the feed is read from next: the `date` and `cursor` of the next
// request. Cursor is empty to start a date from its first page.
type State struct {
	Date   int64  `json:"date"`
	Cursor string `json:"cursor,omitempty"`
}

// Options configures a run.
type Options struct {
	DataDir string
	Profile pack.Profile
	// DryRun plans and reports without writing anything.
	DryRun bool
	// LimitPeople caps how many people one run changes (0 = no cap): the run
	// stops BEFORE the row that would change one more, so a batch is a pull
	// request of about that many people and the next run resumes at that row.
	LimitPeople int
}

// Skip is one row that was not applied, and why.
type Skip struct {
	ID     string
	Name   string
	Style  string
	Reason string
}

// Summary is what a run did. The counts are NET: per person, the portraits it
// ends with against those it started with.
type Summary struct {
	// PeopleChanged are the record ids whose portraits changed, sorted.
	PeopleChanged []string
	StylesSet     int
	StylesRemoved int
	Skipped       []Skip
	// Rows is how many feed rows the run consumed.
	Rows int
	// Limited reports that the run stopped at LimitPeople with rows left.
	Limited bool
	// Files are the pack files written (empty on a dry run).
	Files []string
}

// person is one record the run is editing: its raw entry, and its portraits as
// the run started and as they stand now.
type person struct {
	entry      rawentry.Obj
	start, now model.PersonPortraits
}

// run is one Run's working state.
type run struct {
	store  *pack.Store
	reds   model.Redirects
	people map[string]*person
	// changed counts the people whose portraits now differ from where they
	// started: the people this batch changes so far.
	changed int
	sum     Summary
}

// Run reads the feed from start, applies every row and returns the summary and
// the state the next run starts from.
//
// The returned state is where to resume. A run that drains the feed returns the
// newest `updated` it read as the next date with no cursor (the boundary rows are
// read again next time, which idempotence makes harmless).
//
// A run stopped by LimitPeople returns the stop row's `updated` as the next date,
// with no cursor: the feed sends every row at or after a date in feed order, so the
// next run starts at the stop row and re-reads only the rows of that same second
// this run applied (the feed's documented overlap). It must not resume at the start
// of the page it stopped in: batches are cut back to back, each from a main the
// previous one has not landed on yet, so every row of that page this run applied
// would change its person again and the same people would be in two pull requests.
// The one exception is a stop row in the same second as the first row this run read
// (or as the date it started from): resuming at that date would re-read every row
// this run applied, so that run resumes at the page it stopped in instead.
func Run(ctx context.Context, src Source, start State, opts Options) (Summary, State, error) {
	store, err := pack.OpenForProfile(opts.DataDir, opts.Profile, pack.FamilyPeople)
	if err != nil {
		return Summary{}, start, err
	}
	reds, err := redirects.Load(opts.DataDir)
	if err != nil {
		return Summary{}, start, err
	}
	r := &run{store: store, reds: reds, people: map[string]*person{}}

	st, newest := start, start.Date
	// oldest is the `updated` of the first row read: a limited run resumes by date
	// only past it, since a date no later re-reads everything this run applied.
	oldest := int64(-1)
	// seen holds every cursor this run has asked, so a feed whose pages name each
	// other in a cycle (c1 -> c2 -> c1, or a page naming itself) is refused instead
	// of followed forever.
	seen := map[string]bool{st.Cursor: true}
pages:
	for {
		page, err := src.Page(ctx, st.Date, st.Cursor)
		if err != nil {
			return Summary{}, start, err
		}
		for _, row := range page.People {
			if oldest < 0 {
				oldest = row.Updated
			}
			applied, err := r.apply(row, opts.LimitPeople)
			if err != nil {
				return Summary{}, start, err
			}
			if !applied {
				r.sum.Limited = true
				if row.Updated > max(start.Date, oldest) {
					st = State{Date: row.Updated}
				}
				break pages
			}
			r.sum.Rows++
			newest = max(newest, row.Updated)
		}
		if page.NextCursor == "" {
			st = State{Date: newest}
			break
		}
		if seen[page.NextCursor] {
			return Summary{}, start, fmt.Errorf("fanart.tv feed: the page at cursor %q names %q as the next page, which this run has already read", st.Cursor, page.NextCursor)
		}
		seen[page.NextCursor] = true
		st.Cursor = page.NextCursor
	}

	r.tally()
	if opts.DryRun || len(r.sum.PeopleChanged) == 0 {
		return r.sum, st, nil
	}
	for _, id := range r.sum.PeopleChanged {
		p := r.people[id]
		if p.now.Empty() {
			p.entry.Drop("portraits")
		} else {
			p.entry.Set("portraits", p.now)
		}
		raw, err := p.entry.Raw()
		if err != nil {
			return Summary{}, start, fmt.Errorf("person %q: %w", id, err)
		}
		if err := store.Upsert(pack.FamilyPeople, id, raw); err != nil {
			return Summary{}, start, err
		}
	}
	w, err := store.Flush()
	if err != nil {
		return Summary{}, start, fmt.Errorf("write packs: %w", err)
	}
	r.sum.Files = w.Wrote
	return r.sum, st, nil
}

// apply applies one row. It reports false, applying nothing, when the row would
// change one more person than limit allows.
func (r *run) apply(row Row, limit int) (bool, error) {
	skip := func(reason string, args ...any) (bool, error) {
		r.sum.Skipped = append(r.sum.Skipped, Skip{ID: row.ID, Name: row.Name, Style: row.Style, Reason: fmt.Sprintf(reason, args...)})
		return true, nil
	}
	var url string
	switch row.Status {
	case StatusPending:
		return true, nil
	case StatusApproved:
		url = row.URL
	case StatusRemoved, StatusRejected:
	default:
		return skip("unknown status %q", row.Status)
	}
	if !model.ValidPortraitStyle(row.Style) {
		return skip("unknown style %q", row.Style)
	}
	id := r.reds.Live(model.RedirectPeople, row.ID)
	p, err := r.person(id)
	if err != nil {
		return false, err
	}
	if p == nil {
		if id != row.ID {
			return skip("redirects to %q, which no record holds", id)
		}
		return skip("no such person")
	}
	if url != "" {
		problems, ok := model.PortraitURLProblems(row.Style, url, id, r.reds)
		switch {
		case !ok:
			return skip("url %q is not a portrait url (%s)", url, model.PortraitURLPattern)
		case len(problems) > 0:
			return skip("url %q %s", url, problems[0])
		}
	} else if row.Status == StatusApproved {
		return skip("approved without a url")
	}
	held := p.now.Get(row.Style)
	if held == url {
		return true, nil // already says so
	}
	// A row speaks only for the image filed under its own slug. After a
	// merge-people fold fanart.tv can hold a style under BOTH the survivor's slug
	// and the retired one, and the fold kept the survivor's own (internal/repair
	// fillMembers): a retired slug's approval must not replace it, and a removal
	// deletes the style only when the URL held is the one that slug filed.
	if held != "" {
		_, heldSlug, _ := model.ParsePortraitURL(held)
		switch {
		case url == "" && heldSlug != row.ID:
			return skip("the %s portrait held is %q's, not this row's", row.Style, heldSlug)
		case url != "" && row.ID != id && heldSlug == id:
			return skip("%q's own %s portrait outranks a retired slug's", id, row.Style)
		}
	}
	wasChanged := p.now != p.start
	if limit > 0 && !wasChanged && r.changed >= limit {
		return false, nil
	}
	p.now.Set(row.Style, url)
	if isChanged := p.now != p.start; isChanged != wasChanged {
		if isChanged {
			r.changed++
		} else {
			r.changed--
		}
	}
	return true, nil
}

// person returns the record id's working state, reading it on first use, or nil
// when no record holds the id. A miss is remembered too (a nil entry), so the
// other styles of an id this catalogue does not hold cost no second lookup.
func (r *run) person(id string) (*person, error) {
	if p, ok := r.people[id]; ok {
		return p, nil
	}
	if !model.ValidSlug(id) {
		r.people[id] = nil
		return nil, nil
	}
	raw, ok, err := r.store.Get(pack.FamilyPeople, id)
	if err != nil {
		return nil, fmt.Errorf("read person %q: %w", id, err)
	}
	if !ok {
		r.people[id] = nil
		return nil, nil
	}
	entry, err := rawentry.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("person %q: %w", id, err)
	}
	p := &person{entry: entry}
	if cur, ok := entry["portraits"]; ok {
		if err := json.Unmarshal(cur, &p.start); err != nil {
			return nil, fmt.Errorf("person %q portraits: %w", id, err)
		}
	}
	p.now = p.start
	r.people[id] = p
	return p, nil
}

// tally fills the summary's net counts.
func (r *run) tally() {
	for _, id := range slices.Sorted(maps.Keys(r.people)) {
		p := r.people[id]
		if p == nil || p.now == p.start { // nil: an id no record holds (person)
			continue
		}
		r.sum.PeopleChanged = append(r.sum.PeopleChanged, id)
		for _, style := range model.PortraitStyles() {
			was, is := p.start.Get(style), p.now.Get(style)
			switch {
			case was == is:
			case is == "":
				r.sum.StylesRemoved++
			default:
				r.sum.StylesSet++
			}
		}
	}
}
