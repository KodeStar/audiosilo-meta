package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kodestar/audiosilo-meta/internal/creditvocab"
	"github.com/kodestar/audiosilo-meta/pkg/model"
	"golang.org/x/text/unicode/norm"
)

// libex.go maps a libex (libexdb.com) Audible-metadata export
// into the same internal sourceBook the OpenAudible and Libation paths produce,
// so every mapping, dedup, person, and series rule is shared (see
// openaudible.go / mapping.go / importer.go).
//
// This is the NEW-IMPORT source: it creates works/recordings/people/series that
// are not in the catalogue yet. The ASIN-matched enrichment of records already
// here (enrich.go, reached with --enrich), and the bounded subset selection
// LICENSING.md's import posture requires, build on the same parse layer, which
// stays a plain reader -> rows function doing no I/O of its own.
//
// RECOMMENDED INPUT, both modes: a PRE-FILTERED row set - what the libex-select
// tool emits (a series completion, a contributor's shelf), or rows filtered to
// the catalogue's ASINs at export time - not libex's raw 1.06M-row dump. For the
// CREATE mode that is the import posture itself: importing the dump would be
// mirroring it, which LICENSING.md refuses. For the ENRICHMENT mode the posture
// is satisfied (the run is bounded by our catalogue, not by the source's). The
// parse layer STREAMS the file (parseLibexStream): each row map is dropped once
// its row is parsed, so only the accepted rows' compact sourceBooks are held
// for planning, which still reads the whole batch at once.
//
// Only factual fields are read. Per LICENSING.md the row's description /
// summary / rating / copyright fields are never touched at all, and the row's
// retailer genre strings are mapped onto this project's own vocabulary in code
// (audiblegenres.go), never stored verbatim.
//
// The export shape (libex BookResponse) accepted here:
//
//	asin, title, subtitle, region, regions[], publisher, isbn, language
//	("english"), bookFormat ("unabridged"/"abridged"), releaseDate (an ISO
//	timestamp), imageUrl, lengthMinutes, authors[{name}], narrators[{name}],
//	genres[{asin,name,type}], series[{name,position}], and optional inline
//	chapters[{title, startOffsetMs, lengthMs}].
//
// The file itself may be a top-level JSON array of rows, NDJSON (one row per
// line), or a {"books":[...]} wrapper (streamLibexRows sniffs which).

// utf8BOM is stripped before sniffing: a Windows-side export tool can prepend
// it, and it would otherwise make every shape check fail on the first byte.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// RunLibex imports exportPath (a libex export) into opts.DataDir. Rows are
// normalized into the shared sourceBook, so behaviour is otherwise identical to
// Run / RunLibation. Parse-time warnings (a row with no usable ASIN or no
// marketplace, an invalid ISBN, an unusable cover URL) are merged into the
// run's warnings in REPORTING order: in the catalogue-bounded modes they are
// aggregated (see libexParse.warningLines) and lead, as run-level lines; when
// creating they are per-row lines and follow everything the run raised.
func RunLibex(exportPath string, opts Options) (Summary, error) {
	f, err := os.Open(exportPath)
	if err != nil {
		return Summary{}, fmt.Errorf("read %s: %w", exportPath, err)
	}
	defer func() { _ = f.Close() }()
	var (
		parsed libexParse
		setup  []func(*planner)
	)
	if opts.Mode == ModeRelocate {
		var evidence []relocationEvidence
		parsed, evidence, err = parseLibexRelocation(f, opts.ImportDate)
		if err == nil {
			setup = append(setup, relocationSetup(evidence, parsed.skips))
		}
	} else {
		parsed, err = parseLibexStream(f, opts.CopiesOf, opts.ImportDate)
	}
	if err != nil {
		return Summary{}, err
	}
	// All modes share decoding, admission, planner setup and reporting.
	sum, runErr := runBooks(parsed.books, sourceLibex, opts, parsed.skips, setup...)
	// += rather than =: runBooks has its own parse-layer refusal (the shared
	// AI-credit gate), which is a no-op for libex because the parse layer's AI
	// rule (aiCreditRefusal, listed copies included) has already dropped those
	// rows - but the two counts are of the same thing, and clobbering would be
	// a bug the day that stops being true.
	sum.SkippedRows += parsed.skipped
	// Aggregated parse lines are run-level and lead; a create run's per-row
	// parse lines follow the run's own, keeping Summary.Warnings' order.
	if bounded := opts.Mode.boundedByCatalogue(); bounded {
		lines := parsed.warningLines(bounded)
		sum.Warnings = append(lines, sum.Warnings...)
		sum.RunLevelWarnings += len(lines)
	} else {
		sum.Warnings = append(sum.Warnings, parsed.warningLines(bounded)...)
	}
	return sum, runErr
}

// libexWarnClass buckets a parse-layer warning by the KIND of problem it
// reports, so an enrichment run over a large export can say "1234 rows skipped:
// no well-formed ASIN" instead of printing 1234 near-identical lines about rows
// it was never going to touch. The declaration order is the report order.
type libexWarnClass int

const (
	warnNoASIN libexWarnClass = iota
	warnUnknownRegion
	warnAINarrator
	warnJunkCredit
	warnListCredit
	warnPlaceholderCredit
	warnUnnamedCredit
	warnCoverNotHTTPS
	warnMalformedISBN
)

// aggregateForm is the class's one-line summary, taking the count of rows in the
// bucket. Kept beside the class list so adding a class without a summary form is
// a compile error, not a silently unreported bucket.
func (c libexWarnClass) aggregateForm(n int) string {
	switch c {
	case warnNoASIN:
		return fmt.Sprintf("%d rows skipped: no well-formed ASIN", n)
	case warnUnknownRegion:
		return fmt.Sprintf("%d rows skipped: region is not a known marketplace", n)
	case warnAINarrator:
		return fmt.Sprintf("%d rows skipped: a credited name is an AI voice or system", n)
	case warnJunkCredit:
		return fmt.Sprintf("%d rows skipped: a credited name is a platform account", n)
	case warnListCredit:
		return fmt.Sprintf("%d rows skipped: a credited name is a semicolon-joined list of people", n)
	case warnPlaceholderCredit:
		return fmt.Sprintf("%d rows skipped: a credited name is a cast placeholder", n)
	case warnUnnamedCredit:
		return fmt.Sprintf("%d rows skipped: a credited name does not identify a person", n)
	case warnCoverNotHTTPS:
		return fmt.Sprintf("%d cover URLs were not https; dropped", n)
	case warnMalformedISBN:
		return fmt.Sprintf("%d ISBNs were malformed; dropped", n)
	}
	return fmt.Sprintf("%d rows warned", n)
}

// libexWarning is one parse-layer warning: its class, the row it came from (the
// ASIN when the row has one, else its title), and the full per-row line.
type libexWarning struct {
	class libexWarnClass
	label string
	text  string
}

// libexParse is the outcome of decoding an export: the usable rows, the count of
// rows the parse layer refused, and every parse-layer warning.
type libexParse struct {
	books    []sourceBook
	skipped  int
	warnings []libexWarning
	// skips names each refused row that has an ASIN to name it by, under its
	// rule (Summary.Skips, the --skipped worklist).
	skips []RowSkip
	// copies is Options.CopiesOf: parseRow asks a row it lists only the
	// production rules (refuseLibexCopyCredits).
	copies map[string]string
	// day is the run's date (Options.ImportDate): a row released after it is a
	// preorder, whose placeholder narrator is left off rather than refusing the
	// row (dropPreorderPlaceholders). "" reads no row as a preorder.
	day string
	// strs holds one copy of each genre-claim string the parse has kept
	// (intern). nil leaves strings as they are: a one-row parse, such as
	// libex-select's libexBook, keeps nothing that could share them.
	strs map[string]string
}

