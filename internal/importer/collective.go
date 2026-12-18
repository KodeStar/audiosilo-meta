package importer

import "github.com/kodestar/audiosilo-meta/internal/creditvocab"

// ---------------------------------------------------------------------------
// Collective and placeholder credits
//
// A credit that names no individual is one of exactly four things, and which one
// is decided by what the credit STATES, never by the language it states it in:
//
//  1. a COLLECTIVE statement - "a full cast performed this", "several
//     contributors wrote this". That is a fact about the production, and it is
//     the same fact in English, French, German, Italian and Spanish.
//  2. an UNKNOWN-IDENTITY statement - "who wrote this is not known": the
//     bibliographic "N.N." (nomen nescio) and its translations.
//  3. a BOOKING PLACEHOLDER - the retailer's "to be announced", standing in for
//     a cast that had not been booked when the listing went up.
//  4. a BRANDED ENSEMBLE - a named troupe (The Colonial Radio Players, Museum
//     Audiobooks cast, Das Schauspiel-Ensemble vom Landestheater Detmold,
//     Linguistics Team). A real group with a real name.
//
// Only the third names nobody at all, and it is the only one still REFUSED
// (placeholderCreditNames + placeholderCreditPhrases, libex.go).
//
// The two tables are NOT interchangeable, and a maintainer adding an entry has
// to know which layer they are adding it to: placeholderCreditNames sits at the
// libex parse layer and refuses the whole ROW; this table sits at the tail of
// the cleaning fixpoint, in every importer, and rewrites the CREDIT. The layer
// gap this comment used to record as open - "To Be Announced - narrator" was
// hidden from a raw compare by its qualifier - is closed: the placeholder
// refusal now judges the raw name AND the cleaned one (the shape firstAICredit
// uses), and carries a phrase tier for the forms that arrive with an imprint or
// a studio welded on ("To Be Confirmed Audio"). That was the fix, not moving
// entries between the tables.
//
// The first two name a real party that
// simply is not one identifiable human, and a work needs at least one author, so
// the books carrying them need a record to point at. What they must not need is
// one record per language: the catalogue had minted "autori vari", "divers
// auteurs", "narratore sconosciuto", "N. N." and a dozen more, each a separate
// person of record stating the same thing as an English canonical already on
// disk. This table folds every measured spelling of one statement onto ONE
// canonical record - full-cast, various, anonymous, uncredited, unknown - so the
// statement has one address instead of one address per translator.
//
// The fourth is a person-side record like any other and this table never touches
// it. That is what the matching rule is: the comparison is the WHOLE cleaned
// credit name, exactly, never a pattern and never a substring. "Museum
// Audiobooks cast", "the Full Cast Family" and "ZacharyWebber & full cast" all
// contain the words a pattern rule would fire on, and every one of them is a
// branded ensemble that keeps its own record. So do the people: P.C. Cast,
// Kristin Cast, Jayne Castle, Rainer Castor, Devon Sorvari.
//
// The vocabulary is evidence-driven in the same way as the AI, junk and
// placeholder lists. The count on each entry is credits over the full 1.13M-book
// libex dump, counted across BOTH credit lists - an anthology is as likely to
// state "Various" as its author as a dramatization is to state "Full Cast" as
// its narrator, and the dump does both.
//
// Two ABBREVIATIONS were added on a later, separate maintainer decision, and
// they carry their evidence here rather than only on their table lines: an
// abbreviation is a weaker statement than the word it stands for, because a
// short opaque string could in principle be somebody's actual name. Both were
// checked against the dump before they were folded.
//
//   - "div." (2,096 credits), the German and Scandinavian bibliographic
//     abbreviation of "diverse", and the largest single fold in this table.
//     Nobody real is credited as it: all four author records and all three
//     narrator records spelled this way carry no description, no image, no
//     website and no Wikipedia entry, and the one that carries an Audible
//     author-page ASIN (B0045B438K) is the only name at that ASIN, so it is not
//     a real author's page borrowed by an anthology. The books are anthologies,
//     language courses, devotionals and magazine issues - German (1,642),
//     Swedish (267), English (94), Italian (40), Danish (17) - and where "div."
//     is co-credited it sits beside the named contributors of a collection
//     ("div. | Brüder Grimm | Johann Wolfgang Goethe | Wilhelm Busch"), which is
//     the "diverse" reading exactly.
//   - the bare "div" (5 credits) is the SAME statement rather than a second
//     decision, and it is the abbreviation missing its final period, exactly as
//     "n.n" is to "n.n." below. All five credits are Spotlight Verlag German
//     magazine issues; one of them credits "div" as its author and "div." as its
//     narrator, and another pairs "div" with the already-folded "diverse
//     diverse". Measuring it separately and finding one statement is why it
//     folds here instead of staying an exclusion.
//   - "anonymus" (16 credits), the Latin/German spelling of the anonymity
//     convention. Every credit is a folk-tale collection, a medieval text or the
//     German edition of the "Anonymous" White House book - the
//     anonymous-authorship convention this table already folds in five other
//     spellings.
//
// Four file-tag stand-ins were added on a later maintainer decision (#3193),
// measured through libex's search on 2026-12-18 (exact whole-name credits; the
// search is not the dump, so these counts are books it returned, not dump
// totals) and against the catalogue:
//
//   - "multiple narrators" (48 books) folds onto Various: it is the twin of
//     "various narrators", and it is co-credited beside the named readers of an
//     ensemble reading ("Multiple Narrators | Laurence Kennedy | Maggie Mash" on
//     Ann Granger's mysteries), the "diverse" reading exactly. The catalogue's
//     one record of it ("multiple-narrators", 8 recordings) was merged onto
//     `various` by an asserted merge-people in internal/audit/reviewed.json, so
//     the catalogue stays clean.
//   - "various readers" (1 book, B00D3OK9B0, beside its three named readers)
//     folds onto Various for the same reason; the catalogue holds no record of it.
//   - "multiple readers" (1 book, B002VA9PJY, Michael Moore's Will They Ever
//     Trust Us Again?, its only reader credit) is the same statement again and
//     folds onto Various. The catalogue's one record of it ("multiple-readers",
//     1 recording) was merged onto `various` the same way.
//   - "unknown author" (4 in the dump, 7 books in the search: The Book of
//     Jasher, Cinderella, a Beeton miscellany) folds onto Unknown. Unlike
//     "anonymous guest" below it is no person declining a name: it says who
//     wrote the text is not known, Unknown's statement. No record of it exists.
//
// Deliberately NOT folded, each a judgment call worth restating:
//
//   - "n.n. n.n." (7), the bare "divers" (6), "unbekannt" (1), "desconocido"
//     (1), and the QUALIFIED form "anonymous guest" (5). The first four are
//     further spellings of statements this list already holds and were not in
//     the measured proposal; the qualified form is a different claim - "an
//     anonymous guest" is a person the publisher declined to name on one book,
//     not the anonymous-authorship convention. Both are one-line additions if a
//     maintainer wants them.
//   - the German "anonym", which the approved proposal listed but the dump does
//     not carry at all (0 credits). Every entry below is a form the dump really
//     contains, and a zero-count entry would invert exactly the evidence bar the
//     neighbouring vocabularies state - the rule earns its lines by measurement,
//     not by completing a paradigm.
//
// Which CANONICAL a variant folds onto is decided by the statement, never by the
// variant's language. That is why the German "diverse Sprecher" sits with
// Various rather than with Full Cast: it is the word-for-word twin of "various
// narrators", "varios narradores", "narratori vari" and "divers narrateurs", and
// letting one of five translations land somewhere else is the very failure this
// table exists to end.
//
// The fold is LIVE and the catalogue is CLEAN. The twin migration this table
// once had to be ordered ahead of has landed, so no variant record remains on
// disk: an incoming credit is folded here, and the canonical it names is the
// record the tree already addresses. That closes the fork risk the interim state
// carried - a work recorded under a variant AUTHOR was addressed by a different
// author set than an incoming row for the same book states, so every pass that
// CREATES could mint a second work rather than match the one on disk.
//
// The tolerance for a variant record that EXISTS is kept anyway, as a safety
// property rather than a description of the tree: a fold creates the canonical
// if it is absent and leaves anything else exactly as it found it, so a variant
// REAPPEARING - a bad merge, a hand edit, a restored old pack - is inert rather
// than a crash or a re-fed twin. TestCollectiveFoldToleratesAnExistingVariantRecord
// is what pins that.
//
// The canonical NAME each variant maps onto is the spelling a NEW record would
// be minted under. All five canonicals now exist in the catalogue, three of them
// spelled lowercase ("anonymous", "uncredited", "unknown") from before this
// table; a record that exists keeps its own name, so the canonical spelling here
// only ever decides how an absent one is created. Every canonical name slugs to its canonical id under
// model.PersonSlug, which is what makes this a fold onto an existing address
// rather than a rename (pinned by TestCollectiveCanonicalsSlugToTheirIDs).

