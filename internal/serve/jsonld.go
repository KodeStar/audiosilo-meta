package serve

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/kodestar/audiosilo-meta/pkg/model"
	"github.com/kodestar/audiosilo-meta/pkg/query"
)

// The JSON-LD each entity page carries, built as Go structs and marshaled with
// encoding/json rather than written into a template by hand. Two consequences
// are the reason:
//
//   - it cannot be malformed. A title carrying a quote, a newline or a "</script>"
//     is escaped by the encoder, and encoding/json's DEFAULT HTML escaping turns
//     "<" into <, so the block can never break out of the script element it
//     sits in.
//   - a field that is not a stated fact is OMITTED. Every optional field is
//     omitempty and nothing is defaulted: an unknown runtime emits no duration, an
//     unknown publisher no publisher node. Google reads a defaulted value as a
//     claim, and this project does not make claims it was not given.
const ldContext = "https://schema.org"

type ldRef struct {
	ID string `json:"@id"`
}

type ldPerson struct {
	Type string `json:"@type"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type ldOrganization struct {
	Type string `json:"@type"`
	Name string `json:"name"`
}

// ldSeriesRef is the BookSeries a work belongs to, with the volume position when
// the membership states one. position is a string because a series position is
// ("2.5", "1-3.5"), and schema.org's position accepts text.
type ldSeriesRef struct {
	Type     string `json:"@type"`
	ID       string `json:"@id"`
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	Position string `json:"position,omitempty"`
}

// ldTranslationRef is the other end of a translation link: schema.org's
// translationOfWork (what this translates) and workTranslation (what translates
// this), each a node reference carrying enough to be read on its own. Type is
// "Book" for a work and "BookSeries" for a series, and @id is the node the other
// record's own page defines (workNodeID / seriesNodeID), so the two pages' graphs
// meet on one node.
type ldTranslationRef struct {
	Type       string `json:"@type"`
	ID         string `json:"@id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	InLanguage string `json:"inLanguage,omitempty"`
}