// intern returns the parse's copy of s, so a spelling repeated across rows (a
// genre node id or name, from one small vocabulary) is held once however many
// rows the parse keeps. A parse-scoped map rather than package unique: a
// unique.Handle that nobody keeps is collected at the next GC, after which the
// same spelling is copied again.
func (lp *libexParse) intern(s string) string {
	if lp.strs == nil || s == "" {
		return s
	}
	if c, ok := lp.strs[s]; ok {
		return c
	}
	lp.strs[s] = s
	return s
}

// add records a parse-layer warning. label names the row (its ASIN, else its
// title) so an aggregate report can still point at concrete examples.
func (lp *libexParse) add(class libexWarnClass, label, format string, args ...any) {
	lp.warnings = append(lp.warnings, libexWarning{class: class, label: label, text: fmt.Sprintf(format, args...)})
}

// maxWarnExamples caps how many rows an aggregated warning names. A handful is
// enough to go and look at the data; a full list would be the per-row output the
// aggregation exists to avoid.
const maxWarnExamples = 5

// withExamples appends a "(for example: a, b, c)" tail to an aggregated warning
// line, naming at most maxWarnExamples rows. Every aggregated warning the
// importer emits - the parse layer's per-class buckets and the recordings-only
// pass's unmatched rows - renders through here, so they read identically and a
// caller cannot forget the cap.
func withExamples(line string, examples []string) string {
	if len(examples) == 0 {
		return line
	}
	if len(examples) > maxWarnExamples {
		examples = examples[:maxWarnExamples]
	}
	return line + " (for example: " + strings.Join(examples, ", ") + ")"
}

// warningLines renders the parse-layer warnings for the caller to print. In
// create mode every row's own line is kept (a curated tranche is small, and the
// detail is what a contributor acts on). In the catalogue-bounded modes
// (Mode.boundedByCatalogue: enrichment and recordings-only) the input is an
// export whose rows are overwhelmingly irrelevant to this catalogue, so the
// lines are folded into one per class with a count and a few example rows -
// otherwise a full export buries the run's real output under six figures of
// warnings about rows it never touched.
func (lp libexParse) warningLines(aggregate bool) []string {
	if !aggregate {
		lines := make([]string, 0, len(lp.warnings))
		for _, w := range lp.warnings {
			lines = append(lines, "libex: "+w.text)
		}
		return lines
	}
	counts := map[libexWarnClass]int{}
	examples := map[libexWarnClass][]string{}
	var order []libexWarnClass
	for _, w := range lp.warnings {
		if counts[w.class] == 0 {
			order = append(order, w.class)
		}
		counts[w.class]++
		// Distinct labels only: one row can warn twice in a class (two malformed
		// ISBNs), and a class labelled by CREDIT rather than by row repeats a
		// spelling across rows by nature. Five copies of one example is no example
		// at all.
		if w.label != "" && len(examples[w.class]) < maxWarnExamples && !slices.Contains(examples[w.class], w.label) {
			examples[w.class] = append(examples[w.class], w.label)
		}
	}
	lines := make([]string, 0, len(order))
	for _, class := range order {
		lines = append(lines, withExamples("libex: "+class.aggregateForm(counts[class]), examples[class]))
	}
	return lines
}

// parseLibexStream decodes a libex export ROW BY ROW (streamLibexRows) and
// converts every usable row into the OpenAudible-shaped sourceBook the shared
// pipeline consumes (see parseRow for what refuses a row here). Each row map is
// dropped as soon as its row is parsed, so the parse layer retains the compact
// sourceBook of each ACCEPTED row plus the warnings - never the file and never
// the row maps, which for libex's full dump was most of its memory. copies is
// Options.CopiesOf (nil outside a --copies-of run), day the run's date.
func parseLibexStream(r io.Reader, copies map[string]string, day string) (libexParse, error) {
	lp := libexParse{strs: map[string]string{}, copies: copies, day: day}
	if err := streamLibexRows(r, false, func(_ []byte, e rawBook) { lp.parseRow(e) }); err != nil {
		return libexParse{}, err
	}
	return lp, nil
}

// relocationEvidence is the one fact relocation reads from EVERY row, the ones
// parseRow refuses included: the row's normalized ASIN and the language it
// states (relocationSetup).
type relocationEvidence struct {
	asin, lang string
}

// parseLibexRelocation is parseLibexStream for the relocation pass, which reads
// the rows in a CANONICAL order rather than the file's: sorted by their own
// re-marshalled JSON (stable among identical rows) before any is parsed, so
// titles, credits, notes and source stamps are independent of the order
// duplicate and regional rows arrive in. The rows are therefore held until the
// sort (relocation's input is bounded by its candidates); only the compact
// evidence outlives the parse.
func parseLibexRelocation(r io.Reader, day string) (libexParse, []relocationEvidence, error) {
	type keyedRow struct {
		key string
		row rawBook
	}
	var rows []keyedRow
	err := streamLibexRows(r, false, func(_ []byte, e rawBook) {
		key, _ := json.Marshal(e) // decoded JSON values are always marshalable
		rows = append(rows, keyedRow{key: string(key), row: e})
	})
	if err != nil {
		return libexParse{}, nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].key < rows[j].key })
	lp := libexParse{strs: map[string]string{}, day: day}
	evidence := make([]relocationEvidence, 0, len(rows))
	for _, kr := range rows {
		lang, _ := mapLanguage(kr.row.str("language"))
		evidence = append(evidence, relocationEvidence{asin: NormalizeASIN(kr.row.str("asin")), lang: lang})
		lp.parseRow(kr.row)
	}
	return lp, evidence, nil
}