// collectiveCredits is the fold table this header describes. Its entries and
// their counts live in internal/creditvocab, which pkg/model's IsGenericCredit
// reads too; "this table" and "every entry below" above mean that file.
var collectiveCredits = creditvocab.Collective

// canonicalCreditName folds a CLEANED credit name onto the canonical record for
// the statement it makes, and returns every other name exactly as it was given.
//
// It is applied once, at the tail of creditWithRolesSided, which is the single
// point every cleaned credit name in the importer passes through: the import
// pipeline (sourceCredits), the batch credit census (creditCensusesOf) and the
// initials pre-pass (decideInitialsOf) all read their names through it, so
// authors, narrators and role credits are folded by one call in one place.
//
// Folding THERE rather than at getOrCreatePerson is what keeps a variant from
// counting as evidence of its own spelling: the initials census never sees
// "N. N.", so it never decides a surviving spelling for a group no record will
// be created in, and the credit census records the canonical slug the import is
// actually going to write.
//
// It runs AFTER cleaning, never before, so a variant that arrives with a role
// qualifier or doubled ("Autori Vari - traduttore", "Full Cast Full Cast") is
// folded on the name the cleaning rules produced. The roles that qualifier
// stated are untouched: what the fold changes is WHO is credited, not what the
// source said they did.
//
// A SINGLE-WORD statement doubled ("Anonymous Anonymous", "unknown unknown") is
// the one shape the cleaning rules leave standing, because collapsing it would
// mean collapsing "Duran Duran" too - so it is folded here, where the half has
// to be a listed statement before anything happens. See doubledCreditHalf.
func canonicalCreditName(name string) string {
	folded := foldCredit(name)
	if canonical, ok := collectiveCredits[folded]; ok {
		return canonical
	}
	if half, ok := doubledCreditHalf(folded); ok {
		if canonical, ok := collectiveCredits[half]; ok {
			return canonical
		}
	}
	return name
}