// ldBook is the abstract work node of a work page's @graph. Its recordings hang
// off it as Audiobook nodes cross-referenced by @id in both directions
// (workExample down, exampleOfWork up), which is how schema.org models an
// edition of a work.
type ldBook struct {
	Type string `json:"@type"`
	ID   string `json:"@id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// Description is the community's spoiler-free description where the work has
	// one, and is OMITTED otherwise: the fact sentence the meta tag falls back to
	// is composed from the very properties this node already states, so emitting
	// it here would restate them as prose rather than describe the book.
	Description string       `json:"description,omitempty"`
	Author      []ldPerson   `json:"author,omitempty"`
	InLanguage  string       `json:"inLanguage,omitempty"`
	IsPartOf    *ldSeriesRef `json:"isPartOf,omitempty"`
	// TranslationOfWork and WorkTranslation are the work's stated translation
	// links, in the order the detail carries them (work id order). Omitted when
	// none is stated: a translation is never inferred.
	TranslationOfWork []ldTranslationRef `json:"translationOfWork,omitempty"`
	WorkTranslation   []ldTranslationRef `json:"workTranslation,omitempty"`
	WorkExample       []ldRef            `json:"workExample,omitempty"`
	// DateModified is the page's last meaningful content change (entityPage's
	// modified), omitted where the artifact knows none. The same value is the
	// page's sitemap <lastmod> and its Last-Modified header.
	DateModified string `json:"dateModified,omitempty"`
}

// ldAudiobook is one recording: a specific narration/production of the book.
type ldAudiobook struct {
	Type          string          `json:"@type"`
	ID            string          `json:"@id"`
	Name          string          `json:"name"`
	ReadBy        []ldPerson      `json:"readBy,omitempty"`
	Duration      string          `json:"duration,omitempty"`
	ISBN          string          `json:"isbn,omitempty"`
	Publisher     *ldOrganization `json:"publisher,omitempty"`
	DatePublished string          `json:"datePublished,omitempty"`
	Abridged      *bool           `json:"abridged,omitempty"`
	Image         string          `json:"image,omitempty"`
	InLanguage    string          `json:"inLanguage,omitempty"`
	ExampleOfWork *ldRef          `json:"exampleOfWork,omitempty"`
}

type ldGraph struct {
	Context string `json:"@context"`
	Graph   []any  `json:"@graph"`
}

// ldPersonPage is the whole document a person page carries. A person is one
// node: everything else on the page (their credits) is already modeled as the
// works' own pages.
type ldPersonPage struct {
	Context string `json:"@context"`
	Type    string `json:"@type"`
	Name    string `json:"name"`
	// Description is the record's own description, whole (the meta tag's is cut to
	// its budget), and omitted without one, as ldBook's is.
	Description      string `json:"description,omitempty"`
	URL              string `json:"url"`
	MainEntityOfPage string `json:"mainEntityOfPage"`
}

type ldBookRef struct {
	Type string `json:"@type"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type ldListItem struct {
	Type     string    `json:"@type"`
	Position int       `json:"position,omitempty"`
	Item     ldBookRef `json:"item"`
}

// ldBookSeries is a series page: the series plus its ordered volumes. The whole
// membership is emitted - a series list is bounded by what a series is (the
// largest in the catalogue is a few hundred volumes), unlike a person's credits.
type ldBookSeries struct {
	Context string `json:"@context"`
	Type    string `json:"@type"`
	ID      string `json:"@id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	// InLanguage is the series' DERIVED language, omitted where its members tie.
	InLanguage        string             `json:"inLanguage,omitempty"`
	TranslationOfWork []ldTranslationRef `json:"translationOfWork,omitempty"`
	WorkTranslation   []ldTranslationRef `json:"workTranslation,omitempty"`
	ItemListElement   []ldListItem       `json:"itemListElement,omitempty"`
	// DateModified is ldBook's, for the series page.
	DateModified string `json:"dateModified,omitempty"`
}

// ldWebSite is the site a page belongs to. It carries no facts of its own - it
// is the isPartOf a guide page needs to say which site published it.
type ldWebSite struct {
	Type string `json:"@type"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ldArticle is a community GUIDE page (a recap or a character guide). An Article
// rather than a Book node, because the page is a document ABOUT a book that
// somebody wrote, not the book: `about` points at the work page's own Book node
// and `license` states the share-alike terms the text travels under.
//
// Deliberately minimal and DERIVED: no author (the sidecars are community-
// authored with no single named author in the artifact), no datePublished (the
// artifact carries none for a sidecar), no ratings. Every one of those would be
// a fact nobody gave us. dateModified is the one date it states, and only where
// the artifact knows the page's last content change (ldBook's DateModified).
type ldArticle struct {
	Context          string     `json:"@context"`
	Type             string     `json:"@type"`
	Headline         string     `json:"headline"`
	URL              string     `json:"url"`
	MainEntityOfPage string     `json:"mainEntityOfPage"`
	About            *ldRef     `json:"about,omitempty"`
	License          string     `json:"license,omitempty"`
	IsPartOf         *ldWebSite `json:"isPartOf,omitempty"`
	DateModified     string     `json:"dateModified,omitempty"`
}

// workNodeID is the @id of a work page's Book node. It is ONE derivation because
// two documents name it: the work page DEFINES the node, and a guide page's
// `about` REFERENCES it - a second spelling would point at nothing.
func workNodeID(workCanonical string) string { return workCanonical + "#book" }

// seriesNodeID is workNodeID's twin for a series: the @id of the BookSeries node
// a series page defines, and what every other document names that series by - a
// work page's isPartOf and a translation link - so one series is one node across
// every page that mentions it.
func seriesNodeID(seriesCanonical string) string { return seriesCanonical + "#series" }

// guideJSONLD is the document both guide pages carry. workCanonical is the WORK
// page's canonical URL, which is where the referenced Book node is defined.
func guideJSONLD(headline, siteURL, canonical, workCanonical, modified string) []byte {
	return mustMarshalLD(ldArticle{
		Context: ldContext, Type: "Article", Headline: headline,
		URL: canonical, MainEntityOfPage: canonical,
		About:        &ldRef{ID: workNodeID(workCanonical)},
		License:      ccBySAURL,
		IsPartOf:     &ldWebSite{Type: "WebSite", Name: siteName, URL: siteURL},
		DateModified: modified,
	})
}

// workJSONLD builds the @graph for a work page: the Book, then one Audiobook per
// recording, in the order the detail carries them (recording id order), so two
// renders of one snapshot produce identical bytes.
func workJSONLD(d *query.WorkDetail, siteURL, canonical, modified string) []byte {
	bookID := workNodeID(canonical)
	book := ldBook{
		Type: "Book", ID: bookID, Name: d.Title, URL: canonical, InLanguage: d.Language,
		Description:  query.CommunityDescriptionText(d),
		DateModified: modified,
	}
	for _, a := range d.Authors {
		book.Author = append(book.Author, ldPerson{Type: "Person", Name: a.Name, URL: siteURL + model.PeoplePath + a.ID})
	}
	// The FIRST membership is the one the page presents as the series, matching
	// the card rule (see snapshot.firstSeriesByWork) - any series that is not a
	// variant ordering before every variant.
	if len(d.Series) > 0 {
		sr := d.Series[0]
		url := siteURL + model.SeriesPath + sr.ID
		book.IsPartOf = &ldSeriesRef{Type: "BookSeries", ID: seriesNodeID(url), Name: sr.Name, URL: url, Position: sr.Position}
	}
	for _, t := range d.TranslationOf {
		book.TranslationOfWork = append(book.TranslationOfWork, workTranslationRef(siteURL, t))
	}
	for _, t := range d.Translations {
		book.WorkTranslation = append(book.WorkTranslation, workTranslationRef(siteURL, t))
	}

	nodes := make([]any, 0, len(d.Recordings)+1)
	for _, rec := range d.Recordings {
		recID := siteURL + recordingPath(d.ID, rec.ID)
		book.WorkExample = append(book.WorkExample, ldRef{ID: recID})
		ab := ldAudiobook{
			Type: "Audiobook", ID: recID, Name: d.Title,
			Duration:      isoDuration(rec.RuntimeMin),
			DatePublished: rec.ReleaseDate,
			Image:         rec.CoverURL,
			InLanguage:    rec.Language,
			ExampleOfWork: &ldRef{ID: bookID},
			Abridged:      statedAbridgement(rec.Abridgement),
		}
		for _, n := range rec.Narrators {
			ab.ReadBy = append(ab.ReadBy, ldPerson{Type: "Person", Name: n.Name, URL: siteURL + model.PeoplePath + n.ID})
		}
		if len(rec.ISBN) > 0 {
			ab.ISBN = rec.ISBN[0]
		}
		if rec.Publisher != "" {
			ab.Publisher = &ldOrganization{Type: "Organization", Name: rec.Publisher}
		}
		nodes = append(nodes, ab)
	}
	return mustMarshalLD(ldGraph{Context: ldContext, Graph: append([]any{book}, nodes...)})
}

func personJSONLD(d *query.PersonDetail, canonical string) []byte {
	return mustMarshalLD(ldPersonPage{
		Context: ldContext, Type: "Person", Name: d.Name, Description: d.Description,
		URL: canonical, MainEntityOfPage: canonical,
	})
}

// workTranslationRef is a work's translation link as a JSON-LD reference to the
// Book node the other work's page defines.
func workTranslationRef(siteURL string, t query.WorkTranslation) ldTranslationRef {
	url := siteURL + model.WorksPath + t.ID
	return ldTranslationRef{Type: "Book", ID: workNodeID(url), Name: t.Title, URL: url, InLanguage: t.Language}
}

// seriesTranslationRef is its series twin, a reference to the BookSeries node the
// other series' page defines.
func seriesTranslationRef(siteURL string, t query.SeriesTranslation) ldTranslationRef {
	url := siteURL + model.SeriesPath + t.ID
	return ldTranslationRef{Type: "BookSeries", ID: seriesNodeID(url), Name: t.Name, URL: url, InLanguage: t.Language}
}

func seriesJSONLD(d *query.SeriesDetail, siteURL, canonical, modified string) []byte {
	doc := ldBookSeries{
		Context: ldContext, Type: "BookSeries", ID: seriesNodeID(canonical), Name: d.Name, URL: canonical,
		InLanguage: d.Language, DateModified: modified,
	}
	for _, t := range d.TranslationOf {
		doc.TranslationOfWork = append(doc.TranslationOfWork, seriesTranslationRef(siteURL, t))
	}
	for _, t := range d.Translations {
		doc.WorkTranslation = append(doc.WorkTranslation, seriesTranslationRef(siteURL, t))
	}
	for _, entry := range d.Works {
		if entry.Work == nil {
			continue
		}
		item := ldListItem{
			Type: "ListItem",
			Item: ldBookRef{Type: "Book", Name: entry.Work.Title, URL: siteURL + model.WorksPath + entry.Work.ID},
		}
		if n, ok := listPosition(entry.Position); ok {
			item.Position = n
		}
		doc.ItemListElement = append(doc.ItemListElement, item)
	}
	return mustMarshalLD(doc)
}

// listPosition reads a series position as a ListItem position, which schema.org
// defines as an integer. "2" is one; "2.5" and "1-3.5" are not, and a novella or
// an omnibus is left without a position rather than rounded into somebody else's
// slot.
func listPosition(pos string) (int, bool) {
	lo, hi, ok := model.ParsePositionRange(pos)
	if !ok || lo != hi || lo != math.Trunc(lo) || lo < 0 || lo > math.MaxInt32 {
		return 0, false
	}
	return int(lo), true
}

// isoDuration renders a runtime in minutes as an ISO 8601 duration ("PT16H10M").
// A runtime of zero is UNKNOWN in this artifact, not a zero-length recording, so
// it renders as the empty string and the omitempty drops the field.
func isoDuration(min int) string {
	if min <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("PT")
	if h := min / 60; h > 0 {
		b.WriteString(strconv.Itoa(h))
		b.WriteByte('H')
	}
	if m := min % 60; m > 0 {
		b.WriteString(strconv.Itoa(m))
		b.WriteByte('M')
	}
	return b.String()
}

// mustMarshalLD marshals a JSON-LD document. The inputs are this package's own
// structs over strings and ints, so marshaling cannot fail; an error would be a
// programming mistake rather than a request-time condition, and an empty object
// keeps the page renderable either way.
func mustMarshalLD(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

// An explicit false is a fact. An older artifact's legacy false proves nothing.
func statedAbridgement(value string) *bool {
	switch value {
	case "abridged":
		v := true
		return &v
	case "unabridged":
		v := false
		return &v
	default:
		return nil
	}
}

// Factual directory and chapter pages carry no community prose licence.
func catalogueJSONLD(title, siteURL, canonical, workCanonical string) []byte {
	page := ldArticle{Context: ldContext, Type: "CollectionPage", Headline: title, URL: canonical, MainEntityOfPage: canonical, IsPartOf: &ldWebSite{Type: "WebSite", Name: siteName, URL: siteURL}}
	if workCanonical != "" {
		page.Type = "WebPage"
		page.About = &ldRef{ID: workNodeID(workCanonical)}
	}
	return mustMarshalLD(page)
}