// parseRow parses one decoded row into lp. A row is refused here (with a
// warning) when it lacks either of the two things the parse layer can decide on
// its own - a well-formed ASIN (this source's identity and dedup key) or a
// marketplace the recording schema knows - or when a credit names nobody this
// catalogue can identify (refuseLibexCredits; a --copies-of row is asked only
// the production rules, refuseLibexCopyCredits). Rows missing a title, author,
// narrator or language are left to addBook, which owns those rules for every
// source.
func (lp *libexParse) parseRow(e rawBook) {
	asin := NormalizeASIN(e.str("asin"))
	if asin == "" {
		label := firstNonEmpty(e.str("title"), e.str("asin"), "(unknown row)")
		lp.skipped++
		lp.skips = appendSkip(lp.skips, refusedRowASIN(e.str("asin")), reasonNoASIN)
		lp.add(warnNoASIN, label, "row %q has no well-formed ASIN (%q); skipped", label, e.str("asin"))
		return
	}
	// A row whose marketplace does not map would import as a work and a
	// recording carrying NO asin[] at all: unreachable by lookup and
	// invisible to the ASIN dedup, so a later row for the same book would
	// collide with it. Refusing the row here keeps the ASIN available for a
	// sibling row that does state a marketplace.
	region, rawRegion, ok := libexRegion(e)
	if !ok {
		lp.skipped++
		lp.skips = appendSkip(lp.skips, asin, reasonRegion)
		lp.add(warnUnknownRegion, asin, "%s: region %q is not a known marketplace; row skipped (an ASIN must be marketplace-scoped)", asin, rawRegion)
		return
	}
	// The credit-side refusals: a synthetic narrator, and a credit naming
	// nobody this catalogue can identify (see refuseLibexCredits). Refusing
	// them HERE rather than in a planner is what makes both rules hold for
	// every libex mode - create, enrich and recordings-only alike - and keeps
	// them out of the run's ASIN accounting entirely. The credit lists are read
	// once and handed to libexToBook, which would otherwise re-read them.
	//
	// A --copies-of row is the exception: the recordings-only pass attaches it
	// by its anchor ASIN and reads its credits only to fill a narrator-less
	// recording, asking them these refusals first (fillCopyNarrators), so a
	// credit that names nobody identifiable mints nothing there and refuses nothing.
	// Only a credit that says the listing is another production still refuses
	// it, whatever skuGroup it shares: an AI voice, a platform account, a
	// placeholder narrator (refuseLibexCopyCredits).
	//
	// A PREORDER's placeholder narrator is left off instead (preorder.go): the
	// row is catalogued with no narrator until a listing names one. A listed
	// copy keeps its placeholder, which still refuses it.
	authors, narrators := libexNames(e["authors"]), libexRowNarrators(e, lp.day)
	refuse := refuseLibexCredits
	if _, listed := lp.copies[asin]; listed {
		refuse, narrators = refuseLibexCopyCredits, libexNames(e["narrators"])
	}
	if r, refused := refuse(authors, narrators); refused {
		lp.skipped++
		lp.skips = appendSkip(lp.skips, asin, r.reason)
		lp.add(r.class, r.label(asin), "%s: %s; row skipped", asin, r.detail)
		return
	}
	// The names stay escaped here: the list refusal above reads the
	// SEPARATORS, and an entity reference is a place a ';' hides, so it has
	// to see the escaped spelling. runBooks decodes them with the rest of the
	// book's text (entities.go).
	lp.books = append(lp.books, libexToBook(e, asin, region, authors, narrators, lp))
}

// libexToBook normalizes one libex row into a sourceBook, translating field
// names and shapes to the OpenAudible keys addBook understands and reading only
// the factual fields (description / summary / rating / copyright are never
// touched). asin, region, authors and narrators are already resolved by
// parseRow (the credit lists because the credit-side refusals have to read
// them first). The credits,
// runtime, abridged flag, series claims, genre claims, ISBNs and chapters are
// parse-time facts carried as typed fields on the sourceBook, never smuggled
// through raw in another source's key shape. Its warnings go to the parse
// collector class-tagged, so a large enrichment run can report them in aggregate.
func libexToBook(e rawBook, asin, region string, authors, narrators []string, lp *libexParse) sourceBook {
	raw := rawBook{}
	sb := sourceBook{raw: raw}
	raw["asin"] = asin
	raw["region"] = region

	sb.authors = authors
	sb.narrators = narrators
	// The schema requires an https cover URL, so an http one cannot be
	// recorded - but dropping a stated fact silently hides that the row HAD a
	// cover.
	libexSharedFacts(e, &sb, func(img string) {
		lp.add(warnCoverNotHTTPS, asin, "%s: cover URL %q is not https; dropped", asin, img)
	})
	// updatedAt is when libex last wrote the row: the day the row was CAPTURED as
	// the preorder-estimate rule reads it (planner.rowDay), cut to its UTC day.
	// A row not written since before its release still holds the preorder
	// listing, however late it is read.
	if day := model.TimeKey(e.str("updatedAt")); len(day) >= 10 && datePattern.MatchString(day[:10]) {
		sb.capturedAt = day[:10]
	}
	sb.productState = e.str("productState")
	// bookFormat states the edition when libex knows it; anything else leaves
	// abridged unknown for runBooks' title-marker derivation to seed.
	sb.abridged = libexAbridged(e.str("bookFormat"))
	sb.genres = libexGenreClaims(e["genres"], lp.intern)
	sb.isbns = sourceISBNs(e["isbn"], func(raw string) {
		lp.add(warnMalformedISBN, asin, "%s: ISBN %q is malformed; dropped", asin, raw)
	})
	sb.chapters = e.chapters()
	return sb
}

// libexSharedFacts translates the factual keys a libex row and a store-listing
// row (store.go) share: the title pair, language, publisher, release date,
// cover, runtime and series claims. dropCover hears a cover URL that is not
// https, which the schema cannot record.
func libexSharedFacts(e rawBook, sb *sourceBook, dropCover func(img string)) {
	raw := sb.raw
	// title_short is the work title; title is the fuller "Title: Subtitle"
	// (mirrors the OpenAudible/Libation short/full split). The subtitle is never
	// emitted as work.subtitle: an Audible subtitle is usually marketing or a
	// series designation rather than the edition's own subtitle, so we do not
	// record it as a fact. It does participate in identity though - the composed
	// full title is what tells two same-titled volumes of a series apart, and it
	// therefore appears INSIDE work.title on a work that disambiguation renamed
	// (see resolveWorkTitles / getOrCreateWork).
	title := e.str("title")
	raw["title_short"] = title
	if sub := e.str("subtitle"); title != "" && sub != "" && !strings.Contains(title, sub) {
		raw["title"] = title + ": " + sub
	} else {
		raw["title"] = title
	}
	if lang := e.str("language"); lang != "" {
		raw["language"] = lang // a word ("english") or a code; mapLanguage resolves it
	}
	if pub := e.str("publisher"); pub != "" {
		raw["publisher"] = pub
	}
	if rd := isoDatePart(e.str("releaseDate")); rd != "" {
		raw["release_date"] = rd
	}
	if img := e.str("imageUrl"); img != "" {
		if strings.HasPrefix(img, "https://") {
			raw["image_url"] = img
		} else {
			dropCover(img)
		}
	}
	if mins, ok := coerceInt(e["lengthMinutes"]); ok && mins > 0 {
		sb.runtimeMin = int(mins)
	}
	sb.series = libexSeries(e["series"])
}

// libexNames reads a credits array ([{name: "..."}]) as the list of names
// addBook consumes verbatim, deduplicating repeated names (libex rows can list a
// person twice). The names are NOT joined into a comma-separated string: a name
// that itself contains a comma ("Alexandre Dumas, pere") would be re-split into
// two people. A plain string array is accepted too, and a bare string falls back
// to the comma-split every source shares.
//
// Names come back in the source's own spelling on BOTH shapes: the array path
// never cleaned them, and the bare-string path must not either (SplitRawNames,
// not SplitNames). Cleaning here would strip a trailing role qualifier before
// sourceCredits could read it, so a hand-made row using the joined form would
// lose every contributor role while the array form kept it - the same file,
// two different sets of facts. No row in the received dump uses the bare form,
// so this is a latent difference being closed, not one observed in the seed.
func libexNames(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return SplitRawNames(coerceStr(v))
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(arr))
	for _, el := range arr {
		name := ""
		if m, isMap := el.(map[string]any); isMap {
			name = coerceStr(m["name"])
		} else {
			name = coerceStr(el)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	// A stranded post-nominal is dropped, not rejoined, and only beside a real
	// credit: see suffixpiece.go.
	if hasRealCredit(out) {
		out = slices.DeleteFunc(out, isSuffixPiece)
	}
	return out
}

// libexRegion resolves a row's marketplace: the "region" field, else the first
// entry of "regions". It returns the canonical code with ok=true, or the raw
// value with ok=false when it is not a known marketplace (mapRegion resolves the
// aliases, so an ISO-3166 "gb" reaches the "uk" marketplace).
func libexRegion(e rawBook) (region, rawRegion string, ok bool) {
	rawRegion = e.str("region")
	if rawRegion == "" {
		if arr, isArr := e["regions"].([]any); isArr {
			for _, el := range arr {
				if s := coerceStr(el); s != "" {
					rawRegion = s
					break
				}
			}
		}
	}
	if rawRegion == "" {
		return "", "", false
	}
	region, ok = mapRegion(rawRegion)
	return region, rawRegion, ok
}

// libexAbridged reads the tri-state abridged flag from a bookFormat value.
// "unabridged"/"abridged" are statements of fact; anything else (including an
// absent field) is unknown.
func libexAbridged(format string) *bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "unabridged":
		f := false
		return &f
	case "abridged":
		t := true
		return &t
	}
	return nil
}

// libexSeries turns a row's series array ([{name, position}]) into series refs.
// A position arrives as a string or a number and is validated by the shared
// makeSeriesRef; an entry with no name is skipped (the sourceBook invariant
// that every ref carries a non-empty name).
func libexSeries(v any) []seriesRef {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var refs []seriesRef
	for _, el := range arr {
		m, isMap := el.(map[string]any)
		if !isMap {
			continue
		}
		name := coerceStr(m["name"])
		if name == "" {
			continue
		}
		refs = append(refs, makeSeriesRef(name, coerceStr(m["position"])))
	}
	return refs
}

// libexGenreClaims lifts a row's genres array ([{asin, name, type}]) into raw
// genre claims (the row's "asin" on a genre entry is a browse-node id, not a
// product ASIN). The node type is deliberately not filtered: both Audible
// "Genres" and "Tags" nodes are eligible, and the mapping table decides which
// map onto the project vocabulary (see audiblegenres.go).
func libexGenreClaims(v any, intern func(string) string) []genreClaim {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	// The node ids and names come from one small vocabulary repeated across
	// every row of a dump, so they are interned (libexParse.intern).
	claims := make([]genreClaim, 0, len(arr))
	for _, el := range arr {
		switch x := el.(type) {
		case map[string]any:
			// Names are decoded where the claim is built, as a series name is
			// (entities.go): libex escapes its text, and "Science Fiction &amp;
			// Fantasy" is in no vocabulary.
			c := genreClaim{node: intern(coerceStr(x["asin"])), name: intern(DecodeHTMLEntities(coerceStr(x["name"])))}
			if c.node == "" && c.name == "" {
				continue
			}
			claims = append(claims, c)
		default:
			if name := DecodeHTMLEntities(coerceStr(el)); name != "" {
				claims = append(claims, genreClaim{name: intern(name)})
			}
		}
	}
	if len(claims) == 0 {
		return nil // as before the preallocation: no claims is a nil list
	}
	return claims
}

// ---------------------------------------------------------------------------
// The credit-side row refusals
//
// Three rules refuse a libex row outright on the strength of who it credits: the
// AI-narration exclusion, the junk-credit exclusion and the unidentifiable-name
// exclusion below. All live
// at the PARSE layer so they hold for every libex mode - create, --enrich,
// --recordings-only - and all are applied through refuseLibexCredits, which the
// bounded-subset selector (selectLibexRow) calls too. The one exception is a
// --copies-of row, which takes only the rules that say the listing is not the
// anchor's production - an AI voice, a platform account, a placeholder narrator
// (refuseLibexCopyCredits): a new rule of that kind belongs there as well.
// A row the importer will refuse must never be selected into a tranche as if
// it were importable: it
// would inflate the selection report and, worse, claim a series position slot a
// genuinely importable sibling row could have completed.

// creditRefusal is one credit-side refusal, in the two vocabularies its two
// consumers need: the parse layer's warning class (plus the clause its per-row
// line prints) and the selector's exclusion reason. They travel on one value so
// a further credit rule is named for both consumers or for neither.
type creditRefusal struct {
	class  libexWarnClass
	reason refusal // the rule it is refused under (refusalcodes.go)
	name   string  // the credit that earned the refusal
	detail string  // the middle clause of the parse layer's per-row line
}

// label is what an aggregated warning names as an example of this refusal. For
// the AI and junk-credit rules it is the row (its ASIN): the vocabulary is
// settled, and the row is
// what an operator goes and looks at. For the unidentifiable-name rule the NAME
// is the evidence - the fix is upstream in Slugify, not in any one row - so the
// line carries both, the same reason reportUnnamedCredits names its examples.
func (r creditRefusal) label(asin string) string {
	switch r.class {
	case warnUnnamedCredit, warnListCredit, warnPlaceholderCredit:
		return asin + " " + strconv.Quote(r.name)
	}
	return asin
}

// refuseLibexCredits applies the credit-side row refusals in order and reports
// the first one the row earns.
func refuseLibexCredits(authors, narrators []string) (creditRefusal, bool) {
	// The list rule reads the ESCAPED names (it has to tell an entity's ';' from
	// a separator) and the unidentifiable-name rule decodes for itself
	// (creditIdentifies); the vocabulary rules judge the name as the import will
	// read it, or an escaped spelling of an AI voice or a placeholder would be
	// selected here and refused by runBooks' own gate after the decode.
	decAuthors, decNarrators := decodeNames(authors), decodeNames(narrators)
	if r, refused := aiCreditRefusal(decAuthors, decNarrators); refused {
		return r, true
	}
	if r, refused := junkCreditRefusal(decAuthors, decNarrators); refused {
		return r, true
	}
	if name, isList := firstListCredit(authors, narrators); isList {
		return creditRefusal{
			class:  warnListCredit,
			reason: reasonListCredit,
			name:   name,
			detail: fmt.Sprintf("credit %q is a semicolon-joined list of people, not one person", name),
		}, true
	}
	if r, refused := placeholderCreditRefusal(decAuthors, decNarrators); refused {
		return r, true
	}
	if name, unnamed := firstUnnamedCredit(authors, narrators); unnamed {
		return creditRefusal{
			class:  warnUnnamedCredit,
			reason: reasonUnnamedCredit,
			name:   name,
			detail: fmt.Sprintf("credit %q does not identify a person", name),
		}, true
	}
	return creditRefusal{}, false
}

// refuseLibexCopyCredits is refuseLibexCredits for a --copies-of row: only the
// rules that say the LISTING is not the anchor's production (why: copies.go's
// header). An AI voice is another production; a platform account marks a
// developer or test listing; a placeholder NARRATOR is a cast not yet booked, so
// whose performance the listing will carry is still open. A placeholder author
// says nothing about the production and is not asked.
func refuseLibexCopyCredits(authors, narrators []string) (creditRefusal, bool) {
	decAuthors, decNarrators := decodeNames(authors), decodeNames(narrators)
	if r, refused := aiCreditRefusal(decAuthors, decNarrators); refused {
		return r, true
	}
	if r, refused := junkCreditRefusal(decAuthors, decNarrators); refused {
		return r, true
	}
	return placeholderCreditRefusal(nil, decNarrators)
}

// junkCreditRefusal is the platform-account rule of refuseLibexCredits over
// DECODED names.
func junkCreditRefusal(authors, narrators []string) (creditRefusal, bool) {
	name, junk := firstJunkCredit(authors, narrators)
	if !junk {
		return creditRefusal{}, false
	}
	return creditRefusal{
		class:  warnJunkCredit,
		reason: reasonJunkCredit,
		name:   name,
		detail: fmt.Sprintf("credit %q is a platform account, not a person", name),
	}, true
}

// placeholderCreditRefusal is the placeholder rule of refuseLibexCredits over
// DECODED names.
func placeholderCreditRefusal(authors, narrators []string) (creditRefusal, bool) {
	name, placeholder := firstPlaceholderCredit(authors, narrators)
	if !placeholder {
		return creditRefusal{}, false
	}
	return creditRefusal{
		class:  warnPlaceholderCredit,
		reason: reasonPlaceholder,
		name:   name,
		detail: fmt.Sprintf("credit %q is a cast placeholder, not a person", name),
	}, true
}

// aiCreditRefusal is the AI rule of refuseLibexCredits over DECODED names.
func aiCreditRefusal(authors, narrators []string) (creditRefusal, bool) {
	role, name, why, isAI := firstAICredit(authors, narrators)
	if !isAI {
		return creditRefusal{}, false
	}
	return creditRefusal{
		class:  warnAINarrator,
		reason: reasonAINarrator,
		name:   name,
		detail: fmt.Sprintf("%s %q is %s", role, name, why),
	}, true
}

// ---------------------------------------------------------------------------
// Unidentifiable-credit exclusion
//
// A person's identity in this catalogue is their SLUG, and Slugify keeps only
// ASCII letters and digits (accented Latin folds onto its base letter). A name
// written entirely in a script that has no such folding - Korean, Cyrillic,
// Chinese, Japanese, Greek, Arabic - therefore slugs away to nothing, and
// personSlug substitutes the shared catch-all "person" record for it.
//
// On a bulk libex seed that catch-all is not a gap, it is a falsehood at scale:
// the first wave's dry run produced 6,633 empty-slug warnings, which would have
// made ONE person record the credited author or narrator of thousands of
// unrelated books. Measured over the 142,550-row seed selection, 2,075 rows
// (1.5%) carry at least one such credit, across 417 distinct names - mostly
// Japanese and Arabic authors, several of them prolific (328 rows credit one
// Arabic author alone). Refusing the row is the honest outcome - the book is simply
// absent, which is true, rather than present with an invented shared author,
// which is not - and it is cheap to reverse: when Slugify learns to transliterate
// (or the model grows a non-slug identity), the refused rows can be re-imported
// from the same dump.
//
// The refusal is WHOLE-ROW and covers BOTH credit lists. A row is one book: its
// author list and its narrator list are equally load-bearing facts, and importing
// a book while silently dropping one of its narrators would record a production
// that never existed.
//
// The WHOLE-ROW refusal is DELIBERATELY LIBEX-ONLY. The other importers
// (openaudible.go, libation.go, audiosilobooks.go) read a USER's own library: a
// user who owns a Korean audiobook wants it in their catalogue, and refusing
// their book to keep a shared database tidy would be the wrong trade. They
// never credit the catch-all either (meta#2778): the book is imported with the
// credit left off and the credit reported as not recorded, reason unsluggable,
// and a book left with no individual author or no narrator is skipped
// (internal/importer/unrecorded.go).
//
// There is no SQL twin of this rule in scripts/libex-export-rows.sql, unlike the
// AI-narration vocabulary. Slugify's behaviour is Unicode folding in Go, not a
// name list, and re-spelling it in SQL would be a second implementation that
// could disagree with the first. The export SQL stays the AI rule's belt and
// braces only.

// firstUnnamedCredit reports whether ANY credit in the row's author or narrator
// list fails to resolve to a person identity of its own, naming the first one it
// finds (for the warning, in the source's own spelling).
func firstUnnamedCredit(authors, narrators []string) (name string, unnamed bool) {
	for _, list := range [][]string{authors, narrators} {
		for _, n := range list {
			if !creditIdentifies(n) {
				return n, true
			}
		}
	}
	return "", false
}

// creditIdentifies reports whether one source credit name resolves to a person
// of its own. The name goes through sourceCredits and personSlug - the exact
// pair the import itself uses - rather than straight to Slugify, so the judgment
// is made on the CLEANED name that would become the record: "Created by 田中"
// slugs to a non-empty "created-by" raw, and to nothing at all once the prefix
// credit is stripped, which is the form that matters.
//
// A name that is only whitespace identifies nobody but conflates nobody either:
// sourceCredits drops it outright, so no record is created and the row is not
// refused for it (an absent author is addBook's rule to enforce, for every
// source).
func creditIdentifies(name string) bool {
	// Judged DECODED, as the import will read it: an escaped Cyrillic name
	// ("&#1040;&#1085;&#1085;&#1072;") slugs to its digits, and only its decoded
	// form reveals the name that would fall back to the catch-all.
	return !anyUnsluggedCredit(sourceCredits([]string{DecodeHTMLEntities(name)}, "", creditCensus{}))
}

// anyUnsluggedCredit reports whether any credit's name slugs to nothing, i.e.
// resolves to the catch-all person.
func anyUnsluggedCredit(credits []credit) bool {
	for _, c := range credits {
		if _, fellBack := personSlug(c.name); fellBack {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// AI-narration exclusion (from THIS source)
//
// A synthetic voice is not a person, and naming one in a credit list used to
// mint a person record for a text-to-speech engine - the full-dump
// recordings-only run really did create eleven "ai-voice-*" people before this
// vocabulary existed. That is the harm the rule exists to prevent, and the
// vocabulary below is how it is recognized.
//
// The vocabulary is now read TWO WAYS, by tier. From a USER'S OWN LIBRARY an
// AI-narrated book is admitted: the credit folds onto ONE canonical `synthetic`
// person record, so the persona never becomes an identity and the book somebody
// owns is still in the catalogue (internal/importer/synthetic.go). From THIS
// source - the libex bulk mirror - the row is still REFUSED outright, and that
// is the asymmetry the two tiers are for: 145,558 dump rows credit an AI voice,
// and seeding them would make one synthetic record the most prolific narrator in
// the catalogue off nobody's attestation. Nothing below changes for that, nor
// does scripts/libex-export-rows.sql.
//
// The AUTHOR side is refused in both tiers. The decision is about narration.
//
// libex carries an is_vvab ("virtual voice") flag, and scripts/libex-export-rows.sql
// filters on it - but the flag cannot be relied on. Measured over the full
// 1.13M-row dump: 145,558 books credit an AI voice, and is_vvab is FALSE on
// 145,550 of them and true on only 8. The evidence that a production is
// AI-narrated therefore lives in the narrator credit, not in the flag, which is
// why this rule exists at all.
//
// The vocabulary below is EVIDENCE-DRIVEN, measured over that dump, in the same
// spirit as mapping.go's roleQualifiers: every entry is a form the data actually
// contains, and nothing is a guess at what a retailer might emit. That restraint
// is load-bearing here - a substring search for "tts" or a bare "ai"/"ki" token
// matches Watts, Pitts, Ricketts, Ki Hong Lee and Ai-jen Poo, all real people.
// The four shapes below are the only ones that discriminate cleanly.
//
// KEEP IN STEP with the SQL-side list in scripts/libex-export-rows.sql, which
// applies the same four shapes at export time (belt and braces, so a future
// dump is filtered before it ever reaches this parser).

// aiNarratorNames are credits that are WHOLLY an AI-voice label, in every
// localization the dump carries. Matched as a whole name (foldCredit form),
// never as a substring. Counts are credits in the 1.13M-row dump.
var aiNarratorNames = map[string]bool{
	"virtual voice":    true, // 143,559 - English, and the overwhelming majority
	"voz virtual":      true, // 281 - Spanish
	"voix virtuelle":   true, // 171 - French
	"voce virtuale":    true, // 134 - Italian
	"voz sintetica":    true, // 10 - Spanish "synthetic voice" (diacritics folded)
	"voce artificiale": true, // 2 - Italian "artificial voice"
	"virtuelle stimme": true, // 1 - German
	"voz virual":       true, // 1 - a Spanish typo the dump really carries
	"digital voices":   true, // 1 - Loudly, an AI audio publisher
	"eleven labs":      true, // ElevenLabs, a TTS vendor: 2 credits in the catalogue, not the dump
}

// aiNarratorPrefix is the one prefix family: Audible's "AI Voice <persona>"
// credits (236 distinct names, 1,139 credits), including the bare "AI Voice".
// A prefix rather than a set because the persona is free text. The boundary
// check after it is what keeps a hypothetical real name ("Ai Voicu") out.
const aiNarratorPrefix = "ai voice"

// aiNarratorSuffix is the one suffix family: Audible's authorized voice-replica
// program, which credits a synthetic clone of a real narrator as "<that
// narrator>'s voice replica" (2,203 credits, 81 distinct names, 2,202 books in
// the 1.13M-row dump - is_vvab is FALSE on every single one). The person named
// is real, but the credit is not them: it is a model of their voice, and minting
// a person record for it would put "Steve Stewart's Voice Replica" in the
// catalogue beside Steve Stewart.
//
// A suffix rather than a set because the cloned narrator is free text, and 79 of
// the 81 names in the dump end with the phrase. The other two - "Anne Lance
// (Authorized Voice Replica)" and "AI Voice Veda Skye (Authorized Voice
// Replica)" - are already refused by aiNarratorMarkers and aiNarratorPrefix
// respectively, so the three shapes together cover the program exactly.
//
// The boundary check before it is what keeps a hypothetical real surname
// ("Replica") out: the phrase must start a word. The possessive that precedes it
// in the data ("...'s voice replica") ends in an apostrophe-s that foldCredit
// keeps, so the space before "voice" is the boundary that matches. Nothing in
// the dump ending in this phrase is a person: the near neighbours a looser
// "'s voice" rule would eat are "The Captain's Voice" (4 credits), "April's
// Voice" (2) and "Debra Shieber's Voice Talent" (1), all real credits.
const aiNarratorSuffix = "voice replica"

// aiNarratorMarkers are trailing parenthetical (or bracketed) markers that
// declare the credit synthetic: "Santiago (Voz de IA)", "Elise (AI)", "Mar Cabra
// (Réplica de voz autorizada)". Compared as whole markers against this set,
// because the same position also carries perfectly human qualifiers the dump
// shows - "(Skyboat Media)", "(TheVoiceOgre)", "(The Captain's Voice)".
var aiNarratorMarkers = map[string]bool{
	"voz de ia":                 true, // 500 credits, 33 names - Spanish "AI voice"
	"ai":                        true, // 7
	"replica de voz autorizada": true, // 3 - an authorized synthetic voice replica
	"authorized voice replica":  true, // 2 - the same, in English
	"virtual voice":             true, // 2
	"ki sprecher":               true, // 1 - German "AI narrator"
	"kokoro tts":                true, // 1 - a named TTS engine
}

// aiSystemTokens name a generative-AI SYSTEM rather than a person, and appear in
// the dump as AUTHORS: a book written by a model, credited to the product that
// wrote it. The voice vocabulary above cannot see them - "CLAUDE.AI" is not a
// narration credit and matches none of its three shapes - and gating narrators
// only let one through as an author in a seed wave, minting a person record for
// a language model.
//
// Matched as WORD TOKENS inside the folded credit (see namesAISystem), because
// the dump's spellings are compounds of a real name and a product name ("A.
// ChatGPT", "Sparky From ChatGPT", "Jim Mitchell and Google NotebookLM"), and a
// whole-name set would need one entry per compound.
//
// Every token is measured over the full 1.13M-row dump and every token is a
// PRODUCT name no human carries: across authors AND narrators the list matches 24
// distinct names, all of them AI systems, and zero people. Counts are books.
//
// What is deliberately NOT here matters as much:
//
//   - bare "ai" and bare "claude" - "Ai" is a published poet's mononym and Claude
//     is an ordinary given name (the dump has translators called Claude); only the
//     dotted product spelling "claude.ai" is unambiguous.
//   - bare "gpt" - it would take "Daddy GPT", "Mommy GPT" and "Parents GPT" with
//     it, which are person-shaped pen names rather than a product credited as an
//     author. The versioned product spellings are unambiguous; the bare token is
//     not.
//   - "gemini" and bare "grok" - neither is attested in the dump as a credit at
//     all ("Grok Ai" is), and both are ordinary words a pen name could use.
var aiSystemTokens = []string{
	"chatgpt",    // 1,187 - by far the commonest, incl. "ChatGPT ChatGPT" (1,140)
	"chat gpt",   // 12 - the spaced spelling
	"gpt-5",      // 28
	"gpt-4",      // 5
	"copilot",    // 3 - "Copilot AI", "Copilot Artifical Intelligence" (sic)
	"openai",     // 2
	"open ai",    // 1 - the spaced spelling
	"notebooklm", // 2
	"grok ai",    // 2
	"claude.ai",  // 1
}

// firstAICredit reports whether ANY credit in the row's author or narrator list
// is an AI, naming the first one it finds, which list it came from, and why (both
// for the warning).
//
// ANY rather than "all of them", deliberately. The two rules are
// indistinguishable on the measured narration data - of the 145,558 AI-narrated
// books in the dump, ZERO credit a human alongside the synthetic voice - and on
// the authorship side they diverge on exactly one book, "Jim Mitchell and Google
// NotebookLM". The failure asymmetry picks the rule: refusing a row costs nothing
// (it is counted, reported, and can be added by hand), while admitting one mints
// a person record for a TTS engine or a language model, which is exactly what
// this rule exists to prevent.
//
// BOTH credit lists, and both vocabularies against each. A synthetic voice
// credited as the author is no more a person than one credited as the narrator,
// and the dump proves the model is not tidy about which column its non-people
// land in.
func firstAICredit(authors, narrators []string) (role, name, why string, isAI bool) {
	for _, list := range []struct {
		role  string
		names []string
	}{{"narrator", narrators}, {"author", authors}} {
		for _, n := range list.names {
			if why, ok := AICreditReason(n); ok {
				return list.role, n, why, true
			}
		}
	}
	return "", "", "", false
}

// AICreditReason judges ONE credit name against both AI vocabularies, on the
// name as the source spelled it AND on the cleaned form, and reports which
// vocabulary refused it (phrased for the warning line).
//
// The second look is what a credit QUALIFIER needs: it can hide a trailing
// marker from the parenthetical test ("Elise (AI) - narrator"), and the cleaned
// name is the one that would become the person record. No such form is in the
// dump today; this is the cheap guard against the day one appears.
//
// Exported because internal/issueform asks the same question of a hand
// submission's AUTHOR credits - one typed name at a time, with no row and no
// census - and the two doors must not hold two spellings of one vocabulary.
func AICreditReason(name string) (why string, isAI bool) {
	if why, ok := aiCreditReason(name); ok {
		return why, true
	}
	if cleaned := CleanCreditName(name); cleaned != name {
		if why, ok := aiCreditReason(cleaned); ok {
			return why, true
		}
	}
	return "", false
}

// aiCreditReason judges one credit name against both AI vocabularies and reports
// which one refused it, phrased for the warning line.
func aiCreditReason(name string) (why string, isAI bool) {
	switch {
	case isAINarratorName(name):
		return "an AI voice", true
	case namesAISystem(name):
		return "an AI system, not a person", true
	}
	return "", false
}

// namesAISystemCredit is namesAISystem judged the way firstAICredit judges a
// credit: on the name as the source spelled it AND on the cleaned form, since a
// role qualifier can hide the token from a raw compare and the cleaned name is
// the one that would become the person record. It is namesSyntheticVoice's
// counterpart, and the shared gate asks the two in that order on the narrator
// side - a voice folds, a system refuses.
func namesAISystemCredit(name string) bool {
	if namesAISystem(name) {
		return true
	}
	cleaned := CleanCreditName(name)
	return cleaned != name && namesAISystem(cleaned)
}

// namesAISystem reports whether the credit contains an aiSystemTokens token as a
// whole word. Token containment rather than a whole-name match because the
// product name arrives welded to human text ("Sparky From ChatGPT"); the word
// boundaries are what keep it off a name that merely spells a token inside a
// longer word.
func namesAISystem(name string) bool {
	canon := foldCredit(name)
	if canon == "" {
		return false
	}
	for _, token := range aiSystemTokens {
		if containsToken(canon, token) {
			return true
		}
	}
	return false
}

// containsToken reports whether token occurs in s bounded by non-word runes on
// both sides, where a word rune is a letter or a digit - the same boundary test
// the AI-voice prefix and suffix families use (continuesWord/endsWord), applied
// to both ends.
func containsToken(s, token string) bool {
	for at := 0; ; {
		i := strings.Index(s[at:], token)
		if i < 0 {
			return false
		}
		start := at + i
		end := start + len(token)
		if !endsWord(s[:start]) && !continuesWord(s[end:]) {
			return true
		}
		at = start + 1
	}
}

// isAINarratorName applies the three measured VOICE shapes to one credit name.
func isAINarratorName(name string) bool {
	canon := foldCredit(name)
	if canon == "" {
		return false
	}
	if aiNarratorNames[canon] {
		return true
	}
	if rest, found := strings.CutPrefix(canon, aiNarratorPrefix); found && !continuesWord(rest) {
		return true
	}
	if rest, found := strings.CutSuffix(canon, aiNarratorSuffix); found && !endsWord(rest) {
		return true
	}
	if m := trailingParenRE.FindStringSubmatchIndex(name); m != nil {
		return aiNarratorMarkers[foldCredit(name[m[2]:m[3]])]
	}
	return false
}

// continuesWord reports whether s picks up mid-word - whether the text right
// after the "ai voice" prefix is more of the same word rather than a boundary.
// It is what makes the prefix a WORD prefix: "AI Voice Nina" matches the family,
// a hypothetical "Ai Voicu" does not. An empty remainder is the bare "AI Voice"
// credit, which is a boundary.
func continuesWord(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// endsWord is continuesWord's mirror for the suffix family: whether the text
// right BEFORE "voice replica" ends mid-word rather than at a boundary. It is
// what makes the suffix a WORD suffix: "Steve Stewart's voice replica" matches
// the family, a hypothetical surname "Replica" preceded by nothing but letters
// ("Ivoice Replica") does not. An empty prefix is the bare "voice replica"
// credit, which is a boundary.
func endsWord(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// ---------------------------------------------------------------------------
// List-credit exclusion
//
// A credit name containing a SEMICOLON is not a person, it is a LIST of people
// that the source (or a step before it) joined into one field. Nothing else in
// the credit pipeline can see that: the name slugs cleanly, it names no AI, and
// it identifies "somebody", so it was imported as one person - a Perry Rhodan
// row joined FIFTEEN authors with semicolons and minted a single person record
// whose 100-character slug was cut mid-word.
//
// Splitting the list instead was considered and rejected. The comma-split every
// source shares is deliberately not applied to a structured credit array
// (libexNames: "Alexandre Dumas, pere" is one person), and a row that arrives
// this mangled has already lost the guarantee that its OTHER fields are sound -
// the same Perry Rhodan block carries garbled titles and series claims. Refusing
// the row is the honest outcome, on exactly the terms the AI and
// unidentifiable-name rules use: the book is absent, which is true, rather than
// present with an invented author, which is not.
//
// The separator is a single character rather than a vocabulary, but it is NOT a
// bare substring test, and the difference is measured. The full dump carries 17
// distinct credit names containing ';' and they split cleanly in two:
//
//	10 are real lists   "Roman; Thomas; Michael G.; Dieter; Ulf; Olaf; Kai;
//	                     Madeleine Schleifer; Frick; Rosenberg; Bohn; ..."
//	                    (the 15-author Perry Rhodan credit), "Adrienne Fleming;
//	                    Tor Thom", "Nick; Colleen Sampson; Delany", ...
//	 7 are HTML ENTITIES "Erika B&aacute;lint", "Leo Kni&#382;ka", "Maxine
//	                    Mitchell &amp; Jason Clarke" - real people whose names
//	                    reached the dump HTML-escaped, where the ';' merely
//	                    terminates the entity.
//
// So the entity references are removed before the test. Escaped names are a
// separate defect, fixed by reading the reference (DecodeHTMLEntities, which
// matches references through this same pattern, so the two agree on what one
// is), and refusing them here would hide it behind a rule about something else.
//
// Two of the ten are a person with a STRAY semicolon rather than a list
// ("Morton Levell;", "Dr. Mohamed E;-Reedy", a typo for El-Reedy). Both are
// refused too, deliberately: each is corrupt as it stands and would mint a
// bogus person record, which is the outcome this rule exists to prevent.
//
// ';' is deliberately the ONLY separator refused. '&', '/' and ' und ' all
// occur inside real names and real duo credits.
var htmlEntityRE = regexp.MustCompile(`&(#[0-9]+|#x[0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)

// firstListCredit reports whether ANY credit in the row's author or narrator
// list is a semicolon-joined list of people, naming the first one it finds.
func firstListCredit(authors, narrators []string) (name string, isList bool) {
	for _, list := range [][]string{authors, narrators} {
		for _, n := range list {
			if !strings.Contains(n, ";") {
				continue
			}
			if strings.Contains(htmlEntityRE.ReplaceAllString(n, ""), ";") {
				return n, true
			}
		}
	}
	return "", false
}

// ---------------------------------------------------------------------------
// Placeholder-credit exclusion
//
// A credit can name neither a person nor a collective but a PLACEHOLDER: the
// retailer's "to be announced" standing in for a cast that had not been booked
// when the listing went up. Nothing else refuses them - they slug cleanly, they
// name no AI, and they are not platform accounts - so they imported as people,
// and "to be announced" became the credited narrator of 251 books.
//
// The line this vocabulary draws is between a placeholder and a COLLECTIVE
// credit. A collective names a real (if unnamed) party who really did the work,
// and the project keeps those - it now keeps them under ONE record per
// statement, whatever language the source stated it in (collective.go): "Full
// Cast", "Various", "Anonymous", "Uncredited" and the unknown-identity family
// ("Unknown", the bibliographic "N.N.", "auteur inconnu", "narratore
// sconosciuto") all import, folded onto their canonical record. A placeholder
// names nobody at all, not even a party, and it is the only one of the four
// kinds of nameless credit that is still refused.
//
// Except on a PREORDER (preorder.go): there a placeholder NARRATOR states what a
// narrator-less preorder records, a cast not booked yet, so the parse doors
// leave it off (dropPreorderPlaceholders) and the row is catalogued with no
// narrator. A placeholder author, and any placeholder on a released row, still
// refuses the row.
//
// So this list is now exactly ONE family, and it is the one that clears the
// "cannot be a person, a group, or an unnamed party under any reading" bar: the
// TBD forms, which are an administrative state rather than a credit at all. The
// plural-cast forms this list used to carry ("various narrators", "narratori
// vari", "diverse sprecher", "elenco" and friends) were refusing rows for
// stating something true, and they moved to the normalization table.
//
// Deliberately NOT included, and each is a judgment call worth restating:
//
//   - every collective and unknown-identity form. See collective.go, which owns
//     that question now; nothing about a credit's language belongs here.
//   - "Test Narrator", "Test", "RocQET QA" and friends, for the reason
//     junkCreditNames already records: they read as placeholders but are not
//     provably accounts, and their measured neighbours are real people. (The
//     "Test" rows are fixture BOOKS, so the book is what is fake, not the
//     credit - a different rule's job if one is ever wanted.)
//
// The entries and their counts (books over the full dump) live in
// internal/creditvocab, which pkg/model's IsGenericCredit reads too.
var placeholderCreditNames = creditvocab.Placeholders

// placeholderCreditPhrases are the two MULTI-WORD placeholder statements,
// matched as a whole word-bounded phrase anywhere in the folded credit rather
// than as the whole name. A booking placeholder does not always arrive alone:
// the dump welds an imprint onto it ("To Be Confirmed Atria", "To Be Confirmed
// Gallery", "To Be Confirmed Avid Reader Press", "To Be Confirmed Simon &
// Schuster [UK]"), a studio ("To Be Confirmed Audio"), or the ROLE the booking
// is for, on either side ("Author to be Announced", "Holt Author To Be
// Announced", "BFYR Author to Be Confirmed", "Tor May 2027 Author to Be
// Announced"). Measured over the full dump: 10 distinct names, 16 credits, 15
// books beyond what the whole-name table already refuses - and every one of the
// ten is a placeholder. Zero real names are caught, which is what a three-word
// English imperative phrase buys: no person and no house is named "to be
// announced" with something else attached.
//
// The ABBREVIATIONS in the table above are deliberately NOT generalized this
// way, for the reason collective.go states about "div." - an abbreviation is a
// weaker statement than the phrase it stands for, and a short opaque token could
// be part of a real name. "TBA Studios" is a real production company, so a
// bare-token rule would refuse a house the dump simply has not credited yet. The
// three names that leaves importable are measured and small: "Reader tbd 1" (6
// credits), "Kulturplattformen TBA" and "SW TBC" (1 each). Each is a one-line
// addition to the table above if a maintainer wants it; none is worth a rule
// that can fire on a name.
//
// The fourth name that used to be on that list - "TBD TBD" (dump ASIN
// 1488204705) - is now caught, by doubling rather than by widening either
// table. See doubledCreditHalf.
var placeholderCreditPhrases = []string{
	"to be announced",
	"to be confirmed",
}

// isPlaceholderCreditName judges ONE credit name: the whole folded name against
// the table, then the multi-word phrases as word-bounded substrings, then the
// same table again against a DOUBLED name's half.
func isPlaceholderCreditName(name string) bool {
	canon := foldCredit(name)
	if canon == "" {
		return false
	}
	if placeholderCreditNames[canon] {
		return true
	}
	for _, phrase := range placeholderCreditPhrases {
		if containsToken(canon, phrase) {
			return true
		}
	}
	if half, ok := doubledCreditHalf(canon); ok {
		return placeholderCreditNames[half]
	}
	return false
}

// firstPlaceholderCredit reports whether ANY credit in the row's author or
// narrator list is a placeholder rather than a person, naming the first one it
// finds. Like every other credit-side refusal it is whole-row and reads both
// lists. The whole-name half of the judgment is exact - never a substring, so
// the real authors surnamed Cast are untouched.
//
// It judges the RAW name and, when cleaning changes it, the CLEANED name too -
// the shape firstAICredit uses, and the layer gap collective.go's header used to
// record as open. A credit qualifier hides a placeholder from a whole-name
// compare ("To Be Announced - narrator"), and the cleaned form is the name that
// would become the person record, so it is the one that has to be judged.
func firstPlaceholderCredit(authors, narrators []string) (name string, placeholder bool) {
	for _, list := range [][]string{authors, narrators} {
		for _, n := range list {
			if isPlaceholderCredit(n) {
				return n, true
			}
		}
	}
	return "", false
}

// ---------------------------------------------------------------------------
// Junk-credit exclusion
//
// A credit can name neither a person nor a synthetic voice but a PLATFORM
// ACCOUNT - the publishing tool's own test harness, leaking a row into the
// public catalogue. The dump carries exactly one: "acx-dev+gamma4", the
// plus-tagged local part of an ACX developer mailbox, credited as the narrator
// of one book (B0CTW69SVQ, "Psion Gamma (Psion series # 2)", publisher "test
// company", 43 minutes for a full-length novel). It slugs cleanly, so
// firstUnnamedCredit does not catch it, and it is not synthetic, so the AI rule
// does not either - it simply is not a person, and importing it minted
// "acx-dev-gamma4" as a narrator of record.
//
// The vocabulary is EXACT NAMES, held to the same evidence bar as
// aiNarratorNames (which itself carries four count-1 entries): a name goes in
// only when it cannot be a person under any reading. A pattern rule was measured
// and rejected - "acx" matches this one narrator credit and zero author credits
// in 1.13M rows, so there is no acx-dev FAMILY to generalize over, and the
// email-plus-tag shape `^[\w.-]+\+[\w.-]+$` also matches "I+Everything", a real
// publisher name. Deliberately NOT included, though the same suspicion applies:
// "Test Narrator" (12 credits), "RocQET QA" (7), "Test" (3), "Test Test" (2),
// "Tom Test" (2), "Test Author" (1), "Scott Russell Test" (1). Those read as
// placeholders but are not provably accounts, and their neighbours in the same
// measurement are unmistakably real people - "Tim Sample" (10), "Dev J. Haldar"
// (19), "Kate Sample" (5), "Dev Joshi" (4) - so a token rule over test/dev/QA/
// sample would eat narrators who exist. If one of those names is ever confirmed
// junk it is a one-line addition here.
//
// Like the AI rule, the refusal is WHOLE-ROW and covers BOTH credit lists (a
// test account can be credited as the author just as easily), and it lives at
// the parse layer so every libex mode inherits it.
var junkCreditNames = map[string]bool{
	"acx-dev+gamma4": true, // 1 credit, 1 book - an ACX developer mailbox
}

// firstJunkCredit reports whether ANY credit in the row's author or narrator
// list is a known platform account, naming the first one it finds.
func firstJunkCredit(authors, narrators []string) (name string, junk bool) {
	for _, list := range [][]string{authors, narrators} {
		for _, n := range list {
			if junkCreditNames[foldCredit(n)] {
				return n, true
			}
		}
	}
	return "", false
}

// foldCredit is the canonical comparison form for a credit STRING - a name, a
// trailing marker, or a vocabulary key: lowercased, diacritics folded away, and collapsed to single
// spaces. Folding the diacritics is what lets one entry cover every spelling of
// "Voz sintética" / "Réplica de voz autorizada" a source may emit - precomposed
// (NFC), decomposed (NFD, which a Mac-side exporter really does produce), or
// typed without the accent - the same problem stripRoleQualifier solves for its
// role list. Note the SQL half of this rule (scripts/libex-export-rows.sql)
// compares the literal accented spellings instead, which is why the Go rule is
// the backstop rather than a duplicate. It is shared with the studio-tail rule
// (studiotail.go), which compares its own vocabulary in exactly this form.
func foldCredit(s string) string {
	decomposed := norm.NFD.String(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if model.IsCombiningMark(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
