# AudioSilo Meta - package layout and roadmap

Moved verbatim out of CLAUDE.md so it is read on demand instead of loading into
every session. CLAUDE.md keeps a one-line index of these topics.

## Package layout

```
cmd/metacheck|metafmt|metabuild   thin CLIs; logic lives in internal/ (metafmt drives internal/format; metacheck prints advisories to stderr without affecting the exit status, honours internal/audit/reviewed.json's merge rejections through `audit.ReviewedDistinct` - the census line ends "(N reviewed and suppressed)" - and `--advisory-keys <file>` writes every advisory's `check.AdvisoryKey`, sorted, for the pull-request advisory delta; written whatever the tree's problems, never for a load that built no catalogue, since an empty list would make every head advisory read as new). metacheck and metafmt take `--profile all|core|community` - the TREE PROFILE (pack.Profile, PACK-SPEC.md) naming which families the root holds - defaulting to `all` (the whole database in one tree, which is what the fixtures are and what an unqualified "data root" must keep meaning; this repository is `core` since the cutover and its CI says so explicitly rather than by changing the default); metabuild's twin of that flag is `--community <dir>`, a SECOND data root holding the works-community family alone, which makes `-data` the CC0 core and composes the two into ONE artifact (build.Sources -> check.LoadComposed; a root holding no sidecars is a hard error, since the flag ASKS for the layer). Absent, nothing changes - one root, `check.Load`, the same bytes out. metabuild prints advisories to stderr with metacheck's own prefix and census line, exit status unaffected: the position-scale and retired-sidecar-key rules fire for real only where both trees are present - the compose job in check.yml (PR-time) and the release build are where that happens. metabuild's `--previous <artifact>` + `--revised-at <RFC3339>` (each requires the other; `--previous-tag` optionally records the previous release's tag) date every page after the build through internal/revision; without them the page_revisions table stays empty and the artifact is what the data alone builds
cmd/metaserve       thin CLI: the HTTP API server (flag wiring only; `METASERVE_INTAKE_DB` and `METASERVE_INTAKE_TOKEN` read into `serve.Config` beside the webhook secret; `-version` prints the commit the binary was built from, `serve.Revision`, which the image build verifies)
cmd/metaextract     thin CLI: epub -> chapter text + manifest (split), n-gram no-verbatim check (ngram). The TOOL stays here; the PROCESS docs (EXTRACTION.md, EXTRACTION-AUDIO.md, AUTHORING.md) moved to the community repo with the layer they produce, and the three paths here are pointer stubs
cmd/metascan        thin CLI: scan a local audiobook folder -> import JSON (flag wiring only)
cmd/metaimport      thin CLI: ingest an external library export into data/ (openaudible, libation, libex) and the LibriVox mirror's two steps (`librivox fetch --out <snapshot>`, the one command that calls LibriVox - politely, resumably; `librivox import --from <snapshot> --ids <range>`, offline, `--worklist <path>` appending the worklist as NDJSON (`writeLibrivoxWorklist`, one `LibrivoxWorklistEntry` a line, on a dry run too, as `--conflicts`), and its `--regenerate-genres` mode; cmd/metaimport/librivox.go), and `narrations`, the READ-ONLY merged-narration check (`-o <worklist.ndjson>`, `--works`, `--user-library`, `--limit`, `--rows`; internal/importer/narrationcheck.go)
cmd/metaportraits   thin CLI: applies fanart.tv's people-portrait feed (`GET <base>/v3/people/latest?date=<unix>[&cursor=]`, `Api-Key` from `$FANART_API_KEY`; `--from-file` a saved response) to the people family's `portraits` URLs; `--state` keeps the next date and cursor (written only after a successful non-dry run), `--since` overrides it, `--limit-people N` caps a batch at about one pull request, `--dry-run` writes nothing (flag wiring only; logic in internal/portraits)
cmd/metaissue       thin CLI: an issue-form body -> canonical records + a machine-readable verdict (flag wiring only). `--profile` is the tree profile of `--data` (default `all`, this repository) and `--works-db <meta.sqlite>` is the release artifact a root WITHOUT the works family verifies a sidecar's work slug against - required under `--profile community`, and a usage error under a profile that holds works, since the tree is the better answer; `--content-check` hands the add forms a libex client as `issueform.Options.ContentTypes` (the intake workflow passes it), sharing `--libex` and the one client with `--series-lookup`
cmd/metamigrate     thin CLI: the ONE-OFF conversion of a pre-pack file-per-record tree into the pack layout, with the added_at git-history backfill (--out rehearses out of place; logic in internal/migrate)
cmd/metaremediate   thin CLI: the ONE-OFF GraphicAudio part-product repair (dry-run by default; --write applies; logic in internal/remediate)
cmd/metaaudit       thin CLI: the READ-ONLY data-quality audit -> a report directory (`-data data -o <dir>`; flag wiring only, logic in internal/audit over the internal/titlerule primitives)
cmd/metarepair      thin CLI: applies the audit's NON-ADVISORY proposals to data/ (dry-run by default; `--op`/`--subclass`/`--only`/`--limit` select the wave, `-report <dir>` narrows it to a reviewed worklist, `--write` applies, `-o <dir>` writes the apply-report; flag wiring only, logic in internal/repair). It and metaaudit both take `--profile` and MUST be given the same one (metarepair re-runs metaaudit's detectors in process, so a report taken under one reading of the tree and applied under another is the drift the fresh-audit gate exists to prevent); BOTH default to `core` rather than to metacheck's `all` - see the gate section for why the cost of being wrong sets the default. metarepair additionally takes `--community <dir>`, the community checkout's data/ opened READ-ONLY, WITHOUT WHICH EVERY MERGE IS REFUSED (`community-data-required`): the sidecar-collision guard cannot be asked of a tree that does not hold the layer, and inferring "no sidecars" from its absence is what made it blind
cmd/metaredirectmerge thin CLI: the git MERGE DRIVER for data/redirects.json (`%O %A %B %P`), or by hand on a stopped rebase's conflict (`metaredirectmerge data/redirects.json`: reads stages 1-3, writes and stages the merge; only a stage 1 the index does not LIST - an add/add - is an empty base, a listed one that cannot be read is exit 1, and a missing stage 2 or 3 - a modify/delete - is exit 1 naming that side); logic is pkg/redirects.Merge. Writes Render's canonical bytes and prints "merged both sides" (the sweep names a driver's merge by it in a give-up reason; metacheck runs after every rebase); on a conflict exits 5 and leaves %A with git merge-file's markers, or the two whole sides between markers when the lines merge cleanly although the tombstones do not, so an unresolved file can never pass as a table; 1 a version missing, empty or not a table (as a driver, marked the same way: left as ours' valid table it would read as resolved and a `git add` would drop theirs' side), 2 usage. By hand, a relative path is read from the index in its ./ form, so the stage reads, the write and the `git add` all name the same file from any directory. Tested through real rebases with the repo's .gitattributes, the test binary standing in as the driver
cmd/metadiff       thin CLI: the ENTRY-LEVEL summary of the data change between two revisions (`--base`/`--head`, default HEAD~1..HEAD; `--format text|json`; `--max-bytes`, default 180000; flag wiring only, logic in internal/recorddiff). READ-ONLY - it reads git objects and writes to stdout. It exists because the tree is range-packed: a write re-renders and may SPLIT its whole pack, so a raw `git diff` of a 100-work sync tranche is 136 files and tens of thousands of lines of storage churn, and ai-verify.yml - which feeds the diff to a model under a hard input cap - was reading an arbitrary tenth of it. This keys every changed pack's entries by family + slug across the WHOLE tranche at once, so an entry that merely moved between packs cancels out (counted as moved-only, never printed) and what is left is one line per added or removed record plus a structural field diff per modified one
pkg/model           PUBLIC entity structs, the SERIES-POSITION rules (position.go: `ParsePositionRange`, the rule of record `NormalizeSequence`, and `PositionSpan`/`PositionRange`/`SameSlot` over them - here rather than in internal/importer for the same cycle reason as the slug rules, so pkg/check's duplicate-series advisory and every importer-side reader share one slot rule), slug rules (Slugify and PersonSlug live here, the leaf both internal/importer and pkg/check reach - the importer imports check, so the reverse would be a cycle and a second copy would be a contract with two definitions; the importer mints person ids through PersonSlug and pkg/check verifies them through the same call, including the reserved-word variant it composes; `LibrivoxReaderSlug` is the LibriVox reader's disambiguated id, `<PersonSlug(name)>-librivox-<reader id>`, `LibrivoxAuthorSlug`/`LibrivoxUnslugAuthorSlug` its author twins (`<PersonSlug(name)>-librivox-author-<author id>`, `librivox-author-<author id>`, meta#2778), `PersonIDMatches(id, name, readerID, authorID)` the one test both the checker and the correct-data form ask (a record's OWN LibriVox ids, never its `librivox_reader_aliases`/`librivox_author_aliases`, so a slug composed from an alias is refused and the fold of a twin keeps the survivor's slug), and `WantPersonID` the id a refusal suggests (a name that slugs to nothing: its LibriVox-id form, never the catch-all); the BOUNDED SLUG TAIL, `BoundedSlugTail`/`BoundedSlugTailCut`/`WordBoundedSlugTail` in slugtail.go, moved here from internal/importer, which keeps only its exported `BoundedSlugTail` wrapper (its other callers call these directly), so the reader slug is bounded by the call that bounds every other composed slug), the RESERVED SLUGS (reserved.go: the route literals `search`/`latest`/`match`, IsReservedSlug and the one canonical ReservedPersonSlug both the minting and the checking read), and addressing: PackLocation (pack path + entry key [+ recording key], what pack-layout problem reports render). The file-path addressing the old layout needed (Shard, ParseLocation) is gone. THREE places still parse the retired per-record path shape, each its own copy and each for a different reason: internal/issueform (a correction form's `record` field is a reference a submitter types), internal/testpack (fixture addresses read better than family + two map keys), and internal/migrate (the only one that reads it as a STORAGE location, because it is the only thing that still reads the old tree). Also the SOURCE TRUST TIERS (trust.go): the one table ranking sources[] types and the one bulk-mirror-only test the overwrite policy is written in terms of. The credit rule (credit.go): `IsGenericCredit`, the one public question over internal/creditvocab's tables plus the file-tag labels ("Unknown Artist", "GraphicAudio"), for a matcher reading file tags; it compares whole credits, so a named ensemble keeps its identity. The LANGUAGE helpers (language.go: `LanguageWords`, the ONE language-name-to-ISO-639-1 table - the importer's `languageMap` is it, and titlerule's edition reader reads it - `PrimarySubtag`, `ReadLanguage` (a file tag's spelling - a BCP-47 tag, a 639-2 code, an English, LibriVox or own-language name - read as the catalogue's tag, "" for none; works/match's reading, over `LanguageSpellings`, its exported table, and `StripMarks` in slug.go), `SameLanguage` - both known and one primary subtag, the one spelling of "an unknown side is never judged" - and `SeriesLanguage(works []SeriesWork, langOf)` / `SeriesLanguageOf(works, byID)`, a series' DERIVED language as the strict majority of its members' primary subtags, "" on a tie, read by pkg/check's link rules, internal/repair, internal/issueform and internal/audit) and `(*Series).OrderingPrimary` (ordering_of, else the series itself). And the SLUG TOMBSTONE table (redirect.go: model.Redirects - the ONE canonical statement of what it is for and what must hold of it, which every other site points at instead of restating; RedirectKind, whose value is the family AND the route segment; ValidRedirectSlug, the one rule both the writer and the checker ask; Survivor, the one lookup every resolving writer asks). (leaf; also reached through pkg/check's exported Catalog) The LibriVox fields (LICENSING.md's public-domain exception): `Recording.LibrivoxID`/`ArchiveID`/`Links` (`RecordingLinks`), `Chapter.AudioURL`, `Person.LibrivoxReaderID`/`LibrivoxAuthorID`, all omitempty and additive; source type `SourceLibrivox` sits in the bulk-mirror tier beside libex-import.
pkg/canonical       PUBLIC canonical JSON (sorted keys, 2-space, trailing LF); CheckTree/WriteTree walk a tree, and their `...Except` twins take dir-relative paths (a directory subtree or a single file) to leave alone - just paths, since this package knows nothing about families or profiles, and a skipped file is never READ so it can be neither rewritten nor reported
pkg/check           PUBLIC pack-layout load (packcheck.go walks each family's pack listing; a family that is not in the pack layout is ONE loud problem naming metamigrate, and every JSON file the listing does not account for is an unrecognized location - never silence) + schema validation (wrapper schemas load-bearing; $ref reasons preserved via detailed output) + the pack storage invariants (placement, caps + single-entry exemption, bound validity, key/id agreement) + integrity/uniqueness/chapter/series/credit-pair/person-slug (a person's id must BE `model.PersonSlug(name)` - the same call the importer mints it with - so a record minted under an older slug rule cannot sit at an address nothing will probe again, the shape that forked Madeleine L'Engle in two; the two other legal forms are a LibriVox reader's `model.LibrivoxReaderSlug(name, id)` - `martina-librivox-634`, the id a reader takes when another reader id already holds their name's plain slug - and `model.LibrivoxUnslugReaderSlug(name, id)` - `librivox-reader-11294`, the id a reader whose name slugs to nothing takes - each accepted only on a record carrying exactly that `librivox_reader_id` (the second only when the name really slugs to nothing), and their author twins `model.LibrivoxAuthorSlug` (`ralph-scott-librivox-author-16428`) and `model.LibrivoxUnslugAuthorSlug` (`librivox-author-17538`) on a record carrying exactly that `librivox_author_id`; the hint is `model.WantPersonID` (asked over the record's own ids; the alias lists, `checkAliases` in librivox.go, are sorted and each unique against every id and alias of its namespace, the schema's `dependentRequired` requiring the own id beside them; a retired person slug of a LibriVox id form, `model.LibrivoxIDOfSlug`, must point at a record answering to that id, `checkLibrivoxTombstones`, so a fold cannot lose it), and a LibriVox-sourced record whose name slugs to nothing and that carries neither id is told the id it is missing, never `person`, so it is reachable from the record's own facts and moves with Slugify like the plain form; every form is asked through `model.PersonIDMatches`, and the plain slug's holder is deliberately not required to exist, so a merge retiring it cannot turn the reader red)/unslug-fallback (`checkUnslugFallback`: the shared catch-all `person` that `model.PersonSlug` substitutes for a name that slugs to nothing - a record at that id whose name slugs to nothing - and, unless a person really NAMED "Person" holds the id, a work authoring or role-crediting it and a recording keyed on or narrated by it, are refused whatever the source, since one record standing for every such name is a false credit; no writer produces it since meta#2778, and the tree held no catch-all credit when the rule was widened from LibriVox-stated only)/sidecar-uniqueness/reserved-slug (no work, person or series id may BE an API route literal - see the data-model section)/redirects (the tombstone table is read - through the LISTING, like every other file this package reads, so LoadStore's as-of-open walk cannot disagree with a live disk probe - schema-validated, then checked against the assembled catalogue: a source is never a live id, a target always is, no self-redirects, no chains, no reserved literal either side. A schema-rejected document skips those rules rather than reporting a consequence of its own shape, an empty table returns before any id set is built, and the sets it does need are the ones checkIntegrity already built, hoisted into the load)/language links (languages.go is the ONE RULE OF RECORD for the translation_of / ordering / ordering_of rules stated in the data-model section: `LinkFaults(LinkView, kind, id) []LinkFault` answers every fault involving one record - on the links it states AND on links naming it - as CODES (`LinkDead`/`LinkRetired`(+Survivor)/`LinkSelf`/`LinkSameLanguage`/`LinkChain`/`LinkOneHop`/`LinkDuplicateOrdering`/`LinkUnsorted`/`LinkNotSubset`) with a `LinkSeverity`, over an interface (`LinkView`: live/retired lookup, language, both link directions, ordering, members) each door implements over its own state - `NewLinkView` over catalogue id maps (the load, and internal/issueform's base), a one-record overlay (internal/issueform), the staged plan (internal/repair) - and words in its own terms; `checkLanguageLinks` is the load's door, judging each linking record's OWN links so a fault is reported once, against the record stating it. Profile-gated arm by arm (works / series family), so a community root runs none and LoadComposed runs them on its core side; the view is built only when some record carries a link, and a series' derived language is memoized per load. Two advisory classes are appended to advisoryMarkers: `ordering-variant-not-subset` and `series-translation-same-language`)/series advisories (seriesadvisories.go, two more appended classes, both WARN-only: `series-recording-qualifier` - a series whose NAME carries a recording qualifier per `titlerule.StripSeriesRecordingQualifiers` and states neither translation_of nor ordering_of, 189 on the 282,710-work tree at 2026-10-11 - and `duplicate-series` - a series every member of which another series lists at the SAME slot (`model.SameSlot`, the one slot rule), reported against the subset naming the supersets - but a recording-qualified series is never named as the one a PLAIN series duplicates, whatever it holds ("Bodenstein & Kirchhoff" is not a duplicate of its "(gekürzt)" variant) - the same list twice reported once against the recording-qualified side, else against the side `titlerule.SeriesRank` does not keep (the survivor ladder SER-DUP and internal/repair name, so where the qualifier does not decide the advisory never names the series a repair would keep), linked pairs (translation_of either way, one ordering family) excluded. Indexed by work and probed only from each series' first member, never pairwise over 45k series. Floor `duplicateSeriesMinShared` = 2 members, measured: a floor of one reports 341, 142 of them single-work and about half of those one book that really opens two series; two reports 197 (199 before a plain series inside a recording variant stopped being read as the duplicate), nearly all one series twice - a recording variant, a respelling, a translated-title twin - and a minority of sub-series numbered like their parent. The two classes are the census the data repair works through)/series-designation twins (seriesdesignation.go, one more appended class, WARN-only: `series-designation-duplicate-works` - two works in one language whose author lists nest (oneBookReason) and whose titles are one book's title, one wrapped in a DESIGNATION: a listed series at the position the plain work holds ("The Ghost Brigades: Old Man's War Book 2"), a bare or unlisted volume number the PLAIN work holds, a listed series name ("Percy Jackson and the ...", never a bare "and" joining two books), the author's possessive ("Robert Ludlum's"), a genre tag ("A Slow Living LitRPG"), or "&" for "and"; vetoed by a translation link, two listed positions of one series, a stated number at another position, a collection beside a book, no recording pair within 2x, and a reviewed rejection; a pair the identity key or the same slug already joins is its neighbour's finding. It exists because the identity key strips a series name only where the work is LISTED in it, and the decorated twin is the unplaced one; 469 pairs when it landed (2026-11-04, the LibraForge benchmark follow-up)) rules; Result carries Problems (fail) and Warnings (advisory, e.g. a single entry over the 256KB target); an advisory's CLASS is named by the exported `AdvisoryClass` over the one `advisoryMarkers` table `AdvisoryCensus` also counts through, so a consumer grouping advisories (internal/audit files them as its LOADER subclasses) reads the same classification the census prints - and `TestEveryAdvisoryHasAClass` pins that every rule's advisory belongs to one, which is how the pack-storage advisory was found missing from the census (979 of 991 counted). reviewed.go is how the census honours a REVIEW: `LoadOptions{Distinct []ReviewedDistinct}` through `LoadProfileWith` (LoadProfile is it with the zero value, byte-identical), each `ReviewedDistinct` a namespace (works/series/people) and the ids of one "not one record" decision, resolved through the load's own tombstone table, every pair of them withheld from identity-equal-works, normalized-duplicate-works (pairwise, so a member drops out only when it pairs with nobody), duplicate-series and honorific-person-pair - asked LAST in each rule so `Result.Suppressed` counts exactly the PAIRS a review removed (a finding in the two pair classes; a group finding can lose a pair and still be reported for the rest), which `PrintAdvisories(w, Result)` prints at the end of the census line. The decisions are DATA because internal/audit, which holds them, imports this package. The resolution itself is exported, `ResolveDistinct(ds, redirects) DistinctPairs` with `DistinctPairs.Has(kind, a, b)`, so internal/importer's honorific fold refuses exactly the pairs the census withholds. `AdvisoryKey` is an advisory's stable identity for comparing two trees (class, tab, family + entry + message - never the pack file). `IdentityEqualWorks` is exported for the same reason: it is the one restatement of the importer's work-identity rule, drift-guarded on the importer side, and internal/audit's duplicate detector groups by it rather than by an author-set equality that misses the fork the rule exists for - it is now `IdentityAuthorsMatch` (identity.go) with one side read off a work, so a WRITER holding an incoming row asks the same nesting rule without fabricating a record. identity.go is the NORMALIZED WORK IDENTITY index (`WorkIdentity`: `titlerule.IdentityTitleKey` per work, the series name each title is read against - `SeriesNameIn` resolves a series a free text names, over a list narrowed ONCE at build time to the two-significant-word names no other series' fold collides with - and `MatchKey`/`Match` over the one pairwise predicate: language + author nesting + no stated-volume disagreement, which the census asks of two catalogued works and a writer asks of an incoming row; `SameBookInAnyLanguage` is the same predicate minus its language rule - `MatchKey` asked with the work's own title, derivation and author sets and NO language (an unknown language is compatible with every other), minus the work itself - for internal/audit's translation-link candidates alone, so the census and both writers are untouched). linkoverlay.go is the ONE-RECORD overlay a writer changing a single record's links asks the rules over (`LinkOverlay`: a `LinkView` with one record's `LinkRecord` - translation_of, a work's language, a series' ordering/ordering_of - replaced and every inverse corrected, a series' derived language re-read when the overlaid work's language moves; `LinkRecordOf` reads a record's current members; `IntroducedFaults` is the faults the overlay has and its base does not, two faults being the same when every scalar agrees and each related-records list (`Others`, `Works`) is the same SET - nil and empty alike, order aside - so a pre-existing fault a view merely re-spells is never reported as introduced), shared by internal/issueform's correct-data form and internal/audit's T-LINK class so a proposal the audit calls clean is one the form would accept. narration.go is the NARRATION-LANGUAGE PROFILE, the one rule of record for "which language do these narrators record in" (`NewNarrationProfile(cat)` indexes every recording by narrator once; `Of(narrators, excludeWork)` and `OfWork(w)` answer a `NarrationEvidence` - distinct recordings per primary subtag - over the narrators' recordings of every OTHER work, since a misfiled record must not vouch for itself; `Dominant` is the language holding 80% of at least `NarrationMinRecordings` (2) of them, and `Contradicts(lang)` is a dominant language other than lang - mixed or thin evidence contradicts nothing). Only individuals count: a person whose `kind` is not a person (a full cast, a publisher, a synthetic voice) and the shared catch-all `model.UnslugPersonID` record in every language by nature. It is evidence that WITHHOLDS a change, never evidence that sets a language: internal/audit's L-MIX reads it as a veto and as the evidence behind a set-work-language review, and internal/importer's recording relocation (W4.1) is to read the same call about one recording's narrators excluding its work. Measured at landing over the 281,524-work tree: of the 248 minority memberships of non-tie mixed series, 13 are contradicted, 213 corroborated, 11 mixed below 80% (the language-learning titles, a bilingual narrator at 79%) and 11 unknown; of the 244 cross-language recordings, 201 corroborated, 1 contradicted and 42 unknown. ONE index per LOAD, handed out on `Result.Identity`: the census builds it, and internal/issueform's intake gate and internal/importer's create guard probe THAT one rather than rebuilding it (the build cleans every catalogued title, so a second build is seconds spent on an answer that is identical by construction), which is also what makes the three defences unable to disagree about what one book is. That is why this package may import internal/titlerule (legal in-module, as pkg/scan already reaches internal/importer): the alternative was a second spelling of what a decorated title reduces to. `checkNormalizedDuplicateWorks` is the tree CENSUS over it - the advisory class `normalized-duplicate-works`, one line per collision group, DISJOINT from its identity-equal neighbour (a group is reported only when two members' RAW title slugs differ, so one defect is never counted twice; both classes compare the WHOLE title's slug, `model.SlugifyWhole`, never the id-capped one, so long volume titles that differ only past the cap - the Watergate Report volumes, "History of Our Own Times" Vol II/III, the Slave Narratives state volumes - are two titles, #2778) and never a problem; a whole beside the PARTS of a multi-part work (`partsOfAWhole`/`partAndWhole`, advisories.go: LibriVox's "Anna Karenina, Book 1" ... "Book 8" beside "Anna Karenina") is withheld - a part is a member stating a volume that NO series lists and that has a sibling of the same book (language, nested identity authors) stating another volume, and its whole is a member stating nothing whose title is the part's head (`titlerule.VolumeHeadOf`) with nothing left over - so an unreadable marker ("The Odyssey (Βook 06)", a Greek Beta) or a decorated whole still pairs, so a lone "Hammered, Book 3" beside "Hammered" and a retail serial's placed volumes stay findings (#2761); because the fix is a merge no rule may demand. 2,881 groups on the seeded tree at the time it landed, 3,160 once the key's series strip was boundary-anchored (see internal/titlerule); the count is what a repair wave is measured by, and the load costs ~8% more over 279k works (20.6s -> 22.3s) - the CENSUS's price, paid by every load because it is a rule of every load, which is also why `Result.Identity` is a hand-over rather than a lazy accessor: the work has already happened. A consumer that HOLDS the index holds the catalogue alive with it, so the importer takes it for the create mode only and the other two modes release the tree exactly as before; schema-valid entries that fail Go decoding are reported, never silently dropped. ONE walk per load (pack.Listing supplies the file accounting, the layouts and every family's tree; a data root or family root that is not a directory is an error, never an empty family). The PER-PACK work (parse, schema-validate, decode, size) is independent between files, so it runs on a bounded pool of GOMAXPROCS workers (`parallel.go`) while everything cross-record still runs afterwards, single-threaded, over the assembled catalogue - 66s -> 10s over the 133k-work tree. DETERMINISM is a property of the merge, not of the scheduler: a worker fills a `packResult` of its own (its problems, its advisories, its slice of the catalogue, its path index) and the coordinating goroutine merges them in the LISTING's order, so problems, advisories and catalogue order are byte-identical to the sequential walk this replaced, whatever order the workers finished in (`TestParallelLoadIsDeterministic` pins it across repeat runs and GOMAXPROCS 1/2/3/8 - its teeth are the CATALOGUE-order comparison, since `sortProblems` would mask a completion-order merge in the other two sections; the real-tree output was diffed byte-for-byte before and after). `LoadStore(*pack.Store)` is the writers' door in: it validates the tree the store was opened on over the store's own walk, so a validating writer walks the tree once instead of twice. It is AS-OF-OPEN by construction (documented on LoadStore) and it never grows the writer's memory: a pack it reads is released as soon as it has been validated, and the canonical render memo the cap check leaves is released with it - the store re-reads the handful of packs it writes to, which is what it always did. After a Flush the store's walk is stale, so LoadStore takes a fresh one - post-write validation stays a full independent load. LoadStore is parallel TOO: the borrower only ASKS the store's parse cache (`pack.Reader.Cached`, a lookup in two maps that writes to neither) and never fills it, and LoadStore is synchronous in its caller, so the store's own goroutine is blocked for the pool's lifetime and no Read/Drop/Flush can race it - stated on `pack.Reader` and at `check.readPack`, and filling the cache from there would now be a data race as well as the residency mistake it already was. Peak RSS over the real tree rises ~1.2GB -> ~1.6GB (measured 1.19 -> 1.56GB), most of which is GC pacing under a 6.5x allocation rate rather than packs held - a GOMAXPROCS=1 run sits at ~1.6-1.7GB for EITHER binary, and at most one pack file is resident per worker. The one real retention is the per-pack results a family's pool buffers until it drains, since they are merged in listing order and a pack that finished first waits for the packs before it: +8.4% live set, bounded by the largest family, and the price of the determinism above. A panic on a worker is captured and re-raised on the coordinating goroutine (`workerPanic`, carrying the worker's own stack) rather than killing the process - the sequential walk propagated it up `Load`'s stack and pkg/check is public API, so a consumer that recovers around a load still can. pkg/check's real-data test SKIPS under -race (`raceflag.Enabled`, the build-tagged constant internal/raceflag holds once for every real-data test): the fixture suites cover every path of the parallel loader under the detector, the real tree adds data coverage rather than concurrency coverage, and it cost 13 minutes - past Go's 10-minute default. `FieldsOf(kind)` (fields.go) is the field table a record kind's schema declares - every top-level property with its closed vocabulary (`Enum`, or `ItemEnum` for an array), plus its objects' own property names marked `Nested` - read off the entity schemas compiled once per process by the same compiler setup the load uses (`newSchemaCompiler`), so a reader of a kind's fields (internal/issueform's corrections) never parses a schema itself. `LoadProfile` is Load over a root holding only a `pack.Profile`'s families (Load is it with ProfileAll, unchanged byte for byte): the family LOOP and the "not under any of the ... roots" message read the profile, and a CROSS-FAMILY rule whose other side the tree does not hold is SKIPPED, never failed - a community root's sidecars are keyed by core work slugs it cannot see, so `checkIntegrity`'s parent-work arm stands down (the one explicit gate; `checkSidecarPositionScale` needs none - with no works loaded only a stated scale can be judged, which needs nothing from the works family) and the release build over both checkouts asks instead. The redirect rules need no gate: a profile carrying no tombstone table leaves it out of `Listing.Aux`, so there is nothing to read and the file is reported as an unrecognized location like any other. Everything WITHIN a family still runs, which is what makes a community tree checkable standalone. `LoadComposed(coreDir, communityDir)` (compose.go) is where the skipped half DOES run: the load over the two roots the split produces, which is the only place holding the whole database at once. It reads coreDir as ProfileCore and communityDir as ProfileCommunity - not the caller's choice, since a compose of anything else is two databases rather than one - and after both loads runs four cross-tree rules over the pair - TWO of which are compose-only and two of which any ProfileAll load already runs: EXISTENCE (checkIntegrity's sidecar arm: a sidecar keyed by a work the core does not hold is a HARD error naming the pack entry, never a silently dropped contribution - the CC BY-SA layer is the most expensive data here and a quiet omission is worse than a stopped build), REDIRECT RESOLUTION (compose-only: a key naming a slug the core has RETIRED is re-keyed onto the survivor for this build; a core merge lands in one repository and the community re-key sweep in the other, so resolving here is what keeps the window between them from losing a sidecar - build-time only, nothing is written, the sweep is still the fix - and every ride is WARNED under its own advisory class `AdvisoryRetiredSidecarKey`, because a redirect ridden silently becomes a permanent dependency nobody can date; the census count IS the size of the open sweep), COLLISION (compose-only: two sidecars of the SAME KIND resolving onto one work is refused rather than folded - which entry describes the survivor is a human decision, internal/repair's sidecar-member-collision principle; DISJOINT members simply meet on one work, which is what a composed entry IS. The KEEPER is the INCUMBENT - an entry whose key was already the live slug beats every redirect rider, whatever the pack order, or the message tells the operator to fold away the entry that was correctly keyed all along), and the POSITION-SCALE ADVISORY (`checkSidecarPositionScale`, class `mis-scaled-sidecar`, real here and over a community root only for a stated scale, still a WARNING - a partial sidecar is a legitimate contribution and a release must not turn on it. It compares a member's last position with the SMALLEST chapter count among the work's recordings, read through `shapeOf` (trackshape.go): front and back matter (credits, dedication, epigraph, foreword, preface, afterword, acknowledgments, an author's or translator's note) and PART DIVIDERS (a title opening with part/book/volume/act or pt/bk/vol AND its number - digits, a Roman numeral, a number word or an ordinal, "Book First" - and naming no chapter-level unit, singular or plural, or a bare number word alone or before a colon - "Seven: Intersections"; "Book Club Questions" and "Act of War" are chapters) are not chapters, a divider counting only when the recording has more chapter tracks than dividers ("Book 1" .. "Book 24" are the chapters), and the PART COUNT is the dividers, else the distinct parts the chapter titles state ("Part 2 - Chapter 7"). pkg/extract's toc-label structural rule is the near-twin, deliberately not shared: "Part 1 - Chapter 3" and "Act I, Scene 2" are chapter TRACKS. It fires below 0.4 of that count, on 20 chapters or more, over a gradient of at least 3 distinct positions; a member stopping EXACTLY at a recording's part count gets the distinct message "positions match the recording's N parts (<recording>)", the signature of a sidecar numbered per part (the eight community #450 re-authored). A CHARACTERS member is judged against the same entry's recaps, since a reveal is a first appearance and a cast is front-loaded by nature: recaps reaching 0.6 of the chapters (`sidecarScaleVouchFloor`) vouch and the cast is skipped, else the cast is judged alone at 5 distinct reveals (`sidecarScaleCastMinPositions` - three or four is a sequel's returning cast). Measured over the composed tree on 2026-11-03 (core main + community main, before #450): 362 advisories over 316 works -> 81 over 61 (31 characters, 39 recaps and 11 members naming their parts - the eight #450 works' recaps, the five-act Tragedy of Romeo and Juliet and both members of Death Comes for the Archbishop, a novel in nine books); after #450, 349 -> 70, the parts message left on Romeo and Juliet and Death Comes for the Archbishop). A work whose recordings are the odd one out (a file split, study tracks, scene tracks under the ACT scale) states its ruler in the works-community `position_scale` member (`model.PositionScale`: `length` the book's whole length, `unit` from the schema's closed enum, optional `partial`), served as is on `GET /works/{id}` (artifact `position_scales`, schema_version 10) for audiosilo-server to place positions on a recording's tracks, and read by the guide pages for their labels ("through act 3"). No issue form, the same deliberate decision as `description`: a coarse sidecar by form gets this advisory until a PR states its ruler. In the measure it is a RULER, not an exemption and not a review (it never counts as suppressed): the same floor, no minimum list length and no recording needed, so a community-root metacheck reads it too and a composed load drops that pass's findings for its own; `partial` stands the floor down while still stating the book's length. A position past the length is a PROBLEM (`checkPositionScales`), asked again after the compose's re-key because a scale and a member keyed apart meet only there. It is a statement about the members beside it, so a scale cannot make an entry alone (the wrapper's dependentSchemas), metarepair refuses a merge putting it beside the other half's characters or recaps as `sidecar-member-collision` (the other half by the WORK an entry describes, not its key: a scale and a member that already reach one work by two keys, one riding a tombstone, are not a collision), and the intake refuses a sidecar for a work stating a scale, at its own key or a retired one, since the form neither shows the ruler nor asks for it. EVERY RULE RUNS, RED OR NOT: a whole-database load has never let one malformed pack silence its dangling-sidecar reports, so neither does this - one run reports everything it can see. KEYS ARE REWRITTEN ONLY ON A GREEN PASS, so a failed compose hands back the catalogue as the trees really spell it rather than half-resolved. An EMPTY community root is itself a hard error naming the directory (pack.ListProfile tolerates a missing family root by design, so `--community` pointed at the community repo's top level instead of its data/ would otherwise compose clean and ship the artifact with the whole CC BY-SA layer gone); omitting the flag stays the way to build the core alone. Every community-side path is ATTRIBUTED (`communityMarker`, "community: ", applied once to the community load's problems and to its whole path index, so no rule below knows the marker exists) - two paths are spellable by either root and a composed list has to say which checkout a line belongs to; a single-root load's paths are untouched, byte for byte. EQUIVALENCE with a single tree is CONDITIONAL on every key being live: inside a tombstone window the pair is deliberately more permissive than one tree, which refuses a retired key outright. The path index the rules report against is `load`'s, handed back as a second return value rather than parked on Result - it maps every loaded record to its path, and retaining that on every load would cost hundreds of megabytes over the real tree to serve one consumer; the CORE index is dropped outright, since every cross-tree rule reports against a community path. The one hand-written enumeration of the sidecar member KINDS (`sidecarRefs`) sits beside the pathIndex maps it reads, under `TestSidecarRefsCoverEverySidecarKind`, which derives the kinds from the Catalog TYPE so a member added to the model cannot silently escape the rules over it. It is the ONE list every such rule reads: `checkIntegrity`'s parent-work arm, `checkSidecarUniqueness` (grouping by kind purely so the report reads per member), the compose's existence/redirect/collision rules and the empty-community-root refusal all iterate it rather than carrying a per-kind loop. The two deliberate exceptions each say so: `checkSidecarPositionScale` is short one kind because a description carries no position, and LoadComposed's per-kind CARRY-OVER (the assignment moving the community catalogue's sidecar slices onto the composed one) is hand-written because it must be - a kind forgotten there fails no rule and ships an artifact silently missing that whole layer, so it has its own type-derived drift guard, `TestComposeCarriesEverySidecarKind`. `checkLibrivox` (librivox.go): a recording's `librivox_id`, a person's `librivox_reader_id` and their `librivox_author_id` are each unique across the dataset (the two person namespaces apart), and a chapter `audio_url` requires the recording's `librivox_id`
pkg/pack            PUBLIC pack-file storage: family/cap definitions, bound math + binary-search lookup, pack parse/serialize (canonical via pkg/canonical, raw entries, duplicate keys rejected - CheckNoDuplicateKeys is exported because the rule is about any file the project rewrites, not about packs: pkg/redirects and pkg/check ask it for the tombstone table too); `Store.PendingCanonical` is Pending plus each parsed file's canonical-form verdict (its bytes against its own render, judged on the prefetch pool, the render then released through `File.ReleaseMemo`, which keeps the total size so the cap check never renders twice), metafmt --check's one-parse survey, median split + directory split, and the read-through Store (queued-write-first reads; Flush performs due splits, directory splits and bound normalization, and PLANS EVERY FAMILY BEFORE IT WRITES A BYTE, so a refusal leaves the tree exactly as it found it rather than half-rewritten for a human to heal on top of. Two refusals live there: a pack holding an entry that belongs in a LATER pack (ErrMisplacedEntries - its range no longer describes what it holds, so splitting it would mint a bound the later pack already carries; the entries are invisible to every reader either way, so the writer stops and names the entry, and metafmt --write does the relocating, since only the healer's rules may decide what happens to a second copy, and they refuse one that differs), and the two-plans-on-one-path backstop behind it, which names both packs; the same backstop refuses a bound or directory that is no slug, ErrInvalidBound, since a split names its new pack after the entry key at its cut and a key like a/../../x would otherwise be joined into a path outside the data root). survey.go classifies every JSON file under a family root BEFORE bound math sees it, so a misfiled/misnamed/empty/too-deep file is relocatable content (Salvage), never an authoritative bound; Pending covers every structural invariant metacheck enforces (Salvage/Unreadable/Misplaced/Conflicts/Rebinds/Packs/Dirs) and Heal + Flush converges to a metacheck-green, entry-preserving tree in one pass (duplicate slugs are a Conflict: byte-equal copies in canonical form heal, the duplicate dropped and reported; DIFFERING copies are refused - Heal/HealPending return ErrDifferingCopies naming the entry and both files and queue nothing, `Pending.Differing`/`Healable` say so, and metafmt --write plans every family before its formatting pass so the refusal writes nothing; the surviving copy each duplicate is compared with is the one actually held, the bound-correct pack's or the first relocating copy, audiosilo-meta-community#517). The Store is layout-aware PER FAMILY (absent is writable; a family in the retired file-per-record layout fails with ErrLegacyLayout, which is the loud refusal every writer inherits - DetectLayout says pack as soon as ANY file under the root reads as one, so a stray file cannot flip a converted family back). Reading a tree costs ONE walk per run: Listing is that walk (file-to-family partition, per-family layout, per-family tree - Detect/ReadTree without re-walking) and Reader is the writer's parse cache, so a pack the store reads and rewrites is parsed once; a Store keeps both and exposes them (Store.Listing/Store.Reader), and gives both up at Flush - including a FAILED flush, which has at minimum composed the queue into the packs it holds. The listing is as-of-Open and is a reading optimization only: survey re-scans the family root, because what gets relocated, rewritten or deleted has to be decided from the files that are there now. A borrower validating the tree (check.LoadStore) reads the cache but never fills it - retaining every pack for the rest of a run costs hundreds of megabytes to save a handful of re-reads. Store.HealPending is Heal plus the Pending it computed, so metafmt surveys a family once instead of twice. It also owns the tree's FILE ACCOUNTING, which is why RedirectsFile lives here: a listing partitions every JSON file into a family's files, the one recognized non-pack file (data/redirects.json, the slug tombstone table - Listing.Aux, which is also how pkg/check reaches it) or the strays a caller reports, so metacheck's "every file is accounted for" rule stays total instead of gaining an exemption per caller - and nothing here reads or writes that file. profile.go is the TREE PROFILE (`Profile`: ProfileAll/ProfileCore/ProfileCommunity, the family set a root deliberately holds plus whether it carries redirects.json), built for the community-repo split: `Families()` stays the full table and a profile SELECTS from it, the zero value is ProfileAll so every existing caller is unchanged, and a Listing/Store carries the profile it was opened under (List/Open/Detect/OpenFor each gained a `...Profile` twin; check.LoadStore needs none, it takes the store's). It does exactly two things - a family outside the profile stops being a family ROOT, so its files are strays and metacheck's accounting rule reports every one of them (which is what makes a leftover works-community/ in core a red check, for free), and Store.def refuses every read or write addressed to one, so a misdirected write is loud rather than a silent drop into a directory nothing accounts for (`Store.Tree`/`Store.Layout` answer with a VALUE and cannot return that error, so they PANIC with def's own sentence through `mustHold` - a nil *Tree and a LayoutAbsent are both lies about a family whose packs are on disk, and asking a store for a family its root does not hold is a programming error where every neighbouring error describes a state of the DATA; it can never fire under ProfileAll). `Profile.Excluded()` is the SUBTRACTIVE twin of Families - the paths a profile disclaims - for the one pass that walks by path rather than by family (internal/format's canonical formatting). The one shared implementation every reader and writer builds on (see PACK-SPEC.md)
pkg/redirects       PUBLIC slug TOMBSTONE table (data/redirects.json): Load/Parse/Write/Render/Add/Merge over model.Redirects. Render is Write's bytes without the file (the merge driver hands git its result in a temporary file). Merge (merge.go) is the file's THREE-WAY merge, run by cmd/metaredirectmerge as the git merge driver: per namespace the base decides each key exactly as the pack driver's entry rules do (one side's addition kept, one side unchanged takes the other, deleted against an unchanged base stays deleted; one slug sent to two targets, or deleted on one side and retargeted on the other, is a *MergeConflict), and the result starts as ours and takes theirs' changes THROUGH Add (removals first, then additions; one copy plus one Add per incoming change, since rebuilding every tombstone through Add was O(n^2): 2.2 s at 20k entries against 30 ms, and the same table for any chain-free ours, pinned against that slow path by TestMergeMatchesTheSlowPath) - so a chain the two sides make together (a -> b on one, b -> c on the other, each valid alone) collapses to a -> c, b -> c, which is the table the two edits would have produced landing one after the other in either order, and a cycle (a -> b against b -> a) or a slug the table may not hold is refused rather than carried; collapsing rather than refusing is the choice consistent with Add, whose whole job is that collapse, and refusing would stall exactly what successive repair waves produce. Whether a merged target is still a live record is pkg/check's question over the merged tree, which is why the sweep runs metacheck after a driver merge. Parse is Load's second half exported for a reader that already HOLDS the bytes and cannot use the working directory (internal/recorddiff reads the file out of a git revision), so the duplicate-key refusal, the decode and the namespace normalization stay one implementation rather than being spelled a second time wherever the file is read from. Add is the whole reason it is a package rather than a map assignment - it collapses chains in BOTH directions (a target since retired, and the tombstones already pointing at the source), so every entry names a live record directly and a resolver does one lookup; it refuses what it cannot decide (an unknown namespace, a non-slug, a reserved route literal, retargeting an existing tombstone, a target that collapses back onto the source) and is idempotent, so a repair pass can be re-run. It knows the FILE, not the database: whether a source is really retired and a target really exists are pkg/check's rules over the tree the writer produced. Its callers are internal/repair, the duplicate-merge pass this mechanism was built ahead of (every slug a merge retires is tombstoned in the same change, as is a retitle's ALIAS), and internal/issueform, whose title corrections record the same retitle ALIAS; the chain collapse is what keeps the table one hop deep as waves land over each other. internal/remediate's GraphicAudio fold predates it and was not retrofitted (a one-off that has already run)
pkg/extract         PUBLIC epub split (container/OPF/spine/toc -> plain text) + the word-shingle overlap check. Every archive member it reads goes through ONE `readZipFile`, BOUNDED at `maxEntryBytes` (64 MiB decompressed, several times the largest real member - a whole novel in one spine document is under 10MB of XHTML) through an `io.LimitReader` (a member whose header already declares more is refused before it is opened; the header is the attacker's to state, but archive/zip fails any read that runs past it, so an understated size gets a zip error rather than the bytes; that enforcement is unconditional, so no archive/zip input reaches the LimitReader and it is defence in depth): a deflate stream expands ~1000x, so a few-megabyte crafted epub otherwise exhausts memory. Split additionally caps the spine's decompressed TOTAL at `maxBookBytes` (256 MiB), because a spine may list one member many times - a warning, not an error - and each listing is read and written again; it is summed from the DECLARED sizes before anything is written (sound for the reason above), so a refusal leaves the output directory untouched. Either cap refuses the whole epub with `errEntryTooLarge` - the toc included, which is otherwise allowed to be unreadable, since an oversized one is a hostile archive rather than a missing toc; `TestReadZipFileStopsAtTheCap` pins the bound by what a refusal ALLOCATES (for an honest and an understated header; it reads process-wide MemStats, so it never runs in parallel), because a length check alone would still refuse after reading everything. `expressiveFields` is the SOURCE OF TRUTH for which sidecar fields the ngram check scans, keyed by the works-community MEMBER NAME (which is also its schema file's stem, and the key of its per-item array where it has one - a kind with no `itemField`, `description`, is one flat document and contributes only its top-level prose). A BARE record is discriminated by that kind's SCHEMA-REQUIRED keys, never by one suggestive key: a whisper transcript is `{"text": [...]}`, and under a one-key rule that read as an empty description - zero findings, gate passed, prose nobody scanned - which is the silence collectExprs promises never to produce. Inside a PACK the member's KEY names the kind and nothing is re-discriminated at all; either way a declared field present under the wrong JSON type is a loud error rather than a skip. Three drift guards: TestCheckedFieldsMatchSchemas (a capped own-words field the schemas carry must be listed, so a member kind cannot silently pass the no-verbatim gate as text nobody looked at), TestRequiredKeysMatchSchemas (the discriminator IS the schema's own `required`) and TestSidecarDiscriminatorsAreDisjoint (no record can read as two kinds)
pkg/scan            PUBLIC local folder scanner: embedded tags + path/filename heuristics + ffprobe -> the "audiosilo-folder-scan" import doc (per-field provenance, omit-never-guess, tag-evidence collection split)
                    (pkg/* are consumed by the sibling audiosilo-sidecars module as ordinary deps mirroring how audiosilo-server promoted pkg/launcher + pkg/match; pkg/scan still imports internal/importer for its pure normalization helpers, which is legal within-module and does not leak into pkg/scan's exported API)
internal/importer   OpenAudible books.json + Libation export + libex rows -> work/recording/person/series, ASIN-dedup, writes through the pack.Store under `Options.Profile` (the root's TREE PROFILE; zero value ProfileAll, so every existing caller is byte-identical, and it reaches both the store open and the post-write validation - a SCOPED root must never be validated as ProfileAll, which is the one reading under which a leftover family in the wrong repository looks clean. It never narrows what a run WRITES: writeFamilies is still the importer's own answer to that. The two standalone libex modes - libex-select's loadSeriesIndex and libex-fill's LoadCatalogForFill - take a bare dataDir from a CLI with no --profile flag, so there is no profile to thread there and they stay ProfileAll by the same default rule; adding that flag means threading it) (write.go: one works-family composite entry per work, so a recording edit is a read-modify-write of its work's entry; nothing reaches disk until flush; a legacy-layout tree is refused before anything is planned; a create at a slug the store already holds fails loudly rather than overwriting - the guard against a loader-dropped entry being clobbered). added_at is stamped ONLY on the branches that create a record, never on an ASIN merge or enrichment backfill. No chain ever CLAIMS a reserved slug (the API route literals): the work chain marks the reserved base probe-only, the series chain shifts by one (SeriesSlugAt), and person ids come from model.PersonSlug, which composes the reserved variant itself. Nor does any chain claim a RETIRED slug (`tombstone.go`, which states the rule). **Series resolution is AUTHOR-AWARE** (`seriesauthors.go` holds the fit and its measurement, `seriesresolve.go` the resolution): a same-named series is joined only when it FITS the row. SAME-NAMED is one rule, `titlerule.SameSeriesName` (seriesname.go): a shared slug plus one `SeriesNameKey`, which folds case exactly as the EqualFold it replaced did and, where `DecorationKey` reads a bracketed decoration whole, also the bracket style and the spacing touching the brackets - so a row naming "NOMADS Legacy (German Edition)" joins the catalogued "NOMADS Legacy [German Edition]" instead of stepping past it (and past a retired numbered candidate) to found a `-2`, which is how both duplicates #2441 folded arose. A different decoration, punctuation outside the groups, a name that is only its groups, and a decoration in a script the slug cannot write (exact match only - a half-read decoration never agrees) all stay apart. The chain walk (`seriesCandidates`), the batch grouping (`claimGroups`), the full-title pre-pass (`resolveWorkTitles`), the serial pre-pass and the libex position lookup all read it, so libex-select and the intake bot inherit it through the same resolution; the fit below still judges whatever the name reaches. Measured over the tree and the local dump when it landed: 2 catalogued pairs changed (exactly #2441's two), 7 libex series newly reach a catalogue series, 11 of the 66 claims over their rows resolve to the catalogued series instead of founding a `-2` (Dreamer's Throne, Primal Hunter, Syl and Obsidian Order German editions, Hush Hush Portuguese), none is stepped past by the fit, and libex-select's outcome over those rows is unchanged (every one already catalogued). The fit has three values. SHARED: a row author is a member's author, by slug or a spelling of the name (`personForm.same`: the marked initials key, the fold, one edit on a folded name of at least eight letters (`MinPersonEditLen`), an inserted middle name (`MiddleNameVariant` - both exported because internal/audit's series vetoes read the same two rules), and INITIALS standing for the words they begin, every initial consuming one word in order with the surname fixed ("L. Frank Baum" / "Lyman Frank Baum", never "J.F. Holmes" / "John Holmes" or "SJ Bennett" / "Sophia Bennett"); never a pair a reviewed merge-people rejection keeps apart - `importer.PeopleApart`, the planner's `Options.Distinct` resolved once and carried by every form, so "Dr. Alex George" the TV doctor is not the novelist's series' own author although the rungs strip him to "Alex George") - and an author is every spelling of one person at once (a union of the credited slugs, a spelling that matches two groups bridging them), so a person whose records forked into two slugs is one dominant author rather than two minorities. A review is a NEVER-JOIN constraint inside that union (`personGroups`, the series' groups and `authorClusters` alike), since the union is transitive and the review pairwise: a spelling reaching both people of a pair over the rungs ("A. George", with Alex George and Dr. Alex George both present) is a person of its own, in a series' evidence (`groupPeople`, derived in `seriesAuthors.refresh`) and in a batch (`reviewedBridges` is the one policy), and its rows join whichever of the two the series already belongs to, since slug order would give it to the `dr-` side every time; a chain of spellings is refused by what the groups already hold, a co-author of both does not put them in one cluster, and a row shares a group only when nobody in it is someone the review keeps from any author of the row (`seriesAuthors.sharedWith`), so the doctor does not enter the novelist's series through the initial, nor a cluster holding the novelist the doctor's. A row crediting both people of a pair shares neither's group and meets neither's rows in a cluster: rare, and the cost is a sibling series. The fit's title arm asks the same (`keptFromRow`: "Dr. Alex George's Mind Manual" spells the novelist's name, and does not open his series), and two people who would both ANCHOR on one series in one round, a series holding only the spelling of both, leave it to the cluster step, which takes the larger first (`dropReviewedRivals`). Where one author DOMINATES the series (credits three quarters of its members) the shared author must be that one or co-credit a member with them, so a guest who co-wrote one volume cannot open a franchise to their own same-named series. OPEN: fewer than two members crediting an individual (a collective credit is no evidence), no dominant author, the row's title naming one of the series' OWN authors (a dominant one, or one co-credited with it - never an earlier squatter), or a member sharing the row's publisher where that publisher is not a catalogue-wide house (`largeHouses`: at least 100 works and more than 1% of the catalogue's - measured, the refusals that line adds are two thirds squatters, and lowering it further adds refusals only a third of which are; the 100-work floor keeps a small press in a small catalogue a small press). CLOSED otherwise, and a closed series is stepped past like a differently-named holder, so an unrelated author's "Lost Fleet" joins or mints `lost-fleet-2` instead of squatting another author's slots. **The resolution is LANGUAGE-aware too, and language is judged FIRST** (`seriesresolve.go`'s `languageCloses`, asked at the anchor, cluster and founded-series steps before any author fit): a same-named series whose DERIVED language is known and has another primary subtag than the row's is CLOSED to it, whatever its authors say - Hurwitz's English "Last Man Standing" is not a volume of the German "Orphan X", which is his series too - and is stepped past exactly as an author-closed series is (the create path joins or founds the next chain slug, `--existing-series-only` drops the claim, and the warning, drop example and intake note say `<slug> is in another language (<lang>)` through the one `describeStepped`). A catalogued series' language is the SNAPSHOT's, `model.SeriesLanguageOf` over its catalogued members (the one definition pkg/check and internal/build read, computed once in `SeriesAuthorIndex`), so no batch flips it by arriving; a series the batch FOUNDS takes `model.SeriesLanguage` over the books that founded or joined it (`seriesCandidate.language`); and author clusters form WITHIN one language, so one author's German rows claiming an English-catalogued name found ONE German series together and never share it with the English rows of the batch (`TestABatchOfAnotherLanguageFoundsOneSeries`, `TestSeriesLanguageResolutionIsOrderIndependent`). A tie (`""`) and a row of unknown language are never judged (`TestATiedSeriesIsOpenToEveryLanguage`). The row's language reaches the resolution through `SeriesRowFor`'s language argument (the create path's `mapLanguage`, the form's normalized `Language`). Measured over the 915,526-row libex dump against the 281k-work tree when it landed: of the 39,843 claims of the 39,114 new rows naming a catalogue chain, each resolved alone, 1,226 change outcome - every one a join of a series whose derived language is known and not the row's (de->en 570, it->en 129, fr->en 109, es->en 69, it->de 68, en->de 57, ...) and ZERO same-language claims; libex-select refuses 1,590 rows under the new code (121 of them were selected before - German editions into the English "Wicked Husbands", English "Paw Patrol" episodes into the German one - the rest were already refused by a later rule), and 32 same-language rows it used to refuse as `position-claimed` are now selected, because the cross-language row that took their slot first no longer does (the English Tom Thorne and Wicked Husbands volumes). The one measured cost is a catalogued series that is itself misfiled: 9 claims into 3 edition-named series whose members are tagged in another language ("Black Flagged [German Edition]" holding two English works) are refused - the data is what L-MIX repairs, and the rule deliberately reads the members, not the name. Replayed over the trees the September sync tranches ran against (rows rebuilt from the records they wrote), the cross-language memberships they added are all refused - under `--existing-series-only` the claim is dropped, without it the row founds `<slug>-2`: three Italian Petra Delicado volumes (es series), the German Sherlock Holmes and Lucky River Ranch volumes (en), the French Rougon-Macquart one (en) and the English Beyond the Play collection (de); and "Orphan X", which reads today as English Last Man Standing misfiled in a German series, was a three-volume ENGLISH series when that tranche ran - the misfiles were the eleven German volumes the same tranche added, which are now refused while Last Man Standing still joins. **The resolution is QUALIFIER-aware too** (`seriesqualified.go`, languages Phase 6): the chain finds a held series only at its own name's slug, so a respelled qualifier ("Throne of Glass (Deutsche Ausgabe)" beside the held "[German Edition]"), a held edition series renamed to its plain base, and a German row naming the plain "Harry Potter" (closed by language to the English series) all founded a duplicate. `SeriesAuthorIndex` therefore indexes every catalogued series ONCE per snapshot by (base, language facet, ordering facet), read through the one qualifier reader `titlerule.ReadSeriesQualifiers`: the base compared as `SameSeriesName` compares a name, the language the name's edition decoration states or else the DERIVED language (a tie is not indexed), and a VARIANT (`ordering_of`) only under its stated ordering while a non-variant sits under its own (the field, else its name's qualifier) and, only when that is publication order or none, under no ordering too - a chronological or recommended non-variant ("Vorkosigan Saga (chronological)", eight such in the tree) is a reading order whatever its fields say, so an unqualified claim's position never lands in it. A claim asks with its name's base and ordering and its decoration's language, else the row's. Each name group holds ONE candidate list with a precedence TIER - the chain, reached by the claim's own decoration, reached by the row's language (a facet only claims in that language reach), batch-founded - and a cluster joins the first candidate that admits it in tier order; only a candidate the name spells anchors - the chain, or, for a DECORATED name whose chain holds nothing, the series its decoration reaches, looked up before the anchor step so a held edition series renamed off its slug anchors exactly as it did on the chain (`TestARenamedEditionSeriesAnchorsAsTheChainDid`: judged as one cluster instead, a co-credit-linked batch was refused whole in the renamed tree alone) - and what each name group REACHES (its chain plus the index's candidates, `reachOf`) is computed ONCE, before anything is resolved, and handed to both the unit partition and the resolution (the index itself is built lazily, once per snapshot, by the first lookup, and a name with no qualifier whose base it does not hold costs one map lookup), and every tier is judged by the same language closure and `admits` - so chain candidates keep precedence, an outcome the index cannot change is byte-identical, and order independence holds (`TestQualifierReachIsOrderIndependent`). Name groups that can reach a COMMON catalogued series are one RESOLUTION UNIT (`seriesUnits`, `resolveSeriesUnit`): their candidates of one series share one evidence pool and anchoring and author clustering run over the unit's claims together, so a cluster is judged against everything in it that can reach that series - three rows of another author spelling a one-volume series three ways ("Saga [German Edition]", "Saga (Deutsche Ausgabe)", a German "Saga") are refused exactly as three rows under one spelling are (`TestSpellingsDoNotSplitATakeover`, `TestSpellingUnitsAreOrderIndependent`); each group still tries its own chain first and founds on its own chain, a unit of one group runs the very same rules (`TestASpellingAloneResolvesAsInsideAUnit`) over a cheaper path (no shared pools, one cluster evidence read), and libex-select's batch re-check re-resolves whole units, each partitioned again over its surviving claims (a dropped claim's row language can be all that joined two groups). A membership ADDED to a catalogued series whose stored name is not the claim's by the series-name equality (`titlerule.SameSeriesName`, so a case or bracket respell the chain matches is no hidden join, and a claim whose position was taken joins nothing) is named in ONE aggregated run-level note (`SeriesNameJoinsNote`: a count plus `withExamples`' bounded `"<given>" joined <slug> "<stored>"` examples, a note and never a warning; a retired-slug join keeps its tombstone note instead), and the intake form says the same line in its verdict once the membership is added (`noteJoined`, beside `noteRetired`, with its own dedupe set). A candidate the claim does not join is reported as stepped past only when the claim's name spells it (`named`: the chain's, or one its OWN decoration reached - the series the name spells, whatever its stored spelling), never when the row's language reached it. libex-select's pre-filter (`namesACatalogueChain`) also asks whether the index holds the name's base SLUG (no qualifier read for a name with no bracketed group). The importer still never writes `translation_of`/`ordering`/`ordering_of` and keeps a founded name verbatim. **Recording qualifiers never reach resolution**: `makeSeriesRef` cleans every claim through `CleanSeriesName`, which is `titlerule.StripSeriesRecordingQualifiers` (the narrator see-through it began as, widened to abridged/gekürzt/full-cast/dramatized groups and the separator-form narrator credit), so "Harry Potter (Full-Cast Editions)" claims `harry-potter` under the same language, author and slot rules as a plain claim, and the abridgement a cleaned "(abridged)"/"(Unabridged)"/"[gekürzt]" stated is not lost with it: `makeSeriesRef` keeps `titlerule.SeriesAbridgement`'s answer on the claim and `normalizeEditionMarkers` seeds the recording's tri-state from it after the source's own flag and the title marker (`seriesClaimsAbridged`, claims that disagree stating nothing), and `buildQualified` indexes a catalogued recording-variant series under its stripped base - a recording facet that is never a key of its own - so a claim whose chain holds nothing reaches the variant the catalogue already has instead of founding a second series beside it, while a chain holding the plain series wins on tier order (`TestARecordingVariantSeriesIsReachedOnlyAfterThePlainOne`). A row so claimed whose work the series already holds at that slot lands as a recording of it by the ordinary paths - resolveWork, the duplicate guard, `--attach-editions` (`TestAnAbridgedClaimLandsOnTheCataloguedWork` runs both). The tree's own `wintersmith-discworld-novel-35` beside `wintersmith` escapes every identity rule on its AUTHORS, not its title (Paul Kidby, the illustrator, is a plain author with no credit role, so the author sets do not nest); its key already reduces to "wintersmith". Not measured over the libex dump (not available to the change). Measured over the 915,526-row dump against the 281,965-work tree: of 40,832 claims of 40,082 new rows, each resolved alone, 33 change outcome, every one a join where the base founded (or, under `--existing-series-only`, dropped): 20 plain claims joining their own language's edition series (The Sandman, Deep Waters, Oz, Holly Gibney, Sherlock Holmes, Lightlark, Wax & Wayne, Bevilacqua), 12 joining a same-name same-language series held off its name's chain (the series-hijack splits' author-suffixed survivors: How to Survive, Smoke, North Shore Stories) and 1 decorated claim joining a plain-named Portuguese series; ZERO cross-language joins, ZERO variants reached unqualified, ZERO changed or lost targets; libex-select 30,679 -> 30,705 rows (+26, none lost; the resolution units, the decorated-reach anchor and the reading-order narrowing move nothing on the dump). Renaming the 246 linked edition series to their base (Phase 6 decision 2) and replaying gives outcomes identical to head on the uncleaned tree, which is the proof that rename rests on. Evidence counts WORKS, not rows (`nameClaim.work`, `planner.rowWorkKey`: the catalogued work the row merges into when the create path's own `resolveWork` finds one, else the row's cleaned work title and identity authors, so a title's per-region sibling rows and its edition-marked spelling are one member), and a claim that will not be written is none at all (`claimPlaces` asks addBook's admission tests - an ASIN the catalogue holds, an unknown language, no narrator, no author, no title - before anything is planned, and a claim with no usable position is not counted). Resolution is a BATCH SNAPSHOT (`resolveSeriesClaims`, the initials census's discipline): every claim is decided before anything is placed, against the catalogue plus the batch's own rows, so no outcome depends on row order - SHARED candidates are joined first, in rounds each judged against the evidence as the round began; the rest are clustered by shared author and each cluster, largest first, joins the first catalogued candidate or batch-founded series that ADMITS it (`seriesAuthors.admits`: open to the cluster, and no person dominating the merged evidence who did not already own the series - a one-volume series is open to any one row but not to six rows of another author at once, and an earlier squatter's volume does not become the majority by a batch of the squatter's rows), else founds the next free chain slug (`TestSeriesResolutionIsOrderIndependent`, `TestABatchDoesNotTakeOverAnOpenSeries`). A founded series none of whose rows survives planning (the duplicate-identity guard reads the resolved claim, so its drops cannot be foreseen) is never written, and `settleNewSeriesSlugs` re-mints the written ones through `mintSlug` in founding order (the chain index the resolution stored on the target) at finalize, so no gap is left for a later run to fill with a second series of the name; each series' slug note is emitted then, once the slug is final. **`Options.ExistingSeriesOnly` (`metaimport --existing-series-only`, every source) forbids FOUNDING a series**: a claim whose resolved target is not a series the planner already holds - a name nothing carries, a same-named series closed to the row (the `<slug>-2` step), a series another row of the batch would found - is DROPPED before placement (`refusesToFound`, getOrCreateSeries's own create test asked first, so neither the position lookup, the title arbitration's "placed at" line nor the lost-claim count acts on it), with getOrCreateSeries's create branch refusing too as the backstop before `NewSeries` is counted, so `Summary.NewSeries` is 0 by construction. The row itself is untouched: its work, recording and people are written and every claim landing in a catalogued series is placed (a row whose only claim is dropped imports as a work in no series, the ordinary no-series outcome - the importer does not second-guess what the caller selected). Each drop is counted as `Summary.SeriesClaimsDropped` and named in ONE aggregated run-level warning (`"<series name>" (<ASIN>)` examples, `reportDroppedSeriesClaims`). The batch resolution is not changed at all - it still decides every claim from the same snapshot, and the option only declines to carry out a founding - so order independence holds unchanged (`TestExistingSeriesOnlyDropsAClosedSeriesStep` runs both orders). Default off, byte-identical for every other caller. It exists for the series-completion sync bot, which passes it: libex-select keeps a row for ONE catalogued claim, and the row can carry a second, uncatalogued one (libex B0GDJN7NZQ "Chute Libre", French, claims "The Cordell Logan Mysteries" #8 AND "Une Enquête de Cordell Logan" #1), which the import used to found. Enrichment and recordings-only never found a series, so the flag is inert there. Every caller reads that one decision through one `SeriesAuthorIndex` (one catalogue pass, built only when a batch has a series claim, `SeriesAuthorIndex.catalogue`) and one row builder (`SeriesRowFor`): getOrCreateSeries and every claim/placement/enrich path through `seriesFor`; libex-select through an importer PLANNER loaded over the same catalogue (`seriesIndex.p`), so its claims are the importer's own (`planner.batchClaims`, with the kept batch's credit censuses and initials decision) and a selection cannot count a book or a person differently from the import of it (a row whose candidates are all closed is excluded as `catalogue series belongs to other authors`, or as `catalogue series is in another language` - code `series-other-language` - when the language closed any of them; the kept rows are re-resolved as a batch and the per-series cap applied, the two to a FIXPOINT, since a cut can remove the row another's evidence rested on; a row the batch sends to ANOTHER catalogued series of the name follows it there and claims its position in it, and only the resolution units a dropped row claimed into are resolved again); and internal/issueform through `SeriesAuthorIndex.Resolve`. The same-title serial guard keys positions by the RESOLVED target slug (`rowSeriesClaims`), so a retired spelling meets its survivor's, and a row's claim names both its source's and its title's position (`rowPosition`), the title's counting only when the row is the same production as one of the work's recordings (`titleCorroborated`). (Shared pipeline over a typed sourceBook, with disjoint planning modes over it: create, enrich.go's ASIN-matched backfill (with refresh.go's post-release refresh of a preorder-era recording), recordings.go's alternate-narration pass, relocate.go's cross-language move and regenerate.go's genre regeneration; conflicts.go is the optional NDJSON conflict worklist - the durable twin of the contradiction warnings, written where the guard fires and nil unless --conflicts was passed; audiblegenres.json maps Audible genre browse-node ids, category PATHS and names onto the schema's genre enum, drift-guard + golden-anchor tested, and marks the FORMAT nodes (`format` + the derived `format_tree`; see the libex roadmap entry) whose genre counts only when the row maps nothing else; OpenAudible's `genre` ladder is read through the path table and its `duration` "H:MM" is the runtime a current export carries, since it writes no `seconds`). Beside the pure helpers its in-module neighbours have long shared (the slug composers `BoundedSlugTail`/`NumberedSlugAt`/`AuthorSuffixedWorkSlug`/`SeriesSlugAt`/`FreeSeriesSlug` (seriesmint.go: mintSlug's rule for ONE series minted outside a batch - the first chain candidate no series holds and the tombstone table does not retire, "" for a name that slugs to nothing - read by the audit's L-MIX note and internal/repair's split-series), `ToSet`/`SameSet`, `YearOf`, the credit-name cleaning), it exports two RULES OF RECORD, each because a second copy would be a contract with two definitions: `MarkedNameKey` (the initials identity the importer merges spellings on, read by internal/audit) the ASIN-merge guard's own same-production pair `RuntimesCompatible`/`AbridgedConflict` (read by internal/repair, which asks the identical question of two recordings colliding on one key: the boundaries are within-10%-OF-THE-LARGER and absent-reads-as-unabridged, and a second spelling of either got both wrong), the SERIES-POSITION primitive `PositionSpan`/`PositionRange`/`SameSlot` and the long-standing `NormalizeSequence` (position acceptance + canonical spelling, tolerant of the 104 real "1 - 3" range spellings the schema pattern rejects, read by internal/audit and internal/issueform) - thin wrappers now over pkg/model's, where the NormalizeSequence-then-ParsePositionRange two-step (whose ORDER is load-bearing) MOVED so pkg/check could read the one slot rule too; it replaced the five spellings that two-step had grown across internal/audit and internal/repair, and pkg/check's sixth. The edition-marker rule went the other way - it MOVED to internal/titlerule (`HasEditionMarker`/`StripEditionMarkers`, which `cleanWorkTitle` now strips through) when pkg/check and this package both became consumers of the normalized title identity built on it. **dupidentity.go is the CREATE path's duplicate-identity guard**: before a row mints a NEW work its normalized identity (`check.WorkIdentity`, TAKEN off the catalogue load's `Result.Identity` - the one index the intake gate and metacheck's census also read - and only for a create run) is probed against the catalogue AND against the works this run has already written; the key is derived ONCE per row and probed before the row's credits are resolved, so a row whose identity nothing holds costs two map lookups rather than a cleaning pass over its credit names, and a row the create path would CREATE a work for is SKIPPED - "would create" asked of `resolveWork` itself, the one read-only decision both the guard and addBook call (addBook calls it again rather than reusing the guard's walk, on the same read-only author set (`rowWorkAuthorsRO`); a row's author-side people are created only inside `getOrCreateWork`, once the work is decided, for addBook and the --relocate planner alike (callers hand it the raw credits, never a resolved author set): every author of a row that CREATES its work (`rowWorkAuthors`, whose one caller it is), and for a row that ATTACHES to the work the walk found (or a relocation onto an existing destination), for every source alike (meta#2760), only those that work credits (`attachRowAuthors`, unrecorded.go: one it names in its authors or stored credits, `workState.names`, or a role credit onto a work this run created, which `mergeCreatedWorkFacts` then records) - any other author or translator credit is `Summary.UnrecordedCredits` (the CLI's `credits not recorded` list, and on a library-import issue the intake verdict's notes, one line a credit capped at 20 (`issueform.noteUnrecordedCredits`); keyed by the row's ASIN or LibriVox project id, for meta#2752's recording-level credits; reason `unsluggable` for a name that slugs to nothing (any source but libex, which refuses the row: the row's credits are split ONCE where they are read and cached, `rowAuthorCreditSplitIn` / `rowNarratorSplitIn` (`cacheAuthorCredits` in `batchClaimsIn`), so every pre-pass, the work walk and the recordings-only match see the author set the row lands with; a narrator is left off by every source but LibriVox - whose unsluggable reader has an id slug of their own - and reported with roles `[narrator]`; a row the drop leaves with no individual identity author is a `missing-author` skip (and identifies no work in the recordings-only match, `existingWorkAuthors`) and with no narrator a `missing-narrator` skip, each warned with the dropped names and counted on `Summary.SkippedUnsluggable`, which the library-import intake verdict states plainly - needs-human, never the wrong-format headline - while an enrichment row, which lands nothing, counts a dropped role credit into `reportUnnamedCredits`' aggregate warning, meta#2778 - unrecorded.go); an `--attach-editions` attachment (`attachRow`) reports through the same rule, judging its credits only once addRecording landed it, and a relocation only once its recording moved; the act on a person is `getOrCreatePersonIf`, resolution and creation in one call so neither can run on a stale answer) and its person is not created, since a create run never edits a catalogued work's credits and the record would be an orphan (each credit's `PersonExists` is settled after every row is planned, `settleUnrecordedCredits`, since the row's own narrator or a later row's work can create the person)), and both resolve a row's credits through the ONE `resolvePerson` (getOrCreatePerson's decision without its effects, also read by `rowWorkAuthorsRO`, `rowProductionOf` and `workCredits`), so the guard cannot stand aside for a merge the create path does not perform - the reachability test it replaced walked both titles' chains while the create path only retried the full title when a series claim blocked, which is how #2337 created 17 sibling works. `resolveWork` walks the row's own title first and, when that holds no match, the FULL title's chain - as a MERGE target only (`mergeOnlyWalk`: no serial position probes, and only when the bare slug is occupied, `bareSlugOccupied`) unless the series claim blocked the short chain (the long-standing retry, which may create there). A full-title walk is judged by a claim read off the FULL title (`seriesClaim.forTitle`), and the title the row was resolved by is the one the recording's serial guard and the series placement read a stated volume from, so a short-titled export row ("Nightfall", or "Towerbound" at Audible's renumbered position) meets the full-titled record the bulk mirror created for the same production and the ordinary ASIN-merge path decides the recording. On EVERY walk (create, blocked retry, full-title merge, recordings-only) a hit on a candidate the MaxSlugLen cap CUT (`workCandidate.shortened`, set where `model.SlugifyCut`/`boundedSlugTail` really cut) counts only when the work there carries the walked title whole (`titlerule.CompareKeyWhole`, the comparison key without the slug cap): a long retail title loses its volume tail at the cut, so a cut hit with a different title is some other book and the walk steps past it. A skipped row is counted as `Summary.SkippedDuplicateIdentity`, named in one aggregated warning, and written to the `--conflicts` worklist as a `work_identity` row carrying both titles. It skips rather than merging or routing to recordings.go on purpose: a refused row is re-importable and a wrong merge is not, and attaching a recording would assert "this IS that book" on exactly the evidence internal/audit measured five vetoes for. Five vetoes keep it off the shapes a title cannot judge - a row the serial pre-pass suffixed (its siblings collide by construction), a row whose series claim puts the matched work at a DIFFERENT position (`seriesClaim.compatible`, read from the series record), a row whose own TITLE states a volume the catalogue does not positively place the matched work at (`seriesClaim.places`: silence is a veto, not agreement, which is what stopped "Circus of the Dead, Book 2" being refused against the plain "Circus of the Dead" when no series, no membership or no claim could confirm it), a COLLECTION on exactly one side (inherited from `check.WorkIdentity.matches` through `titlerule.SameCollectionStatus` - a boxed set is not the volume it collects), and a key naming SEVERAL works (which cannot say which one the row is, the bare-series-name serial shape). The intake gate applies the last three too, so an intake verdict can never contradict what a re-import would do. Nothing about enrich or recordings-only changes: neither takes the index. **seriespos.go settles WHICH POSITION a claim is placed at**, in two narrow rules measured on the two intakes that prompted them. (1) A MISSING position is filled from the live libex service: a personal library export states the series a file is tagged with and, on those intakes, no part number on 97 of 123 series rows - every one of them a `missing or invalid position` warning and a work left out of its series, over a fact the retailer holds. The lookup is an INTERFACE on `Options.SeriesLookup` (`SeriesPositionLookup`), nil by default, so an offline run and every existing test are byte-identical; `cmd/metaimport` and `cmd/metaissue` pass the real `LibexClient` behind `--series-lookup` (which the intake workflow gives the bot) and a test passes a map. It is USER-LIBRARY CREATE only (the gap belongs to a personal export and only the create path places a work), bounded per run by `SeriesLookupLimit` counting only the rows that NEED a lookup (default 100, libex-fill's `--limit` posture: a free public service), and best-effort throughout - a position is used only when libex names the SAME series by the importer's own test (`titlerule.SameSeriesName`, the series chain walk's own name rule, not a looser one) with a position `NormalizeSequence` accepts, and anything else leaves today's warning exactly as it was. One aggregated note per run says what was filled, and a second says what could not be reached, because a run whose lookups all failed and a run that needed none otherwise land identical records. (2) A position the row's own TITLE contradicts is arbitrated in the TITLE's favour: "Towerbound, Book 6" arrived at `series_position` 8 - Audible's index counts the side stories this catalogue numbers 3.1 and 5.1 - and was placed at 8 until a maintainer moved it. The title is read under `titlerule.WriterPolicy` against the series name the row states, the SAME call on the same two strings dupidentity.go's positive volume test makes, so the two readings of one title cannot disagree; it additionally requires a volume MARKER (`titlerule.HasVolumeMarker`), because `bareSeq` also reads a residual that is nothing but digits and a work titled "1984" would otherwise be placed at position 1984. Every collision rule is untouched - a work the series already lists keeps its entry, a title position another work holds is not free to move into so the source's stands, and a taken source position reaches addToSeries's own warning by the path it always did - and a range/omnibus position is never arbitrated. It applies to EVERY source, libex included, because the rule is about a title contradicting its own source. `Summary.Warnings` is in REPORTING order (`planner.result`), three tiers each in the order raised: the run-level (aggregated) lines, then the CONFLICT lines (a row refused for contradicting a recorded runtime or release date - what the intake verdict's "disagreed ... see the warnings below" note points at), then every other per-row line `bookWarn` raised; a libex CREATE run's per-row parse-layer lines follow the planner's row lines rather than interleaving with them (the bounded modes' aggregated parse lines lead, as run-level lines). `Summary.RunLevelWarnings` says where the first tier ends and `RowWarnings()` is the rest, so a reader showing only the head of a long list - the intake verdict's bound - keeps what a maintainer acts on, and one that wants the row evidence (issueform's "may not match the selected export type" examples, `falloutExamples`) can ask for it **`metaimport libex --relocate` (`relocate.go`) is the cross-language recording pass**: all ASIN rows must agree with the recording's stated language, the old work keeps an own-language recording, and `check.NewNarrationProfile(cat).Of(narrators, oldWork).Contradicts(lang)` vetoes contradictory evidence. It asks the create guard's normalized-identity probe (`check.WorkIdentity` from the load's `Result.Identity`) in the recording's language with the row's author sets first: exactly one same-language match other than the old work IS the destination; two or more refuse with `relocate-ambiguous-home` and sorted `candidates` in the --skipped row; no match falls through to resolveWork and ordinary creation. The guard's collection, stated-volume contradiction and serial pre-pass suffix vetoes still exclude matches. It then moves the raw recording (numbered id on collision), or merges into a same-production sibling through `rawentry.MoveRecording`, shared with repair: identifiers/sources union, absent fields fill from the mover (except `added_at`), and the longer chapter list wins (ties keep the sibling's) with lost values in Notes. Claims never found series; a claimed SameSlot membership on a series deriving the recording's language is re-pointed. Summary carries the three relocation outcomes, re-points and refusal counts; relocation's atomic --skipped worklist retains refused already-catalogued ASINs. Input copies are sorted and all are evidence, including parse-refused copies; repeats move nothing already homed. `internal/rawentry` now owns the unchanged credit-sort and genre-union helpers, with importer wrappers, so relocation can consume its raw unions without a cycle. LIBRIVOX (librivox.go, librivoxmatch.go, librivoxauthors.go, librivoxreviewed.go, librivoxfetch.go, librivoxsnapshot.go, librivoxlang.go, librivoxgenres.go): a tranche reads the snapshot through the manifest's per-page id ranges (`librivoxManifest.PageIDs`, each with its page's byte size, written by the fetcher): a page whose range misses `--ids` and whose size is unchanged is never opened, any other page is decoded, and a decoded page holding an id outside its range reads the snapshot whole; a project with no readable id is warned about and skipped (`readLibrivoxSnapshot`). `RunLibrivox` sets aside a RETIRED project number first (`librivoxRetiredNumber`: no author and a "DO NOT RE-USE PROJECT NUMBER" / "REUSE project number" title, counted on `Summary.LibrivoxRetired`, never listed), then an IN-PROGRESS project (`librivoxInProgress`: totaltimesecs 0, missing or unreadable AND no archive.org item in url_iarchive, `archiveIDOf`; a zero runtime with an archive.org item, id 66, still imports) - it writes nothing for it and, once the catalogue is loaded (`settleLibrivoxInProgress`, so a catalogued one is counted already present instead), lists its id on `Summary.LibrivoxInProgress` (the CLI's `skipped N in-progress projects` line), so a rerun once LibriVox completes it lands it - then turns the snapshot's other projects into sourceBooks for runBooks with `sourceBook.lv` set, which is what switches on the LibriVox rules inside the shared planner - `dedupeByLibrivox` (the project id, never the title or an ASIN) before `dedupeByASIN`, `routeLibrivox` (librivoxmatch.go, meta#2743; in addBook after the admission tests, before the duplicate-identity guard, read-only so a skipped row leaves no person behind; a REVIEWED DECISION answers first: librivoxreviewed.go's embedded librivoxreviewed.json, one `attach` (a named work, tombstones resolved, optional `moves` for a loose spelling's id, a work gone the worklist's `reviewed-work-gone` and another language's `reviewed-other-language`, never the rules) or `own-work` (the ordinary walk with the identity guard standing down, a walk reaching a work that is no home of its text, `ownWorkHomeOf`, the worklist's `reviewed-own-work-taken`) per project with its `title` (a changed key is `reviewed-title-changed`: LibriVox reuses numbers), the worklist's answer as an importer input so a rebuild reaches the same work (`librivoxPlanOrder` plans attach rows last; `keyLibrivoxAuthorVariants` proposes nothing of its own for a decided row, and keys an attach's `moves` for the batch; a row refused before routing warns that it shadows its decision), own-work homes set apart from a duplicate REFUSAL's candidates (`check.SetApart` in `identityMatch` and the intake gate, derived from the recordings by `LibrivoxOwnWorkHomes`, so every source, a later run and the intake gate agree: 102 of the 114 homes share a key with another work, and two candidates would read as ambiguous; `attachFor` and `relocationHomes`, which place a recording, still count them), `Options.LibrivoxReviewed` a test's own table, `Summary.LibrivoxReviewedPlaced` the count, real-data `TestDataLibrivoxReviewedDecisionsHold` the table's STALE check) decides the WORK (its title first stripped of LibriVox's repeat markers by `librivoxTitle`: a trailing "(version N)", "(ver N)", "(ver. N)" or "(Dramatic Reading)", stacked or combined in one parenthetical, or a bare "Version N" after whitespace or a separator (`librivoxBareVersionRE`, the full word only, N of one or two digits), "version" also in its Italian, Spanish and Portuguese spellings (`librivoxVersionWord`), a separator before the marker going with it, end-anchored and repeated, a parenthetical's version number of one or two digits as the bare form's ("(Version 1611)" stays), and a version marker ending a parenthetical that holds something else removed from it alone (`librivoxSharedVersionRE`: "Spring (Barber version 2)" is "Spring (Barber)", "(abridged, version 2)" is "(abridged)", so the abridgement stays stated; a translation name ending in "Version" keeps the word, `librivoxVersionNamedTranslation`: "(King James Version 2)" is "(King James Version)"), so such a row is another recording of the plain-titled work): the ordinary resolveWork walk first; else the ONE work by the same authors (matchWork) in a compatible language whose title shares the row's `librivoxTitleKey` (one leading article dropped - the/a/an, le/la/les/l', der/die/das, el/los/las, il/lo, de/het/een - then SlugifyWhole folded without hyphens save one between two digits (`joinSlugWords`: "Vol. 1, 2" is not "Vol. 12"), or for a NON-LATIN title (`librivoxNonLatinTitle`, after the article drop: it slugs to nothing, or MORE THAN HALF its letters are not unicode.Latin, digits and punctuation uncounted - so "Сборник стихов 001" never walks as "001") its own lower-cased letters, digits and marks with only the generic combining diacritics dropped and one separator kept between two numbers (`librivoxScriptKey`: a Devanagari vowel sign or the kana voicing mark spells another word, and "Том 1, 2" is not "Том 12")), found through a lazily built key -> slugs index over p.works kept current by `indexLibrivoxWork` (called where mergeOrCreate creates a work), probed BEFORE the row's credits are resolved so a key naming no work costs no author resolution or walk; two or more such works (`several-works`), or a title match whose authors only partly agree (`author-unmatched`), is a skip on `Summary.LibrivoxWorklist` (the CLI prints it, `LibrivoxWorklistEntry.String`), as is a row the guard refuses (`differently-spelled-title`; its --conflicts row carries `librivox_id`); so is a Latin title about to create a work whose title, trailing parenthetical or bracketed qualifiers removed one at a time (`trailingParenRE`, the package's one locator), has rule 2's key and authors (`librivoxQualifiedTwin`: `differently-spelled-title` through the guard's own bookkeeping `noteIdentityDuplicate`, `several-works` for more than one; never an attach, the qualifier can be a volume); a row that ATTACHES to a work (walk.ws) creates only the people that work will credit, the rule every source shares (`attachRowAuthors`, above; `workState.names` is what `stampLibrivoxPeople`'s `workCreditsPerson` reads too), and its `Summary.UnrecordedCredits` entries carry the project id and the credit's `librivox_author_id` (`librivoxAuthorIDOf` matches a name that slugs away to nothing by name, never through the shared catch-all slug); AUTHOR SPELLINGS (librivoxauthors.go, meta#2751): with no agreeing work under the key, a work whose identity authors each pair with one of the row's by the same surname, one name's words a subset of the other's (`gradeAuthorSpelling`: a trailing Jr./Sr./II-IV set aside and required on both names or neither, the shorter name at least two words), is that work - attached with the row's author credits moved onto the catalogued people (`moveLibrivoxAuthors`, `librivoxRoute.moves`, person slug to person slug on `credit.person`, onto people recorded at their own name's slug, `movesOntoOwnNames`; the person schema has no alias field, so LibriVox's spelling survives only in the run note `Summary.LibrivoxAuthorVariants`), except a credit whose own spelling is already a person record (catalogued, keyed by the LibriVox id it carries, or created earlier in the run: `splitLibrivoxMoves`), which is kept, an unrecorded credit of the work, so its id never moves between two records, only when nothing else under the key resembles the row; a looser likeness (an initial, another given name, a one-word name, Saint/St, Jr. against Sr. or a suffix on one name only), a variant onto a work author carrying another LibriVox author id than the row's credit (`pairsCarryOtherIDs`: LibriVox keeps them as two people), or a variant beside other candidates is an `author-spelling` skip, two variants `several-works`, a surname apart another author; a variant whose LibriVox author id no person carries yet and whose LibriVox spelling is no person record, onto a catalogued person no other author id holds (`heldByOtherAuthorID`: catalogued, claimed, or decided onto it for this run by the person rules, so "Henry Adams" 42 resolved onto an id-less `henry-adams` keeps "Henry Brooks Adams" 7030 off it in one run as in two, meta#2778), is decided ONCE per id before the rows are planned (`keyLibrivoxAuthorVariants`, from planCreate over the catalogue-only index in project order, only for rows the planner admits and the ordinary walk does not resolve, refused when the id's rows disagree and for every id but the first proposing one person), so the id's other projects credit that person too; the per-row rule's `pairsCarryOtherIDs` asks the same `heldByOtherAuthorID`; an author or translator credit whose name slugs to nothing is filed by its author id at `librivox-author-<id>` when it carries one (person rule 4, `mintLibrivoxAuthor`), else (no id, or the slot taken: a run warning, reason `librivox-author-slot-taken`, worklist `author-slot-taken` for a sole author, `planner.lv.slotTaken`) dropped before routing (`rowAuthorCreditSplitIn`, the split every source shares, never the catch-all `person` record) and reported on `UnrecordedCredits` with reason `unsluggable`, and a row left with no individual identity author (only a translator or a collective) is an `author-unsluggable` skip; a non-Latin title never walks a slug chain and, matching no work, is created at `librivoxWorkSlug` (`librivox-<id>`, `fallback-slug-taken` when occupied), and a non-LibriVox row whose chains hold no match finds the ONE such work by its own-script key, same authors, compatible language, compatible series claim, as resolveWork's last merge-only step (`librivoxScriptWalk` over `librivoxScriptIndex`, meta#2778), so the duplicate-identity guard and every other resolveWork caller see it too; the title key spells every volume number one way (`librivoxVolumeSpelling`: "Vol. 1 of 3" is "Volume 1"), and every lookup of it keeps a stated total (`librivoxTitleWorks`, `librivoxVolumeTotalsAgree`: "Vol. 1 of 3" never meets "Vol. 1 of 5"), read from a work's title AND from the `librivox_title` of each LibriVox recording on it, catalogued (replaced, before routing, by the project title this run's snapshot holds for it, which the recording pass restates: `noteHeldLibrivoxTitles`) or landed this run (`workState.volumeTotals`), so a work titled "Volume 1" holding "Vol. 1 of 3" sends "Vol. 1 of 5" - by its authors, a spelling of them or one shared author - to the worklist as `volume-total` (`LibrivoxVolumeTotal`), never an attach and never a work minted beside it; rule 2's author-evidence keys fold totals on purpose (who wrote a text, not which division); the variant, fallback and author-variant counts are taken once the row's recording lands (`noteLibrivoxLanded`); a different author's same-titled work is walked past, so the row creates its own. no same-narrator merge in addRecording (every project is its own recording; `applyLibrivoxRecording` puts librivox_id/archive_id/links on it), `resolveLibrivoxAuthors` (meta#2799: after the batch's credit decisions, `creditContextOf`, the censuses and the initials step, and before any row is planned; `decodeLibrivoxCredits` only decodes the names before the censuses read them, which stay as LibriVox spells them): the person of every LibriVox author or translator credit is decided ONCE per author id, in the order of the lowest project crediting it (`librivoxRowsByProject`), so the batch decides alike in any row order, and carried on the credit (`librivoxCredit.person` -> `credit.person`, set only through `setLibrivoxPerson`, which rebuilds a row's cached credits, a `creditPerson`: slug, the name a new record is created under, the tombstone it rode, the spelling the report uses; `librivoxAuthorCredits` puts it on the row's cleaned credits, spelled by it and read through a quiet census); every reader of a credit's person asks `resolveCredit` (work identity `splitWorkAuthors`, `workCredits`, `attachRowAuthors`, the unsluggable drop, the stamp's `librivoxCreditSlug`, `claimLibrivoxAuthors`, `librivoxAuthorIDOf`, `settleUnrecordedCredits` through the person each `UnrecordedCredit` carries), never the name again - which is what retired the respelling loops and `keepTitled`: the honorific fold may strip a pinned credit's spelling, it cannot move it, and on a LibriVox run the censuses report no honorific merge, `noteLibrivoxFolds` reports the folds the import really makes (an author credit credited by the stripped name, a reader id the catalogue does not hold). A catalogued id is its holder (spelled as catalogued); every other id runs the PERSON rules, librivoxpeople.go, meta#2778, `decideLibrivoxAuthor`, judging the person the import would credit (the census-cleaned spelling under the initials decision, so "A.B. Kovacs" is judged as the catalogued "AB Kovacs" it resolves to): (1) THE FOLD: a titled credit is never folded onto a bare twin that is another author id of the batch, whatever their years (the owner's rule: both records kept, the pair listed in `Summary.LibrivoxAuthorPairs` - printed as the worklist's people half - for a person to merge or confirm, metacheck's honorific-person-pair advisory naming it too: Mrs. William Platt 14096 beside William Platt 13717 are two people, Livingston 1456/15071 LibriVox's own duplicate) or a catalogued person rule 2 does not call the same (`sir-hugh-fraser`, not `hugh-fraser` the narrator; an unsure verdict is the same-name-author worklist skip, and a titled name left unfolded meets rule 2 under its own spelling); a bare credit about to mint resolves onto the ONE catalogued twin behind a courtesy title or a military rank (`deTitled`, `librivoxRankPrefixes`, `librivoxTitledTwin`: Frederick Treves onto `sir-frederick-treves`, Joseph H. Alexander onto `colonel-joseph-h-alexander`, the undated duplicate 15071 onto `mrs-c-m-livingston`; only a record at its own name's slug, never one that only narrates) unless the years disagree or the twin carries another id and the credit states other years; a pair a reviewed merge-people rejection names (`Options.Distinct`, `PeopleApart.Has`) is two people both ways: the titled credit is kept apart (`librivoxFoldVerdict`, asking the census's own veto, so by every slug the two spellings can LAND on: such a review settles it before rule 2's dates could send the id to the worklist) and the bare one never resolves onto that twin; (2) SAME-NAME AUTHORS: a name meeting a catalogued person who is someone else (`librivoxVerdict`: another author id without the same birth and death years, stated years that disagree (`lifeCompatible`, a flourished year outside the life included), or with neither id nor years `librivoxCreditEvidence`: credited only as a narrator (not a LibriVox reader meeting an undated id: LibriVox's own volunteer), or only on works first published - a TEXT date: a stated `first_published`, else the copyright year a LibriVox recording of the work states (`workFirstYear`) - more than `librivoxLateMargin` (25) years after the death, the flourished year or, with a birth year alone, the end of `librivoxLifespan` (100) from it (`librivoxBound`, `lifeEnd`: born 1840 wrote no 2020 first edition), `lvApart`) is credited at its dated name (`datedName`: `James Grant (1822-1887)`, `(d. Y)`, `(b. Y)`, `Richard Wilson (fl. 1916)` from a `fl.` dod, `lifeYears.fl`, never written as a year) and one with no year to date it by is (4) AUTHOR-ID FORMS: a person of its own at `model.LibrivoxAuthorSlug` (`mintLibrivoxAuthor`, the reader form's twin; never off a collective statement, `individualAuthor`, and never onto an occupied or retired slot, which falls back to the `same-name-author` worklist skip, `holdLibrivoxAuthor`, `librivoxSameNameSkip` before routeLibrivox, keyLibrivoxAuthorVariants skipping such rows, candidates the person's works), the split listed on `Summary.LibrivoxAuthorSplits` (the CLI's `author ids filed at <name>-librivox-author-<id>` worklist block) because LibriVox may list one person under two ids, and the decision that they ARE one person lives on the survivor in `librivox_author_aliases` (`librivox_reader_aliases` for a reader), which `loadLibrivoxPerson` indexes beside the record's own id so every rule reads the alias as held and nothing re-mints the twin (`answersTo` where a test compares ids), the rule on `model.Person` (meta#2863); works dated only by their recordings' release dates are `lvUnsure`, also that worklist skip, because a release date dates a modern book and a modern edition of an old one alike (measured on tranche 9: about 23 of 30 such ids were genuine classics), unless a project the id AUTHORS shows the releases are editions (`librivoxReleasesAreEditions`, `lvClaimProject.own`; a project of at most two authors, `librivoxEditionAuthors`, never an anthology, where one contributor's edition would clear every other's evidence: a project LibriVox dates by its text within the bound that the catalogue holds under the same FULL title key, dated only by a release past the bound and credited to a catalogued person the project credits beside the id (`lvClaimProject.coAuthors`, by slug, never a mere shared surname, which the id's own name supplies: Mary Webb's "Garden Verses" says nothing beside a modern Precious Webb's; a namesake whose stated years or other author id rule 2 would keep apart is no co-author either, `librivoxYearsVerdict`) - Narrative of Sojourner Truth 1850 beside the catalogued Olive Gilbert edition of 2009 - which then leaves only a text-dated work as evidence against; a translator's project is another author's book and shows nothing (measured: Thomas Taylor, the 1816 translator of Proclus, would otherwise land on the modern novelist), so Margaret Hunt stays a worklist row, and "Metamorphoses (Howard Version)" names one translation, so J. J. Howard fl. 1807 still holds); a title in common (`librivoxTitleKeys`, never over a project the id only translates (the translator suffix, the one role LibriVox states besides the author): a translation is another author's book, so its title is no evidence of who translated it - a novelist's own 2015 "Metamorphosis" says nothing of Kafka's translator; `collectLibrivoxClaims`; the variant key, qualifier-stripped forms and the identity key; a generic title made only of `librivoxGenericWords` such as "Poems" or "Selected Essays" has no keys, judged per form, so "Poems (Ballads of a Cheechako)" keys its full title though not its bare base; a work's keys are memoized, `librivoxWorkKeys`), an undated work or a work co-credited with someone dead within the margin is the same person; two ids of the batch meeting one person are judged as a later run would judge them: the first keeps it, a second is the same person only on the same birth and death years, else dated, or held as `same-name-author` when it states no year, its candidates the first's works once the run has planned them (`lvHold.deferred`, `finishLibrivoxHolds`), as a later run names them; the decisions go in one run note), `decideLibrivoxReaders` / `decideLibrivoxReader` + `rowNarratorSlugs` -> `librivoxReaderSlug` (every reader id's person is decided before planning, right after the author ids, in the order of the lowest project crediting it, held projects included (a held credit naming one of the held recording's narrators that no other reader id holds holds the name for the run), so the outcome does not depend on row order and `noteLibrivoxFolds` reports a reader fold only when the reader lands on the folded name's person, never one split off it; `librivoxReaderSlug` only applies the decision at planning, creating a split reader's record (`lvReaderMint`) when a row of theirs lands: a READER resolves by id first - the person carrying it, else the name's person when that is free or held by the same id (not when it is an AUTHOR record, `librivoxAuthorRecord`: a catalogued librivox_author_id or a life ending (`lifeEnd`, a birth year alone counting) before `librivoxFounded`, 2005, its own or that of an author id of the run landing on it (`runAuthors`, decided before planning, so the row order does not matter; an id a row of the run only claimed does not count, so a living or undated author and a reader of one name are one person in either order) - rule 3 of librivoxpeople.go, so a 2023 reader called Adam Smith is `adam-smith-librivox-19341`, not Adam Smith 1723-1790), else a person of their own at `model.LibrivoxReaderSlug`, created carrying the id, so two LibriVox accounts called "Martina" are two people and the first holder by project id keeps the plain slug (a project of a language the import does not know decides nothing; one that lands on the worklist still does, as an author id's does); an occupant or tombstone at the composed id is never written over, the run warns and falls back to the name; a reader whose name slugs to nothing is a person of their own at `model.LibrivoxUnslugReaderSlug` (`librivox-reader-<reader id>`, name kept as written, created carrying the id by `librivoxReaderSlug`, so a rerun resolves them by id and two such readers are never one record; `Summary.LibrivoxReadersUnslugged`), never the catch-all, and a row whose unsluggable reader has no free slot (no reader id, an occupied or retired `librivox-reader-<id>`) is refused before planning (`librivoxUnfiledReader`, asking the same `librivoxReaderDecision` `librivoxReaderSlug` acts on, so a slot a row of the run filled is blocked there too; a `credit-not-a-person` skip) rather than failing post-write validation; authors are split only by the person rules' rule 4 (below); `Summary.LibrivoxReadersSplit`), `splitHeldLibrivoxReaders` (the one edit a SKIPPED row makes: on a held project, a narrator credit sitting on a person held by ANOTHER reader id moves onto this reader's own person, the holder's credit kept when the row also credits it, so re-importing a pre-fix tranche's ids splits its folded readers and a second rerun is a no-op; `Summary.LibrivoxReadersMoved`) and `stampLibrivoxPeople` (before commit: each landed row's ids onto the people it resolved to, checked against the recording's narrators / the work's credited people; a person already holding another id in that namespace keeps it and the run warns), then the RECORDING PASS (librivoxrecording.go, `restateLibrivoxRecordings`, meta#2752/#2761): on every LibriVox row whose recording the catalogue holds - landed, or skipped as held (`librivoxState.heldRows`, so a rerun over the snapshot IS the backfill and a second one is a no-op) - it restates LibriVox's own `librivox_title` (markers and spelling kept), `librivox_genres` (verbatim, each once, LibriVox's order), the translators as the RECORDING's `credits` (translator is the only role the schema admits there; a work the run creates still carries them as WORK credits too - the two levels are additive, authors staying the identity list) (`librivoxTranslatorSlug`, through the run's per-id decision, never the name again - a HELD row's translator ids included: `collectLibrivoxClaims` gathers them (`heldRowSkips`) after every planned id is decided, so `decideLibrivoxAuthor` judges each one no person carries and no planned row claimed by the same rules 1 and 2 without moving a planned decision, and an id the rules hold - or find the same person as a record carrying ANOTHER LibriVox author id, which the pass refuses since two author ids never fold - stays uncredited, its project on the same-name-author worklist (`worklistHeldLibrivoxTranslators`): the person carrying the author id, else the credit's decided person (`librivoxCredit.person`, resolveLibrivoxAuthors: a catalogued spelling, or a dated name, or its author-id form (rule 4: `librivox-author-<id>` for a name that slugs to nothing, `<name>-librivox-author-<id>` for an undated same-name author), for a same-name author who is someone else) - created there when no record exists yet, a translator of an attach, which records no work credit and so created nobody (#2831), carrying the id and years, `LibrivoxRestated.TranslatorsCreated`, no orphan since the recording credits them; a record carrying another author id is never credited, and a credit with no decided person (no id, held, or a name that slugs to nothing with no `librivox-author-<id>` slot to be filed at) is credited only to a record its name already is, else left off, `TranslatorsUnresolved`; a translator matched to an existing person BY NAME alone is credited but deliberately left UNSTAMPED - a name match is not identity evidence, and a LibriVox author id on the wrong record would key every later project of that id onto it, so the feed names such a translator without an id or years), and on each chapter when the stored chapters are the sections one to one (otherwise any number or readers an earlier run wrote there are cleared, so a reader who has since stopped being a narrator never fails the run - except on a row listing NO sections, a thinner fetch that contradicts nothing: there the numbers stay and so does every reader still narrating, only the others dropped, `LibrivoxRestated.StaleReadersDropped`) a `section_number` where LibriVox's differs from the 1-based position and the section's `readers` (`librivoxReaderOn`: this run's resolution of the reader id, the person carrying it, or the name's person holding no other reader id, and always one of the recording's narrators; one unresolvable reader leaves the recording with none, `ReadersUnresolved`; a one-narrator recording reading every section states none); a rerun never deletes what its row does not contradict: a row stating no genres keeps the stored `librivox_genres`, one stating no translators keeps the stored `credits`, and a stored translator credit is dropped only when the row names its translators, every one resolves, and that person is not among them (`LibrivoxRestated.TranslatorCreditsDropped`; an unresolved name adds nobody but deletes nothing); it fills an author's or translator's stated life years onto the person carrying the author id where the record lacks them (`refreshLifeYears`, once per person per run: a stated year LibriVox contradicts is kept and warned, `LifeYearConflicts`, and a filled half must pair with the other). Apart from those translators it resolves people only, never creating or stamping one. `sourceBook.lang` + `language()` let a parser hand over a resolved language code (LibriVox names Latin, Esperanto, Ancient Greek...; librivoxlang.go, 639-1 else 639-2, unknown = the `language` refusal, never `und`); `buildChapters` carries a row's `audio_url` (https only). A snapshot is `manifest.json` + `pages/*.json` (verbatim feed bodies); the fetcher pages limit=100 extended=1 coverart=1, 5 s between request starts, LibrivoxUserAgent, Retry-After (seconds or date) else 30 s doubling to 10 min for 6 retries on 429/5xx/transport errors, page then manifest written atomically; end = a short page or the feed's "could not be found" 404. Fixtures: four real feed responses (527, 296, 801, 1870) in testdata/librivox/snapshot; the fetcher tests run offline against httptest. narrationcheck.go is the MERGED-NARRATION check behind `metaimport narrations`: the stored facts pick the suspects (`SelectNarrationSuspects`: two or more distinct ASINs in ONE marketplace, since an asin[] entry stores no narrator or runtime; `UserLibraryNarrations` keeps those a library import touched), `LibexClient.CheckNarrations` asks libex what each ASIN is, and a finding is a recording whose ASINs fall into narrator groups sharing nobody (`asins-name-different-narrators`, The Martian's r-c-bray-2020 holding Wil Wheaton's B082BHJMFF) or whose individual narrators none of its ASINs credit (`recording-credits-other-narrators`); group and cast credits are never compared. Read-only, a worklist for a reviewer; the split itself is a hand edit plus `libex --recordings-only` over the rows it wrote. **ISBN claims** (`claimISBNs`, `attachRowISBNs`, meta#2827): every door that adds an ISBN to a recording claims it against two sets, the recordings' (`planner.isbns`, checkUniqueness's rule) and the works' print ISBNs (`planner.printISBNs`, from `model.Work.PrintISBNKeys`, both the ISBN-10 and ISBN-13 spelling through `model.ISBNSpellings`, because `lookup?isbn=` asks recording_isbns first and a claim would answer a print ISBN as an audiobook edition). `pkg/check`'s checkUniqueness fails a tree where a recording carries one, on any work. The issue forms read the same keys through `composer.printISBN`: each door keeps the status it gives any claimed ISBN (add forms and corrections duplicate, a takeover needs-human); an add-work form stating one value as both is invalid, and one naming a print ISBN a recording already holds is a duplicate (`printISBNClaimed`). `AttestAt` loads no catalogue, so a print ISBN is its caller's to refuse, as `applyTakeover` does, with the post-write validation behind it. ISBNs are only ever appended, in every tier: an exact-ASIN row meeting an already-attested recording appends one though it writes no other fact (`addRowISBNs`, `Summary.ISBNRecordings`, which `Produced` counts, so a re-run stays a no-op), and so does a sibling row of an ASIN this run landed (`addSiblingRowISBNs`, `planner.runASINLoc`), or the next run would add what the first dropped. An ASIN-LESS row adds its ISBN to a recording it meets only when that recording is the one same-narrator candidate, not a LibriVox project, both sides state a runtime within the same-production window, the merge's abridged and series-position guards pass, the row's year is at most one year before the recording's, which is the signal of a library row matched to a print edition, and the record is NOT bulk-mirror-only, asked last and only of a row stating a value the claim would take, so `Summary.ISBNsMirrorOnly` counts the rows that rule alone held back. Nothing else of the row is applied, and its stamp names the value (`ref: isbn:<value>`), since the row has no ASIN to name. A bulk-mirror-only record is refused on purpose (`isbn-not-attached: mirror-only`, `Summary.ISBNsMirrorOnly`): the stamp would end its status on a match that identifies nothing, and a later row with the ASIN attests it and carries the ISBN. Publisher is deliberately not in the test: the disagreeing rows measured were one production's regional imprints. Measured over the 2026-10-30 abs-agg export as a synthetic envelope (first author only, 488 rows): 3 recordings gain an ISBN (1 catalogued and already attested, 2 created earlier in the same run), 36 rows are refused as mirror-only, and 54 on the other tests (50 no runtime on one side, 3 several candidates, 1 year); of 13,077 distinct ISBNs in 93,768 cached libex rows none is a work's print ISBN, and replaying those rows gave the same output from both binaries, so the seed changed no libex claim.
internal/portraits  metaportraits' business logic: `Run(ctx, Source, State, Options)` applies each feed row in order - approved sets `portraits[style]`, removed/rejected deletes it (the object dropped once empty), pending is ignored - resolving the row's id through redirects.json (one `Live` lookup) and SKIPPING, never creating, an id no record holds, as well as any row pkg/check's `checkPortraits` would refuse (unknown style, URL off the pattern, naming another style or person); a row speaks only for the image its own slug filed, so a retired slug's approval never replaces the survivor's own portrait and a removal deletes a style only when the URL held is that slug's. Idempotent, so a re-read page is harmless: a `--limit-people` stop returns the date and cursor of the page it stopped in, a drained feed the newest `updated` read. Writes through pack.Store and internal/rawentry (every other byte of the record carried through) with a canonical render at Flush; the summary is NET per person (people changed, styles set, styles removed, rows skipped). `Feed` is the HTTP source, `FileSource` a saved page (its cursor dropped)
internal/issueform  issue-form parse + compose (add-work/recording/correction/characters/recaps/import) -> dedup -> pack entries through the pack.Store (both community sidecars share ONE works-community entry, so placing recaps preserves an existing characters member; family gating is per template; a legacy tree is needs-human, not the contributor's fault; a person-name correction that would change the record's SLUG is a rename - the record moves and every work crediting it has to be rewritten - so it is needs-human too, rather than being written and then reported as "invalid" by the person-slug metacheck rule; a title or series name that slugs to a RESERVED route literal steps onto the same candidate the bulk importer would mint - AuthorSuffixedWorkSlug / SeriesSlugAt / PersonSlug - and says so in the verdict, rather than composing a record metacheck would bounce (the form's series name is read through `formSeriesName` - the importer's recording-qualifier strip, with a verdict note saying how it was read - so "X (Narrated by Y)" extends X, and "X (abridged)" with the dropdown left Unknown composes an abridged recording (`formAbridged`); `seriesForForm`, over the importer's own author-aware resolution `SeriesAuthorIndex.Resolve`, is the one series lookup placement and the duplicate gates share - a same-named series of other authors, or in another language than the form's `Language`, is never extended: the form composes the submitting author's own series at the next free chain slug and says so, in the importer's own words, `importer.SeriesMatch.Why`); and no name is composed at a RETIRED slug either, by internal/importer/tombstone.go's rule), the ok/duplicate/needs-human/invalid verdict the intake workflow branches on; Result.Files names the pack files flush rewrote - on the IMPORT template too, where the bulk importer does the writing and reports its own flush as `importer.Summary.Files` (result.json used to report nothing there; the pull request body now lists the tree the bot commits instead - see the .github/ entry - since the libex fill step can widen it). The import template is dispatched BEFORE the composer's catalogue load (`loadExisting`), straight after the store opens (whose legacy-layout refusal is still its verdict): the importer loads the catalogue through a store of its own, so the composer's dedup maps were a SECOND whole-catalogue load held live for the importer's entire run (10.8 -> 7.8 GB peak RSS on the real tree). Its file list lands in the same `wrote` field the compose path's flush fills, so both report through one `fileList`. Its attachment field is labelled "Export file"; the old "Additional notes" heading is still read (`fImportAttachmentLegacy`, through `sections.firstRaw`), because GitHub renders the label an issue was OPENED with and an edit re-runs the bot on it, and `TestLegacyLabelsAreGoneFromTheirTemplates` keeps the legacy label out of the template. Before them, a title ending in " | <one of the SUBMITTED authors>" (a store's page title pasted whole) is read without that suffix by every reader of the title (`formWorkTitle` over `titlerule.StripAuthorSuffix`: the gates, the slug, the series row and the takeover's title comparison; the same name case- and whitespace-folded, or the same person slug; a pipe before anything else is part of the title). **dupidentity.go adds the three gates the EXACT ones cannot answer** (the audit's 4,596 near-duplicate clusters walked past all of ASIN/ISBN, narrator set and work slug, because a decorated title compares exact to nothing): a SERIES-VOLUME gate first (a title stating a known series and a volume number that series already fills is that member - the most specific claim, so its verdict names the volume), then the DECORATION STRIP (`titlerule.StripDecoration` at compose time, which is also what lets the existing slug gate see the collision at all - "Mageling (Unabridged)" cleaned to "Mageling" collides where the decorated spelling did not; a strip whose residual names no book or reads as a fragment is needs-human naming the reason, and every other refusal leaves the title as submitted, since a title that IS its series' name is ordinary), then the NORMALIZED-IDENTITY gate (`check.WorkIdentity.Match`, the same index the bulk guard reads, with the language and author-NESTING rules so a catalogued work whose author list carries a role-credited translator still meets a form that names only the novelist). The two DUPLICATE gates route through `failDuplicateWork` - `failDuplicate`'s sibling for a work record - so the bulk-mirror tier discipline (an ASIN match takes a mirror seed over through `importer.AttestAt`, any other match routes it to a maintainer naming why - `takeover.go`) is the same at all five duplicate gates, while the strip is not a duplicate verdict at all (it rewrites the title or refuses on its own terms). All three read ONE derivation of the submitted title (`titleContext`: the series it is about, the record we hold for it, and whether it states a volume that record has no work at), so the series resolution happens once per submission. The bounds are the bulk guard's, restated in the intake bot's terms so the two doors cannot disagree: a title that STATES a volume is only a duplicate of a work the catalogue positively places at that volume (`placesMatch`, the mirror of `seriesClaim.places` - silence is a veto), a COLLECTION is not the volume it collects, and a key naming SEVERAL catalogued works decides nothing (the ambiguity veto). The STRIP reads the same rules before it rewrites anything (`sameBookAs`): a title whose cleaned form lands on a work this submission is not a second record of keeps its decoration instead, which is what stops "Hammered, Book 7" and "Hammered: The Complete Boxed Set" being handed the slug gate's duplicate verdict for books we do not hold. A series name the INDEX would not read a title against - one significant word, or a fold another series also spells - is not read against one here either (`WorkIdentity.Admits`), so what a submission composes never depends on how an unrelated series spells its name, and a one-word series' sequel ("Cars 2") keeps the number that is its whole identity. The work-slug gate itself (`gateWorkSlug`) is AUTHOR-AWARE: a taken title slug is a duplicate only when the work there is the submitting author's, judged by the importer's same-person rule (`importer.PeopleApart.SamePerson` under `audit.ReviewedDistinct()`, so "J. Doe" meets "Jane Doe" and a reviewed pair is two authors - not even NEAR ones, since a maintainer already told them apart), and a CLEARLY different author's book of the same title is composed at `importer.AuthorSuffixedWorkSlug`, the bulk chain's next candidate - an author NEAR the incumbent's (`importer.PeopleApart.NearPerson`, SamePerson's other door under the same review: the same surname, or one edit apart, so a misspelling cannot mint a second record of the book) and two other authors' books on both candidates are needs-human - in both trust tiers, so a decorated title that cleans onto another author's work is composed beside it rather than refused. The import template inherits the bulk guard instead: a run whose only outcome was refused duplicates is needs-human, not `duplicate`. Before that allowlist is asked, a correction is judged against the EMBEDDED SCHEMAS (`schemafields.go`: `recordFields`, each correctable kind's field table from `check.FieldsOf` - read off the COMPILED schemas, so the jsonschema library resolves every `$ref` and there is no second schema reader; the genre vocabulary the add-work form validates against is the same table's), for the two submissions nobody could apply as filed - so "a maintainer will apply it" would be untrue: a field the addressed record lacks but its work/recording SIBLING has (`misaddressedField`: `runtime_min` against a work URL is `invalid` naming the recording reference form and listing the work's recordings; a work field against a recording names the work's page URL; a name the record carries NESTED, a work's `xref.isbn`, is not redirected), and a value outside the schema's closed vocabulary (`enumViolation`: a license other than CC0-1.0, a person kind outside the enum, a genre outside the vocabulary - `invalid` naming the allowed values; an in-vocabulary value is then spelled the schema's way, so "Publisher" is the enum's "publisher"). ANY scalar corrected to the value the record already carries is a no-op duplicate that writes nothing (`unchanged`, compared as JSON after coercion) - not a provenance-only write and, for a field the form cannot write, not a maintainer's job. The recording reference a verdict hands out is `recordingRef`'s shard-less, EXTENSION-less `data/works/<work>/recordings/<rec>`, which `refPath` reads back (`TestRecordingRefRoundTrips`), so no shard rule is spelled in production code - the missing `.json` is load-bearing, since with it a recording slugged `work` (or `characters`/`recaps`/`description`) spells the four-segment shape of a WORK named `recordings`. The suggestion is built from the work the record lives under NOW: a retired slug is followed through the tree's tombstone table (`liveWorkSlug`, the verdict-free half of `resolveWorkKey`) and the message says it was merged; the work reference is the page URL over `model.SiteURL`, the one spelling of the public origin (metaserve's `--site-url` default reads it too). `TestCorrectableFieldsAreSchemaFields` pins every allowlisted field to a top-level property of its kind. Corrections run off ONE op-typed allowlist (`correctableFields`, values are a `correctOp` carrying either a scalar coercion kind or an add func, so a listed field always has an op and can never be reachable with nothing to do - which would stamp provenance onto a record it left unchanged). A scalar op may also carry an `implies` hook for what the write means OUTSIDE its record, which decides it after the no-op test and hands back a commit that `correctOne` runs only once the record is queued (so a change that fails writes nothing, its consequence included): a work TITLE correction records the retitle ALIAS (`aliasRetitle`, the rule metarepair's retitle-work follows, through the same `importer.WorkTitleAlias` - the slug an import of the new title would mint at, retired onto the work with `redirects.Add`; nothing when the chain still reaches the work, and nothing for a serial volume at `<title>-book-<n>`) and, through `retitled`, takes the new title off the work's `alternate_titles` when it was listed there (pkg/check refuses an alternate equal to the title; metarepair's retitle-work does the same), and `flush` then writes `data/redirects.json` (`redirectsChanged`) and lists it in Result.Files beside the pack, so the bot's pull request carries it (intake.yml's `add-paths: data/**` already covers the path). Both correct-data and the correction-batch form take it, since the batch runs `correctOne`. The table has no merge driver of its own (pkg/redirects), so an open intake retitle whose alias line conflicts with a table change landed on main meanwhile (another retitle, a repair wave's tombstones) stops the rebase sweep on that file for a maintainer (`pack-union-merge.sh` refuses it). The alias is never added to a table the catalogue load could not read: the load leaves no table then, as for a tree without one, so `aliasRetitle` reads the file itself (`redirects.Load`) and a read failure is needs-human rather than a rewrite holding only the alias. A shortened serial volume is recognized only by an exact position tail (`serialPositionTail`), so a long slug merely carrying the word "book" keeps its alias. The Languages LINKS are correctable too (`compose_links.go`): a work's or a series' `translation_of` is an ADD op contributing ONE original (a reference through the family's descriptor, `linkFamilies`, resolved through the tree's tombstone table by `liveSlug` - a retired slug composes under its survivor with `noteRetired`'s note, an unknown one is `invalid` naming it), and a series' `ordering` (enum scalar) and `ordering_of` (a series-reference scalar) are judged through the `resolve` hook a scalar `correctOp` may carry - which runs BEFORE the no-op test, and which the person-rename and publisher/publishers[] checks also ride. The rules are pkg/check's `LinkFaults`, asked over the catalogue with the ONE corrected record overlaid (`check.LinkOverlay`, the overlay internal/audit's T-LINK asks too), and what is refused is the faults the correction INTRODUCES (a fault the catalogue already carries is not this submission's): a fault in the submitter's OWN input - a self-link, both sides in one primary language (a series side's derived language included - refused here although a load only advises, and a tie or unknown is not judged), a target that is itself a translation or a variant, a second series in one ordering of a family - is an `invalid` naming the fix, while a conflict lying in OTHER records (the target already names this record as its original, or this record is already an original or a primary) is needs-human; `ordering_of` on a series stating no `ordering` is `invalid` ("state this series' ordering first"), an original or primary already recorded is the no-op duplicate, and the set is re-sorted. A work `language` correction is asked the same question (`checkWorkLanguage`): landing a work on the language of a work it translates or that translates it is needs-human (which statement is wrong is a maintainer's call) - the series side is deliberately not asked, since correcting a misfiled member is how that advisory is resolved. Most fields are scalars the correction REPLACES; two on a recording are ADDITIVE - `isbn` and `publishers` contribute one entry to an array of independent facts rather than replacing the list - an ISBN nobody recorded is appended, an ISBN recorded BARE and corrected with a region is upgraded in place (a bare entry states no region, so scoping it only adds information), and a DIFFERENT stated region, or a different imprint for a region already listed, is needs-human because a stated fact is never rewritten mechanically. The add forms take the same two shapes (`region: ISBN` lines beside bare ones, `region: Publisher` lines) and refuse the schema's/pkg/check's own violations at compose time - a restated publisher of record, a repeated region, publishers[] with no publisher - so a submitter gets a verdict naming the fix instead of a raw metacheck line - and the same pair is guarded from the SCALAR side too (correcting `publisher` to a name publishers[] already lists for a region is needs-human, not a write that metacheck then bounces). Note the deliberate ASYMMETRY in the two identifier parsers: a bare ASIN defaults to `us` (an ASIN only exists inside a marketplace), a bare ISBN stays region-UNSTATED (that is a true state, and inventing one would be a fabricated fact). **It is PROFILE-AWARE** (`Options.Profile`, threaded to the pack store, to `check.LoadProfile`'s post-write validation and to which TEMPLATES are in scope), which is what lets the COMMUNITY repository run the same bot: a form is admitted iff every family `writeFamilies` says it writes is one the root holds, DERIVED rather than a second list of which forms are core and which are community, so ProfileCommunity admits the two sidecar forms alone (everything else is needs-human naming the core repository's issue chooser) and ProfileCore is its mirror image. The `import` template threads it one level FURTHER, into `importer.Options.Profile` (the store open and the post-write validation), because that is the one form that hands the tree to another writer and a scoped root validated as ProfileAll is the one reading under which a leftover family in the wrong repository looks clean. The WORK-EXISTENCE question is the other half: a sidecar's entry key IS a core work slug, and a community root cannot see the works family, so `worksdb.go` asks the newest data release artifact instead (`Options.WorksDB`, a read-only meta.sqlite - the same stand-in the community repo's own `scripts/key-check.sh` reads on the PR path) through the ONE `resolveWorkKey`, which is also where a root that HOLDS works answers - from the catalogue AND, where the works map has no answer, from that load's own `data/redirects.json`. The two branches are deliberately SYMMETRIC: a submitter pasting a work-page URL for a retired slug is 301'd by metaserve and never learns the slug changed, so the reference they type is the tombstoned one on either repository, and answering "not found" while holding the table that names the survivor would be the bot refusing to read its own data. Three verdicts, deliberately the key check's own with one divergence: live composes, unknown is REFUSED naming the slug (never compose a key that would dangle - the release build stops on one, and the CC BY-SA layer is the most expensive data here) as **needs-human**, since the artifact is stale in ONE direction BY DESIGN and "nothing holds this slug" may be the bot's gap rather than the submitter's mistake - the same verdict class a works-holding root gives for the same state, because one state should not change class with the repository it was sent to - and a RETIRED slug composes under the SURVIVOR with a note, because the bot is choosing the key rather than repairing a written one and writing the tombstoned spelling would open a pull request its own CI rejects. Resolving is not enough on its own: `retiredKeysFor` asks which slugs were retired ONTO the survivor and the sidecar path probes the member at every one of them, because the state a core merge actually leaves is the community entry still keyed by the OLD slug until the re-key sweep lands in the other repository - and a probe under the survivor alone sees nothing and composes a COMPETING member of the same kind for the same book, which the release build then refuses and a human has to unpick. Asked that way round it covers both directions (the form named the retired slug, or the live one). No artifact and no works family is needs-human, never a compose: the bot's inputs are wrong, not the submitter's. The artifact is opened through a URI-ENCODED `file:` DSN (`internal/sqlitedsn.ReadOnly`, which pkg/query's `Open` - metaserve's snapshot loader - now shares), not a splice - a `?` in an operator-supplied path otherwise ends the file name, silently dropping `mode=ro` and opening (and creating) a different file, which is pinned from the failing side. The ATTACHMENT fetcher (fetch.go) is capped PER TEMPLATE, the cap passed by the caller (`Fetcher` takes it): 25 MiB for the import form's library export (GitHub's own ceiling for a non-image issue attachment, cited in the file) and 1 MiB for a community sidecar - an OpenAudible export of a few hundred books is past 1 MiB, which is what the single sidecar-sized cap refused - and the request deadline is derived from the same cap (`attachmentTimeout`: 20s plus 2s per MiB), so a sidecar fetch does not wait a 25 MiB export's minute on a dead link. It applies its https-plus-GitHub-host rule to the URL the SUBMISSION names and `ghhost.HopPolicy` - https, never an IP literal - to every redirect hop after it, so an allowlisted host answering 302 cannot send the workflow's client (on a runner with network reach the contributor does not have) at the runner's own loopback or a metadata service. The policy goes on a shallow COPY of the caller's http.Client: assigning it through the pointer reconfigured a client the caller still holds and raced any concurrent fetch through it. The verdict's WIRE form is BOUNDED (`Result.MarshalJSON` over wirecap.go): `messages` carries at most 50 lines, 40KB in total and 2KB each (cut at a rune boundary), then one "... and N more" line (unless only one message is left over and showing it costs no more than that line), and the complete list rides beside it as `all_messages` - the intake workflow renders `messages` verbatim into a pull-request body or an issue comment, both of which GitHub stops at 65,536 characters, and prints result.json whole to the run log. In Go the Result keeps every message; the bound keeps the HEAD, so producers order the actionable line first **The correction-batch template** (compose_batch.go, title prefix `[corrections] `, label `data:correction-batch`) carries up to 25 changes to one book as a fenced version-1 JSON document (`{"v":1,"source","changes":[{"record","field","current","corrected"}]}`, unknown keys refused) beside the correct-data form's Record (the default record) and Evidence and the CC0 box. Its field vocabulary is closed (`batchFields`): a work's title and a recording's release_date and isbn AUTO-apply, a work's authors/series/series_index/more_series and a recording's narrators go to a maintainer, anything else - or a value over 500 characters, a control character, a field stated twice, a work field against a recording - refuses the WHOLE issue before anything applies (a batch is machine-written, so a bad change is a mapping bug). Each auto change runs through `applyCorrection`, which runs the single form's own body (`correctOne`, lifted out of correctData) with the composer's status, messages and no-op flag set aside and restored, so the one change's verdict becomes its OUTCOME (applied / unchanged / needs-human / invalid; a non-no-op duplicate, an identifier on another record, is needs-human) instead of the submission's. The verdict: any invalid -> invalid with only the invalid lines (nothing written); at least one applied -> ok, with `Result.NeedsHuman` the remainder intake.yml comments on the issue and labels data:needs-human after the pull request opens; else needs-human, else duplicate. `Result.Changes` is the per-change outcome list. A recording field against a work is needs-human (the filer may not know the recording), a retired work slug is followed to its survivor with a note, and a title equal to the record's "title: subtitle" is unchanged. The two ADD forms refuse a non-book ASIN (`contenttype.go`, meta#3582): with `Options.ContentTypes` set, each distinct submitted ASIN (at most `contentTypeLookupCap`, after the form's local gates so a duplicate spends no lookup) is asked libex's `contentDeliveryType` (`importer.LibexClient.ContentDeliveryType`), and a stated type `importer.LibexIsBook` does not admit (anything but `SinglePartBook`/`MultiPartBook`, the sync lane's rule) is `invalid` naming the ASIN and the type; an unstated type, an ASIN libex does not hold and a lookup error (which ends the check) leave the verdict alone, and the type is never written to a record (LICENSING.md).
internal/format     metafmt's business logic: `CheckProfile`/`WriteProfile` take the root's `pack.Profile` (Check/Write are the ProfileAll twins) and BOTH passes are scoped to it, by two mechanisms - the STRUCTURAL pass is ADDITIVE (it surveys the profile's families and refuses a legacy layout among them) and the CANONICAL pass is SUBTRACTIVE (pkg/canonical is layout-agnostic, so it walks the whole root through `CheckTreeExcept`/`WriteTreeExcept` minus `Profile.Excluded()`: every out-of-profile family root plus redirects.json where the profile carries none). Subtractive because the two are not the same set - the difference is stray JSON at the data root, which belongs to no family and has always been formatted - and under ProfileAll nothing is excluded, so a whole-tree run is byte-identical to what it always was. The scoping is load-bearing rather than tidy: a whole-tree canonical pass under a subset profile left churn in the directory a repo split is about to extract byte-for-byte, and where the out-of-profile family was still LEGACY it rewrote those files in place while exiting 0, since refuseLegacy no longer reached them - the exact failure that refusal exists to prevent. A file outside the profile is neither touched nor judged here; what it IS stays metacheck's unrecognized location. Canonical formatting (pkg/canonical) sequenced with the self-healing placement pass (--check surveys with pack.PendingCanonical; --write uses pack.HealPending -> Flush, one survey for both the report and the fix). --check parses every pack ONCE: the survey runs first and judges canonical form from its own parse and render (a pack's render IS canonical.Format of the file for every document pack.Parse accepts), and the canonical walk is handed every judged file as one more skipped path, so it reads only what the survey did not parse - stray JSON outside the family roots and the files that would not read or parse, which keep their old verdicts and I/O errors - and the two lists merge back into the walk's sorted order; each render is released once judged (its size kept for the cap check), so the resident tree is the entries alone. Measured on the real core tree (2026-11-03, a loaded 20-core machine): peak RSS ~9.6-10.1 GB -> ~4.4-4.7 GB, user CPU ~230-360 s -> ~135-225 s, byte-identical output and exit codes (internal/format's TestOneParseCheckMatchesTheTwoPassCheck keeps the old two-pass check as its reference); a tree holding a non-pack family is refused before the first write (tidying files no reader will load would make a stale checkout look maintained); Report embeds pack.Pending so every category surfaces in --check/--write; unreadable files are reported and left for a human while the rest still heals; formatting runs FIRST because Flush judges an untouched pack by its on-disk size
internal/testpack   test support (imported only by _test.go files): `Snapshot` (every file under a dir, keyed by its relative path - the before/after tree comparison the issueform, format and migrate suites share; pkg/pack's in-package tests cannot import it, and the importer's copy also records modtimes), and seeds and reads a pack-layout tree addressed by the old per-record path syntax (a fixture syntax it parses itself), resolved onto family + entry key; shared by the importer, issueform and metaimport suites. fixtures.go additionally RENDERS the minimal schema-valid records a fixture tree is seeded with (WorkJSON/RecJSON/PersonJSON/SeriesJSON/CharactersJSON/RecapsJSON plus their option funcs), shared by internal/audit's detector suite and internal/repair's writer suite - the two had each grown a copy and the copies had drifted on the two details that matter (which separator a "<work>@<position>" member is cut at, and whether a recording's globally-unique ASIN is derived from its id alone or from its work too, which handed two recordings of one slug the same identifier). A fixture that differs between the suite that PROPOSES a repair and the suite that APPLIES it is drift neither suite can catch
internal/rawentry   the RAW-MEMBER pack-entry editor (Obj: members kept as bytes, so a writer edits what it decided about and carries every other byte through - pkg/pack.WorkEntry's own instruction, because marshalling through the typed structs emits every zero-valued required field and stating a fact nobody gave us is the one thing this project does not do) plus the BY-VALUE union rules a merge folds two records with, each keyed exactly as pkg/check's matching uniqueness rule compares (ASIN by value, ISBN by value, a credit by (person, role), a source by its whole entry). internal/remediate/obj.go is its ANCESTOR and was not rewritten onto it - a spent one-off, so a rewrite would change nothing on disk - but its header now names this package as the successor, so the third consumer extends a leaf instead of forking a second copy Recording merge/move policy lives in recordings.go: `MoveRecording`, `SameProduction`, and `MergeRecordings` serve repair and importer relocation, preserving each caller's candidate selection, re-key bounds and note format.
internal/recorddiff metadiff's business logic: the entry-level comparison itself (Compute over a pair of Sources, so the command diffs two git revisions through one long-lived `git cat-file --batch` while the tests diff two fixture trees on disk), the per-family one-line summaries, the STRUCTURAL field diff of a modified entry (arrays as added/removed items, the recordings map walked one level down, a chapter list collapsed to a count WHETHER OR NOT both sides carry one - a backfill ADDS the array, which is the case the rule exists for) and the budgeted render - which fits `--max-bytes` by dropping WHOLE entries and saying how many, never by cutting a line, and never drops the header or the per-family counts, because the counts are how a reader knows the tranche was larger than the summary. Two properties carry more weight than they look. ONE RECORD IS ONE LINE, structurally: a title is free text whose length is all the schema caps, so every line the render emits goes through `oneLine`, and a record cannot open a second line and forge a count, a warning or an omission line claiming nothing was dropped (the model is told to read the summary BY its shape, so a data-controlled shape is a data-controlled instruction). And the ENTRY COMPARISON IS RAW-BYTES-FIRST: every writer renders a pack through pkg/canonical, so an entry nobody edited is byte-identical on both sides and a memcmp settles it, with `canonical.Format` reserved for the pair that really differs (where it still answers "a re-indentation is not a change" for a hand-edited pull request) - measured 12.5s -> 5.3s on a 150-file chapter batch and 27.8s -> 15.6s on a 561-file intake import, with byte-identical output. Two git-level contracts are load-bearing and easy to get wrong: the changed-path listing passes `--no-renames` (a pack REBIND renames the file, since a pack's bound is its name, and rename detection reports only the destination - so the old path never reaches the comparison and every record in an untouched pack reads as ADDED, the exact storage-churn lie the tool exists to end), and the base side's CONTENT is read at the MERGE BASE, the same revision the three-dot path listing is taken against (a pull request's base sha is the base BRANCH's tip and moves while the branch sits open, so reading the bytes there would report every record another pull request merged in the meantime as removed by this one). The `git cat-file --batch` reader is strictly request/response, so a reply is always consumed WHOLE (a "missing" one-liner as much as an object), a failed read LATCHES the reader broken rather than answering from a desynchronized stream, and Close drains stdout before Wait - closing stdin alone would hang forever on a git blocked writing into a full pipe. And the TEXT render NAMES NO COMMIT (Base and Head ride the JSON only): it is ai-verify's context and so its reuse key, and every intake-sweep rebase moves both commits while the records stay put - a `range:` header line meant no rebased pull request's verdict was ever reused (#2961, six identical flags in a day), pinned by TestTextNamesNoCommit
internal/sqlitedsn  the read-only `file:` DSN a SQLite artifact path is opened with (`ReadOnly`) - a LEAF, shared by pkg/query's `Open` (metaserve's snapshot loader) and internal/issueform's works-artifact stand-in because a spliced `file:`+path is not a URI and a second spelling of that rule is a second chance to lose mode=ro silently (the package doc has the three characters and why); `ReadWrite` is the writable twin (path escaped the same way, `mode=rwc`, the driver's `_pragma`s), which metaserve's intake queue opens its operator-supplied path through
internal/ghhost     the two rules its callers apply to a URL that arrived as DATA - a LEAF, shared by pkg/release's asset downloader and internal/issueform's attachment fetcher. `Allowed` is the strict GitHub host allowlist and is asked of the INITIAL URL alone (each caller keeping its own extra hosts: pkg/release adds api.github.com); `HopPolicy` is what every REDIRECT hop is judged by and is deliberately NOT the allowlist - https and never an IP literal (the SSRF guard), but no host pinning, because GitHub chooses the CDN a download 302s to, has moved it before, and net/http already strips Authorization on a cross-host hop, so a hop allowlist would trade a guarantee we already have for an outage the day it moves again. `CheckRedirect` composes them with the hop bound (`DefaultMaxRedirects`, used when a caller passes 0 - never "unbounded", and the reason neither caller carries a constant of its own) and an `exempt` predicate that is nil in production and is how a test admits its own local server
internal/creditvocab the two tables of credits that name no individual (`Collective`: variant -> canonical, `Placeholders`: booking placeholders), a leaf both internal/importer and pkg/model's `IsGenericCredit` read, so the tables stay out of the public API; read-only, the rules for each stay in collective.go and libex.go
internal/unionfind  the one integer union-find (`Set`: `New`/`Find`/`Union`, the LOWEST index always the root, so components come out in input order) - a LEAF shared by internal/audit's W-DUP and L-MIX clusters and internal/importer's series resolution units; and, under `importer.personGroups` (the review's never-join constraints on top of a `Set`), its series same-person groups (seriesAuthors, whose slugs index first-seen, so a group's root is its earliest-seen spelling) and author clusters
internal/parallel   the one bounded worker pool (`Do(n, fn)`: GOMAXPROCS workers, each index handed out once, the caller owning one result slot per index so determinism is a property of the MERGE, never of the scheduler; a worker's panic is captured as a `*WorkerPanic` carrying its own stack and re-raised on the caller once the pool drains; GOMAXPROCS=1 is the plain loop). A LEAF shared by pkg/check's pack load, pkg/pack's survey (`Reader.prefetch` parses a family's files on the pool and caches only what parsed, so a broken file's Read answers exactly as before; `pendingFrom` warms each pack's render on it) and pkg/canonical's `CheckTreeExcept`/`WriteTreeExcept` (the first error in walk order is returned, as the sequential loop did). It is what took `metafmt --check --profile core` from ~124 s on one core to ~35 s on a 4-core runner's worth (GOMAXPROCS=4), byte-identical output and tree for --check and --write. Moved out of pkg/check (its `parallelDo`) when the second and third callers arrived
internal/raceflag   the one "was this binary built with -race" constant (`Enabled`, a `//go:build race` / `!race` pair - Go has no runtime predicate). The real-data tests ask it: pkg/check, pkg/canonical, internal/importer and internal/repair SKIP under the detector (minutes there, no coverage the fixtures lack; real-data.yml runs them without -race), and internal/recorddiff's real-checkout test diffs a bounded sample of the last commit. It replaced a `raceEnabled` test-file pair copied into each of the four skipping packages
internal/atomicfile staged output files: `Stage`/`StageIf` write beside the destination, `CommitInOrder` renames a set only once all were written, in the order given (libex-select commits its subset last); a failed run leaves none of them, and its non-zero exit is the rest of the contract
internal/reportdir  the shared plumbing of the two tools that write a REPORT DIRECTORY beside the data tree (internal/audit, internal/repair): the containment guard that refuses an -o inside the data root (with the SYMLINK resolution the comparison needs - a link outside the tree pointing into it defeats a lexical test), the buffered NDJSON writer both reports are made of, the thousands-separator renderer and the two-column table their markdown summaries read better for, and the one-line "first problem" of a failed load. None of it is a rule about data, which is why the two tools can share it without either reaching into the other
internal/remediate  metaremediate's business logic: the ONE-OFF repair that folds GraphicAudio's multi-part dramatized products back into one work per book and gives the series slots those parts hijacked back to the plain text editions. Cohort gate is the PUBLISHER, not the title marker (other publishers really do spell a series volume "Book 1 of 10"); it plans the whole change - merges, same-ASIN twin collapses, series repairs - before writing a byte, and a book it cannot resolve unambiguously is left exactly as it was and named in the report (author splits, a part with several recordings, a slug another work holds, an ambiguous plain twin, a series position two works would share). Reads the tree ONCE outside the store's parse cache, writes through pkg/pack, deterministic and idempotent. See scripts/README.md for the operator flow
internal/titlerule  the RULE PRIMITIVES the audit (and, next, the repair pass) judge titles, series names and person names by: what a retailer's decoration looks like (`Decorations` over a priority-ordered table), a trailing " | <author>" a store's page title appends (`StripAuthorSuffix`, authorsuffix.go: only against the caller's known authors, so intake-only; the bulk importer's catalogue titles never carry it), what a title reduces to once it is removed (`Clean`), the comparison keys (`CompareKey`, `FoldKey`, `SeriesKey`/`SeriesSagaKey`), the slug-shape predicates, `OneEditApart`, the SERIES NAME equality every writer joins a series by (`SameSeriesName`/`SeriesNameKey`, seriesname.go - see internal/importer), the series QUALIFIER reader (`ReadSeriesQualifiers`, seriesqualifier.go: a name's trailing edition group - the very vocabulary `SplitEditionName` reads, through one shared peel - and trailing reading-order group, a closed vocabulary of nine phrases - eight measured over the dump and the tree, plus "reading order" - mapped onto the model ordering enum and exported as `OrderingOfDecoration` over a single group's `DecorationKey`, which is also internal/audit's SER-DUP ordering-qualifier test (`isOrderingDecoration`), so the two cannot keep separate vocabularies, giving the base the importer's qualifier index keys by; `SeriesNameGroupKey` / `SeriesName.Key` is the one slug-plus-`SeriesNameKey` key the importer's claim grouping, its qualifier index and internal/audit's L-MIX all read), and the CANONICAL-CHOICE ladders (`WorkRank`/`SeriesRank`) - so a report and a repair can never name different survivors. language.go reads the one LANGUAGE statement a title or series name makes about itself, the own-language edition decoration (`EditionLanguage` over a record's title and subtitle together, `EditionLanguageOfDecoration` over a `DecorationKey`, `SplitEditionName`, `StripEditionLanguage`, `SameUntranslatedTitle`, `NamesALanguage` - a language word outside the edition decoration, the course shape), plus `IsDramatization`, for L-MIX's title-language, `StatesDramatization`, for works/match reading a request's own text, and `DramatizationOf`, what a work's title says of a recording that says nothing of itself (`model.Recording.IsDramatization`), for works/match and T-LINK; titlelang.go holds that subclass's two weaker title readings - `GlossOf` (a trailing "[Y]" that glosses a non-English title: not a language edition, dramatization, collection, tie-in, number, the record's series name or a recording's publisher, its head carrying no English function word) and `TitleFunctionWords` (two distinct function words of one language, none English, from closed per-language lists net of an English set built on `titleStopwords`; every language the edition vocabulary states has a list or a commented exclusion, `TestEveryEditionLanguageHasAFunctionWordDecision`); its language words are `model.LanguageWords` with the edition-only spellings layered on ("Castilian Spanish", "Fench", and "Persian" - the one decoration language in the tree the importer's table does not map). qualifiers.go holds the three TITLE QUALIFIERS that state a product fact rather than the book - a MARKETPLACE edition ("International Edition", `DecMarketEdition`), a NARRATOR credit (`DecNarrator`, over `NarratorLeadIns` - gelesen von, narrated by, gesprochen von, the very list internal/importer's mid-title strip reads, unchanged from when it lived there - plus `TitleOnlyNarratorLeadIns`, "read by", which the trailing strip alone reads) and an ADAPTATION label ("(Dramatized Adaptation)", `DecAdaptationLabel`, whole bracketed groups only, a split-release part keeping it) - each removed by `Clean` and `StripDecoration` only as a WHOLE bracketed group, quoted run or separator-led trailing segment, a narrator credit additionally bounded to a NAME (two to six words, first and last capitalized, only name connectives between, no object lead, digit, bracket or inner segment separator: "Tarzan - Narrated by William Martin 2" is a volume, "Murder: Read by Candlelight" and "The Book Thief: Narrated by Death" are prose; every real credit in the tree and the dump is a full name), so "Narrated by the Author: ..." and "...Classic Narrated by Chandler Craig" stay; a title that is ONLY a qualifier is not filed as a decoration; plus `foldBrandPossessive`, a comparison-only fold of a leading two-or-three capitalized-word possessive with no article or possessive determiner ("My Sister's Keeper" stays), run by `Clean` AFTER the series strip ("Tom Clancy's Oath of Office" compares as "Tom Clancy Oath of Office"; "A Doll's House" and "Dragon's Magic" do not - a fold anywhere formed one wrong group in 22; raw `CompareKey` callers do not get it). Measured over the 282,052-work tree (c7ef08466), where 51 titles carry "International Edition" (48 with a same-author twin W-DUP clusters, 3 with none) and 29 hold a narrator lead-in (27 stripped): W-DUP 2,818 -> 2,891 clusters and non-advisory 129 -> 192 (65 in - 44 International Edition twins, 19 brand pairs, Lock In, the three ESV Audio Bible narrations - and 2 out, below), W-TITLE non-advisory retitles 22,323 -> 22,391, metacheck's census 1,503 -> 1,576, every other audit class byte-identical; the writer guards now refuse a decorated self-variant ": International Edition"/", Read by X" of 280,279 of 280,280 keyed works where 957 met it before (", Read by X" 280,267, "(Narrated by X)" 280,220 against 957 and 277,222). A LEAF on purpose: these rules were born inside internal/audit, which imports pkg/check, so nothing pkg/check could reach was able to call them and every other consumer would have needed a copy. It is now a TRUE leaf - pkg/model and nothing else - which is what the intake-time duplicate prevention needed: `IdentityTitleKey` (the normalized work identity, `CompareKey` over `Clean`) is read by internal/issueform, internal/importer AND pkg/check, and the old arrangement (reaching internal/importer for the edition marker and the initials key) made those last two impossible to serve. So the edition-marker rule MOVED down here (edition.go records the move; internal/importer strips through `StripEditionMarkers`) and the `MarkedNameKey` re-export went away (internal/audit, its only caller, asks the importer directly). `IdentityTitleKey` returns NO IDENTITY for a title whose cleaned residual does not name a book (`CarriesIdentity`), which is the guard that makes it usable as a duplicate key at all: the packaging residuals ("the", "boxset", "omnibus") name no book, and a one-word series name used to be excised from its own titles, so "Cars 2" and "Hawk 2" both reduced to "2" - 199 purely numeric keys over 3,287 works in the tree (the boundary anchoring below is what retired that half of the hazard: a name mid-title is no longer removed at all). Beside it lives the key's SOUNDNESS CONDITION, `SameTitleUnderCommonSeries`: the key is one-sided (one title, one series name), so two records meeting on it is evidence only when the decoration each of them shed was the SAME decoration - read both titles against ONE name, either side's, and the keys must still agree. Two different books whose subjects were each removed as somebody else's series name meet on the template that is left ("Cold War: A History from Beginning to End" against "The Hundred Years War:" the same), which is how a live wave proposed 5 wrong merges non-advisory. It is read by the MERGE path only (internal/audit's `vetoStrippedSeriesDiffers`) and deliberately NOT by pkg/check's pairwise predicate: in the census direction the same rule costs 58 groups to gain 3, and about half of what it removes is a real duplicate under a series with two names, whose duplicate PREVENTION the two writer gates rest on - a refusal is recoverable, a deletion is not (the trade that withdrew the welded-function-words layer; the measurement is recorded on both sides).
                    **`Clean`'s SERIES REMOVAL IS BOUNDARY-ANCHORED**, through `stripSeriesAtBoundary` - the very rule the retitle proposal uses, not a second spelling of it: a whole leading segment, a whole trailing segment or a whole bracketed group comes off, and a name spelled mid-title stays. The excision it replaced was the copied `stripSeries` reached through `CleanTitle`, and it was the one mechanism behind the retitle proposal's measured 55% wrong rate; the KEY kept it after the proposal was fixed, which merged two different travel guides ("New Orleans: The Best of New Orleans for Short Stay Travel" and its New York twin both reduced to "The Best of for Short Stay Travel") non-advisory in a live repair wave. The anchoring is the WHOLE fix: the key deliberately does not read the retitle proposal's fragment test (`hasDanglingConnective`) in either arm, and both refusals are measured - its EDGE arms cost 8 correct merge proposals for no false one ("At the Mountains of Madness" is a poor title to WRITE and a perfectly discriminating key), and its INTERIOR arm (two function words abutting, the scar of a mid-title removal) was tried and withdrawn: it prevented zero wrong merges, cost one correct cluster, three correct retitles and one census group, and silently emptied the key of ~198 works whose titles merely abut two function words ("To Have and to Hold", "For Better or for Worse", "Murder in E Minor", eleven volumes of "Girls from da Hood") - which the intake gate and the importer's create guard read as "no identity to collide with", losing those works their duplicate PREVENTION. `hasDanglingConnective` does now tokenize through `identityWords` rather than a raw ASCII split, which had cut every accented word in half and read the half as a stranded article ("astronomía" -> "a"), refusing the Spanish catalogue wholesale. Measured over the 279k-work tree: W-DUP 4,596 -> 4,910 clusters, its non-advisory merge pairs 2,014 -> 2,112 (29 withdrawn, 127 found), metacheck's census 2,881 -> 3,160 groups, W-TITLE's non-advisory retitles 23,080 -> 23,133. One of the 127 found pairs was filed as WRONG ("Hellmervick" beside "Hellmervick, Book Two: The Black Forest", #2230) and turned out to be RIGHT: libex lists both ASINs (B0F5QTRQMM, Martin Landry; B0GCFY9F4H, Alexis Parker) at position 2 of the one series "The Black Forest", whose position 1 is the different book "The Black Forest", so they are two narrations of one book, and the reviewed wave 730ba907d8 merged them (`hellmervick-book-two-the-black-forest` is a tombstone onto `hellmervick`). The shape is the retailer's "<Title>, Book N: <Series>" spelling of the series position - "Hammered: The Iron Druid Chronicles, Book 3" with the marker before the series reference instead of after it - so the marker never attaches to the book's own title. A merge veto on that shape (a member's title is another member's whole title followed by a volume marker) was proposed there and DECLINED, measured over the 302,279-work tree on 2026-11-03: of the 8 non-advisory W-DUP merge proposals left, none carries the "Book N" shape and one carries the general one ("Andersen's Fairy Tales, Volume 1", a volume 1 `vetoLaterVolumeOfPlainTitle` deliberately leaves to the merge), and the veto is wrong by construction - the cluster forms only when the trailing segment is a series name the title is cleaned against, the cases where that series places the plain title elsewhere are already `vetoStatedVolumeElsewhere`'s and `vetoPositionConflict`'s, and what is left is exactly the catalogue-confirmed duplicate. The one exception is a residual that IS its numbers and whose numbers name a book (a year, a date range - `numericIdentity` over the existing `numbersAreIdentity`), bounded to a residual with no WORDS in it, since "Level 1 Lessons 1-5" holds three numbers and named 36 Pimsleur courses alike. `StatedVolume` reads the three volume spellings `markerSeq` cannot - a DIVISION-class ordinal ("Season 2", "Level 3", which the key drops as packaging), a ROMAN numeral ("Volume II", which it drops as a marker) and a WORD number ("Book Two", which `wordVolumeMarker` matched all along while capturing no number, so the key lost it - inside a decorative group, "Wildwood (Book One)", or with the tail the series strip leaves dangling, "Hellmervick, Book Two: The Black Forest" - and nothing stated it back) - and `SameStatedVolume` compares the whole SEQUENCE of division markers, in EITHER number spelling, so "Level 1 Lessons 1-5" and "Level 1 Lessons 6-10" disagree where their first numbers agree (the sequence also reads "chapter", never as a volume, so LibriVox's one-project-per-chapter histories - "(Volume 1, Chapter 02)" - disagree with their sibling chapters; an unreadable chapter number is skipped rather than voiding the sequence, and StripDecoration's unnamed-part refusal reads it too, so "Lord Primcock: Chapter One - The Vanity Mirror" is no longer proposed as "Chapter One - The Vanity Mirror"); all three widenings are layered in rules.go/identity.go rather than in the copied `match.go`, so internal/audit's own volume measurement (taken with `BareSeq`) is untouched and no widening moved W-DUP's cluster count (the boundary anchoring above did: 4,596 -> 4,910). The word arm's vocabulary IS `wordVolumeMarker`'s own (one..twelve, now shared constants so the rule that STRIPS the shape and the rule that READS it back cannot drift): a title saying "Book Thirteen" keeps those words through `Clean` and discriminates on its own, so there is nothing there to read back. Measured over the 277,618-work tree it moved 7 clusters out of `title-author` into the advisory `volume-conflict` subclass ("Prepper's Crucible, Volume Two", "Cinders & Ashes Book Three", "The Infinity Dungeon (Book One)", "Legacy Wars: Part Three", "Long Road to Survival ... Book Two", "Other Seasons ... Volume One", "Twilantia ... Part One") and 9 groups out of metacheck's census (1,861 -> 1,852) - every one of the 7 ALREADY advisory, so the non-advisory merge set is unchanged at 78 proposals / 109 pairs with nothing entering it, and W-NOSERIES, W-TITLE and every other class byte-identical. Issue #2258 closed the two gaps that widening left, and its review bounded the fix; the rule is stated ONCE, on titlerule's VOLUME STATEMENTS. (1) A DIVISION marker numbered in WORDS ("Wildwood (Season One)", "Powder River - Season Four") is read too, through the number arms `divisionSequence` uses (`divisionNumberArms`, one reader `readDivisionNumber`) - but only in MARKER POSITION (`divisionMarkerAt`: it opens a title segment and closes one, at `divisionSeparators` = rules.go's `segmentPunct` plus the slash, brackets and a spaced dash), because "Season", "Series", "Level", "Unit" and "Lesson" are ordinary title words ("Level One Dropout", "A Series Two-Step" state nothing). (2) WHICH of several markers is the volume is a TIER order - `BareSeq`, then a volume marker in roman numerals or words, then a division marker - with POSITION deciding inside a tier and an unreadable match passed over for the arm's next one; the roman rules require a separator ("Parti Animals" read "Part i"). When those tiers find no marker, a series name followed by a number before a subtitle also states a volume: one to three digits, or a single-letter roman numeral (I, V, X) after a series name of two significant words or more, the two spellings the key drops with the series name (after one word the letter is as often the name's own: all five of Striker's books are "Striker V: ...", at positions 1 to 5). For example, "The OP MC 2: The God of Winning" states volume 2 when the series is The OP MC (#2926), and "Hell Divers V: Captives" volume 5 of Hell Divers (#3193). A longer numeral ("Hell Divers II: Ghosts") stays in the key, so the sequel keys apart without a reading. The rest of the title can withdraw it: a range ("Sternkreuzer Proxima 13 - 15", "Amaranthe I - III"), its own division numbers ("Multiple Love 2: Books 4-6") or the series with another number ("Z-Risen 1: Outbreak and Z-Risen 2: Outcasts") states no volume. Measured over the 304,810-work tree (2026-12-18): the reading fires on 704 memberships (25 of them roman, in 16 series), metacheck's advisories and metaaudit's report byte-identical; the roman readings disagreed with the recorded position only for "Striker V" (V is part of the product's name) and two Amaranthe omnibuses recorded as ranges, both one-word series names. The two-word floor takes those out, and with them SPQR, Necroscope and The Academy, which return to no reading: 14 roman readings in 11 series remain, each at its recorded position. The tiers are kept rather than flattened into "earliest marker wins" on measurement: over the 14,366 memberships whose title states a volume, the flat order agreed with the recorded series position 57 times more and 27 times LESS than the previous rule (every loss a nested serial whose volume is the INNER number); the shipped rule agrees 27 more and 0 less. (3) WHO READS WHICH is a VALUE, `titlerule.VolumePolicy`: `ReaderPolicy` (every spelling) for internal/audit, whose readings can only withhold a MERGE, and `WriterPolicy` (no word-numbered division) for everything that decides or counts a CREATE - the importer's positive test, contradiction test and title-arbitrated placement, the intake gates, and metacheck's census through `check.WorkIdentity` (which precomputes each keyed work's `VolumeStatement` beside `seriesOf`), so the three defences still agree about what one book is. A writer turns a reading into a create twice over - a stated volume nothing places mints the row, and two stated volumes that differ veto the match - and with ReaderPolicy there a decorated second listing of 19 catalogued works (the "Stranger Things: Season One" shape) flipped from refused to minted. Measured over the 279,367-work tree against the previous rule: 84 new word-numbered division readings for the reader and none for the writer, one reading lost ("Epi-paleo Rx", "Ep"+"i"), no value changed on today's titles (a title carrying a word/roman volume marker beside a division marker does read differently - "Book Two, Season 3" 3 -> 2 - pinned by tests); writer decisions on a decorated self-variant of every work change for 1 work ("Epi-paleo Rx", create -> refuse); writer contradictions between same-key catalogued works 0; metacheck's census 1,866 -> 1,866; metaaudit identical but for W-DUP notes. A volume-conflict note labels a member with `VolumeStatement.Label` ("2 [1/2]", "[1]" for "Books 1-3"), injective over what `Agrees` compares, which took the 79 notes that named NO volume to 0. `StripDecoration` is `ProposeTitle` with a typed REFUSAL code, so the intake gate branches on the reason - `residual-names-no-book` and `residual-is-a-fragment` are a maintainer's, the rest leave a submitted title alone - rather than on prose. `match.go` is a documented COPY of audiosilo-server's pkg/match (the seriesForms/seriesRefIn behaviour postdates that repo's v1.9.0 tag and a replace directive is not CI-resolvable); its header ENUMERATES all nine deltas from the source rather than claiming byte-identity, and every widening lives in rules.go so the copy stays re-diffable. Delta (9) is THE PUNCTUATION FOLD (rules.go): an apostrophe is folded on BOTH sides - `removeFoldBounded` lowers through `lowerFold` (every glyph of the one `apostropheGlyphs` list, which `apostropheSplit` is built from too, mapped to the straight one) with its rune-offset mapping advancing by `lowerFoldRuneLen`, so the cut still lands on the original bytes and a retitle keeps the title's own glyph, and `SeriesRefIn` compares a folded title against forms lowered once per name in the forms memo - while a SEPARATOR is expanded (`withSeparatorVariants`, at most three spellings, a no-op for a name holding none) ONE-WAY: a colon in the NAME matches a spaced " - "/" – " in the title, one dash matches the other, a dash in the name never matches a title's colon. So finding and removing a series name read "The Tournament at Gorlan: Ranger’s Apprentice - The Early Years, Book 1" against "Ranger's Apprentice: The Early Years" and every reader of the forms (Clean/IdentityTitleKey, ProposeTitle, SeriesRefIn, the census, both writers) treats a typographic spelling exactly as its straight twin; internal/audit's series-name index lowers through the exported `LowerFold` and reports the form it found written as the title writes it (`SpelledAsIn`). Measured on an ordinary title against origin/main: SeriesRefIn 94 -> 88 ns and 1 -> 0 allocs, Clean 4.92 -> 4.86 us and 42 -> 38 allocs. The symmetric fold was measured first and made one regression ("Quicksilver: Saga Alquimia & Fae, Vol. 1" read as the series "Quicksilver - Saga Alquimia"), hence one-way. Measured over the 282k-work tree: metacheck's census 1,491 -> 1,492 (the Gorlan pair), W-DUP +4 mechanical merges (Gorlan, Twilight, a Marvel Cosmic Quest volume, The Hitchhiker's Guide), W-NOSERIES +20 advisory only, W-TITLE mechanical 22,339 -> 22,370 - mostly wrong leftovers replaced ("Emergence: Jake’s Dragon" -> "Emergence"), plus three curly titles now meeting the class's existing weak shapes their straight twins already hit ("Charassi’s Fae Queen: Six Book World Boxset" -> "Six Book World Boxset", "...: Compete Season One", the "Books 13 - 16" range cut to "Books 13"). Those three are now closed by TWO MORE `StripDecoration` refusals, which every caller inherits (W-TITLE, W-DUP's clean-twin rung, the intake strip - internal/issueform maps both onto "proceed with the title as submitted"): `residual-is-a-part` (the series name came off the FRONT - the first two significant words changed, so a shared article or first word is not the head surviving - and what is left `statesPart`: a collection statement, or a division/volume through `divisionSequenceOf`; a name removed from the tail or a bracket leaves the title's own head, "First Command Box Set: Spacers, Books 1-6" -> "First Command Box Set", and is not asked), and `proposal-cuts-a-range` (the proposal keeps one END of a stated range, each end recognized by its own context in the title; dropping a whole range is the existing, reviewed collection shape and is not a cut). W-TITLE additionally withholds (advisory, `namedAfterTheBook`) a series-name strip whose series is one book's own EDITION series - `SplitEditionName`, this work alone at position 1, its base the title's head - six records, 22,206 -> 22,200; it reads membership, so it lives in the W-TITLE caller and the intake strip does not move. pkg/check's `SeriesNameIn` picks the longest MATCHED spelling consistently (`titlerule.FormWeight`, a separator variant weighed as the spelling it varies). Measured: W-TITLE mechanical retitles 22,370 -> 22,206 (154 part - 126 collection, 28 volume - and 10 range; all 38 volume/range and a 32-record collection sample reviewed as wrong proposals withheld), 27 advisory records gone, every other class byte-identical. recordingqualifier.go is the series RECORDING QUALIFIER reader (`StripSeriesRecordingQualifiers`): trailing bracketed groups from closed vocabularies - a narrator lead-in (`SeriesNarratorLeadIns`, MOVED here from the importer's `seriesNarratorQualifiers` unchanged, plus `narratorCredit`'s name-bounded "(Read by X)"), abridged/unabridged/gekürzt/ungekürzt, full-cast, dramatized (`recordingFormatPhrases`; every group the strip removes is also a `seriesNote` catalogue note, through `recordingGroup`, so "(Hörspiele von X)" is both) - any number of them, an edition or ordering group among them KEPT in place, plus a trailing separator-form narrator credit under the title rule's own bound ("Harry Potter - Gesprochen von Rufus Beck"). NOT read: language editions, reading orders, collections, Hörspiel/radio runs and "(Narración en Castellano)". Measured over the tree (2026-10-11): 189 of the 196 names the broad pattern matches, every one a production statement (127 abridged, 23 gekürzt, 8 unabridged/ungekürzt, 25 dramatized, 1 full-cast, 5 narrator credits). variants.go is the closed US/UK SPELLING table (`SpellingVariantKey`, armour/armor, colour/color, grey/gray, travelling/traveling, ... whole words only, no suffix rules, words that are also unrelated common words left out) plus `SameVariantTitleUnderCommonSeries`; it is NOT in CompareKey or IdentityTitleKey, and its one reader is W-DUP's extra key
internal/audit      metaaudit's business logic: the READ-ONLY, deterministic data-quality audit. Twelve detector classes plus the LOADER carry-through, over one pkg/check load - near-duplicate works (W-DUP, keyed through `titlerule.IdentityTitleKey` - the same normalized identity pkg/check's census and both writers' duplicate guards key by, so a pair this class clusters is a pair they would refuse to re-create - plus `check.IdentityEqualWorks` (the project's own work-identity rule, so a fork whose author list gained a role-credited contributor still meets its twin) and confirmed pairwise, with the series-embedded-in-the-title derivation that finds a retailer's second record of one book; language splits use pkg/check's `languagesCompatible` semantics so an UNKNOWN language never separates a work from its twin, and a cluster whose titles CONTRADICT each other about a volume is filed as volume-conflict with no merge proposed - the contradiction is titlerule's (`VolumeStatement.Agrees` under `ReaderPolicy`), so the division-class ordinals, the roman numerals and a nested division SEQUENCE ("Level 1 Lessons 1-5" against "Level 1 Lessons 6-10") are all read by the one vocabulary, while W-NOSERIES's position proposals keep the narrower `BareSeq` they were measured with; THREE EXTRA KEYS beside the identity key, all W-DUP's alone, so W-TITLE, W-NOSERIES, the census and the writers are untouched by them: the embedded-series key, the US/UK SPELLING key (`titlerule.SpellingVariantKey`, only where a derivation has an identity key; the stripped-series soundness veto is asked in its own terms through `SameVariantTitleUnderCommonSeries`, since under the plain key the two spellings never agree - measured: +24 clusters, 23 mechanical, all UK/US editions of one book), and the SUBSERIES-TAIL key (`seriesTailKey`: a title "<P>: <R>" whose head is the post-colon tail of a series name - "The Royal Ranger" of "Ranger's Apprentice: The Royal Ranger" - of 2+ significant words, held by a series sharing an author with the work, cleaned against P; SeriesForms deliberately has no tail form because a two-word tail is an ordinary phrase - measured: +6 clusters, the five Royal Ranger volumes mechanical and Duel at Araluen advisory on its slot), decorated titles (W-TITLE, title-only - a slug is identity and is never proposed for change, and a proposal that would reduce a title to packaging is withheld rather than made), unmodeled series memberships (W-NOSERIES), per-series integrity (S-INTEGRITY - its old minority-language review is L-MIX's now - whose position grammar is `importer.NormalizeSequence` for acceptance and canonical spelling plus `model.ParsePositionRange` for the span - in that order, since the span reader is a ParseFloat and would otherwise mint slots for values the model rejects), duplicate and parenthetical-decorated series (SER-DUP / SER-PAREN, the latter proposing nothing because a parenthetical is often a deliberate second ordering; SER-DUP's merge is guarded by the three NAME-level vetoes in `seriesdup.go` - language, a collection name on one side, a parenthetical decoration (judged by what it SAYS, `titlerule.DecorationKey`, so bracket style and spacing are not a difference: two different decorations or a one-sided one veto, one decoration on every member does not, and a one-sided ORDERING qualifier - a closed vocabulary, "(Published Order)" - stands down only where its list IS the undecorated survivor's, every membership at the same slot and none more or fewer, while a one-sided ABRIDGED format qualifier - "abridged"/"gekürzt" only, never "unabridged", a dramatization, Hörspiel, radio or full-cast - stands down where the undecorated survivor already holds each of its memberships at the same slot, a part of the list being enough (abridgement is the recording's `abridged` field, and only some volumes are ever abridged; `oneSidedFoldMovesNothing`, one mechanism for both vocabularies); a decoration holding text the ASCII slug cannot write - Cyrillic, CJK - is never read as agreeing with another; the members of a vetoed group sharing ONE decoration are proposed again apart, as the `same-decoration` subclass keyed `<group>[<decoration>]`, which is how the two French "Throne of Glass" spellings fold while the group holding the English series and the German edition stays advisory. Measured: non-advisory merge-series 4 -> 7, exactly those shapes; the broader "any one-sided decoration that moves nothing" would add 57 more, 42 of them "(Abridged)", and is deliberately not taken as a whole - only its abridged half, through the closed vocabulary above. The abridged arm (languages Phase 6) folds only where every work the abridged spelling lists has a recording stating `abridged: true` - otherwise the series name is the only record of the abridgement and the fold would erase it. It took non-advisory merge-series 4 -> 48 over the 281,682-work tree, all 44 new ones a plain series beside its "(abridged)"/"(gekürzt)" spelling, every other class byte-identical but the reason text of SER-PAREN's decorated-pair records; 3 more (amelia-peabody, pia-korittki, womens-murder-club) stay advisory on that recording guard, and 7 because their group holds other series a veto stops) - plus the four MEMBER-level ones in `vetoseries.go`, which came out of an EXHAUSTIVE review of every non-advisory merge-series proposal the class made (all 694, against the full membership/authorship/language of the 1,443 series involved): 586 were wrong and 39 undecidable, and 36 of the 106 a repair run would have applied cleanly would have folded two different franchises into one public series slug. The evidence the name-level rules could not reach lives in the MEMBERS. **AUTHOR AGREEMENT** (`vetoSeriesAuthorsDisjoint`) is dominant - 581 of the 694, and ALL 36 of the applied ones: a normalized name collision ("Absolution", "The Academy", "Renegades") is two romance or LitRPG franchises far more often than two spellings of one. Asked at both levels a fold makes a claim at - the SIDE (against the TARGET, not pairwise, or a third franchise rides along on the two that agree: `doctor` is two E L Todd spellings plus somebody else's "The Doctor") and the MEMBER (a work the fold MOVES that shares no author with the target, which is `kingkillerchronicle`, whose loser contributes the Dozois/Martin/Gaiman/Flynn anthology "Rogues" at 1.5) - and compared through `samePersonSpelling`, not by id, so a PEOPLE-family fork cannot manufacture a veto (`girlfromthestars` is disjoint only because Cheree Alsop's records forked into `cheree-alsop` and `cheree-lynn-alsop`; never a pair a reviewed merge-people rejection names, `index.distinct`; the rungs are P-DUP's own three keys plus the middle-name insertion P-DUP does not report). It refuses one CORRECT proposal, `jackryanjr`, and rightly: a ghostwritten franchise really is author-disjoint, and "a human should confirm" is what an advisory says. **MEMBER-LEVEL COLLECTION EVIDENCE** (`vetoSeriesCollectionMembers`, 17 of the 36): the name-level rule cannot see a plainly-named series whose members are all omnibuses, so the members are read two ways - every TITLE a collection (`titlerule.IsCollectionIn`, read against that series' own name), or every POSITION a RANGE against single slots on the other side (a range IS the "covers those volumes" statement, which is what reaches the three Bayne omnibuses at 1-3/4-6/7-9 whose titles say nothing). Judged WHOLE, so a series that merely HOLDS an omnibus is untouched, and exempt for a loser whose memberships are already in the target at the same slots (nothing moves, so nothing can land in a volume's place - `mephistosmagiconline`). **ORDERING AGREEMENT** (`vetoSeriesOrderingDisagrees`, 39): a fold is only ever sound as retiring a spelling whose memberships the survivor already holds at the same slots, or adding ones it has room for; everything else - the same slot holding different works (`barsoom`), the same work at two slots (`parasolprotectorate`) - needs a human to choose an ordering. Slots compare through `importer.SameSlot`, the same rule internal/repair refuses on, so the two passes cannot disagree about what a conflict is; these were being refused at PLAN time rather than on the merits, so the audit was publishing them as mechanical work. **LANGUAGE ON THE MERITS** (`vetoSeriesLanguagesDisagree`, 9): the rule it replaced compared the sides' strict MAJORITY languages, and a tie has no majority, so a side contributed NOTHING to compare - which is how the French edition of Hyperion (en 2 / fr 2) stayed mechanical. A veto asks "does anything disagree", so it is now any two STATED member languages across two sides (an unknown still separates nothing). The one-work-loser shape the review measured separately (31 of the 36: a loser holding ONE work landing in a free slot, invisible to any position check) is deliberately NOT a veto of its own - author agreement already refuses every one of them, and 36 of the 69 CONFIRMED-correct proposals are one-work losers, so a veto on the shape would cost the class half its mechanical path to catch nothing new. Measured over the review: the non-advisory merge set goes 694 -> 66, holding 66 of the 69 confirmed-correct proposals and NONE of the 625 wrong-or-undecidable ones; the three it costs are `jackryanjr` (correctly advisory, above) and `crowbrothers`/`londoncoven`, where a box set at 1-4/1-3 folds into the series of the volumes it collects and which slot it should hold is a human call. The metarepair dry run over the same tree goes from 106 applied / 588 refused to 66 applied / 0 refused. A further STATED rule, `vetoSeriesOrderingFamily`, withholds a group holding two members of one ordering FAMILY - one `model.Series.OrderingPrimary` comparison, so one's `ordering_of` naming the other and both naming one primary are the same test: two reading orders of one franchise are views to keep, not spellings to fold. It moved nothing when it landed, since no record carried the field. Under a group withheld for an ordering family or a translation, the FAMILY FOLDS are proposed apart (`seriesfamily.go`, one proposal per plain loser keyed `<group>/<loser>`, Others that loser alone, so a reviewed acceptance never goes stale as a sibling lands): a PLAIN member - no ordering_of names or carries it (`index.variantsOf`), no translation_of touches it (`index.translationNeighbours`, the one link index L-MIX reads too), stating no ordering or the target's (the field, else `titlerule.ReadSeriesQualifiers`), in no other language, and not folded by a mechanical same-decoration subgroup - is judged against each FAMILY member as a pair by `foldOnto` (eligibility, then `retiresCleanly`: the whole veto list plus `foldMovesNothing` - a fold only retires; adding to a reading order is an ordering claim), the one pair judgement ordering-twin shares. Two veto refinements serve it and every SER-DUP group alike (moving no whole-group record on the tree): the decoration veto stands down when every decoration only RESTATES the target's stated `ordering` field (`decorationsRestate`, so "(Author's Preferred Order)" on a series stating recommended distinguishes nothing), and the ordering-agreement veto names a renumbering apart (`renumberedOnto`, its reason opening with `renumberedVeto`). A family member is the only target, so a target here is never a loser. `family-spelling`: exactly one member passes - mechanical onto a primary, ADVISORY onto a variant, because the importer's qualifier index (internal/importer/seriesqualified.go) reaches a variant only under its stated ordering and the retired plain name would then reach it only through the slug tombstone, which joins without comparing names; several passing members are settled by a CONTAINING plain spelling's resolution (`closesToRoot`: "The Kingsbridge Novels (abridged)" closes onto "Kingsbridge" with "The Kingsbridge Novels" - advisory whenever a container resolves there only as a REVIEW, whose best match is review-level evidence) or are a review; none passing names the member sharing the most same-slot works in a REVIEW carrying the vetoes and the W-DUP clusters holding each conflicting slot, never mechanical beside the work merge that would unblock it. `family-renumbered`: a loser stating the target's ordering and listing only its works, in the same relative order, under other numbers (Ranger's Apprentice's Audible numbering omitting The Lost Stories) - ALWAYS advisory, Field `position` (`audit.FieldPosition`, rendered "keeping <target>'s numbering"), which internal/repair applies keeping the target's numbering. `ordering-twin` (`seriestwin.go`, ALWAYS advisory, keyed `twin/<orphan>` so no slug can collide with a group key): an ungrouped series stating an ordering that is its own primary, folded (`foldOnto`, forced advisory) onto the ONE same-ordering non-variant sharing `titlerule.SeriesFranchiseKey` (SeriesKey also peeling a trailing " universe"/" saga"), an author, every membership at the same slot and every pair veto - "The Jack Ryan Universe (publication order)" onto "A Jack Ryan Novel (publication order)"; a series a translation_of link touches is neither side, and a "<parent>: <sub>" name headed by the other side's base is refused, in both directions, so a sub-series (Rincewind beside Discworld) never folds onto its parent. Measured over the 282,027-work tree at landing: SER-DUP 2,084 -> 2,089 records, every other class and every other SER-DUP record byte-identical; 4 family-spelling (one advisory fold onto a variant, the-kingsbridge-novels-abridged -> kingsbridge, and three reviews - Narnia, The Kingsbridge Novels, Ranger's Apprentice (published order) - each waiting on work merges W-DUP does not yet cluster), 0 family-renumbered (Ranger's needs its Royal Ranger works merged first) and 1 ordering-twin (Jack Ryan); no new mechanical proposal, the merge-series dry run unchanged at 0 applied / 0 refused), TRANSLATION LINK candidates (T-LINK, `translink.go`, ops `add-work-link` / `add-series-link` - Target's `translation_of` gains To, in the family the op names - proposed from the ONE statement a record makes about its own language, a bracketed own-language edition decoration read by `titlerule.EditionLanguage`/`SplitEditionName` over a CLOSED vocabulary: "<Language> Edition" for every language of the project's one word-to-code table (`model.LanguageWords`, the importer's language mapping - so the two cannot drift, a guard test pins it) plus "Castilian Spanish", "Deutsche Ausgabe", "edición en español", "edizione italiana", and the tree's one "Fench" misspelling. Two subclasses, one per op. `series-edition` (`add-series-link`, candidates bucketed by SER-DUP's shared `seriesKeyIndex` tight key and gated by `titlerule.EditionLanguageOfDecoration` over its decoration key): a series named "<base> [<Language> Edition]" whose derived language IS that language, linked to the ONE other series named <base> (the importer's `SeriesNameKey` equality) sharing a member-work author (`samePersonSpelling`, so a forked person is no miss) and deriving another known language; advisory where that base derives anything but `en` (the decoration is the US Audible marketplace's convention, so its base names the English series, and a base from another marketplace is often itself a translation - harry-hole de, primal-hunter fr - while Vernon Subutex [English Edition] -> fr is a real non-English original), is itself edition-named, or has a member translator-credited or own-language-decorated. `work-edition` (`add-work-link`): a work whose title or subtitle states its OWN language's edition is a translation, linked to the ONE work in another language that is the same book by `check.WorkIdentity.SameBookInAnyLanguage` (the identity predicate with only its language rule removed) and states no translation itself (no decoration, no translator credit - a translator credit marks a translation, never an original, and alone proposes nothing: 11 pairs, several wrong, `madame-bovary` en being itself a translation); MECHANICAL only where the title is the original's LEFT UNTRANSLATED (`titlerule.SameUntranslatedTitle`, CompareKey after both sides' edition decorations and markers come off), since the key is wider on purpose and a link asserts more than "not contradicted" - "Families First, Volume 2 (German Edition)" and "Mia & Korum (Die komplette Krinar Chroniken Trilogie) [German Edition]" both met the plain title through it - and advisory onto a dramatized/adapted original (`titlerule.ProductOf`'s Adapted statement plus `titlerule.IsDramatization`). EXACTLY ONE original or no proposal in both, the ambiguous and candidate-less records tallied in SUMMARY.md's count-only table (`Report.Links`); a link already stated is never re-proposed (the wave's idempotency through the fresh-audit gate), and a record stating a DIFFERENT original, or a link that would INTRODUCE a fault of `check.LinkFaults` - a chain, a same-language link, a retired original, asked through `check.LinkOverlay.IntroducedFaults` over a view carrying the loaded tombstone table - is advisory. `assertProposalsConsistent` pins that no translation gains two originals and nothing is a translation in one proposal and an original in another. Measured over the 281,524-work tree at landing: 288 series-edition (255 mechanical) and 331 work-edition (292 mechanical), every other class byte-identical, the detector ~0.2s. ONE REVIEWED-DECISION LIST, `internal/audit/reviewed.json` (`reviewed.go`), replaces the T-LINK rejection list. It is embedded audit policy, not data/: metarepair inherits it through its fresh `Analyze` with no flag to forget, and metacheck's census reads its `merge-works`/`merge-series`/`merge-people` REJECTIONS through `ReviewedDistinct` (every pair of target + others distinct; `merge-people` is an op no detector proposes, so a decision of it is a reject or an assert, never an accept, and an unmatched merge rejection still naming two live records is `census-only`, not STALE, as is - reported `unresolved`, a LISTED status so a mistyped slug still surfaces - an unmatched merge-PEOPLE rejection naming one live record beside one that is not, since the importer honours a people rejection whatever is live (`unmetRejection`); see the gate section). Entries copy the proposal's identity fields `(op, target, series, field, from, to, others)` and add `decision: "accept"|"reject"|"assert"` and a reason. All seven identity fields matter across the classes: the action, records, field, old/new values, and merge/split members or membership destinations/evidence; Advisory and Reason are judgements and excluded. Omitted optional fields mean empty, never wildcard. The JSON must be canonical (pkg/canonical), sorted by that tuple, with unique keys, sorted unique Others, known ops, valid decisions and one-line trimmed reasons in hyphens, and no `accept` of an op no repair applies (`AcceptableOp`: not review, rename-candidate, repoint-sidecar or link-librivox-repackage, pinned against internal/repair's appliableOps; `merge-people` and `merge-recordings` refuse an accept by their own shape rules, since nothing proposes them) - except link-librivox-repackage, the one RECORD-ONLY op: its decision IS the record of the link and is never applied, so accept means "link recorded" (`linked`) and reject "not this project's audio" (`suppressed`), neither may be asserted, the entry names target (the work, resolved through the works tombstones since a merge carries both recordings), from and to (two different recording ids) and nothing else, and `applyRepackageReviews` settles it before the generic pass ever indexes it: in force while the work holds both recordings, from a retail one and to a LibriVox project, whether or not the detector still proposes the pair, withdrawing the pair's proposal from R-REPACKAGE (an accept withdraws EVERY pair of its retail recording, since one retail recording repackages one project, and a later accept naming that recording with another LibriVox recording is REFUSED), and STALE (naming what moved) otherwise; init panics on a defect. Exact decode/re-encode equality refuses case-variant JSON keys. Slug-valued identity fields resolve through the appropriate tombstone namespace (including Series and Others), except the work an accept or assert of a `judgesOneWork` op names, which reads STALE once retired (below); titles, languages and positions stay literal. Decisions are resolved once into a proposal-key index, with a per-class index only for OpReview; each finding does one lookup. Comma-joined Others are unambiguous validated slugs. Known ops come from the action renderer and link namespaces from T-LINK's shared linkOps definition. Reviews converging onto one key keep every distinct reason; a converged rejection refuses an opposite acceptance. The pass runs ONCE after ALL classes propose and before actions render: reject makes mechanical proposals advisory, accept makes advisory proposals mechanical, with the review's reason. A decision already in its requested state is reported as a no-op. An acceptance that would break the shared `proposalConflicts` / `assertProposalsConsistent` invariant (which also holds a drop to its homes: a home a series merge folds is a conflict, L-MIX's emitDrop veto restated) stays advisory and is reported as refused with the conflict named; rejections run first, acceptances in list order. Conflict indexes are built once on the first promotion and extended incrementally; a failed promotion restores every touched claim. The test assertion uses the same conflict implementation. Repair's structural plan-time refusals remain in force. SUMMARY.md lists unmatched entries as STALE, never fatal or applied; temporary candidate ambiguity can make a still-useful decision stale. All 30 wave-2/3 T-LINK rejections migrated without changing their review reasons. A third decision, `assert`, SOURCES a proposal no detector can see (an alternate title, a reissue, a work stating no series, a retitle W-TITLE's own fragment rule refuses - "Lock In (Narrated by Wil Wheaton)"): the entry's identity IS the proposal, for `merge-works` / `merge-series` / `merge-people` (target + others only; a people fold is P-DUP's, applied by internal/repair's `people.go`), `merge-recordings` (target the work, `from` the recording that folds and `to` the one it folds into, two different ids, nothing else; class W-DUP; REFUSED while the work holds no `to`, STALE once it holds no `from`), `add-series-member` (target, series, a canonical position by `canonicalPosition`; `field` may be omitted and is read as the detector's `series`), `drop-membership` (target, series, the canonical `from` it is listed at; `field` read as `position`; no `to` or `others`; a work no longer listed is STALE, while a live one listed elsewhere or the series' last member is REFUSED) or `retitle-work` (target, `from` the recorded title and a different `to`, both one-line and trimmed; `field` read as `title`; compared with the title the work states NOW: `to` is STALE, `from` is sourced, anything else is REFUSED naming it, so a stale review never overwrites a title nobody reviewed; an ACCEPTED or ASSERTED decision of an op judging one work's own record (`judgesOneWork`: `drop-membership`, `move-membership`, `restate-position`, `retitle-work`, `set-work-language`, `fill-field`, `merge-recordings`) whose target WORK was since retired (data/redirects.json) is STALE whatever its survivor holds, even the very slot, title or missing field the decision names, its why saying so when the survivor still sits at that slot or states that title or language, so it is reviewed there rather than pruned unread (`retiredSubject`, `survivorHolds`; a merge, an added membership or an added link still resolve, since a merge carries those facts over): the work it named is gone and a survivor is another record nobody reviewed - resolving onto it would let a reviewed drop of a duplicate Philosopher's Stone, once merged, remove the real one - so it neither matches a fresh proposal nor sources one and metarepair never sees it (a rejection still resolves, since withholding writes nothing; a work deleted without a redirect is REFUSED as an assertion naming no record, STALE as an acceptance meeting nothing); a REVIEWED retitle (asserted or accepted, `Finding.reviewed`, set only when the decision takes effect) of a work a mechanical merge folds away, or a second retitle of the same work to another title (a detector's included), is a `proposalConflicts` conflict in either order - a no-op acceptance of a detector's mechanical retitle beside such a merge is refused alone, never tripping the fail safe - while an unreviewed detector's retitle of a merge loser stays consistent, the real tree holding 20 such pairs) - anything else panics at init. In the same single pass it is first SOURCED as an advisory finding of its op's class (W-DUP / SER-DUP / W-NOSERIES / S-INTEGRITY / W-TITLE) under subclass `asserted`, key `asserted/<target>` (`@<series>` for a membership, `/N` on a collision), reason `asserted by review: ...`, then promoted by the unchanged acceptance loop in file order (withdrawn if refused); no detector veto is asked, only that every slug names a record, live or retired (else REFUSED as a typo - "no such work"), that no loser was retired onto a survivor other than the target (else REFUSED naming it - a merge is never widened), and, for a membership, that the work is not listed at another position and no other work holds its slot (`importer.SameSlot`; else REFUSED naming it, since metarepair would refuse it every run). A merge whose others all resolve to its target, or a membership the series already lists at that slot, is STALE too - the applied steady state, so a re-run proposes nothing. A detector already making the identity turns it into an acceptance reported `redundant` (rewrite it as accept) - promoting even a detector-vetoed advisory proposal, as an accept does; a converging rejection (reported `rejected-an-assertion`, never STALE, so pruning cannot drop it) or a conflict under `proposalConflicts` refuses it, named - whose invariants now also hold that no loser is folded by two mechanical merges (a survivor may absorb several) and no membership is added twice (the real tree trips neither). metarepair applies it like any proposal (`TestReviewedAssertReachesMetarepair`); measured: no asserts committed leaves every class NDJSON byte-identical, and a scratch `oakleaf-bearers` -> `the-battle-for-skandia` assert dry-runs as applied; likewise for the drop arm, with a scratch drop of the omnibus `10-classic-fantasy-works` (`1-7`) from `the-chronicles-of-narnia-authors-preferred-order`; and for the retitle arm, which changed no class NDJSON with origin/main's list and sourced exactly the two committed retitles (Lock In, Head On) as W-TITLE records that a `--op retitle-work --subclass asserted` dry run applies and the next audit reads STALE. SUMMARY.md always uses the general reviewed-decision report; its entry count is derived from matched outcomes plus stale decisions. Rejection annotations use the general reviewed-decision wording. Tests pin canonical sorted committed bytes, tombstone convergence, full identity matching, no-op/stale/refused reporting, and the unchanged metarepair runner applying an accepted set-work-language while leaving a rejected split untouched), LANGUAGE MIX (L-MIX, `langmix.go`, the languages plan's wave 4.2: every series whose members state two or more primary languages, read against ONE keeper language - the derived one, or for a TIE the language the name's own-language edition decoration states (when a member states it), else the INCUMBENT, the half holding the member with the earliest `added_at`, ties by work id. Every member in another language B is filed under ONE subclass: `already-homed` (drop-membership - it also sits in a series deriving B; Others names those series as evidence), `target-exists` (move-membership - exactly one OTHER series deriving B is this series under another language, by the importer's name equality over the base `titlerule.SplitEditionName` leaves or a translation_of link either way, and its slot at the work's position is free by `importer.SameSlot`; Others[0] is the target, To the position), `several-targets` (two or more such series: a review), and `no-target` (split-series, ONE proposal per minority language keyed `<series>/<lang>`: Others move to a NEW series named S.Name verbatim at the importer's chain slug, which the audit NAMES in a note and the repair re-derives, positions preserved; From is the keeper language, To the language moving). A fifth, `narration-contradicts` (set-work-language, Field language From -> To), is ALWAYS ADVISORY: a minority member whose recordings all state its language while its narrators (`check.NarrationProfile`) record in the keeper language, and - over the whole catalogue - the Rubinrot shape, a work whose every recording states one other language with narrators agreeing; a language is only ever set by a reviewed decision. A sixth, `title-language` (`titlelang.go`, the same set-work-language shape, ALWAYS ADVISORY), is what a work's own TITLE supports where no narrator has recorded twice elsewhere: an own-language EDITION decoration of another language than the tag, over the whole catalogue ("The Gambler [Persian Edition]" tagged en; "Persian" is an edition-only word in titlerule), and an en-tagged member of a mixed series whose language L (the derived one, or for a tie the one language every other member states) is not English, titled in L by a BRACKET GLOSS ("La Odisea [The Odyssey]", `titlerule.GlossOf`) or by two distinct L FUNCTION WORDS and no English one ("Il Cuore Spezzato Di Arelium", `titlerule.TitleFunctionWords`) - the title rules live in titlerule, the series, keeper and candidate logic in the audit. Only an en tag is read - a translation keeps its original's English title all the time ("A Dance of Lies", fr) - and a title naming a language outside its decoration (`titlerule.NamesALanguage`, a course) yields nothing. Narrator evidence is named in the reason, never a veto; a work narration-contradicts already proposes keeps that one record with the title evidence in its notes (a different To makes it a review). Measured at landing over the c7ef08466 tree: 10 proposals (the two Persian Dostoevsky titles, two Mandarin Companion readers, "The Snow Queen (French Edition)", and five series members - la-odisea, il-cuore-spezzato-di-arelium, anjo-negro-alado, desespero-despair, la-expedicion-de-sabina), 5 course titles withheld, every other class byte-identical. A proposal is advisory when anything withholds it, every reason named: a tie by incumbency, a decorated name stating a language other than the keeper's, a COUPLED member (a recording in the keeper language - the recording relocation pass comes first), a member whose narrators CONTRADICT its language, an ordering family, a name that slugs to nothing, a non-canonical position written into a target, and a record another class changes MECHANICALLY in the same audit (a merge-works member, a merge-series member, a membership S-INTEGRITY restates, a slot W-NOSERIES fills - `mixLocks`, read off those classes' findings, since the two would not commute); two moves contending for one target slot or one work are both withheld. A SPLIT carries five more, each a doubt about WHICH half keeps the slug or what the new series would hold, found by reviewing the real tree's splits (`slugVetoes` plus the naming rule): the halves share NO author (the series-hijack shape - Peckham and Valenti's Zodiac Academy beside Amber Auburn's German one), the moving half is itself several author groups (the new series would found the hijack anew - "Alien"; it also withholds the French Star Wars novelizations, whose authors differ), the keeper half STATES a translation (an own-language edition decoration, a translator credit or a translation_of link) where the moving half states none (the English Horus Heresy originals leaving the slug to their German editions, Orphan X, Rougon-Macquart), the moving half was catalogued a DAY before the keeper half (the majority is the later arrival), and the new series would carry an edition-decorated name onto works of another language ("Dave Pelzer [Spanish Edition]" holding an English book - which is also why a tie decided by decoration is mechanical for a drop or move but not for a split). A MAJORITY keeper is only mechanical UNCONTESTED (`contest`): every proposal over a series is advisory, its notes naming the signal and evidence, when a keeper-language member STATES a translation (`statesTranslation`), the keeper and minority halves share no author (COLLISION, `samePersonSpelling`), or the HOME language of its principal author (the individuals credited on the most members - not every author, since a translation credits its translators as authors often enough to outvote the novelist - summed over their catalogue works, collectives and kind-classified records left out) is a minority language there. Wave 4.2 applied several splits the wrong way round on a count (the German Horus Heresy translations and Amber Auburn's German Zodiac Academy kept the slugs; Orphan X lost English members to drops), and `added_at` incumbency is no fix (one bulk seed week). EVERY mixed series' split is ALSO proposed in every other orientation (a count is no evidence of the original and no signal sees every case - smoky-barrett: one author, nothing stated; the rule's own choice stays mechanical only when uncontested, and a reviewer rejects it and accepts the other) (`other-keeper`, keyed `<series>/<lang>/keep-<keeper>`, From the other keeper, always advisory; drops and moves stay against the majority; offered even beside a same-name series in the moving language, which a note names, since under a contest whether the two are one series is the question; members homed elsewhere stay out and their drops follow on the next audit), so a reviewer accepts exactly ONE orientation in reviewed.json - the consistency check refuses two splits of one series with different From - and internal/repair's split-series applies a non-majority From as it does any other. Measured over the pre-wave-4.2 tree: 56 contested series (stated 25, collision 14, home 38), 151 other-keeper proposals (18 on the live tree), mechanical no-target 54 -> 42 and already-homed 15 -> 3, every other class byte-identical. SUMMARY.md carries a count-only table (`Report.LangMix`: mixed series, ties, ties by decoration, minority memberships, coupled, narrator-contradicted, cross-class, contested and each signal, other-keeper proposals, cross-language recordings and their works, the all-recordings-other shape). `assertProposalsConsistent` pins that no series is split in two orientations, no membership is moved by two proposals, no work joins one series twice, a move's slot is claimed once (with add-series-member's), and no work or series an L-MIX op changes is in a non-advisory merge. Measured at landing over the 281,524-work tree: 177 mixed series (41 ties, 3 decided by decoration), 306 memberships outside the keeper language (25 coupled, 13 narrator-contradicted); already-homed 15 mechanical / 27 advisory, target-exists 1 / 0, no-target 59 / 91, narration-contradicts 16 (13 minority members plus Rubinrot, Saphirblau and Smaragdgrun); S-INTEGRITY lost exactly its 136 minority-language records and every other class is byte-identical), possible duplicate people (P-DUP, advisory throughout), sidecar hazards (REF-SIDECAR, a spoiler-gated sidecar on one half of a duplicate pair), LibriVox REPACKAGES (R-REPACKAGE, `repackage.go`, op `link-librivox-repackage`, issue #2751 as decided on #2743: a recording with no `librivox_id` that is a retailer's edition of a LibriVox project of the SAME work - Metamorphosis's `david-barnes-2016`, Paperless, beside project 527 - proposed as a LINK for a person to review, never a merge, and ADVISORY throughout. Required: narrators exactly the project's readers as person slugs in any order (an overlapping set is a group project's volunteer, counted and never proposed) and one primary language subtag; then either both runtimes stated inside the window - never longer than the project beyond `max(2, 1%)` minutes, at most `max(1, one a section, min(5, 20%))` minutes shorter, the LibriVox preamble a repackage trims (the floor is relative so a one-minute track is never a six-minute poem's audio) - or, a runtime unstated, a publisher carrying `repackPublisherMin` (3) retail recordings with a runtime-confirmed pair across the catalogue (each recording once however many projects of its work it matches, and never through a pair a reviewed rejection refuted), counted by `importer.PublisherKey` (the importer's own publisher comparison form, so "Saga Egmont" and "SAGA Egmont" are one imprint; an empty key, a publisher of only generic words, never qualifies); a stated runtime outside the window refuses the pair whatever the publisher. Never across works: a candidate on another work is W-DUP's question. Measured 2026-11 over the 302,261-work tree: 158 same-reader pairs, 149 proposed (all same-readers-runtime), 9 outside the window (8 longer than the project by 7 to 136 minutes, re-recordings), 63 overlapping reader sets; every other class byte-identical. The proposal names Target the work, From the retail recording, To the LibriVox recording, the project id and evidence in its reason and notes; SUMMARY.md tallies the near-misses), field hygiene (F-HYGIENE), and pkg/check's own problems/advisories carried through under the loader's own `AdvisoryClass` names (LOADER). Every finding carries a TYPED `Proposal` (op/target/others/field/from/to/**advisory**/reason) and the prose `action` is RENDERED from it in report.go, so the repair pass reads structure rather than parsing English and the two cannot drift. `Advisory` is the load-bearing flag: it marks a proposal a mechanical pass must NOT apply, and a proposal-soundness audit by stratified sampling is what set every class's flag. Only ~47% of records are non-advisory. The VETOES a merge must clear are all things a TITLE cannot answer, and each was measured as a wrong proposal: two members at different positions in one series (read from series_works, not from the titles - 520 clusters), entirely disjoint series memberships (two memberships at one slot, `importer.SameSlot`, of two series that are one series spelled twice count as SHARED - one `titlerule.SeriesKey` and either the same `DecorationKey` or a decoration on one side only, `titlerule.SameSeriesSpelling`, beside SameSeriesName - a ONE-SIDED decoration counts only when every group is a catalogue note from closed vocabularies (`seriesNote`: an ordering, an own-language edition, a dramatization, a narration credit, abridged/full-cast/Hörspiel/"Narración en Castellano"), never a dialect ("(Brazilian)") or a translated series title ("[The Accursed Kings]"), which took 34 correct merges back to advisory, 149 -> 115; the decoration clause is what keeps "Pimsleur Chinese (Cantonese)" and "(Mandarin)" apart, seven wrong merges without it, at the price of 10 correct ones such as the James Bond "(Celebrity Performances)"/"(Original)" pairs. Measured: 149 clusters this veto alone withheld became mechanical - dramatized adaptations beside their novels, abridged-series records, "[Spanish Edition]" series spellings - all hand-reviewed as one book; non-advisory merge-works over all four widenings 72 -> 218. The stripped-series soundness veto (`vetoStrippedSeriesDiffers`) is asked of every pair inside each of a cluster's JOINS - the candidate groups it was closed from, read through the derivation each met on - so a pair that met only on a spelling or subseries-tail key is judged too; it moved nothing when it landed), a COLLECTION on one side only (multilingual, read through `titlerule.IsCollectionIn` against the series name the title is cleaned against - memoized lazily per work, `index.isCollection` - so a collection word that belongs to that NAME - "Sanctuary: The Caretaker's Collection, Book One", "Annihilation: The Southern Reach Trilogy, Book 1" - is not the title announcing an omnibus; discounted only where the title also states a volume of that series, since naming the series with no volume is how an omnibus is titled, and the name comes off only at a title BOUNDARY, Clean's own mechanism. Its checks run cheapest first - StatedVolume only for a collection-worded title against a collection-named series, the enumeration regexp only past a separator pre-scan - so it costs about what IsCollection does on an ordinary title. It ADDS the enumerated multi-volume statement ("Book 1 & 2", "Books One and Two" - not an English PART list, which is as often one book's own title), which StatedVolume would read as volume one. It is the ONE predicate: the writers and the census reach it through `titlerule.SameCollectionStatus` in `check.WorkIdentity.matches`, the importer's run-local guard and the intake gates, so a pair W-DUP clusters is still a pair they refuse to re-create; SER-DUP's member-level collection veto reads it too. Measured alone: 23 clusters lost a false collection veto, 13 of them to the mechanical path, all 13 the same book; census 1,866 -> 1,875 groups (11 in - the Southern Reach/Fever Crumb/Sanctuary shape - and 2 out, a two-in-one and a 4-book set beside a 2-book one), 270 works changing collection status (96 on, 174 off), 21 writer identity pairs changing outcome, SER-DUP's mechanical set unchanged), a runtime ratio over 1.5x (the first draft argued this the wrong way, calling 409 vs 3,843 minutes 'two productions of one work'), a decorated target beside a clean-titled loser (which the canonical choice now mostly avoids: where `cleanTwins` finds CLEAN TWINS the ladder chooses among them alone - the undecorated member whose title IS what every decorated member's `titlerule.ProposeTitle` reduces to and whose slug the importer's own candidate chain composes for that title and its credits (`importer.OnWorkSlugChain`, walking the chain `newWorkChain` composes rather than restating it, so a shortened chain slug is recognized and a hand-made "emma-1996" is not) - so "Insurrection" survives over the MODELED "Insurrection: The Lost Fleet, Book 2", the membership, recordings and chapters move onto it, the decorated slug is tombstoned and no retitle (blocked on the title-to-slug coupling) is needed. Every other veto still judges the cluster. Measured over the 279k-work tree on top of the collection fix: the decorated-target veto 579 -> 66 clusters, non-advisory merge-works 93 -> 502 (126 -> 554 pairs), every other class byte-identical; all 422 newly mechanical proposals plus the one retargeted one were reviewed by hand with none wrong, and the metarepair dry run went 14 applied / 66 refused -> 431 / 71, every refusal a sidecar-member collision), and THREE found by MEASURING what a repair would actually retire rather than by reading proposals (`vetoruntime.go`, all advisory at SOURCE so internal/repair inherits them through its fresh-audit gate): a cluster whose members' CLEANED TITLES carry no identity and are not even the same string (`vetoUnaddressableTitle` - the comparison key folds away everything non-ASCII, so two different Russian novels by one author pair both reduce to the key "1"; the legitimate "1984"/"22-11-63"/"1177 B.C" members of that regime, whose cleaned titles are IDENTICAL, keep their merge), an UNEXPLAINED same-narrator runtime contradiction (`vetoUnexplainedRuntimeGap`: two members carrying recordings by the same narrator set whose runtimes fail `importer.RuntimesCompatible` with nothing to explain it - one narrator does not read one book at two lengths, a second narrator reading it is a second production. The ONE explanation the data can carry is an ABRIDGEMENT beside its unabridged twin, so a cluster whose sides DISAGREE about `abridged` keeps its merge - the Mageling shape, live on the tree: `to-carve-a-fae-heart` at 734 unabridged minutes merges with its 623-minute abridgement and the repair then re-keys the colliding recording. `model.Recording.Abridged` is a plain bool, so "stated false" and "unstated" are one value to any reader of the catalogue and the veto reads a DIFFERENCE as the explanation, which is what it can honestly say), and SLUG-ORDINAL evidence (`vetoSlugOrdinal`: members whose slugs differ only by a trailing volume ordinal, because the id preserves the number the title lost - `bravelands-book-1..6` is six Erin Hunter volumes titled the bare series name, in no series, with a 1.47x runtime spread that cleared the 1.5x rung. Narrow on purpose: both tails ordinal material, both carrying a number, the NUMBERS MUST DIFFER (`...-tarzan-series-3` against `...-tarzan-series-book-3` is one book whose ids spell "Book 3" two ways, and is exactly the duplicate a repair should fold) and a volume MARKER present, which keeps the importer's bare collision suffix `x` vs `x-2` out of reach; the table is the SLUG-segment vocabulary, deliberately its own because titlerule's is title syntax), and TWO MORE found by REVIEWING a live wave's own merges (`vetostrip.go`): a pair that met on a key each side reached by shedding a DIFFERENT series name (`vetoStrippedSeriesDiffers` over `titlerule.SameTitleUnderCommonSeries` - "Cold War: A History from Beginning to End" against "The Hundred Years War:" the same, "Ladybird Audio Adventures: Outer Space" against "... The Frozen World"; the key is one-sided, so a collision is evidence only when the decoration both sides shed was the same decoration, and the test is asked only of a pair that MET ON THE SAME KEY because a closed cluster's members need not have met each other), and a title stating a volume the CATALOGUE contradicts (`vetoStatedVolumeElsewhere`: the negative arm of the importer's own position veto asked of two catalogued works, which is what caught "Adaptation: ... Empty Bodies Series, Book 2" folding onto the "Empty Bodies" the tree places at position 1 - vetoPositionConflict cannot see it because the volume-stating side is modeled in nothing. Its POSITIVE arm, silence-is-a-veto, is measured and declined at 57 correct merges). Together they moved 59 clusters and 74 slugs out of the mechanical path - Bravelands, four series of the Alan Partridge podcast, three volumes of Ascendance of a Bookworm, two different Big Nate collections - which an independent merge-destruction review then re-verified as the complete set it had hand-classified as wrong. THREE MORE plus a widened collection rung came out of hand-reviewing the non-advisory set a later wave (#2372) excluded only by worklist narrowing (`vetostated.go`, over `titlerule` predicates in `stated.go`), each one SPECIFIC STATED shape rather than a silence rule: a LATER PART of the plain title (`vetoLaterVolumeOfPlainTitle`: another member's whole title - the plain side read by its CLEANED title, so a decorated twin counts - followed by a volume marker numbering it 2+, where the marker is read off `titlerule.VolumeHeadOf`, the volume statements' own tiers; decided by the marker alone only for a PART-class word - volume/vol/part/pt, never "Book N", the "All In, Book 3" convention - and otherwise only where the catalogue models the stating record at 2+ in a series NAMED the plain title; a head whose segment already ends in the number, "Z-Burbia 2: ..., Volume 2", is exempt, and the stand-down reads only the series the stated volume refers to), two DIFFERENT EDITION ORDINALS (`vetoEditionOrdinalDiffers`; one-sided and "Anniversary" editions are not read), a young-readers ADAPTATION or a "<title>: The Series" EDITION on one side (`vetoAdaptedEditionOneSide`; a dramatization is deliberately not in it, and a series spelling that announces a collection is the collection rung's), and on the collection rung itself two COLLECTIONS whose recordings no same-production rule pairs (`collectionsDiffer`, the both-sides branch of `vetoCollectionOneSide`). One more reads a record's OWN language statement (`vetolang.go`, `vetoEditionLanguageDiffers`): a member whose title or subtitle states an own-language edition (`titlerule.EditionLanguage`) of a language other than another member's - judged on primary subtags, the statement beating the tag on the stating side, an unknown side never judged - is a translation, not a duplicate; identityClusters already separates two stated TAGS, so this catches the mis-tagged translation, and over the 282,052-work tree it fires on exactly the two clusters it was written for ("The Gambler [Persian Edition]" and "White Nights (Persian Edition)", both tagged `en`, which were mechanical merges onto Dostoevsky's English editions). The "(2 in 1)" bundle needed no veto of its own - `titlerule.IsCollection` reads the "N in 1" ANNOUNCEMENT (`bundleAnnouncement`: hyphenated, with "books", bracketed, naming its product, or a whole segment - never a phrase anywhere, so "Lose 5 in 1 Month" is not a bundle; 276 titles match over the tree, every one a bundle), census 1,476 -> 1,469, all seven departures bundle-vs-single pairs. Measured over the 278,914-work tree: non-advisory merge-works 82 -> 73, EXACTLY the nine targeted clusters and nothing else, every other class byte-identical but LOADER's census; across the whole title-author set the vetoes fire on 142 clusters (43 part, 60 series-named, 3 edition, 16 adapted, 20 collections), every one reviewed as a different work or a human's call - the arguable ones are a part product beside the whole it divides ("A Game of Thrones (Part Two)"), which the runtime rung already withholds - and the metarepair dry run applies none of the nine. Two reviewed pairs are deliberately NOT vetoed: `green-ember` (a pure runtime doubt, 1.48x, whose only rule - a closest-recording ratio - would also withhold the Dramatized Adaptation merges that sit at 1.35-1.47) and `hellmervick` (the catalogue places "Hellmervick" at position 2 of "The Black Forest", so "Hellmervick, Book Two: The Black Forest" reads as that very book re-narrated - which libex confirms, and the reviewed wave 730ba907d8 merged the pair; see internal/titlerule for the declined veto). Clusters are then TRANSITIVELY CLOSED over shared works before anything is proposed, because the un-closed set contradicted itself - 27 overlapping pairs named different targets, 25 works were told to fold onto two, 9 were a target in one proposal and a loser in another - and a repair applying them in file order would produce a different catalogue than one applying them in reverse. `assertProposalsConsistent` pins that invariant over every fixture. W-DUP's `series-volume` subclass is ADVISORY WHOLESALE: a title's number is as often a part, an episode, a season or a collection index as a series position, measured at 34% wrong with no guard that fixes it. The retitle proposal is `titlerule.ProposeTitle`, which is still not the same function as the comparison key but now shares its series-strip mechanic: a series name is removed only at a title BOUNDARY (a whole leading segment, a whole trailing segment, a whole bracketed group), never excised mid-title - the excision turned "More Than Words" into "Words" and "The Screwtape Letters" into "The Letters", a 55% wrong rate that was all one mechanism, and while the KEY still carried it, it merged two different cities' travel guides (see internal/titlerule) - and a proposal is refused when the residual names no book, reads as a fragment, or would collide with a sibling in the same series (852 groups where a volume number is the only human-visible discriminator). Read-only BY CONSTRUCTION: it reaches the tree only through check.Load, never opens a pack.Store, and refuses an output directory inside the data root. Deterministic BY CONSTRUCTION: every list sorted, every group iterated in sorted key order (the one generic `groupBy`), no timestamps - two runs over one tree are byte-identical. Writes one NDJSON file per class plus SUMMARY.md; the per-work title derivation, the sidecar index, the per-person keys and the per-series keys are each computed once, and the series-name lookup is a two-word-bucketed prefix probe, which is what keeps a 280k-work run near half a minute. The rules themselves are internal/titlerule
internal/repair     metarepair's business logic: the WRITE half of the audit, and the most dangerous code here - a merge DELETES records from a public database. Four properties carry that weight. (1) THE WORKLIST IS A FILTER, THE LIVE TREE IS THE TRUTH: a run re-runs the detectors in process (audit.Analyze over one check.LoadStore, ~30s over 280k works) and applies only what the FRESH run proposes as non-advisory; a `-report` directory only narrows that set, and a record in it the fresh run no longer proposes the same way is refused and NAMED (`stale-proposal`, with both decisions rendered side by side). That is what makes the pass idempotent by construction - a second run over repaired data proposes nothing - and what makes an old reviewed report safe to re-run. (2) PLAN EVERYTHING BEFORE WRITING A BYTE, remediate's and migrate's discipline with the grain moved to the PROPOSAL: each is planned in a `txn` against the plan so far and either commits whole or is discarded whole (the tombstone additions are validated first - over a COPY of the table when there are several, since a single `redirects.Add` decides every refusal before it writes - so a redirect refusal cannot leave the entries committed beside a tombstone that was never recorded); the plan carries its own series-membership index, so a later proposal sees what earlier ones did. (3) A MERGE LOSES NO RECORD AND NO SET-VALUED FACT, and every POSITIONAL fact it has to choose is chosen deliberately and REPORTED: loser recordings move - merged with a colliding sibling only on the importer's OWN same-production rules, CALLED not restated (`rawentry.RuntimesCompatible` (also called by the importer): two known runtimes within 10% of the LARGER, an unknown compatible with anything; `rawentry.AbridgedConflict` (also called by the importer): an ABSENT flag reads as unabridged, so an abridgement never folds into an unstated recording; `rawentry.SameProduction` compares narrator sets, and first LibriVox projects: a recording carrying a `librivox_id` is the same production only as one of the same project, so two projects, or a LibriVox recording beside a retail one, re-key rather than fuse - the importer never merges a LibriVox row into a sibling either, nor another row's ASIN into a LibriVox recording (`recInfo.librivox`); `MergeRecordings` fills `archive_id`, `librivox_id`, `links` and `copyright_year` like every other fact, reporting a value both state differently, and a chapter's `audio_url` travels with the list kept) through `rawentry.MoveRecording` - else re-keyed through `importer.NumberedSlugAt` and moved intact; works-community sidecar members move; series memberships are re-pointed and same-slot duplicates collapsed, and every path that asks whether a slot is taken compares SLOTS rather than strings (`slotKey` over `importer.SameSlot`, so "3" and "03" are one place in the order - pkg/check compares the strings, so a merge that put two works there would have left a GREEN tree); identifiers, provenance, genres, credits, authors and xrefs are unioned on exactly the keys pkg/check enforces uniqueness with (the union rules and the raw-member editor are internal/rawentry; the ASIN union keys on the (REGION, ASIN) PAIR and the ISBN union on the value alone, mirroring pkg/check's two rules - a by-value ASIN fold collapsed `{us,B0X}` and `{uk,B0X}` and dropped a stated marketplace); the author union is ONE-SIDED (`unionAuthors`): credits union first, across the WHOLE cluster before any loser folds (unioned per loser, a credit only a later loser stated let an earlier loser import that person, so the result turned on slug order), then a loser author the merged work credits in ANY role (translator, introduction, foreword, illustrator...) is NOT imported as an author - a source's author column carries those people, and the plain union put them on survivors that credit them only by role (12 Rules for Life's foreword writer and illustrator, A Fine and Private Place's introducer, White Nights' translators, all hand-fixed in one day's waves) - while the survivor's OWN authors are never removed, credited or not; each skip is named in the applied record's notes (`authors: did not add <slug> (<role>) from <loser>`) and returned as `declinedAuthors`, a loss type the unusedresult guard below tracks, and it changes no identity set outside the all-role-credited fallback, because check.IdentityEqualWorks and the importer's diskIdentityAuthorList already drop role-credited authors; a chapter LIST is chosen by LENGTH rather than by which side was the keeper, because both recordings describe the same production and a longer timeline is more of the same truth (a keeper with 3 chapters used to beat a mover with 42; measured over a 386-merge wave, 4 of 40 dropped lists were richer, about 7,198 chapter entries wave-wide); every value that could not survive - a scalar, a raw member, a chapter list, a second differing wikidata QID, and on a merge-series the retired series' own NAME wherever it is spelled differently (compared exactly, since the importer joins a series by name and a source still spelling it the loser's way stops meeting it) and any differing xref member - is NAMED in the applied record's notes, which is the audit trail for a pass that deletes records, all through one note format (`txn.noteLost`), and a call that DISCARDS a loss-returning helper's result is a lint failure rather than a convention (govet's `unusedresult` over the helpers `.golangci.yml` lists, a list `TestLossHelpersAreLinted` keeps complete - and which also refuses a result assigned to `_`, the discard the analyzer cannot see); and every retired slug is tombstoned through pkg/redirects.Add (so is a retitle's ALIAS, the one tombstone a non-merge op records - see the tombstone paragraph). The Languages LINKS never dangle either (`links.go`): a loser's `translation_of` is UNIONED onto the survivor (a set-valued fact) and every record OUTSIDE the cluster naming a loser - a translation of it, or on merge-series a variant whose `ordering_of` names it - is re-pointed onto the survivor, deduped and re-sorted, through an INVERSE link index built once per run and updated as each txn commits (the seriesMembers pattern, so a later proposal sees an earlier one's re-points); a link that would then name its own record is dropped and noted, a variant folded into its own primary drops its `ordering_of` (noted), two variants of one primary keep the survivor's, and the `ordering` scalar is always the survivor's (a differing loser value noted); a merge that would promote a variant (the survivor a variant of a loser) or move one out of its family is refused before anything is re-pointed. The RESULT is then held to pkg/check's rule of record: each merge planner ends in `txn.refuseLinkFaults`, which asks `check.LinkFaults` over the STAGED merge (`stagedLinkView`: the txn's stages, the plan's inverse index corrected for them, the txn's tombstones; a series' derived language memoized per judgement and read off the load's every-work language map (`workLanguages`, built unconditionally so no link-creating op has to remember to extend it), so it parses no pack for an untouched member) for every staged work and series, and refuses on the first PROBLEM - a chain, a second hop, two series of one ordering in a family, a translation in its original's language - as `translation-link-conflict` / `ordering-link-conflict`. An ADVISORY never refuses, so a fold that only flips a linked series' derived language is applied (the post-write load advises on it). A tree stating no link returns before building anything. All of it is planned in the txn, with pkg/check's post-write rules as the backstop, never the mechanism. `added_at` is never touched on either record kind: it says when THIS record entered the database, and the loser's date travels in the unioned sources[]. (4) A RED TREE IS A FAILED RUN: after writing it heals and canonicalizes through internal/format (metafmt's rules, not a restatement of them) and loads the tree again through pkg/check, exiting non-zero with the problems named - and it refuses to write into a tree that does not validate, or one with uncommitted changes (git is the recovery story, as for metamigrate). All three of those - the store it opens, the format pass and the validation - read `Options.Profile` (zero value ProfileAll, so every existing caller is unchanged), because a pass that healed under one profile and was then judged under another would report a file it had just been told not to touch; `writeFamiliesIn` narrows the write list to the families the profile holds, which is not tidiness - pack.OpenForProfile REFUSES a named family the root disclaims, and under `core` works-community is one - and the WORKS-COMMUNITY VIEW is built over whichever root can answer for it (`sidecarSource`, plan.go), which is the half that was actually load-bearing. The merge planner asks every loser whether it carries a sidecar member UNCONDITIONALLY, so a refused READ killed every merge over the real core tree - and answering EMPTY instead, the first fix, was worse: it made the sidecar-collision refusal STRUCTURALLY BLIND, and a wave would have folded 25 of its first 30 clusters' CC BY-SA sidecars away, surfacing later as a release-blocking LoadComposed error nobody could attribute to it. So there are THREE modes and safety is never inferred: `sidecarInTree` (the root holds the family - the pre-split shape, read and written as before), `sidecarReadOnly` (`--community` names the community checkout's data/: the collision question is answered from there and the refusal works exactly as pre-split, but NOTHING is written to another repository - the members ride the slug tombstone to the survivor until the community re-key sweep lands them, which the applied record's notes say out loud; and because a riding member lands on the survivor at compose time, the collision is asked of every entry that RESOLVES onto a cluster member, its own key and each retired key whose tombstone names it (`sidecarHolders`, meta#2923)), and `sidecarUnknown` (neither: every merge-works proposal is refused with `CatCommunityRequired`, naming the flag). The STAGING is identical in all three - a read-only run still stages the merged entry so a LATER proposal sees what an earlier one decided, which is the only thing that catches two clusters folding two characters-carrying works onto one target - and `view.queue` is the single place the WRITE paths part (the sidecarUnknown refusal parts earlier, at mergeSidecars, where a per-proposal Refusal row can be written). `openCommunity` refuses at the door both a `--community` root the tree already holds the family for and one carrying no works-community packs (metabuild's own rule: pointing the flag at the community repo's TOP LEVEL rather than its data/ would answer "no sidecars anywhere" for every cluster, which is the original blindness wearing the flag meant to end it). `TestMergeWorksOverTheSplitPairMatchesTheWholeTree` pins the pair and the whole tree to the same decision and the same DATABASE (read through check.LoadComposed, so the tombstone and the compose-time re-key are what make it pass), and the real-tree measurement agrees exactly: 5 applied / 25 refused / 5 tombstones either way. REFUSAL TAXONOMY - the exported, NAMED type `Category` with `Categories()` as the list a triage script reads instead of writing its own, because REFUSED.ndjson is a published artifact, all reported and never applied: sidecar-member-collision (both halves carry characters, or both carry recaps - the CC BY-SA layer is the most expensive data in the repo and which entry describes the survivor is a human decision), series-position-conflict, translation-link-conflict, ordering-link-conflict, record-retired, record-missing, stale-value, no-value-stated, malformed-proposal, recording-key-exhausted, redirect-refused, community-data-required (the one refusal about the RUN rather than the records). The unaddressable-title veto (two different Russian novels whose cleaned titles both fold to the key "1") lives in internal/audit as `vetoUnaddressableTitle`, advisory at source, and reaches this pass through the fresh-audit gate - the taxonomy above is complete. fill-field is wired but always refuses today: no detector states a VALUE for a missing field, and inventing one is not a mechanical pass's job. merge-series with Field `position` is SER-DUP's family-renumbered fold: a loser membership the target lists at another slot keeps the TARGET's slot and names the loser's number through `noteLost` (`position of <work>: kept "<target's>", dropped "<loser's>" from <loser>`), a loser membership the target does not list still refuses as series-position-conflict (a renumbered fold only retires), and any other Field is malformed-proposal; the audit never proposes it mechanically, so only a reviewed acceptance applies it. A plain spelling folded onto a variant needs nothing new: the survivor is cloned, so it keeps its own ordering and ordering_of. `add-work-link` / `add-series-link` (`addlink.go`, the family read off the op through `linkOpFamily` beside `linkFamily`) apply T-LINK: the record is re-read and its `translation_of` compared with the proposal's From (a moved record is stale-value, so a second proposal naming one translation fails safe), To is unioned in sorted, and the staged link is held to `txn.refuseLinkFaults` - whose early return now also asks whether the txn stages a link, and whose refusals say "after this change" - so a proposal chaining onto an earlier one in the same run, or a same-language link, is translation-link-conflict with nothing written. No --community is needed (nothing reads the sidecar layer), and `--op add-series-link` alone is the series wave. Measured dry run over the real tree: 547 applied, 0 refused; applied to a copy, metacheck stays green and a re-audit proposes none of them. The L-MIX ops (`membership.go`) write the series family alone, except set-work-language: `drop-membership` removes Target from Series at From once a home among Others still lists it and derives its language (a drop naming no home applies only as a reviewed assertion - subclass `asserted`, any other is malformed-proposal, and no detector emits one, pinned by `assertProposalsConsistent` - and re-reads only the membership, its note carrying the review's reason), `move-membership` moves it to Others[0] at To (canonical position, slot free by `importer.SameSlot` or series-position-conflict, the target still deriving the work's language), and `split-series` moves Others - each still listed and still stating To - to a NEW series (id, S's name verbatim, license CC0, S's sources raw; no authors, xref, ordering or translation_of) at `importer.FreeSeriesSlug`, RE-DERIVED against the plan so far (a held, retired or reserved candidate stepped past, `retiredBy` included), so two splits of one name in a run take two slugs; each re-reads what it changes and refuses a moved record as stale-value (the membership at another position, the work no longer a minority because an earlier proposal set its language, the series left empty), and ends in `txn.refuseLinkFaults`. `set-work-language` sets a work's language and every recording's that equals From to To, iff every recording then states To (a third language is stale-value), held to `txn.refuseLinkFaults` (a translation_of either side landing in one language is translation-link-conflict); the audit never proposes it mechanically, so it is applied only through a reviewed acceptance, and it is appliable so that decision has a writer. No new refusal category was needed. Measured dry runs over the real tree: drop-membership 15 applied / 0 refused, move-membership 1 / 0, split-series 59 / 0; applied in that order to a copy, metacheck stays green and a re-audit proposes none of them. Two folds only a reviewed ASSERTION sources: `merge-people` (`people.go`) folds person Others onto Target - the target's statements win, a loser fills only gaps (sort_name, kind, description, life years, xref members), sources union, a loser's LibriVox id becomes the target's own or, when it states another, joins its alias list (the assertion is the evidenced decision the alias rule asks for) - and re-points every credit: work authors and credits, recording narrators, credits and chapter readers (the chapter's other bytes untouched), series authors - pkg/check's `forEachPersonRef` sites - each list deduped in first-seen order, found through the plan's `personIndex` (the catalogue at load, read at a retired work's survivor, a committed fold folded into its target's entry, so chained folds reach every record); losers are deleted and tombstoned in the people namespace, so `writeFamilies` now holds people. `merge-recordings` (`recordings.go`) folds recording From of work Target into To, only where `rawentry.SameProduction` agrees and the two state one language (else `different-production`, the one category it added: the records say two productions, so they are fixed first), through `rawentry.MergeRecordings`; a recording id has no tombstone. Dry run is the DEFAULT and its report (APPLIED/REFUSED NDJSON plus a PR-ready SUMMARY.md) is the review artifact; deterministic, no timestamps, so two runs over one tree are byte-identical
internal/migrate    metamigrate's business logic: its OWN parsing of the retired file-per-record layout as a storage location (issueform and testpack parse the same shape as a reference/fixture syntax - see pkg/model), the added_at git walk with release.yml's exact semantics extended to recordings, entry composition from RAW record bytes (only added_at spliced in), and greedy planning to ~50% of the caps (sized by pkg/pack's own renderer, never by re-spelled arithmetic). Renders every pack before deleting anything, and refuses what it cannot do safely: a shallow clone (which would date every record at the tip commit), an uncommitted in-place tree (git is the only recovery from an interrupted run), a tree holding no works, a non-JSON file, an already-converted family. Deterministic; the fixture-scale artifact equivalence proof lives in its tests
internal/build      SQLite builder (deterministic, FTS5 search_fts, asin/isbn indexes plus the per-(work,recording) and per-series covering indexes every serve request reads - guarded by `TestServeLookupsAreIndexed` in pkg/query, which EXPLAIN-QUERY-PLANs the very query CONSTANTS the request path uses and fails on a full table scan, so an edited query cannot drift away from its index; adding an index does NOT bump SchemaVersion, which versions what a reader may SELECT; added_at from the record, else the newest sources[].imported_at compared chronologically; the slug tombstone table as redirects(kind, old_slug, new_slug) at schema_version 5, rows in namespace-then-slug order and the primary key doubling as the lookup index; the community spoiler-free description as work_descriptions(work_id, text, license) at schema_version 6, one row per work carrying the member, inserted in work-id order, work_id being both the key and the index; the LANGUAGES layer at schema_version 7 - `translations(kind, id, target)` in primary-key order (namespace, translation, target, each record's set re-sorted so an unchecked catalogue is still deterministic) with `idx_translations_target(kind, target, id)` COVERING the reverse read, the series table's `language` (DERIVED here through `model.SeriesLanguageOf`, the one definition pkg/check, internal/repair, internal/issueform and internal/audit share - a series states no language, so the artifact is where the derivation is written down; NULL on a tie), `ordering` and `ordering_of` columns with `idx_series_ordering_of`, `idx_works_language(language)` for the stats census, and `search_fts.language` as the LAST column (a work's tag, a series' derived language or '', a person '') so no existing column index moves. `TestBuildLanguagesIsDeterministic` rebuilds with the input slices reversed and requires the same bytes; the REVISION layer at schema_version 14 - `page_revisions(kind, id, revised_at)`, WITHOUT ROWID, the primary key the lookup index - which Build creates EMPTY and internal/revision fills, so an unstamped build is still exactly what the data alone builds; a person's PORTRAITS at schema_version 15 - `person_portraits(person_id, style, url)`, WITHOUT ROWID, one row per stated style, the primary key the lookup index - served on `GET /people/{id}` as `portraits` (pkg/query `portraits.go`, gated and shape-checked at load). `sources.go` is the OTHER half: `Sources{Data, Community}` and the one choice `--community` exists to make - one root through `check.Load`, or two through `check.LoadComposed`. Nothing about the artifact changes either way (no SchemaVersion question, the same sorted-id inserts), and `TestComposedArtifactEqualsSingleTree` pins that for a pair whose keys are all LIVE: split a fixture tree's works-community into a second root, compose it back, and the SQLite file is byte-identical. The same proof was taken by hand over the 1.6GB seeded tree, which is what the cutover rests on. (Inside a tombstone window the compose is deliberately more permissive than one tree - see check.LoadComposed.) HOW the two roots meet is deliberately NOT here - the profiles, the cross-tree rules and the retired-key resolution are validation rules over a catalogue, so they live in pkg/check
internal/revision   the PAGE REVISION DATES (schema_version 14): `Digests(ctx, db, workers)` reduces every page metaserve serves (works, people, series, and the recap/character guides) to a 128-bit digest of exactly what the page renders from, read through pkg/query's exported reads - a work page is its whole WorkDetail, sidecars included (its embedded #entity-data payload is that document and its JSON-LD description the community description, so a sidecar edit moves the work page as well as its guide page), plus the guide facts its Guides section shows plus every recording's chapter list (its chapters pages carry its date); a guide page is the work's title, byline, first cover and first series, the position unit, the sibling guide's presence and its own sidecar; a person page is the credit window it shows plus every page of its recording credits; a series page every page of its listening guide. EVERY field of every struct those documents carry is decided hashed or excluded in `fields.go` (excluded: WorkCard.AddedAt as provenance, the window echoes, and ChapterOut.AudioURL, which no page renders), the walk refuses an undecided field, and `TestEveryDocumentFieldIsDecided` fails a field added to WorkDetail, RecordingDetail, PersonDetail, SeriesListeningGuide or anything they carry until it is decided. `Stamp(ctx, out, Options{Previous, Base, At, Workers})` digests the new artifact AND the previous release's with the SAME code (so a code change moves no date by itself) and dates each page: same digest - the previous date carried, or none when the previous release knew none (a cold start from schema 13 leaves unchanged pages unknown); changed or new - `At`, moved to one second past the previous meta(revisions_at) when it is not after it, so a changed page's date always advances. Rows are inserted in (kind, id) order, so the result is a pure function of (data, previous artifact, stamp); an unreadable previous artifact is an ERROR (release.yml fails closed rather than restarting every date), and an artifact is stamped once. internal/serve's `TestDigestsMoveWithTheRenderedPage` bounds the digests by the rendered pages over a spread of fixture mutations: a moved digest always means changed page bytes, a changed work page (payload included) always moves its digest, and any other page's changed head or fact sheet always moves its digest (a guide page's payload is the work's whole detail, which the work page owns, and a person page's work cards carry added_at). Measured on the real catalogue (500,709 pages, a 20-core Mac): one artifact's digests take 1m52s at 4 workers and MORE at 8 or 16 (2m50s, 3m23s - the reads contend inside the pure-Go driver), so metabuild caps the pass at 4; a whole Stamp (both digests and the write) took 3m50s, and page_revisions adds ~30 MB to the raw artifact. Digests keeps one idle connection per worker (`query.DB.SetMaxIdleConns`): database/sql keeps two, and every reopen re-parsed the schema
pkg/query           PUBLIC: the read side of the artifact and the JSON API over it - `DB` (metaserve's "snapshot": `Open(path, tag)` runs the loadStats integrity gates, `Info`, `Close`), `KnownASINs(ctx, asins)` (the exported known-ASIN read: which of these an artifact's recordings carry, in any region, by exact spelling; metaserve's intake queue filters with it), every SQL query the server runs (lookup, works/people/series detail, FTS search and its boosts, the STRUCTURED MATCH in match.go + the pure scoring in matchscore.go, coverage, the watch feeds, the ABS provider, the sitemap page families and guide probes in pages.go) and `NewHandler(current, HandlerOptions)`, the handler for every artifact-reading API route (`Routes()`; healthz, stats, the four searches, latest, match, watch feeds, works/{id}, chapters, people/{id}, series/{id}, lookup, coverage, the LibriVox feed, /abs). It is the very handler metaserve serves and the one a mirror-mode AudioSilo server mounts in-process, so see the PUBLIC API note under the API server below. `MaxSchemaVersion` is pinned to `internal/build.SchemaVersion` by `TestMaxSchemaVersionIsTheBuilders`. No CORS, no gzip: those are the caller's
pkg/query/querytest PUBLIC test support: `Build(tb, dir)` writes a small real artifact (the shared fixture, compiled by internal/build, deterministic, <1 MiB) plus constants naming its facts (an ASIN/ISBN that look up, a missing ASIN, a numerically ordered series, a chaptered recording, a retired slug, the community layer) - for downstream tests against true metaserve behaviour; `public_test.go` checks every constant through `NewHandler`
pkg/release         PUBLIC: the GitHub DATA-release fetcher, the ONE implementation of the asset contract - `LatestData(ctx, etag)` (newest non-draft, non-prerelease release carrying meta.sqlite.gz by max published_at, conditional; the caller keeps the ETag), `DownloadData` (gz streamed through gunzip into a temp file beside the destination, verified against meta.sqlite.gz.sha256, fsynced, renamed; bounded by `DecompressBound`, stall-guarded, allowlisted hosts via internal/ghhost) and the pieces metaserve's cache path needs (`ReadDigest`, `VerifyFile`). Shared by metaserve's poller and mirror-mode AudioSilo servers
pkg/release/releasetest PUBLIC test support (imported only by tests, here and downstream: audiosilo-server's mirror-mode tests publish their data releases on it): the ONE fake of GitHub's releases API (ETag/304, hit counts, the User-Agent of every request, failing/down/throttled/hung knobs, a redirect route) and the checksum/gzip helpers, shared by pkg/release's and internal/serve's suites. It must not import pkg/release (that package's internal tests import it), so asset names are literals pinned by `TestReleasetestNamesTheContract`
internal/serve      metaserve: serves pkg/query's handler for the API routes (registering `query.Routes` in front of it behind its CORS + gzip + per-client rate limit, ratelimit.go, and default Cache-Control, cache.go) and adds what is its own - the snapshot hot swap and its refcounted retirement, the GitHub-release poller over pkg/release (with the cache-volume path, github.go), the release webhook, the optional unknown-ASIN INTAKE QUEUE (intake.go + intake_queue.go, its own SQLite file and middleware, off unless `METASERVE_INTAKE_DB` is set; "The INTAKE QUEUE" below), the OpenAPI document, the server-rendered HTML ENTITY PAGES (html.go/shell.go/jsonld.go/guides.go: /works|people|series/{id} injected into the built Astro shells) and the SITEMAPS over them (sitemap.go: /sitemap-index.xml + /sitemaps/<family>-<n>.xml, rendered from pkg/query's page families); the schema_version 7 LANGUAGES reads (translation links, series language/ordering/family, the primary-first series choice, the stats census) are described with the rest of the server below
internal/httpx      the response helpers pkg/query and internal/serve share - a LEAF: the JSON writers and error envelope, the one fixed 500 (`Fail`/`InternalErrMsg`), the no-artifact 503 (`WriteNoArtifact`) and Retry-After rendering, the If-None-Match comparisons, the validator digest and the XML renderer - so the two packages answering on one server cannot spell any of it twice
internal/artifacttest test support (imported only by tests and pkg/query/querytest): the fixture catalogues, the facts they are built from (querytest's public constants alias them), the deterministic artifact builders (`Build`, `Altered`, `Downgraded`, `Golden`) and the HTTP helpers (`GetJSON`, `GetNoFollow(With)`, `QuietLogger`) pkg/query's and internal/serve's suites share, so the suite that tests the query layer and the one that tests the server on it build from one fixture
schema/             JSON Schemas (the contract), embedded via schema.go; the four pack-*.schema.json wrappers are load-bearing (pkg/check validates every entry and entry key through its family's wrapper fragments); redirects.schema.json is the one whole-DOCUMENT schema (the tombstone table is a file, not an entry)
data/               the CC0 half of the database, in the PACK-SPEC.md range-packed layout: works/ (composites), people/, series/, plus the one non-pack file redirects.json (the slug tombstone table). The CC BY-SA works-community/ family lives in audiosilo-meta-community since the cutover, and a copy of it REAPPEARING here is a red metacheck (the `core` profile makes it an unrecognized location). It also holds `data/go.mod`, a code-free nested module whose only job is to keep the data tree out of this module's zip so pkg/* importers (audiosilo-sidecars) can `go get` a release, pinned by `TestDataTreeIsANestedModule` (module_test.go)
Dockerfile          image: site build + metaserve, NO baked data (the catalogue is fetched from the newest data release at boot; a UI change never rebuilds the database). The build context excludes .git, so the binary is stamped at link time instead: the `REVISION` build argument (image.yml passes github.sha) becomes internal/serve's `stampedRevision`, which the page and sitemap validators carry, and the build stage VERIFIES `metaserve -version` reports it. All three base images are pinned by DIGEST with the tag kept for readability (dependabot's docker entry is what keeps them current), and there is deliberately NO HEALTHCHECK: /healthz is a READINESS probe (it answers 503 while the server waits out a GitHub outage - a healthy process with no data yet) and a Docker healthcheck's "unhealthy" is what autoheal/Swarm/compose supervisors RESTART on, which would turn that patient wait into the crash loop the degraded boot exists to avoid. The orchestrator wires /healthz as readiness/startup itself (audiosilo-docs docs-developers/meta/api.md says so explicitly)
scripts/            operator scripts: the libex dump-to-rows SQL flow (+ README), genrepaths/ (the Go generator that DERIVES audiblegenres.json's marketplace-keyed by_path table and its testdata/genrepaths.json verification file from libex's per-marketplace /categories taxonomies - see the README), and pack-union-merge.sh - the mechanical resolution for a pack-file conflict (a three-way merge of the entries, then metafmt --write), usable by hand on a conflicted file AND as the git merge driver .gitattributes routes data/**/*.json to, with packmerge_test.go driving both through real rebases including every case it must REFUSE (a non-pack file among them: handed data/redirects.json it used to empty the tombstone table and report success) and the add/add shape git's own line merge duplicates `libex-export-rows.sql` takes an optional `-v asins=` list, and then exports every row for those ASINs, without its content or credit filters, in the same shape; README documents deriving that list from the tree and the relocation review/run flow.
.gitattributes      routes data/**/*.json to the packjson merge driver (scripts/pack-union-merge.sh) and data/redirects.json (no pack, which that driver refuses) to the redirectsjson driver (cmd/metaredirectmerge), the later line winning; both inert until a checkout configures them, which the intake sweep does with main's builds
.github/            scripts/ai-verify.sh no longer reads a DIFF. ai-verify.yml builds its context.txt by compiling `cmd/metadiff` in the job and rendering the tranche as an ENTRY-LEVEL SUMMARY, with the raw diff of `data/redirects.json` appended (the one non-pack file, small enough to send whole, less the `index` blob ids and `@@` line numbers that move whenever main's table does); a metadiff failure falls back to the old raw-diff context and says so BOTH in a note at the top of the file and in a `CONTEXT_FORMAT` environment variable the script selects its system prompt by - a prompt explaining how to read an entry-level summary is WRONG, not merely unhelpful, in front of a unified diff, and it is what would tell a model it is reading the whole change when it is reading a truncated part of one. The fallback covers the BUILD too (`go run`, inside the `if`: under `set -e` an unguarded `go build` would abort the step before the fallback it exists for), and if the raw diff is empty as well the step goes RED rather than buying a verdict on a context.txt holding only the note - a data pull request is verified or loudly skipped, never quietly passed. That is the fix for a silent defect, not a tidy-up: the tree is range-packed, so a 100-work sync pull request (#2278) was 136 files and +46,300/-22,193 lines, of which the script's `MAX_INPUT_BYTES` head -c let the model see a tenth - an arbitrary tenth, with nothing in the input saying so. `MAX_INPUT_BYTES` stays as the OUTER bound; metadiff's own `--max-bytes` is what now decides what is dropped, and it drops whole entries with a count. Its CLI transport (a subscription token, used only when no `ANTHROPIC_API_KEY` is set) takes an optional second subscription's token, `CLAUDE_CODE_OAUTH_TOKEN_FALLBACK`, tried ONCE when the primary's run fails with a usage or rate limit (`USAGE_LIMIT_RE`, audiosilo-meta-sync's `usageLimitRE` in ERE, kept in step by hand, read from the CLI's own error signal only), and alone it is simply the token; the CLI sees only the token it runs on, the log names the slot that answered and the comment does when it was the fallback, never token text, and the reuse key does not move with it (scripts/aiverify_test.go's `TestAIVerifySubscriptionFallback` and `TestAIVerifyFallbackKeepsTheReuseKey`). The PROMPT is written to that input (what `+`, `-`, `~` and `...` lines mean, that moved-only entries are omitted, that an absent field reads `(none)`) and the JSON verdict contract is unchanged. A rebase that leaves that context byte for byte the same REUSES the verdict (`.github/scripts/ai-verify-reuse.sh`, the `reuse` step): the key is the SHA-256 of context.txt, the format, origin and UTC day that shape the prompt (it states today's date, so a verdict is reused within its day), the advisory list and the steward's confirmation evidence (confirm.txt, empty when there is none, so it adds nothing then), and the scripts and workflow that judge it; a fresh verdict appends `<!-- ai-verify-key: <sha> verdict: pass|flag -->` as its comment's LAST line, and the next run with the same key re-applies that label with no model call. Only github-actions[bot]'s newest verdict comment counts and only its last line is read, a skip is never reused, and a workflow_dispatch, a re-run (`run_attempt > 1`, which is how audiosilo-meta-sync asks for a failed run or a disputed flag to be judged again) or the opt-in label always judges afresh. Why: every merge makes the intake sweep rebase every open intake pull request, and each rebase re-ran the model on content it had judged - N ready pull requests cost about N*(N+1)/2 model runs on the shared subscription (14, about 100, on 2026-09-30) - and a verdict on unchanged content could flip between rebases. audiosilo-meta-community's ai-verify.sh reviews prose with its own prompt; its transport half (the model id, the temp directory, the CLI's time limit, the refusal and timeout skips on both transports) is kept in step with this one by hand. An optional `ADVISORIES_FILE` (the advisory delta below) adds a section to the message, a paragraph to the prompt asking for a finding per advisory, and forces a pass to a flag (a NOTE that the list could not be computed does not; a sync-bot or LibriVox lane pull request's list goes into the verdict comment instead, unflagged, since its flag feeds automation rather than a person); unset or empty, the prompt and message are byte for byte what they were, which is how a run with no advisory delta reads. The gather step's `origin` decides ONE paragraph of the prompt, the middle of the first caution (what an ASIN in the pull request proves): `librivox-lane` for a `sync/librivox-*` branch, tested FIRST because the lane's pull requests also carry `bot-sync` and a `sync/` branch (GOVERNANCE.md, "The LibriVox lane": a `librivox_id` and an archive.org item are the evidence, no ASIN is expected, any series change is a finding), then `sync-bot` for any other `sync/` branch or a `bot-sync` label, else `contributor`, which an unknown origin also reads as. scripts/aiverify_test.go runs the workflow's selection block as written and pins the contributor and sync-bot prompts by SHA-256 (date fixed, both context formats), so adding an origin cannot move another's prompt. The origin also picks the summary guide's note on a `+ SERIES` line (`SERIES_NOTE`): the bot and the lane never found a series, so one there is worth a closer look, while a person founding the series their book belongs to (a fork, its `steward/fork-<n>` mirror, an issue form, a `steward/*` branch, all `contributor`) is ordinary and the series is judged by its own record. THE STEWARD'S CONFIRMATION (GOVERNANCE.md, "The steward"): a fresh verdict also appends `<!-- ai-verify-context: <sha256 of context.txt> -->` just before the key line, the hash audiosilo-meta-sync binds its evidence to, and the `confirm` step (`.github/scripts/ai-verify-confirm.sh`, between gather and reuse) reads the steward's evidence into confirm.txt only from the account the `STEWARD_LOGIN` repository variable names (unset, nothing is read), only with author_association OWNER, MEMBER or COLLABORATOR, only from the newest such comment carrying the marker, never from one edited since it was posted (`updated_at` is not `created_at`: anyone with write access can edit a comment and the API still names its author), only with exactly one whole `<!-- audiosilo-steward:confirm context=<64hex> head=<40hex> flag=<64hex> -->` line as the comment's LAST line, after the `<!-- confirm-evidence:begin -->`/`<!-- confirm-evidence:end -->` block (the same account relays agents' text in other comments, which the steward always ends with lines of its own), only when that block holds exactly one `confirm-answers` sub-block and then exactly one `confirm-records` sub-block (the steward's service renders the records; the answers are the agent's, with every delimiter name broken), only when its context is this run's, and never once a trusted comment of the steward's, edited or not (a withdrawal can only keep evidence out), ends in `<!-- audiosilo-steward:confirm-withdrawn context=<this run's> -->` (posted when a confirmation ends without a pass, its park comment after a second flag), nor once ai-verify's own flag (github-actions[bot], the whole first line `### AI verification: flagged` (never a skip, whose reason is unflattened model text), a `verdict: flag` key line) names this confirmation in its `<!-- ai-verify-confirm: <id> -->` line and this run's context in its `ai-verify-context` line, which closes the window before the steward's withdrawal; confirm.txt is `{"records","answers"}`, the answers whole and the records cut at a row so both fit 32 KB. ai-verify.sh's `CONFIRM_FILE` then adds a prompt paragraph (only the records are evidence, the answers are claims, judge afresh), the records and the answers as two message sections whose opening and closing lines carry a tag hashed from both (so an answer cannot forge a records heading), the comment line `_This verdict read the steward's confirmation evidence_` and `<!-- ai-verify-confirm: <id> -->`; unset or empty, the prompt, message and comment are byte for byte what they were. Advisories still force a flag beside it. scripts/aiverify_test.go drives the script's allowed and refused comments (COMMENTS_FILE) and the post step's own lines through the reuse script. It is core-only: three families in the storage-layout paragraph, every record must be CC0-1.0, and a `community` entry or a CC-BY-SA-4.0 record appearing here is ITSELF a finding (the sidecar length/spoiler/position rules went to the community repo's reviewer, which sees diffs that can actually contain one). Issue forms - the four CORE ones (add-work/add-recording/correct-data/import-library); add-characters.yml and add-recaps.yml moved to the community repo with the layer they contribute to, and ISSUE_TEMPLATE/config.yml carries a contact link pointing a sidecar contributor there. The COMPOSER for both stays in internal/issueform (the community repo runs this very cmd/metaissue under the community profile), so TemplateFromLabels still routes characters/recaps - and intake.yml passes `--profile core`, which is what makes a sidecar label that still arrives here (a maintainer applying data:recaps by hand, a bookmarked prefill, the sibling contributor tool) REFUSE-AND-REDIRECT through issueform.templateBelongsElsewhere, naming the community repo's issue chooser, instead of composing a works-community entry into a family this root does not hold - which would be a green-looking bot PR putting CC BY-SA content in the CC0 repo, permanently unmergeable since CI is core-profile too. Machine-parseable ids, data:* routing labels; check + release + image + intake + ai-verify + real-data workflows (real-data.yml runs the whole suite WITHOUT -race daily and on Go-touching pushes to main - see its header - since every real-tree test skips under the gate's -race, and files or closes the one `ci-real-data` issue through `.github/scripts/real-data-report.sh`). The intake bot's pull-request body lists its Files from `git status -- data/` AFTER the libex fill step - what the pull request actually carries, which the fill can widen past metaissue's own list - capped at 50 with a count, and renders Notes from metaissue's already-bounded `messages`. check.yml and the intake bot pass --profile core; release.yml checks out audiosilo-meta-community beside this tree and composes the artifact with metabuild --community, accepts a `community-data` repository_dispatch as a third trigger, and names both SHAs in the release notes. intake.yml also rebases the bot's own open PRs on every push to main that touches data/ (the packjson merge driver + metafmt + metacheck, per-PR failures contained to a comment; a rebase the driver resolved is re-rendered and amended before the push). The sweep holds a write token beside each checkout, so what it takes and how it names things is narrow: one `--raw` pass over the whole change AND every commit checks mode and name together (no symbolic link, submodule or executable bit, nothing but `[A-Za-z0-9._/-]` in a path ending `.json` under `data/`); it fetches into `refs/intake-sweep/{main,head}` and works by commit id from there, pushing `refs/heads/<branch>` leased on the checked head, since a tag or branch called `origin/main`, or a branch called `HEAD` (whose `refs/remotes/origin/HEAD` points at main), would otherwise change the rebase base; a refused path is quoted with only `[A-Za-z0-9._/ -]` left and the give-up reason, which carries a line of the failing tool's output, in one code span (its backticks dropped, so a link or a #reference in it stays text); what its tools and the replay say about the branch's data is printed with workflow commands stopped (`logged`, resumed by a token from /dev/urandom, since the job log shows each earlier token while later branches are still to be fetched); metafmt runs only when every entry key in the packs the branch changed is a slug (`fmt`; a split names its new pack after the key at the cut, and pkg/pack's `plannedPaths` refuses a non-slug bound too, `ErrInvalidBound`); a rebase that stops with no conflicted path, or a merged tree that cannot be staged, is that pull request's failure; and a pull request listing it cannot read fails the step red. The step runs under `bash -e`, so anything not tested by `if`, `!` or `||` stops the whole sweep (scripts/intakesweep_test.go drives the step's own script against a local origin). The sweep selects its branches by the `bot-intake` LABEL rather than by branch name, so the series-completion sync bot's pull requests - labelled `data`, `bot-intake` AND `bot-sync`, with `sync:needs-human` marking one parked for a maintainer - are swept by it unchanged, and ai-verify.yml already runs on them (same-repo branches touching data/); permissions are per-job and the rebase sweep has its own concurrency group; release.yml is a SHALLOW checkout now that added_at lives in the data. EIGHT MORE SHELL SCRIPTS under .github/scripts (eleven in all, with the three ai-verify ones above) carry what would otherwise be duplicated or untestable YAML. `require-on-main.sh` is the ANCESTRY GUARD both publishing doors share (release.yml's `workflow_dispatch`, image.yml's `v*` tag): it fetches main TREELESS (`--filter=tree:0` - reachability needs commit objects and nothing else, over a shallow checkout or a complete one) and refuses a HEAD that is not an ancestor, with the caller's own remedy sentence as `$1`. `notify-release.sh` is the WEBHOOK SENDER, a script rather than twenty lines of YAML because internal/serve's `TestReleaseNotifyScript*` runs it in `--print` mode and posts what it emits to the real handler through httptest - the envelope broke silently once (a `printf` in single quotes, so every delivery was a 400 the poller papered over) and sender and receiver cannot drift again; that is scripts/packmerge_test.go's precedent. `pr-changes.sh` is check.yml's `changes` job: ONE listing of a pull request's files, two answers - `go` (the Go gate: build/vet/`go test -race`/golangci-lint/govulncheck, skipped when every changed file is `data/**` (bar `data/go.mod`) or `*.md`, because most pull requests here are the bots' and a tranche of pack files cannot change what `go vet` says) and `compose` (the narrower release path set). Both FAIL OPEN, which the inline compose probe it replaced did not, and both are consumed as STEP-level `if`s over a job output rather than a `paths:` filter - these are required checks and a filtered-out job never reports at all. metacheck/metafmt are never gated: they are the data's own check. real-data.yml's push `paths:` filter mirrors the `go` answer minus site/**, and scripts/realdatapaths_test.go drives both over the same paths, so changing what the Go gate skips means changing that filter too. `advisory-delta.sh` is the PULL-REQUEST ADVISORY DELTA (the gate section says why): `keys <metacheck> <rev> <out>` extracts data/ of a revision (`git archive`) and runs the given metacheck with `--advisory-keys` (success is the file existing, not the exit status - a tree with problems still has a census), and `diff <base> <head>` prints the head keys no same-class base key covers, bounded (MAX_LINES 40, MAX_WIDTH 500 bytes on a UTF-8 boundary, a header counting every one per class, a "... and N more" line), or nothing; `summary <list>` renders it for `$GITHUB_STEP_SUMMARY` in a fence longer than any backtick run in it. check.yml compares its merge commit with the first parent (`fetch-depth: 2`): the `advisories` job extracts the base keys on its own runner beside the `metacheck` job, which writes the head keys, both hand them on as artifacts, and the `check` verdict job diffs them into its job summary, `continue-on-error` throughout and never counted in the verdict; ai-verify.yml the merge base with the head (metadiff's pair) into `advisories.txt`, hashed into the reuse key, a failure becoming a NOTE rather than a skip. scripts/advisorydelta_test.go drives the three subcommands (a stub metacheck over a temporary repository, through the shared `gitFixture`/`runScript` helpers in packmerge_test.go) and ai-verify.sh's advisory arm (a stub `claude`). `real-data-report.sh` is real-data.yml's reporter: `summarize` bounds a `go test` log to its FAIL and panic lines and `report` opens, comments on or closes the one `ci-real-data` issue through `gh`, both driven by scripts/realdatareport_test.go against a stub `gh`. `go-test-shard.sh` is check.yml's `test` matrix partition: `go list ./... | go-test-shard.sh <shard> <count>` prints one shard's packages, a greedy longest-first packing over measured -race weights (an unlisted package weighs 2), a pure function of the listing and the count so every package runs in exactly one shard, and an empty listing or empty shard is exit 1 (`xargs go test` over nothing would test the root package and pass); scripts/gotestshard_test.go pins the coverage, that every weighted package exists, that the matrix names shards 1..N with `strategy.job-total` as the count, and that the shards run `go test -race -count=1` (they restore a race GOCACHE, which holds test RESULTS too, and go test keys a result only on what the test itself read - so without it an unchanged internal/recorddiff would print `(cached)` and its real-checkout test, which reads HEAD~1..HEAD through git, would stop testing the commit in front of it). `check-verdict.sh` is the `check` VERDICT job's body: it reads `toJSON(needs)`, passes only when every job not named advisory concluded `success` (skipped and cancelled are failures, and so is a needs context it cannot read), and on a failure ends its log with the tail of each FAILING job's log (`<job>.log`, `<job>-<n>.log` for a shard; empty logs left out, nothing else filtered, since the directory holds only the verdict's failing set), TAIL_LINES shared between them so two fit the sync bot's 200-line evidence window, printed between a `::stop-commands::` and its resume token because they carry the runner's own `##[group]`/`##[error]` markers, which this job's runner would otherwise act on (a second annotation per failing job, groups folding the evidence). Those logs are `failed-job-logs.sh`'s: the verdict job (`permissions: contents: read, actions: read`, asked only when a needed job did not pass, `continue-on-error`) is handed the verdict's own failing set (every need but `advisories` whose result is not success), lists the CURRENT attempt's jobs (`/actions/runs/<id>/attempts/<n>/jobs`), and for each of those that concluded failure, cancelled or timed_out fetches `/actions/jobs/<id>/logs` (three tries), strips the timestamps, BOM and the runner's colour codes, cuts it at the first `Post job cleanup.` / `Cleaning up orphan processes` line and then after its LAST `##[error]` line (an `always()` step still writes after a failing one - metacheck's advisory-key upload on a pull request), so the file ENDS with the failing step; a log it cannot fetch is a one-line note under the job's name, and a matrix job `test (2)` is `test-2.log`. It replaced every job teeing its output and uploading it as a `check-log-*` artifact: artifacts belong to the RUN, so after a re-run of the failed jobs the download still held an earlier attempt's log, and since `needs.test.result` is one result for the whole matrix a shard that had passed since printed its stale failure beside the one failing now. `gh run view --log-failed` would be shorter but refuses a run still in progress, which the verdict's own always is. scripts/failedjoblogs_test.go drives it against a stub `gh` (the listing filtered through the script's own `--jq`) and end to end into check-verdict.sh; the job runs under `always()`, since a `!cancelled()` verdict is SKIPPED in a cancelled run and a skipped required check reads as a pass. scripts/checkverdict_test.go drives it and pins the job's wiring (its needs cover every gate job, `always()`, `advisories` the only advisory job, `actions: read` and the current-attempt fetch, and no `check-log-*` artifact left). image.yml publishes the server image on a `v*` tag: the ancestry guard above (a `v*` matches any commit, and this pushes names people deploy from), `latest` only for a tag with no prerelease hyphen, and buildx provenance + SBOM attestations. Every `uses:` in every workflow is pinned to a COMMIT SHA with the version in a trailing comment - a tag is a moving pointer into somebody else's repository - and .github/dependabot.yml (gomod, npm over site/, github-actions, docker, minor+patch grouped per ecosystem) is what keeps those and the Dockerfile's digests from going stale. Every `setup-go` step reads `go-version-file: .go-version` - a one-line file at the repo root holding the bare MINOR (`1.26`) - together with `check-latest: true`, which is what actually resolves it to the newest 1.26.x patch. It cannot be `go-version-file: go.mod`: go.mod's `go 1.26.0` is an exact patch (`go mod tidy` will not let it stay a bare minor), setup-go takes it as the exact constraint, and `check-latest` then finds no newer patch of it to check for - every job would build on EXACTLY 1.26.0 and every stdlib advisory fixed since that patch would read as ours. setup-go uses a non-go.mod version file's trimmed contents as the version spec verbatim (`parseGoVersionFile`, read in the source AND the shipped dist/ of the pinned v5.6.0, where action.yml still documents only go.mod/go.work; upstream main documents `.go-version` outright), so the file is exactly the old inline `go-version: "1.26"` held in one place instead of eight. The `test` shards add a RACE build cache to setup-go's: its key is the runner, the Go version and go.sum alone, so every Go job shares one key, the first to finish saves it - nearly always `build`, without -race - and every other job hits that key and saves nothing, so the shards restored no race-instrumented object and rebuilt the standard library and every package under -race on every run. So each shard also restores `~/.cache/go-build` through actions/cache/restore from ONE race key shared by the three (`go-race-<os>-<arch>-go-<setup-go's resolved go-version>-<hash of go.sum>`, a restore-key without the go.sum hash; the stdlib and 69 of the 78 third-party packages are common to all shards), and actions/cache/save writes it only on a push to main, after a green shard and when the key was not already there - a pull request's cache is scoped to its merge ref and no other run can read it. A Go bump is therefore FOUR edits and no more: go.mod's `go` line, `.go-version`, the Dockerfile's `golang:<minor>-alpine` tag + digest, and check.yml's govulncheck pin. go.mod carries NO `toolchain` line and its floor is the `.0` patch on purpose: pkg/* is imported by audiosilo-sidecars, whose `go` line must be at least ours, so a patch floor would push a security choice onto every consumer, and a `toolchain` line is read by neither CI (check-latest runs a newer patch) nor the image (the golang base image sets `GOTOOLCHAIN=local`). Its one effect is LOCAL: nothing moves a checkout onto a newer patch - a `GOTOOLCHAIN=auto` checkout on an older minor downloads exactly `go1.26.0`, and an installed 1.26.x below the newest is used as it is - so run a local govulncheck under the newest patch (`GOTOOLCHAIN=go1.26.N`), or it reports stdlib advisories CI does not have. The `vuln` job runs `govulncheck` directly (`go run golang.org/x/vuln/cmd/govulncheck@vX ./...`, pinned) rather than through `golang/govulncheck-action`, which installs `@latest` - see check.yml's comment for why, and bump the pin with `.go-version` - the linter version is PINNED rather than `latest` (a new release adds checks, and a baseline that goes red on a day nobody touched Go code is a broken gate), and workflows.yml runs actionlint (with the shellcheck and pyflakes its image bundles) over `.github/workflows/**` plus shellcheck (`-S style`, its own digest-pinned image) over `.github/scripts/**`, which actionlint cannot reach - it lints a `run:` block and never follows a `bash .github/scripts/x.sh` into the file, so the scripts that decide what is skipped, published and reported had no lint at all
```

**`pkg/query` is a PUBLIC API.** Mirror-mode AudioSilo servers (`metadata.mode:
mirror`) download the release artifact once a day and answer the same API
in-process with `query.NewHandler` over `query.Open`, so two things are now
contracts rather than internals. The handler's RESPONSES (shapes, status codes,
redirects, match scores) are decoded by the server with the very structs it uses
against meta.audiosilo.app (CROSS-REPO section 17), so they change additively like
any public API. And ARTIFACT SCHEMA CHANGES MUST STAY ADDITIVE - new tables and
columns, never a renamed or dropped one: a mirror-mode server reads whatever the
newest data release is, routinely an artifact NEWER than its code, so `Open`
accepts one (every optional read is gated with `>=`, and `Info` reports the
version against `MaxSchemaVersion`) and a query that breaks on it is a 5xx the
server answers from the remote service instead. pkg/release is public on the same
terms (the asset names and the selection rule are the contract). The exported
reads beyond `Open`/`Info`/`NewHandler` (`WorkDetail`, `Person`, `Series`, the page
families and guide probes, `HasRecapGuide`/`HasCharacterGuide`/`HasChapteredRecaps` (the
ONE definition of which guide pages exist), bounded `Browse`, `RecordingChapters`, `Chapters`,
`SeriesListeningGuide`, `PersonRecordings`, `PageRevision`, `PageRevisions`, `RevisionsAt`, `PositionUnit`, `FirstCover`, `RedirectRetired`, `DisplayDescription`) exist for
metaserve's pages and internal/revision's digests.

**The API server (`pkg/query`, served by `internal/serve`)** opens the SQLite artifact read-only and
serves JSON under `/api/v1` (stats, `search?q=`, `works/latest`, `works/match`, `works/{id}`,
recording `chapters`, `people/{id}`, `people/{id}/recordings`, `series/{id}`,
`series/{id}/listening-guide`, `lookup?asin=|isbn=`) plus
`/healthz`; it can also serve a static site at `/`. Search comes in four
flavours: the combined `search?q=` plus the **type-scoped** `works/search`,
`people/search` and `series/search`, which are the same FTS query with an added
`kind = ?` predicate (a stored UNINDEXED column - no new index, no artifact
change, so they answer against every already-published release) returning the
same per-kind result shapes. The kind travels as DATA - `kindAny` is the
unscoped search - so ONE `DB.search(kind, q, limit, lang)` and one
`handler.searchHandler(kind)` serve all four, `ftsHits` picks the SQL constant
and builds that constant's args together, and `DB.results` composes every
page, batching EVERY per-hit read (cards, work narrators, person names, series
name+count) over the ids the page holds - a scoped page is 100% one kind, so a
per-hit query there would be a whole page of sequential round-trips. The ABS
facade's work search goes through the same `ftsHits`, so a ranking change lands
on both surfaces (the three query-side boosts do NOT: they sit in
`DB.search` and its `searchPage`). The two WORK boosts apply to `works/search` too and
to that scope ONLY, since the ids they resolve are always works (the third, the
exact-series-name ranking below, applies to the combined search and
`series/search` instead); a literal path
segment beats `{id}` in ServeMux's precedence, which is what lets the three sit
beside their families' detail routes as `works/latest` already does - and is
exactly why `search`, `latest` and `match` are RESERVED slugs (see the data-model
section): the one work that was stored at `search` had become unopenable, and was
renamed in the same change that added the rule. The whole
public surface is described by an **embedded OpenAPI 3.1 document**
(`internal/serve/openapi.json`, served at `GET /api/v1/openapi.json` OUTSIDE the
loaded-artifact gate - it is static, and a client discovering the API on a cold
boot must still get the contract; being embedded it is constant for the life of
the binary, so the route carries an `ETag` over those bytes and answers a
matching `If-None-Match` with 304).
`TestOpenAPICoversEveryRoute` diffs its path set against the route TABLE
buildMux registers from (`Server.routes`, which lists `query.Routes` beside metaserve's own), so the guard observes the server
rather than a third hand-written list and a route added on one side only fails
the build. `TestOpenAPIProseStaysInTheRenderedSubset` additionally pins the
spec's prose to the one markdown construct the docs page renders (inline code
spans). The site's `/docs/api` page imports that very file at build time and
renders it in the site's own design system (`site/src/lib/openapi.ts` +
`site/src/pages/docs/api.astro`) - no vendored spec viewer, and no second copy of
the API's shape to keep in step. Membership lists are resolved
in a fixed number of queries (`cardsByID` batches works + authors + series +
covers over an id set) rather than four per work, and the two unbounded lists are
windowed: `people/{id}` pages by default (100, max 500 - a corporate credit like
"Full Cast" narrates thousands of works) while `series/{id}` returns the whole
series unless `?limit` is given, because audiosilo-server composes the player's
series rail from the full list. Both report unpaged totals, so the window is
additive to every existing consumer. It additionally exposes an
**Audiobookshelf custom metadata provider** at `GET /abs/search` (`pkg/query/abs.go`,
transport-only handler over testable `*snapshot` methods): ABS sends
`?mediaType=book&query=&author=&isbn=` (never an ASIN), and we return
`{"matches":[...]}`, one `absBook` per recording (ISBN exact-lookup first, else an
FTS work search with loose author boosting), capped at 10; duration in minutes;
genres from the work's normalized vocabulary when present, tags never (there is
no tag concept in the data model). The `description` it sends is
`absDescription`'s: `displayDescription`'s choice of text - the community's
own-words paragraph where the work carries one, the CC0 record's own field
otherwise, the same helper the HTML work page reads, so the two surfaces cannot
disagree about what a work's description is - plus, for the COMMUNITY text only,
a plain-text attribution line (`(Description CC BY-SA 4.0, AudioSilo Meta
community)`). `absBook` has no license field, the shape is Audiobookshelf's and
ABS pastes the description straight into a library record, so on this one surface
the credit travels IN the text or not at all; the CC0 fallback gets no suffix.
The description reaches `workForABS` through `absWorkFacets`, BATCHED over the
whole candidate set beside the genres (one `IN` query each), never a point lookup
per candidate. It never writes: all data is
public so there is no auth, and responses carry permissive CORS. EVERY 500 carries
one fixed body (`httpx.InternalErrMsg`, written by the one `httpx.Fail`) and the error's
own text goes to the LOG instead: an internal error names a SQL statement, a path
on the cache volume or a driver message, and every route here is public and
CORS-open, so reflecting it hands that to anyone who can provoke it. The 4xx
messages are untouched - those are about the request, which the caller sent. The
log line QUOTES the method and the path: `r.URL.Path` is the DECODED path, so a
`%0A` in it used to split the entry and let the caller write a log line of their
own. The current
artifact lives behind an atomic pointer (`snapshot`); with `--poll` a background
loop fetches the newest DATA release conditionally (`If-None-Match`/304) - the
non-draft, non-prerelease release carrying `meta.sqlite.gz` with the maximum
`published_at`, so code/image `v*` releases are skipped (pkg/release's `LatestData`
scans the release list and selects by max `published_at`, since the list order
is not publish-chronological; GitHub's "latest" can be a code release with no
data assets). A
new release the cache volume does not already hold (below) is a full
`meta.sqlite.gz` download (`fullRefresh`, verified against
`meta.sqlite.gz.sha256`). There is NO DELTA PATH: releases up to 2026-11-19 also
carried a zstd `--patch-from` delta (`meta.sqlite.patch.from-<prev tag>.zst`),
but once the artifact passed 2 GB the zstd CLI refused to build one and
metaserve's own 1 GiB patch-base cap (a raw zstd dictionary is one contiguous
slice, ~2x the base in transient memory) declined it anyway, so both the asset
and the poller's patch path were removed; a release that still carries one is
adopted through the gz like any other. **The artifact streams**, never buffered:
`fullRefresh` hashes the response body while decompressing it straight into the
artifact's temp file in ONE pass (`release.Client.DownloadData` ->
`gunzipStreamTo`), so no `.gz` is ever staged on the cache volume. It lands
through pkg/release's `installStream`, which runs the verification gate AFTER the
copy and BEFORE the rename, so unverified bytes never become a file. That writer
is additionally BOUNDED, and the bound is a
CEILING whose failure mode must never be being too LOW: a bound the real artifact
exceeds is not a caught attack, it is every refresh failing forever - the whole
asset re-downloaded each poll, maxBytes+1 bytes written to the cache volume each
time - while the server serves stale data. So `release.DecompressBound` is the MAXIMUM of
three arms: 16x the size the release metadata declares for the asset (the real
artifact's gzip ratio measures ~3.8x), a 4 GiB floor, and TWICE THE ARTIFACT
CURRENTLY LOADED, which is the arm that keeps the bound tracking a growing
catalogue instead of needing a constant raised by hand (the release client's
`expansionBound` reads the loaded artifact's size, which metaserve hands it with
`release.WithBaseSize`; a release that declares NO size logs a warning naming
the asset and lands on the other two arms - the 1 GiB floor it used to land on was
below the ~1.6 GB artifact it was bounding). A bound is needed at all because a
gzip stream declares no output size and the sha256 gate only fires once the
bytes are on disk; hitting it fails the copy, and the temp file goes exactly as
it does on a digest mismatch. Asset downloads are also
HOST-ALLOWLISTED before the request is built (`checkAssetTarget` over
internal/ghhost: github.com, api.github.com, `*.githubusercontent.com`, over https
AND WITH NO EXPLICIT PORT - the allowlist reads `u.Hostname()`, which strips the
port, so an allowlisted NAME with a port of the release JSON's choosing was
dialled with the bearer token attached). The URLs come out of the release JSON and
`get` attaches this server's token to whatever host they name, so a release naming
another host would otherwise be handed the credential. That is production policy
EXACTLY: a test points the client at an httptest server through an explicit
`release.WithAPIBase` / `release.WithAllowedOrigin` (matching a WHOLE origin -
scheme, host and port), not through a clause inside the rule.
A REDIRECT HOP is judged by a DIFFERENT and deliberately weaker rule
(`ghhost.HopPolicy`: https, never an IP literal, chain bounded). GitHub picks the
CDN a `browser_download_url` 302s to and has moved it before (*.s3.amazonaws.com),
so a hop allowlist would one day mean every refresh failing forever - and it would
buy nothing, since net/http strips the Authorization header on a cross-host hop.
Only the ~80-byte checksum assets are read into memory (`ReadDigest`,
size-capped). An adopted release hot-swaps the pointer; in-flight requests finish
on the old handle (closed after a grace delay), a rejected download never swaps,
and a poll failure only logs and retries, never crashes the process. Before the
download it checks the CACHE: if the volume already holds a file for the newest
tag it is hashed against that release's published `meta.sqlite.sha256` and
adopted as is (`cachedRefresh`), so a restarted container does not re-download
the artifact it already has - verified, never trusted by name. Superseded cache
files are **pruned on every successful adopt** and again once each swap grace
elapses (`pruneCacheLocked`, under the refresh lock, never touching the live
artifact, a `--db` path, or ANY retired artifact - `swap` refcounts the file of
every snapshot that has been swapped out but not yet closed, because several can
be draining at once and SQLite reopens pooled connections lazily, so unlinking
one still in grace breaks its in-flight queries). Pruning at
adopt time is what cleans up after a cold boot, whose first adopt supersedes
nothing. Request deadlines are split by KIND rather than shared: the release
metadata gets a whole-request timeout (30s - a slow small JSON is a broken one)
while an asset download gets a generous ceiling plus a no-progress watchdog
(`stallGuard`, 60s), because one number cannot bound both an 80-byte checksum and
a hundreds-of-MB artifact without either aborting healthy slow downloads or
tolerating dead ones for just as long. The poll loop runs one refresh **immediately at
startup**, before the first `--interval` tick, which matters for any boot that
loaded a local `--db` artifact (`New()` skips the poll-only synchronous refresh
in that case); on a poll-only boot `New()` already refreshed, so the startup poll
is a cheap conditional 304.

**The production image ships no data** (see Dockerfile): the boot is poll-only,
so `New()`'s synchronous first refresh IS the load. A first fetch that fails is
not fatal - `New` logs it and falls back to the newest artifact on the CACHE
VOLUME (`adoptStaleCache`), the one the previous container was serving, flagged
as stale in the log and deliberately NOT recorded as `loaded`, so the first
reachable poll confirms it against the release (one checksum request, no
download). Only with nothing cached does it return a server with no snapshot,
which serves the
static site, answers `/healthz` with 503 `{"status":"starting"}` and every API
route with 503 (pkg/query's `gate`), and retries until a release lands - first
after `bootRetry` (30s), then doubling up to `--interval` (`nextBootBackoff`),
because a failed fetch of a large artifact is not free and an outage can last
hours. Those 503s carry a `Retry-After` reporting the wait the loop is ACTUALLY
on (`nextRetry`), not the initial 30s it has long since backed off from. The
backoff resets as soon as an artifact loads. A crash loop would be the
worse failure mode; this one is visible in the logs and in the readiness check.
The image build context excludes `data/` (`.dockerignore`), so image build time
is genuinely independent of catalogue size rather than only nominally so.
Production can additionally set `METASERVE_WEBHOOK_SECRET` (at least 32 bytes)
while keeping `--poll` enabled. That registers
`POST /hooks/github/release`, which accepts only HMAC-SHA256-signed release
notifications for the configured repository. `release.yml` sends the signed
notification after every asset is uploaded AND read back verified, so the
receiver cannot race an incomplete or corrupt release. The body is composed with
`jq -cn` and the HMAC is taken over exactly those bytes - the `printf` that
preceded it sat in single quotes, so its backslashes were LITERAL and every
delivery was rejected 400 by `webhook.go` with nothing but the poller to notice.
Delivery is now VERIFIED: the step reports the HTTP status, which is what tells a
rejected payload apart from an unreachable receiver. The request body is only a
trigger: the server re-queries GitHub and goes through `refresh`, including the
release-asset checksum and atomic-swap checks. The hourly loop remains the
fallback for missed notifications. The workflow reads
`METASERVE_WEBHOOK_URL` and `METASERVE_WEBHOOK_SECRET` from Actions secrets; if
either is absent, the data release still succeeds and polling
catches it later - and so it does on a failed delivery, which is a `::warning::`
naming the status rather than a red release.
**The listener carries all four deadlines** (`httpServer` in serve.go, named
constants pinned by `TestServerDeadlines`): `ReadHeaderTimeout` 10s,
`ReadTimeout` 30s (every route is a bodyless GET except the webhook, capped at
1 MiB), `WriteTimeout` 2m and `IdleTimeout` 3m. Each bounds how long a CLIENT can
hold a connection, never how long the server may work, because nothing
artifact-sized runs inside a request: the webhook answers 202 and refreshes on a
goroutine of its own (`TestWebhookAnswersBeforeTheRefresh` holds the refresh lock
and requires the answer anyway). `WriteTimeout` runs from the request headers to
the last byte, and was sized on the 278,607-work artifact: the slowest handler
cold was ~3.4s (a 200-series watch feed, `/abs/search` on a stopword), the
largest body a 50,000-URL sitemap shard (6.2 MB identity, 0.5 MB gzip), the
largest static asset ~360 KB - so 2m carries that shard to a ~4.5 KB/s gzip
client. `ReadTimeout` does not cancel `r.Context()` mid-handler (net/http clears
the read deadline before its background read). `IdleTimeout` must stay LONGER
than the fronting proxy's idle timeout (production is nginx, upstream keepalive
60s by default), since an upstream closing an idle connection as the proxy
reuses it is a 502. **Security headers**:
`nosniffMW` wraps the whole mux, so `X-Content-Type-Options: nosniff` is on every
response (the mux's own 404 included); `Referrer-Policy:
strict-origin-when-cross-origin` and `Content-Security-Policy: frame-ancestors
'none'` go on HTML DOCUMENTS only (`setDocumentHeaders`). Which responses those
are is decided BEFORE the handler writes, by route and file rather than off the
response's Content-Type, because a 304 carries no Content-Type and is exactly the
response that updates a cached page's headers: every page route wears
`documentMW` (`Server.html` - the page, the shell, the site 404, the HTML 301s
and the 304s all answer for a document), and the static handler asks
`isHTMLFile`, the same extension-to-MIME lookup `http.FileServer` types the file
by. The sitemaps wear `Server.compressed` - gzip alone, the fourth named stack
beside `public`/`api`/`html` (no CORS, no document headers). Nothing in the
workspace frames a meta.audiosilo.app page and the Astro build sets none of
these through `<meta>`; the CSP is frame-ancestors ONLY, since a script policy
would have to track every inline script the build emits. `TestSecurityHeaders`
crosses every surface (JSON, ABS, API 301/304/404, sitemaps, entity
200/301/304/404, legacy 301, static page/asset/304/404).
FTS queries are built defensively through one pair, `ftsMatch`/`tokenPhrases`
(over the shared `ftsTerms` rule), that every search surface and both boosts
reach: **punctuation is a word boundary** - a term is a maximal run of letters,
numbers and combining marks, approximating unicode61's own class - and each term
becomes its OWN quoted one-word phrase, the last one prefix-starred by
`ftsQuery`; no term at all yields the harmless empty-phrase match, never a syntax
error, and no user input can break the MATCH. Splitting is load-bearing: several
words inside ONE phrase are an FTS5 ADJACENCY constraint, so the whitespace-only
predecessor made punctuation written INSTEAD of a space
("Greg.Bear-Halo.Primordium", a filename-derived query) demand those words sit
consecutively in one column - unsatisfiable across `title`/`names` - and return
ZERO rows for a work the catalogue holds. **The one exception is an initialism**:
a token whose terms are ALL single runes stays ONE adjacent phrase, so `Q&A` and
`M*A*S*H` keep their selectivity instead of becoming a conjunction of the
commonest tokens in the index (measured on the 279k artifact: splitting emptied
the page for 12 of the 21 all-initials series, lost the right book off
`/abs/search`'s ten matches, and ran 30-45% slower for the class). Neither form
widens the walk - n one-word phrases read the same n posting lists a phrase of n
words does - and the same terms feed `nameKey`, so retrieval and equality judge
one vocabulary. The cost gates (`worthProbing`/`worthTitleProbing`) measure their
two-rune minimum on the WHITESPACE token for the same reason, refusing a token
whose terms are all stopwords ("the-a") rather than every initialism. `ftsMatch`
is also where a query is BOUNDED - 256 bytes, cut at a rune boundary, and 64
phrases - since one phrase is one posting-list walk and the length of that list
must be the server's to decide rather than a per-keystroke caller's. Both numbers
are ANCHORED on the real tree rather than chosen for looking round, under the rule
that no real name is cut: measured 2026-09-24 over data/, the longest work title +
subtitle is 252 bytes / 44 terms, the longest person name 161 / 26, the longest
series name 160 / 21, and the most terms in any one of them 46. Both bounds
TRUNCATE rather than reject (a 400 mid-typing is the worse answer), the leading
phrases are what survive, and the prefix star still goes on the last phrase KEPT.
**A POSSESSIVE matches in either spelling**: unicode61 indexed "Ender's" as
`ender` + `s`, so "enders game" - the spelling of a filename, which is what
`/abs/search` receives - returned ZERO rows for Ender's Game; 15,303 work titles
(5.5%) and 1,453 series names carry an apostrophe-s (measured 2026-09-24 over the
six marks `isApostrophe` reads; an earlier 15,405 counted ANY lone `s` term,
middle initials and "Model S" included). A qualifying term (`isPossessive`, the
one statement of which words qualify) becomes the group `("enders" OR "ender
s")`, and the MIRROR holds too: a title stored without its apostrophe
("Finnegans Wake") holds `finnegans`, so a possessive WRITTEN with one - a lone
`s` separated from the word before it by exactly one apostrophe, where the joined
word qualifies (`apostropheS`) - becomes `("finnegan s" OR "finnegans")`, the two
terms as one adjacent phrase, which is also tighter than the two free-standing
phrases it replaced. That retires byte-identity for apostrophe queries (their
pages may change: "a dog's purpose" gains "Dogs with a Purpose"); a query with
neither form keeps its old expression byte for byte. An expression holding a
group joins every part with an explicit `AND` (FTS5 refuses the implicit AND
beside a parenthesized group; the two spellings parse to one AND node). Measured
bounds: MORE THAN THREE RUNES (the three-rune s-words are articles and function
words - das 2,377 title words, des 1,874, his, los, les, was - so "its" for
"It's", 282 titles, is the one casualty, a contraction), and NOT A DOUBLED S (79
of the 15,303 apostrophe-s titles follow a word ending in s, and "james" already
finds "James's", while 8.5% of the 4+-rune s-words - darkness, business,
princess - would pay the walk to match nothing). A GROUP COUNTS AS TWO phrases
against the 64 in both directions - the walks it adds include the `s` list (25k
rows) - so "enders" and "ender's" cost the same, and every real name stays under
the cap (the longest re-measures at 50 phrases). A group that does not fit WHOLE
is cut like any term past the cap - the leading parts survive and nothing after
them does - rather than half-rendered as a phrase that may match nothing. The
prefix star goes on the LITERAL branch only, the one spelling what was typed
(`("enders"* OR "ender s")`, `("ender s"* OR "enders")`). `nameKey` folds on the
same `apostropheS` marks - a lone `s` joins the term before it only across ONE
apostrophe - so the exact-title boost and `preferWholeName` accept the title the
expansion just matched ("enders game" IS "Ender's Game", "finnegan's wake" IS
"Finnegans Wake"), while a free-standing S (a middle initial, "Model S") and an
initialism's fragments never fold: equality is deliberately narrower than
retrieval, so "models" does not boost "Model S". Measured over the 279k artifact:
every apostrophe-less regression query went from an empty page to the target
first (ABS: rank 1-2 of Philosopher's Stone's recordings) at no more than the
apostrophe spelling costs (Philosopher's Stone 12.2ms against 13.1ms); the
apostrophe spellings kept their targets at the same rank and got slightly
FASTER ("ender's game" 4.3 -> 3.4ms, "the hitchhiker's guide to the galaxy"
21.1 -> 20.0ms, ABS Philosopher's Stone + author 12.2 -> 11.1ms), and
"finnegan's wake" went 0 -> 1 row; common plurals moved +0-2.5ms ("games" 3.7 ->
6.2ms, "the chronicles" 25.5 -> 27.6ms), 76 of 76 queries with neither form are
byte-identical across the four search surfaces, and the adversarial ceiling - 31
common s-words, 32 groups - is 5 -> 34ms, well under the one-letter keystrokes
("s" ~425ms either way).
A `search?q=` that names a series and a number ("jack reacher 2", "jack reacher
02", "jack reacher book 2"/"band 2") additionally resolves that volume and
returns it FIRST, ahead of the FTS hits (`seriespos.go`): the trailing token is
read as a position, the rest (the "residual") resolves through the same FTS
index restricted to series rows, and the stated number is compared against
`series_works.position` through `parsePositionRange` - the package's one copy of
the position grammar, so `02` finds `2`, `2.50` finds `2.5`, and `2`, `2.5`,
`1-3.5` stay three different volumes. A residual that names a series OUTRIGHT
drops the partial matches (`preferWholeName`), so "jack reacher 2" is volume 2
of *Jack Reacher* and not also of *The Hunt for Jack Reacher*, and the whole
residual is tried before a trailing volume word is stripped, so "the jungle
book 2" is volume 2 of *The Jungle Book*. It is deliberately QUERY-side rather
than extra text in the artifact's FTS row: bm25 cannot be steered to rank the
volume first, the FTS tokenizer splits `"2.5"` into `2` and `5` (an indexed
position would blur the novella into volume 2), and nothing about the artifact
changes - no new table, no `SchemaVersion` question, nothing to version-gate,
and the feature works against every already-published release. It fires only
when the query ends in a number AND a series resolves AND that series holds a
work at that position, so `1984`, `Fahrenheit 451` and every ordinary title
search return exactly the page they returned before; the boost is additive and
`/abs/search` is deliberately untouched. Because the endpoint is
unauthenticated, CORS-open and hit per keystroke, the probe is bounded on both
sides: it matches the residual as WRITTEN (`ftsPhrase`, no prefix-star - a
half-typed name simply gets no boost) and skips a residual made only of
articles, one-letter tokens or bare volume words (`worthProbing`), stopwords
being left out of the MATCH entirely. Without those two bounds a "the 1"
keystroke walked a large fraction of the index (measured 110ms-237ms) and
prepended three arbitrary volumes; with them every such query is byte-identical
to the plain search page and within noise of its latency. A probe that errors
degrades to "no boost" and is logged, never a 500.
Its sibling is the **exact-title boost** (`exacttitle.go`, issue #1838): a
`search?q=` that IS a work's title - compared whole through the same `nameKey`
normalization, so case, spacing and punctuation are not identity - returns that
work FIRST, every work sharing the title, in id order. bm25 scores a ROW and a
work's FTS row carries its authors, narrators and series names beside the title,
so a short common title on a heavily credited work ("Spare") ranked below "Spare
Us!", "Spare Parts" and "Spare Room" and never reached the first page; no column
weighting fixes that, because the length normalization divides by the row's total
token count. It is query-side for the same reasons as its sibling - a
relevance score cannot express an equality, and nothing about the artifact
changes: one FTS query, COLUMN-FILTERED to the title over a PARENTHESIZED phrase
list (an FTS5 column filter otherwise binds to the first phrase only, which
matched "spare" in a title and "harry" anywhere), ordered by title LENGTH so the
exact matches lead the window, then confirmed in Go against `works.title` (the
indexed column is title + subtitle). Unlike the series probe it is reached by
EVERY query, so the cost gate is what bounds it: a query made only of articles
and one-letter tokens is never probed (`worthTitleProbing`, sharing
`probeStopwords` and the shared `hasIdentifyingToken` rule but deliberately NOT
the volume words - a work really can be titled "Book"). Measured on the 279k-work
artifact, "the" cost 426ms against the plain page's 196ms and can boost nothing;
everything the guard admits costs at or below the page it enriches (worst case
"book", 21ms against 24ms; "spare" 0.2ms). Both boosts apply to the combined
`search?q=` and to `works/search` only, an exact title leading a resolved volume
(an equality before an inference), and `mergeHits` collapses them when they name
the same work.
Their SERIES twin is the **exact-series-name ranking** (`exactseries.go`): a
query that IS a series' name (`nameKey` equality) puts the series of that name
FIRST among the page's series rows, ranked by TIER then id - the PRIMARY (no
`translation_of`, no `ordering_of`), then same-named translations, then same-named
reading-order variants - and the partial matches follow in bm25 order. A link
demotes a row only when its target is among those same-named rows: a translation
or variant of some other series ranks as a primary there. The real
case: "harry potter" held three series all named "Harry Potter" (the English one
and its German and Spanish editions), and identical names are identical FTS rows,
so bm25 ties them and the order is whatever the tie falls to.
It is a RANKING OF THE COMPOSED PAGE, not a probe: `rankSeriesRows` runs on what
`DB.results` built - every series row already carries its name, `ordering_of` and
`translation_of` - and moves the tiered block to the page's first series slot,
every other row keeping its relative order, so the ranking costs NO query (nameKey over at most
`limit` names) and needs no cost gate - the one read it can add is the pull below,
planned purely and issued only on a page that needs it; `DB.search` runs it on the combined and
series scopes only, over `searchPage`'s unranked page. A title-filtered FTS probe
that also pulled an exact name the page lacked was measured on the 282k-work
artifact: it cost every common-word keystroke a
second posting-list walk ("book" 66 -> 96ms combined, 43 -> 78ms on
series/search) for a case bm25 does not produce (an exact name is the shortest
series row holding every query word), and probe and page agreed on every page
for the 638 real series names tried, on both surfaces; the page ranking measured
within noise of the base on every query timed. `?lang=` needs nothing of the ranking: the page is
filtered at the source, so under `lang=de` the English primary is not on it and
the German edition leads (the pull below asks the filter itself, so it never
brings that primary back). An older artifact or an empty layer states no link, so
every exact name is a primary, by id. Every GROUP of two or more page rows
sharing one series name is also ranked by TIER ALONE, stably, inside the slots
the group already holds (`rankSameNamedGroups`: no other row moves, nothing joins
the page, bm25 order stands within a tier, so an all-primary group such as
"Reaper's MC"/"Reapers MC" is untouched), so a half-typed "harry pot" or
"potter" - no whole name, the same bm25 tie - leads with the primary too.
Measured over 1,879 typing prefixes of the names below on both surfaces, the
groups moved only Kingsbridge's reading-order variant behind its primary ("Kin",
"King", "Kings"). The one way a row JOINS a page is the **pull**
(`pullPrimaries`: `planPrimaryPulls` -> one read -> at most one more ->
`placePrimaries`), and it is a contract change: a window smaller than the tie
(`limit=1..3` on the fixture) can hold same-named translations and variants and
no primary - and with their target off the page the group-relative tiers rank
them as primaries, so whichever edition the tie let in led. Wherever a set of
rows of one name (a lone one included, so `harry pot&limit=1` gets the primary
too) holds a row linking by `translation_of`/`ordering_of` to a series of the
same `nameKey` the page lacks, those ids are read in ONE `seriesResultsByID`
batch, sized by the links on the page's own rows - whether or not some other
primary of the name is on the page, since an unrelated "Harry Potter" stating no
link says nothing about the series the German edition translates, and beside it
the German edition still led by id. What comes back a PRIMARY OF ITS NAME - a
row none of whose links names a series of the same `nameKey`, the name-level twin
of `tierOf`'s group test - inside the live `?lang=` is put at the set's first
slot. A link is SAME-NAMED only inside the filter: a `translation_of` target the
filter refuses (by its stated language) counts neither for the plan nor for the
primary test (`sameNamedLinks`; an `ordering_of` target states no language and
always counts), so under `lang=de` the German edition is the primary of its name
and a German reading-order variant of it pulls it. With no filter that variant
names a translation, which comes back no primary; its own same-named link is
read in a SECOND batch (`secondHop`: only for such rows, nothing the page or the
first read holds) and, where it comes back a primary of the name, placed
TOGETHER WITH the translation between them, so the variant ranks behind the
translation and the translation behind the original whatever the ids say (the
translation joins on the first read alone where the original is on the page
already). A third hop is never read, so a page costs at most two reads. The
pulled rows JOIN THE GROUP: the page is ranked again (`rankSeriesRows`, so the
rows linking to them now judge their link against a group holding its target and
fall behind it, translations before variants) and cut back to its limit, the
last row dropping - a linked same-named series may now appear on a page the
relevance window did not put it on, never one outside `?lang=`. The plan is
pure, so an ordinary page issues no read (a differently-named link, a set whose
same-named links all land on the page, a translation_of target the filter
refuses: nothing planned); a failed first read serves the ranked page and a
failed second one what the first read places. Measured on the 282k-work artifact: over the 2,242
series names and typing prefixes above, at the default window with no filter and
with `lang=de`, and over the 931 franchise queries at `limit=1` and `2`, no page
planned a read (the real primaries win their bm25 ties); one pull read costs
about 0.1ms. Re-measured under the widened trigger and the second hop, over the
962 names and prefixes of the 260 series names a link touches, both surfaces,
`limit=20`, `2` and `1`, unfiltered and `lang=de`: still no page planned a read. A page
naming no series outright, holding no such group and planning no pull is byte-identical; measured, the rule moved 1 of 400 random series-name pages ("Of
Magic" now leads "Magic of Magic") and none of the 238 franchise names carrying a
translation or ordering variant. The fixture is `artifacttest.SameNamedSeries()`,
whose primary id deliberately sorts after its same-named siblings so the bm25 tie
shows.
**The STRUCTURED MATCH** (`GET /api/v1/works/match`, `match.go` + the pure
scoring in `matchscore.go`) identifies the work a FILE is, for audiosilo-server's
"Match with community metadata" dialog and any client like it. `works/search`
ANDs every word of one query, which cannot identify a file whose tags are garbage
(title tag "Bernard Cornwell", author tag "Sharpe's Eagle (Sharpe 08)") while its
path is good ("Bernard Cornwell/Richard Sharpe/Sharpe - 08 - Sharpe's Eagle"); on
a real 1,166-book library 463 books were unmatched that way although all are in
the catalogue. The endpoint takes the facts SEPARATELY - repeatable `title` and
`author` guesses (4 read of each), `series` guesses (2 read: a client sends the
path's series folder and the tag's without choosing; their forms are judged
together, so the best agreement wins) + one `position`, `runtime` (seconds),
`asin`/`isbn`, the typed text `q`, and two facts that only weigh what the others
found (an optional `language`, repeatable `narrator`) - gathers candidates along each (the
identifier lookup; `q` exactly as works/search reads it plus the exact-title probe
of its leading/trailing word runs; every title guess as whole words plus the
exact-title probe; EVERY WORK BY THE NAMED AUTHORS, people resolved through the
FTS person rows by full name then by surname with first-name/initial agreement,
the surname's 400-row window ORDERED by how many of a row's words begin with the
guess's initial (a given-less mononym ranked level, since it agrees too) before it
is cut (`personInitialSQL`), so a surname with more bearers than the window - 594
Smiths - cannot crowd out the one the initial names
(`TestPeopleNamedOrdersTheSurnameWindowByTheInitial`), save a given-less name read
through a suffix or bracket ("James III"), which ranks as two words; a bare surname keeps the
unordered window, which cannot lose a book the title probe found, since every
candidate is judged on its own credits
(`TestMatchABareSurnameBeyondTheWindowKeepsTheTitledBook`);
the members of the named series) into one pool capped at 2,500 works, loads each
candidate's title/subtitle, authors, memberships and runtimes in batched indexed
reads (`TestBatchLookupsAreIndexed` covers all of them), and scores in Go. A
request is TWO sets of evidence and a candidate scores the better: the structured
facts as a weighted average of title 60 / author 20 / series 10 / runtime 10 over
the facts stated (each field judged by its best guess; titles that identify
nothing keep their weight unless series and position agree), and `q` read PER
CANDIDATE as the facts it states about that work (`textFacts`: its author words
are the author, its series words plus a volume number are that volume and stand
in for the title, the rest is a title guess) and judged by the same
`structuredScore`. The rules that make it right on real data, each pinned by a
`TestMatchExamples` case: metaserve is the ONE place a title's numbering is
read - clients send names raw - and `cutNumbering` takes it off guesses and
stored titles alike (`SW06 - `, `Sharpe - 08 - `, `01 `, `(Unabridged)`, `:
Series, Book 5`), its number becoming the position when the request states
none, while `titleVariants` adds `titlerule.CleanTitle` against the request's
series (cut again: "Vorkosigan Saga 03 - Barrayar" is volume 3, "Barrayar"); a
stored title is also compared by either side of its colon at 0.9; a title guess
that is the series name plus a number (`volumeOf`) is position evidence, never a
title - unless a position is stated and the number disagrees with it, when it
stays a title (a series whose volumes are titled with their own numbers,
"Dungeon Diving 102" at volume 2, `TestMatchTitleNumberIsNotAStatedPosition`) -
and so is a title that is the series name, a number and then the end or
a separator (`titleVolume`, "He Who Fights with Monsters 4: A LitRPG Adventure" -
a mirror of audiosilo-server's `metadata.PositionInTitle` that judges the name as
`volumeOf` does, stopwords aside, and reads a hyphen glued to a word, "Bodyswaps
4-Pack", as a pack size; every numbering shape reads its volume words from the
one `volumeKeywords` list). A number TIED to the series name that way wins over
a bare prefix number within one guess (a series named "7 Days" leaves only "7"
of "7 Days: Book 1" to `cutNumbering`), and it is read off the guess with its
numbering cut too, so "01 - He Who Fights with Monsters 4: ..." is volume 4.
Across guesses the first that states a number decides, as before. A title guess
that is the name of THIS work's author is not judged against it (per candidate,
because the strings cannot tell which tag is the garbage one). `seriesVerdict`
is the one place a candidate's numbering is judged. A GENERIC title ("Dork
Diaries 6": the series name and a number) counts as numbering, at
`genericTitleValue`, and in full only for a guess spelled exactly as one of the
record's full-weight title forms, so a real title of the same volume still ranks
first. A named title in the 0.3-0.75 band vetoes an agreeing position ("Sharpe's
Siege" filed at 20 must not become "Sharpe's Revenge"). A candidate sitting in
the named series at ANOTHER position, or whose generic title names another
volume, gets no credit for a title that does not agree - unless the series lists
it at exactly the stated position (an omnibus at 1-3,
`TestMatchAnOmnibusListedAtTheStatedRange`). A LISTING VOUCHES for a work
(`listedHere`): a series the request's names resolve to lists it at exactly the
request's position (a range included: its `position`, or else the volume its title's
numbering carries, since audiosilo-server leaves `position` out beside a differing
series folder and lets the leaf speak; vouching at a stated one alone measured -7 / 0,
`TestMatchListingVouchesAtAReadPosition`, meta#2922), its closest recording is within
`listedRuntimeAgrees` (2%, plus the stored minute's `runtimeStoredSlack`) of the
runtime, and it is in the request's language when one is stated, else not listed
through a series that translates another (`DB.seriesTranslators`) - and the
request's title does not name a sibling more clearly (`namedElsewhere`: a work
the resolved series list only at another position, its runtime not ruled out by
`runtimeNear`, whose named title agreement reaches `seriesDistrustHigh` and beats
this one's; "Sharpe's Siege" filed at 20 is not Revenge however close its
length, `TestMatchListingDoesNotVouchOverANamedSibling`, while a tag naming a
volume a third longer than the file is a mislabelled tag,
`TestMatchListingVouchesOverASiblingTheRuntimeRulesOut`); then the band does not distrust its series and its title,
when it is in or above the band, counts at least `genericTitleValue` (the series-named first volume whose file names
only the subtitle, a pack against its range); a title below the band shares nothing
with the request's and is lifted only while the request's title names no other work
of the pool that could be the book (`namedByAnother`: by a named author, its runtime not
ruled out, and in no other known language than a stated one, which is another edition
of the book: the Polish "Podbój" stays the volume of a Polish file tagged "Conquest"; "American
Dragons, Book 3" or a shared "A LitRPG Adventure" subtitle names
none) - "Blood of Elves" filed at The Last Wish's position counts its 0.13 as it is
(`TestMatchListingLiftsNoTitleBelowTheBand`, meta#2922). The pool's title agreements
are read once for this (`matchFacts.named`, inside the budget like the judging) and
reused by the scoring. The names
resolve per request over the pool, each series guess on its own (`resolveSeries`,
preferWholeName's rule; an exact "Cosmere" beside "Mistborn" no longer stops
"Mistborn" reaching the series that only fits it, while a guess that only fits a
series another guess spells, "Dresden" beside "The Dresden Files", is that series
and adds none of its other fits, meta#2922): to the
series spelled as named (`sameWords`, or `titlerule.SeriesKey`, so "Dark Road
Series" is "Dark Road") when any is, else to every one that fits - so a fuzzy
sub-series ("Frontlines: Evolution"), a shorter one ("Summoner" beside "Summoner
School") or a spin-off ("System Apocalypse: Kismet") gains nothing
(`TestMatchListedRivalsDoNotRise`). Measured on the LibraForge harness with the title-number
rule: +31 auto-right, 0 auto-wrong alone, +52 / 0 over the scanner's leaf series (E1). A guess that is ONLY the series'
name (`titleGuess.onlySeries`) never counts as agreeing there, because "He Who
Fights with Monsters", the folder "FWM04 - He Who Fights With Monsters - Book 4"
left uncut, is contained in every "He Who Fights with Monsters N" and let a
neighbouring volume sit 5 points behind the stated one
(`TestMatchStatedVolumeBeatsItsNeighbours`). The one exception is a work whose
own title is that name ("02 - Throne of Glass" still finds Throne of Glass, as
it always did), and it lapses when a guess ties the volume read to the name
(`matchFacts.tiedVolume`, `TestMatchSeriesNamedVolumeKeepsItsTitle`). A request
stating no volume is judged exactly as before
(`TestMatchWithoutAVolumeAppliesNoVolumeRule`). Named authors none of whom wrote a work
scale its score by 0.75. Four more factors and weights in matchscore.go, start values
from the LibraForge benchmark (2026-11) that audiosilo-server's harness tunes, each
pinned in `match_factors_test.go`: a work in the named series at ANOTHER position
than the stated one (a membership elsewhere, or a generic title naming another
volume) is scaled by `positionConflictFactor` (0.8) unless a membership's RANGE
covers the stated position (`positionCovers`, an omnibus at 1-3 for a stated 2),
since a sibling whose cut title agrees ("..., Vol. 4" for volume 1) otherwise sat
only the series weight behind; a stated `language` (a tag, a 639-2 code or a name,
`model.ReadLanguage`, exported with its table `model.LanguageSpellings` so a client reads a
tag the same way (meta#2875, #2922); anything else is unknown) scales a work in another KNOWN language by
`languageMismatchFactor` (0.8), an unknown side judging nothing; a closest recording
more than `runtimeFar` (25%) off `runtime`, once the minute a stored runtime_min may be
off is allowed for (`runtimeStoredSlack`, `runtimeFarOff`), scales the work by
`runtimeMismatchFactor` (0.85); and repeatable `narrator` guesses (split and matched
like authors, `agreeAuthors`) add `weightNarrator` (10) to the shared base with the
runtime, judged only when a recording of the work credits narrators (read in one
extra batch, `matchNarratorsSQL`, issued only for such a request), and pick
`recording_id` (the best-agreeing recording, the closer runtime breaking a tie,
unless it is far off the runtime, another edition, when the runtime's pick stands;
`narratorVerdict`). The runtime and language factors scale the better of the two
readings, never an identifier hit; the position factor is structuredScore's, and
it scales the typed text's reading of the same sibling too unless the text names
that work, its title at `seriesDistrustHigh` or its volume ("sharpe 12": an admin
correcting a misfiled book), so `q` beside the facts no longer bypasses it
(`TestMatchTypedTextKeepsThePositionFactor`, meta#2875). A
request without `language` and `narrator` scores as before, except for the
position and runtime factors, which apply to every request. Each title form, guess and series name is folded once
(`termForm`), person and series names and work language tags once per request (`factMemo`). The ranking is score, then the identifier's hit (it scores 100 and a better-titled
work can tie it: it ranks first, so a `limit` never cuts the book the identifier
names, `TestMatchIdentifierHitSurvivesTheLimit`, meta#2875), then title, runtime and
id (`scored.better`). Each result is
the `WorkResult` search returns plus `score` (0-100), `recording_id` (the
recording the identifier is ON - `identifiedIDs`, lookupIDs less the first-recording
stand-in /lookup gives a work's print ISBN, which names no recording - else the narrator-agreeing one's, else the closest runtime's, never a
dramatization by length unless the request's own text states one: `model.Recording.IsDramatization`,
then `titlerule.DramatizationOf`, whose adaptation label speaks only for a recording stating no
publisher and whose "(Dramatized)" stays on the title and speaks for all of them) and `reasons`
(`title`/`text`/`author`/`series`/`runtime`/`identifier`/`narrator`/`language`, each
omitted unless the request let it be judged). Bounds: every text value through `boundQuery`, at most
8 matches at once (`HandlerOptions.MatchConcurrency`) and 2s each (`query.PublicMatchBudget`,
which metaserve passes as `HandlerOptions.MatchBudget` - an in-process consumer's
zero value is a 30s runaway guard instead; past it a 503
with `Retry-After: 1`). The budget reaches every read: the helpers a match shares
with search, lookup and the ABS facade (`ftsHits`, the boosts, `lookupIDs`,
`cardsByID` and the batches) take a context and run QueryContext, so a spent
budget refuses the next query rather than letting a slow FTS walk hold a slot
(`TestMatchReadsHonourTheContext`); search and lookup pass the request's, and a
failure that IS the request's own cancellation is not logged as a 500 (a real
error still is when the client has gone: `httpx.Fail` tests the error, not the
context). No Cache-Control, like the searches. Measured against the
2026-10 core artifact (282k works) over that library's 434 books with a reviewed
answer: every pick right (8 differ from the reference, 4 being reference errors the
path's numbering and runtime refute and 4 duplicate records of the same book),
p50 16ms, p95 43ms, worst crafted input ~260ms. Query-side only: no artifact
change, so it answers against every published release. "match" became a
RESERVED slug with the route.
**`expand=work` on works/match** (`matchexpand.go`) carries what a bulk match
otherwise fetches: over the public service the network is most of a run's time, and
it pays one wait per book instead of three. Only the BEST result (the first: an
identifier hit ranks first at its score, `scored.better`) gains
`work`, byte for byte `GET works/{id}`, and `series_facts`, by series id the
`language` and `translation_of` ids of the work's memberships in order (variant
orders aside, at most `matchExpandSeriesMax`, 16, audiosilo-server's `maxSeriesFacts`)
and never a member list, so one response adds one work whatever the series' length.
It reads after the match has its answer, inside the same slot and budget, every read
under that context (`workDetail`; `WorkDetail` is it under `context.Background()`),
and the slot goes back before the answer is written (`matchInSlot`), so a client slow
to take a long work's document holds none. Out of budget or on a read error the match
goes out as it would have without expand, never a 503 of its own, and all or nothing:
the client falls back to fetching, as it must anyway for an older metaserve, which
ignores the parameter. That degraded 200 carries `Cache-Control: no-store`
(`expandBest` reports it, `handleMatch` sets it), so no cache repeats it. Two
additions an older metaserve ignores (meta#2875): `expand=work,lean` inlines the work
without its CC BY-SA sidecars (characters, recaps, `recap_summary`, `position_scale`;
`workDocument` skips their reads, the community description stays), about three
quarters of a sampled long work's bytes and nothing a bulk match reads, and
`expand_min=<1-100>` leaves a best scoring under it unexpanded (an identifier hit
scores 100), a whole answer (`parseExpansion`, `TestMatchExpandLeanLeavesTheSidecars`,
`TestMatchExpandMinSkipsAWeakBest`). An unknown value is
ignored; without expand the answer is byte-identical. Measured on the 2026-11 core
artifact at load ~520 on the Mac, so only the ratios mean anything: the expansion
costs the same as the work read beside it (p50 25 ms against 29 ms over 300 series
works, noise included; the facts are one batched indexed query), so production's
3-6 ms `works/{id}` is the estimate for what it adds to a 20 ms median match. On that
artifact, which holds no community layer, it adds 1.3 KB raw and 290 bytes gzipped to
a mean response; a work with characters and recaps adds those too.
**A RETIRED slug answers 301**: every route that takes a family id -
`works/{id}`, its recording `chapters` route, `people/{id}`, `series/{id}` -
consults the artifact's redirect table where it would otherwise 404 and, on a
hit, sends `Location` at the same route under the surviving slug plus a
`{"redirect": "<new-slug>"}` body, so a client that does not follow redirects can
heal the id it stored rather than only learn it is gone, and a bounded
`Cache-Control: public, max-age=3600`, because a tombstone is NOT permanent the
way 301 invites a client to assume - reversing a bad merge has to withdraw it. It
is ONE helper (`DB.RedirectRetired` + `DB.redirectTarget`; pkg/query's
`handler.redirected` and the pages' entity handler differ only in the body)
composed from ROUTE DATA rather than four per-route closures: the namespace comes
from the route table (pkg/query's `route.namespace`, indexed by the
`http.Request.Pattern` that matched; a page's `htmlEntityRoute.namespace`), and the
`Location` is that same pattern with its wildcards filled in - the new slug for
the record wildcard, the request's own values for the rest (so the `chapters`
route needs no special case) - plus the request's query string, because a
`?limit`/`?offset` window describes the request rather than the id. Which
wildcard is the record's is DERIVED (`idWildcardOf`: the first single-segment
wildcard), so nothing depends on it being spelled `{id}`, and the `Location` is
built as the wire string with each segment escaped exactly once - handing it to
`url.URL` escapes a second time (`%` becomes `%25`) and setting `Path` alone does
not escape at all. Two drift guards, one per route owner, each diffing its own
routes' namespaces exactly as the OpenAPI guard does: pkg/query's
`TestEveryRecordRouteNamesANamespace` over `query.Routes()` (judged by
`idWildcardOf`, the resolver's own parser) and internal/serve's
`TestEveryIDRouteResolvesRetiredSlugs` over metaserve's own routes (pages,
sitemaps, webhook, spec; candidates derived from each pattern's SHAPE rather than
from that spelling, `redirectCoverageGaps`). In both, a route may instead be
listed in its test's `redirectExemptRoutes` - the ABS language segment and the
sitemap shard file - to say out loud that its wildcard is not a record, so a
fifth family route cannot ship without redirect support whatever it calls its
id. A row
pointing a slug at ITSELF is ignored rather than served, so the resolver cannot
loop even on an artifact `pkg/check` never saw. Cost is bounded at LOAD: the version gate
(schema_version >= 5) and "does the table hold anything at all" are both asked
once, in `loadStats` (`DB.hasRedirects`), so an empty table - every release
until the first merge lands - costs no query at all, and a hit costs one
primary-key point lookup. A lookup error degrades to "no redirect", not a 500.
The `chapters` route is the one that consults it on a 200 path: an unknown pair
is an empty list there, and only a slug the catalogue does not hold can be a
redirect source, so a live recording with no chapters still gets its empty list.
The site's fetches and audiosilo-server's `/meta` seam are following GETs, so the
301 is transparent to both.
**It also serves real HTML ENTITY PAGES** (`html.go`, `shell.go`, `jsonld.go` -
the SEO campaign's Phase A): `GET /works|people|series/{id}`, plus the legacy
`GET /work|/person|/series` which 301 a `?id=` to the path route (no snapshot
read, so a retired slug simply takes a second hop) and serve the static shell
without one. They live in a SECOND route table, `htmlRoutes()`, registered
between the API table and the "/" fallback and only when `--site` is set, so
`openapi.json` keeps describing the API alone and
`TestHTMLRoutesAreDisjointFromTheAPI` pins the separation. metaserve owns no
parallel page design: it loads each built shell ONCE at construction, splits it
on the markers the Astro build emits (`<!--ssr:head-->` / `<!--/ssr:head-->`
around the replaceable head, `<!--ssr:entity-->` where the fact sheet goes), and
per request concatenates the literals around a composed head (title, meta
description, canonical, og/twitter, JSON-LD) and a composed body (`#ssr-entity`,
a plain html/template fact sheet the island removes on mount, plus
`#entity-data` holding the entity in the existing detail shape. Series membership
is composed from the bounded guide page. Person and series pages add optional
`recording_credits` / `listening_guide` initial data, each equal to the matching
bounded endpoint response. Work and guide payloads remain the matching work API
document, and hydration needs no second fetch. Missing artifacts and temporary
composition failures return 503 with Retry-After and no-store. Missing or invalid
shells return 500 with no-store; missing records remain 404. The handlers read
through pkg/query and add no SQL. Person base credits retain their 500-entry
window, while new recording credits and series membership/guide windows use 50
rows and real `?page=N` links. Rendering is deterministic (golden files in
`internal/serve/testdata/golden`), successful pages carry ETag and
`Cache-Control: public, max-age=300`, and a retired slug 301s
here too - each `htmlEntityRoutes` row names its namespace and the entity handler
answers a retired slug with the HTML writer, and serve's redirect guard reads the
same table, so a page cannot ship without redirect support. The
public origin is `--site-url` (default `https://meta.audiosilo.app`), because a
canonical link cannot be relative and the server cannot discover its own origin.
The WORK page reads the community DESCRIPTION wherever it says anything about the
book in prose: it is the `<meta name=description>`/og/twitter text (truncated to
the tag's budget), the intro paragraph of the fact sheet - carrying the CC BY-SA
`rel="license"` notice, which follows the TEXT rather than the paragraph, so the
CC0 field can never be published under somebody else's licence - and
`description` on the JSON-LD Book node. Everything else is unchanged: a work with
no description member gets the composed fact sentence it always got
(`workFactDescription`), and the JSON-LD omits the field rather than restating
properties the node already carries. The description adds NO page and NO sitemap
family - the text renders on the work page itself, unlike the guide pages, which
exist because their content could not be shown unopened.
The work page also renders each recording's derived `purchase_links` on BOTH
surfaces, split by the caching model: the fact sheet lists EVERY link in
response order and picks no marketplace (the page is publicly cached and
golden-file tested, so it may not vary by who asked), while the island
(`WorkDetail.tsx` + `site/src/lib/marketplace.ts`) chooses a default
client-side - the stored pick, else the browser languages' region subtags, else
`us` - with every other recorded region one click away, and an explicit pick
persisted in localStorage. The label rule is a HAND-MIRRORED twin
(`html.go` `purchaseLabel` / `marketplace.ts` `retailerLabel`, cross-referenced
comments, each side's test pinning the same cases), and the site deliberately
mirrors NO region vocabulary: a guessed or stored region counts only when the
recording's own links carry it. The copy says "Find on", never availability -
the data's `unknown` is by design.
The new URL shape is a contributor-facing one too: `internal/issueform`'s
`resolveWorkRef` accepts `/works/{slug}` (strictly one segment, slug-shaped)
beside the legacy `?id=` URL, the data-tree path and a bare slug - and the two
guide-page spellings below.
**Two COMMUNITY GUIDE PAGES hang off the work page** (`guides.go` - the SEO
campaign's Phase F, targeting "<title> recap" / "<title> characters" queries the
sidecar layer could never rank for while it rode only in the island's
client-side accordions): `GET /works/{id}/recap` and `GET /works/{id}/characters`,
two more rows in `htmlEntityRoutes` with an EMPTY legacy route (they replaced no
`?id=` URL, and `htmlRoutes` skips registering an empty legacy), so shell
injection, the ETag, the retired-slug 301 and both coverage guards all apply
unchanged. The trailing literals FOLLOW the wildcard, so the reserved-slug set
does not grow. A page EXISTS iff the work does and carries the member
(`hasRecapGuide` counts a whole-book summary; `hasCharacterGuide`); everything
else takes the compose-nil path, so a stale URL 404s rather than indexing an
empty page. The BODY costs no new SQL - both compose over `DB.WorkDetail`
and embed its marshal as the payload, so the island
(`site/.../work-guide.tsx`, hydrating the same panels the work page renders)
needs no second fetch - and the one query they add is the PRESENCE PROBE that
runs FIRST (`hasRecapPage`/`hasCharacterPage`, one indexed `EXISTS` point query
per page, version-gated exactly as the sitemap families are and pinned
positively by `TestGuidePresenceProbesAreIndexed`): almost every work carries no
sidecar, so almost every request to these routes is a 404 that would otherwise
have paid workDetail's 6+4N-query cascade to learn there was nothing to render.
`hasRecapGuide`/`hasCharacterGuide` are still asked of the composed document, so
the probe stays an optimization of the definition the links and the sitemap are
built from rather than a second copy of it. The spoiler posture is
structural: titles/H1s lead with the query phrase, meta descriptions and JSON-LD
(`Article` with `about` = the work's Book node, `license` CC BY-SA) are composed
from FACTS only, and every recap/description body sits inside a closed
`<details>` under `<div data-nosnippet>` - indexable, never quoted into a
snippet, never shown unopened, functional with no JS. The pages carry the CC
BY-SA notice (`rel="license"`) and the `/build` contribute deep link; the work
fact sheet links them from a "Guides" section (the one place the work page says
"recap"/"characters" - the guide pages own the TEXT, so crawl weight is never
split), and `pageIdentity` mixes in the shell's NAME so a work and its guides
can never share a validator.
**Ordinary links also reach the catalogue** (`catalogue.go`): `/browse` links
five directories at `/browse/{works|series|people|recaps|characters}?page=N`.
Each directory uses 50 display-title/name entries (SQLite NOCASE, then id),
a native GET search form and composable A-Z/0-9/Other filters. All initials
remain reachable; Other includes punctuation and non-ASCII scripts. First/last,
nearby numbered links and a page jump appear above and below the results.
Filters survive paging and directory changes; search or letter changes reset
the page. Repeated/invalid parameters and oversized searches return 400;
normalized URLs use deterministic letter/page/q ordering. Filtered content has
its own canonical and ETag; nonempty searches are noindex,follow. Optional
NOCASE display indexes in artifact 13 accelerate new builds without
being required by published schema 11 and 12 artifacts. The homepage/header/footer link to `/browse`.
`/works/{id}/recordings/{recording}/chapters?page=N` uses 100 bounded chapter
rows, validates the work/recording pair and page bounds, and displays title,
start and duration. Empty chapter lists remain useful pages for real recordings;
unknown recordings are 404. Retired work slugs preserve the recording suffix and
pagination, canonical redirects omit page 1 and tracking parameters, and ETags
include both recording identity and page. These HTML reads use `DB.BrowseFiltered` and
`DB.RecordingChapters`; the exported `DB.Browse` retains its id-order contract, with no unnecessary public JSON endpoints.
Work pages compare recordings beside the detailed cards, with stable
`#recording-{id}` links, chapter navigation and explicit unknowns. Series pages
show bounded recording alternatives and link to all versions on the work.
The interactive planner requires explicit recording choices; missing runtimes,
unselected entries, other pages and overlapping positions keep its total
partial. Person pages group a page of narration recordings by the first listed
series and stated recording language, retaining distinct versions of one work.
A later page (`?page=N`) carries those credits alone: the written, narrated and
translated lists stay on the first page, which it links back to, in both the
fact sheet and the island; a later page reads only their totals.
The additive JSON endpoints are `GET /api/v1/series/{id}/listening-guide` and
`GET /api/v1/people/{id}/recordings`, default 50/max 100 plus offset. The latter
accepts optional series and lang filters. The guide counts alternatives before
capping each work at five, chosen and listed by a stated order
(`listeningCandidatesSQL`): narrator continuity (the most OTHER volumes of the
series any one of the recording's narrators also narrates, counted over the
whole series), then release date (earliest first, undated last), then recording
id. It uses numeric/decimal/range series order (`seriesMemberOrderSQL`, the ONE
member order: `DB.Series` pages through the same `seriesMemberPage` read, the
coverage gap list's `present` comes from it, and the watch feed's cross-series
sort keys on its `seriesPositionStartSQL`), and batch reads only candidates on the
visible page. Person recording credits, and the person detail's authored,
narrated and translated lists, are ordered by work title under the browse
directories' NOCASE collation, then work id (and recording id). Neither new route calls WorkDetail
per member. Recording summaries carry only stated language, abridgement,
runtime, release date, publisher, chapter count and narrator references.

**Those pages are DISCOVERABLE through the SITEMAPS** (`sitemap.go`, Phase B):
`GET /sitemap-index.xml` - which shadows the Astro build's static file of that
name, the one robots.txt already points at - plus `GET /sitemaps/{file}` for the
entity shards. The index lists `/sitemap-0.xml` (the dist's own static-pages
sitemap, only when the dist carries it), then recaps, characters, series, people
and works shards in that order. This is document order, not crawler priority;
a search engine decides which URLs to crawl and index. A shard is
50,000 URLs (the protocol cap) of `<siteURL>/works/<slug>`-style locs in id
order (a `sitemapFamily` carries an optional SUFFIX, so the guide families list
`/works/<slug>/recap`-style pages over the same id space). A URL's `<lastmod>`
is its page's REVISION date - the last meaningful content change, which
internal/revision dates at release time across the composed core/community
releases (schema_version 14, `page_revisions`) - read by the shard query itself
(`PageEntry.RevisedAt`: when the artifact holds any revision, each family's
*Revised* spelling adds a correlated primary-key probe of page_revisions as its
third column, so the walk is unchanged; an artifact holding none is read with
the plain spelling). It is omitted where the artifact knows none: every URL of an older
artifact, every page unchanged since the chain started. added_at is never used:
it records creation/import, not content revision. The SAME date is the page's
JSON-LD `dateModified` (Book, Article, BookSeries; never a Person) and its
`Last-Modified` header (`DB.PageRevision`, a point query behind a load-time
`hasRevisions` memo; a chapters page carries its work's date), which is
INFORMATIONAL: If-Modified-Since never yields a 304, because the date covers the
content and not the dist or the renderer, so only the ETag validates
(`TestIfModifiedSinceNeverRenews`). The index states the artifact build time for
each shard document itself. There is no changefreq/priority. The shard COUNT is arithmetic over per-load memos
(`DB.Stats`, plus the guide-page counts settled in `loadStats` behind the
sidecar version gate - an older artifact honestly advertises no guide shards,
and the recap family's count and shard SQL come from ONE pure derivation over
the artifact's schema_version, `recapSitemapSQL`, since its URL set spans
`recaps` UNION `recap_summaries` only from schema_version 3 - so the count and
the listing are structurally unable to be computed against different tables), so
no request runs a COUNT; the shard queries walk their
family's primary key or sidecar work_id index and are guarded by
`TestServeLookupsAreIndexed` like every other query constant (the recap
compound's COUNT form must wrap a subquery, so it is pinned by its own positive
EXPLAIN test instead). A third route table (`sitemapRoutes()`) registered
unconditionally - a sitemap needs no shell, so an API-only deployment serves one
too - with gzip, no CORS, `Cache-Control: public, max-age=3600` and an ETag over
the artifact, origin, document and renderer identity (an explicit XML version,
plus the binary's revision - the link-time stamp a released image carries,
else the toolchain's VCS revision - when it has one), both landing on the 304 and the composed
200 ONLY (a query or render failure in between - a hot swap closing the db
mid-request - would otherwise ship an error body under an hour of public caching
and the document's own validator, which a shared cache then 304-renews for the
life of the release). The dist's identity is deliberately absent from a SHARD (no
byte of the shell reaches one) and the index's validator carries exactly the one
bit of it that reaches a document: whether the dist has a static sitemap to list,
so a UI-only redeploy cannot 304-renew a wrong index. The file name is matched
STRICTLY (`<family>-<n>.xml` over the known family names, no leading zeros, so
one shard has one URL), and a bad name, an out-of-range shard or an empty family is a 404 that
costs no query. With no artifact the index degrades to the dist's static file -
`no-store`, because that stand-in describes the boot window and not the site -
and the shards answer the API's 503. Rendering is `encoding/xml` and
deterministic - two renders of one snapshot are byte-identical. Business
logic stays in `internal/serve` and `pkg/query`; `cmd/metaserve` is flag wiring only.

**The stateless WATCH FEEDS** are `GET /api/v1/watch/feed.atom`,
`GET /api/v1/watch/feed.json` and `GET /api/v1/watch/releases.ics`: `s` carries up to 200 comma-separated series
slugs, or `z:<base64url(deflate(csv))>` using raw DEFLATE and no padding, so the
server needs no account or subscription store. They resolve retired series
slugs, report unknown ones, return released, newly catalogued and preorderable
work cards from the artifact, and are SELECT-THEN-BUILD: a request reads each
watched series' membership without cards (`watchMembersSQL`: work id, position and
`works.added_at`), asks the news rule ITSELF which of them is news - `watchNewsOf`,
the ONE function that turns a release date and an added_at into a state, an id
suffix, a summary and the item's two timestamps, over release dates read from
`cardFactsByWork` and batched across every watched series' members at once, so the
selection cannot disagree with the card the survivor ends up carrying - and builds
full cards for the survivors alone, RENDERING the decision the selection already
made (`buildWatchItem`) rather than asking again. `watchItem` is the two composed,
for a caller holding a whole card. That the cheap pass and the expensive one agree
is structural rather than a prose invariant: there is one rule and it reads the
two dated facts alone. Reading each series WHOLE through
`DB.Series`, which is what it did, materialized a card, its authors, its
first series membership and its recordings' facts for every member of up to 200
series and then discarded nearly all of it: measured over the 278,582-work
artifact on the 200 biggest series (10,335 memberships), 309-355ms and 25 MiB
allocated became 120-126ms and 14 MiB, for a byte-identical feed (357 items, the
same ids). `TestWatchFeedMatchesTheWholeSeriesSweep` pins that equivalence against
the sweep it replaced, and
`TestWatchItemDecidesOnTheDatedFactsAlone` pins that the item build adds no
condition over the shared rule - over a fixture holding TWO watched series that
share a work (one news, one not, the second requested by a RETIRED slug), which is
what makes the dedupe's "seen on first SIGHT" claim a test rather than an
assertion. The
feeds let a feed reader deduplicate stable item
ids (the id suffix is `preorder` or `released`, so a preorder BECOMING a
release is a new item and nothing else is). A work belonging to SEVERAL watched
series is emitted ONCE, under the first of them in request order (`seenWork` in
`watchFeed`): one book is one item in a reader, and since the item id is also
the calendar UID, two would be two events on one day. The 200-item CAP is
applied PER REPRESENTATION, after each renderer's own filter (`capItems`) - the
calendar leaves undated works out, so a cap taken over the shared list let those
spend calendar slots and pushed real dated releases out of the `.ics` while Atom
and JSON still carried them. Dates are read at the precision the
catalogue states them - `releaseIsFuture`/`formatReleaseDate` in `watchfeed.go`
are a HAND-MIRRORED TWIN of `site/src/lib/dates.ts`, pinned to the same cases on
both sides, so the feed and the watching page can never say two different things
about one book. All THREE representations are public-cacheable for one hour and
use an ETag over the artifact identity, the representation (the PATH, so each of
the three has a validator of its own), the raw `s`/`window` parameters AND THE
DAY: this is the one body on the server whose content moves
with the clock (a rolling window, a preorder becoming a release), so a validator
naming only the artifact would let a conditional GET 304-renew a stale feed for
every hour between data releases.

**The CALENDAR is the third representation of that one feed** (`handleWatchICS`
/ `renderICalendar` in `pkg/query/watchfeed.go`, golden-tested against
`pkg/query/testdata/golden/watch-feed.ics`): the same handler, the same `s`/`window`
parameters and the same items, rendered as RFC 5545 for a reader who subscribes
by swapping the scheme to `webcal://` (`REFRESH-INTERVAL` and `X-PUBLISHED-TTL`
12h), so a watched series' releases land in Google, Apple or Outlook Calendar
rather than in a feed reader. One all-day VEVENT per DATED item, on the day the
stated date names AT ITS OWN PRECISION - a bare `2026` is 1 January and
`2026-10` the 1st of October, with the DESCRIPTION (the feed item's own summary)
saying which precision that was. An UNDATED item is OMITTED rather than placed
on the day the catalogue learned of it: "we do not know when this comes out" is
not an event and an all-day one has nowhere to say so - Atom and JSON still
carry it, so the calendar is deliberately the smaller list. The UID is the feed
item's id in mail-address form (`watchTagPrefix` is the one spelling of the tag
URI authority both are built from), so it carries the `preorder`/`released`
suffix with it and a preorder BECOMING a release is a NEW event rather than a
moved one. DTSTAMP is the GENERATION DAY (`watchFeed.generated`, `dayStart(now)`)
- what RFC 5545 asks of it, and day-granular so the body stays a function of the
day-granular ETag and therefore golden-testable. It deliberately does NOT derive
from the item's release date, which for a preorder is a FUTURE stamp and which a
correction moves backwards. Whether an item is dated at all is `item.release`,
a `time.Time` the item CARRIES (zero = undated), not an invariant on `updated`
asserted 200 lines away. `icsText` and
`icsFold` own the wire format: RFC 5545 TEXT escaping, CRLF endings and
75-OCTET folding broken at a UTF-8 BOUNDARY, since a title is frequently not
ASCII and a naive cut hands the reader a calendar it cannot decode - and where
the value is not decodable (invalid UTF-8), the fold cuts at the limit rather
than backing off to a zero-width segment that never advances.

**The work CARD carries `release_date`** (`pkg/query/store.go`'s `WorkCard`, so every
surface that composes one: `GET /series/{id}` entries, all four searches and
`works/latest`). It is the EARLIEST release date across the work's recordings -
the minimum by plain STRING order over the values that state one, which sorts
`YYYY`/`YYYY-MM`/`YYYY-MM-DD` chronologically and lets the less precise value
win a same-year tie - and it is `omitempty`, since most works state no date at
all. It costs NO extra query: `cardFactsByWork` folded the old
`coversByWork` and this into one batched read of the recordings table (both
facts come from the same rows, by the same primary-key prefix), so
`TestBatchLookupsAreIndexed` covers it and the card's "which value wins" rules
still live in exactly one place. A future date is a catalogued PREORDER, not an
error - the coming-soon import puts real ones in the catalogue.
The card also carries the work's `language` (a BCP 47 tag), ALWAYS present
rather than `omitempty`, since every work states one (`works.language` is NOT
NULL) - it is what lets a list tell "Throne of Glass" from its French and
German editions, and it is the first step toward a `lang=` filter. It too costs
NO extra query: it rides the `worksByIDSQL` read `cardsByID` already makes,
which `TestBatchLookupsAreIndexed` EXPLAINs. It reaches every card surface
(the four searches, `works/latest`, `series/{id}` entries, both `people/{id}`
credit lists, `lookup`, and the `#entity-data` payloads of the person and
series pages), pinned by `TestCardCarriesLanguageOnEverySurface`; the watch
feeds read cards but serialize none of their fields, so they are unchanged. A
search hit EMBEDS the card (`workResult`) rather than restating its fields, so
a field the card gains reaches every search surface by construction.

**The LANGUAGES layer (artifact schema_version 7, `languagesSchemaVersion`)**
reaches the API as additive, `omitempty` fields, every one absent on an older
artifact. `GET /works/{id}` carries `translation_of` and `translations` - the two
directions of the `translations` table, each `[{id, title, language}]` in work id
order, read in ONE query per record (`workTranslationsSQL`/`seriesTranslationsSQL`,
a `UNION ALL` with a direction column, split by the one generic
`translationLinks`): the "what this translates" arm walks the primary key and the
reverse arm `idx_translations_target(kind, target, id)`, which COVERS it - without
the `id` the planner (no sqlite_stat1 in a built artifact) prefers the primary key
as a covering index on its `kind` prefix alone, a SEARCH that walks every link of
the family and that `assertNoFullScan` cannot see. Each arm's second column is the
other record's id read off the translations row, so `ORDER BY 2` MERGEs the two
arms in index order with no sort; `TestReverseTranslationsUseTheTargetIndex` pins
both positively. No read names an index (`INDEXED BY` would make one part of the
read contract, and an index is invisible to readers by the SchemaVersion rule).
`GET /series/{id}` carries the derived `language`, the stated
`ordering`/`ordering_of`, `translation_of`/`translations` (`[{id, name,
language}]`) and `orderings` - the whole ordering FAMILY (`seriesOrderingFamilySQL`
over the primary's id, `model.Series.OrderingPrimary`'s answer: the primary first,
then its variants by id, a MULTI-INDEX OR over the primary key and
`idx_series_ordering_of`), served identically on the primary and every variant and
omitted when there is no variant. `seriesHeaderSQL(languages)` is the header in
two texts of ONE shape (the pre-v7 one selects NULL for the three new columns);
it, `seriesSummariesByIDSQL` and works/match's `seriesLanguagesByIDSQL` spell
the layer's columns (or their NULLs) through `seriesLayerCols`.
`seriesRef` gains `ordering_of`, and the ONE series choice every surface makes -
the card (`firstSeriesByWorkSQL`), works/latest's per-series cap, the coverage
browser, the work detail's `series[0]` and the JSON-LD `isPartOf` (`seriesOfSQL`)
- orders by `primaryFirst`, `(s.ordering_of IS NOT NULL), s.id`, so a work in
"The Saga" and "The Saga (Chronological)" is presented under the series itself
however the ids sort (`TestPrimaryOrderingWinsTheSeriesChoice`). WHICH order is one
pure choice, `membershipColumns(orderings)`, made by whether the artifact carries
any ordering at all rather than by its version: `ordering_of` is the only value the
primary-first text adds, so an empty layer (and every pre-v7 artifact) runs the
plain id order selecting NULL in its place, and both texts scan into one shape.
works/latest's cap keys that choice by its ordering FAMILY (`OrderingPrimary` over
the card's `seriesRef`), so two reading orders of one franchise count as one series
- a prequel only the chronological variant lists shares the primary's two slots
(`TestLatestCapsAnOrderingFamilyAsOneSeries`). `/api/v1/stats` gains `languages: [{language, works}]` (works desc, then tag),
computed ONCE in `loadStats` over `idx_works_language(language)` - the language
alone, since works/latest's `(added_at IS NULL)` order is no index column's to
serve; the language-scoped latest needed no index of its own (see the language
filter below). Two load-time
memos keep an empty layer - every release until Phase 3 data lands - free on the
work and series pages: `hasTranslations` (the table holds anything) and
`orderingPrimaries`, the SET of series some variant names (`orderingPrimariesSQL`, a
range over `idx_series_ordering_of`), so only a variant or a listed primary pays
for the family query and the set being empty is `hasOrderings()`. A v7 claim
without the translations table or ANY of the three series columns the gated reads
name (`seriesShapeSQL`, a `LIMIT 0` prepare) fails the LOAD naming it
(`TestLanguagesRefuseAVersion7ArtifactWithoutTheTable`); a v6-SHAPED artifact
(table, columns and indexes dropped through the test helper `alteredDB`, not just
the version stamp) serves every route 200 with the v6 payload
(`TestLanguagesTolerateAV6Artifact`). The JSON-LD Book node carries
`translationOfWork`/`workTranslation`, and the BookSeries `inLanguage` plus the
same pair; every reference names the NODE the other page defines - `workNodeID`
(`#book`) for a work, its twin `seriesNodeID` (`#series`) for a series, which the
series page's own BookSeries and a work page's `isPartOf` carry too - so one record
is one node across every page that mentions it. Goldens `work-translations`,
`work-translation-of` and `series-orderings`, all through the package's one
`assertGolden`.

**The LANGUAGE FILTER (`?lang=`, `langfilter.go`)** narrows the list surfaces -
the combined, work and series searches (both boosts included), `works/latest` and
`coverage/works` - and nothing that names a record (`works/{id}`, `series/{id}`,
`people/{id}`, the pages, sitemaps, feeds, lookup). ONE parser,
`parseLangFilter`: a comma list (a repeated parameter is the same list), each item
the schema's tag pattern, reduced to `model.PrimarySubtag`, deduped and sorted, at
most 8; a non-tag item is a 400 naming it, a language the catalogue does not hold
filters to nothing, and `people/search` validates and then ignores it (a person
has no language). Matching is RFC 4647 basic filtering on the primary subtag
through ONE SQL spelling, `langFilter.predicate`: per language `(col = ? OR (col >
? AND col < ?))` with the bounds `de-`/`de.`, so `de` matches `de-at` and the
works-table form stays index-friendly (LIKE defeats `idx_works_language`). On the
FTS side the predicate adds `language = ''`, so a person row and a TIED series
(derived language NULL, '' in the FTS row) pass every filter - an unknown side is
never judged. It is a plain predicate on the v7 columns (`search_fts.language`,
UNINDEXED; `works.language`), so no artifact or SchemaVersion change, and THE gate
is `DB.liveLang`, asked ONCE per request at the transport (`langParam` ->
`DB.langFilterFor`, or the ABS language handler) against the snapshot the
handler then queries: below `languagesSchemaVersion` the parsed filter becomes
nil, i.e. validated then ignored, and the people scope drops it too, so every
snapshot method takes an already-live filter. The tag pattern is
`model.ValidLanguageTag`, the one copy of the schema's `$defs/language` pattern
(issueform reads it too; `pkg/model`'s `TestLanguageTagPatternIsTheSchemas` is
the drift guard). An absent filter emits EXACTLY the old SQL
(`ftsSearchQuery` composes `searchSQL`/`searchKindSQL` from the same pieces a
filtered query is built from and yields them unchanged, pinned by
`TestFTSSearchQueryWithoutAFilterIsUnchanged`; works/latest's phase one is now the
named constant `latestCandidatesSQL`, composed with its filtered twin from one
`latestOrderSQL`). The two boosts resolve works OUTSIDE the
FTS query, so each probe applies the filter INSIDE its own bounded window
(`exactTitleQuery`, `seriesMatching` - the exact-title window is 20 rows and the
series one 3, so filtering afterwards let a franchise's other-language records
crowd the reader's own out of the boost; with no filter both issue exactly their
old SQL), and the ids then also go through `worksAdmitted` (a primary-key
read, only when a boost fired under a live filter) before `mergeHits`, since a
series judged by its derived language can hold a member in another - a page
never carries a work outside the filter. `parseLangFilter` bounds the RAW item
count (`maxLangItems`) before validating any, since the 8-language cap is taken
after deduplication. The works-table surfaces read the predicate through
`DB.worksPredicate`, which picks the planner's path off the in-memory stats
census: through `idx_works_language` when the filter selects at most half the
catalogue, with the index switched off (`+col`) when it selects more, because a
built artifact has no sqlite_stat1 and walking the index over most of the table
then reading every row loses to one read of it. ANALYZE would not fix it:
sqlite_stat1 stores an AVERAGE rows-per-key, so `en` at 87% and `de` at 7.6% look
the same to the planner, and only sqlite_stat4 samples (an artifact change) see
the skew - the census switch is the design, not a stopgap. A series search hit gains its
derived `language` plus what tells same-named series apart - its `ordering`, a
variant's `ordering_of` and `ordering_of_name` (the primary's name, through one
more primary-key join spelled only when `hasOrderings`), all from
`seriesSummariesByIDSQL(ph, languages, orderings)`'s one row, and `translation_of`
in the series detail's `SeriesTranslation` shape, one batched read of the
translations primary key per page (`seriesTranslationOfByIDSQL`, over only the
page's series rows in `seriesTranslators` - the load-time set of series stating a
link, `seriesTranslatorsSQL` - so a page holding none costs no query), composed by
`seriesResultsByID` - and a coverage row
the work's `language`. Measured over the 281k-work
artifact (median ms, base / head no-lang / `lang=en` / `lang=de`): `search?q=the`
196 / 181 / 336 / 223, `works/search?q=the` 327 / 318 / 333 / 220, `search?q=book`
46 / 50 / 75 / 58, `harry` 3.7 / 3.9 / 5.6 / 3.7, `spare` 0.9 / 0.9 / 1.1 / 0.4,
`works/latest` 88 / 85 / 92 / 21 (en through the index measured 135),
`coverage/works` 453 / 459 / 423 / 58 - no-lang within noise, and the FTS
premium is the language column read per MATCHED row, so it scales with the match
set ("the" on the combined search is the worst case; the site sends nothing under
2 characters). The rejected alternative - language as an INDEXED FTS token
(artifact v8) - is recorded in the plan as the option if broad-query latency ever
matters. **`GET /abs/{lang}/search`** is the per-language Audiobookshelf provider
(an admin configures `https://meta.audiosilo.app/abs/de`; ABS concatenates
`/search` and sends only its own parameters, so the language rides in the path,
and a trailing-slash base arrives as `/abs/de//search`, which ServeMux's path
cleaning 307s to the clean path with the query kept). It RANKS, never filters:
`absCandidates` is the language-matched FTS window followed by the unfiltered one
(each `limit*3`, deduped; with no author and a language window already holding
`limit` works the unfiltered one is skipped, since it can never reach the page),
and `rankByAuthor` partitions (author + language,
author, language, rest) - the author is evidence about this book, the language a
library default. A segment that is not a language list is a 404, the route is in
pkg/query's test-side `redirectExemptRoutes` (its wildcard is a filter, not a record), and the unscoped
`/abs/search` is byte-identical to before (`TestUnscopedABSSearchIsUnchanged`,
goldens captured on the base code).

**The LIBRIVOX layer (artifact schema_version 8, `librivoxSchemaVersion`;
LIBRIVOX-PLAN.md phase L2).** internal/build writes the recording's LibriVox
facts as `recordings` columns (`librivox_id`, `archive_id`, `link_librivox`,
`link_zip`, `link_rss`, `link_text`, `copyright_year`, and `added_at`, the
record's own or its newest source's import day - `addedAtOf`), the partial
`idx_recordings_librivox`, `chapters.audio_url`, the people columns
`librivox_reader_id`/`librivox_author_id`/`birth_year`/`death_year` (signed:
negative is BC, which is why they are integers and not `date_year` strings),
`work_credits(work_id, person_id, role, ord)` (the work's role-qualified credits;
the feed reads its translators) and `recording_sources(work_id,
recording_id, type)` with `idx_recording_sources_type(type, work_id,
recording_id)`. loadStats proves the claim (`librivoxShapeSQL`), so a version 8
artifact without them fails to open, as for 5-7. A person's
`librivox_reader_aliases`/`librivox_author_aliases` are data only: nothing reads
them from an artifact, so they have no column and no schema_version, and the feed
states the record's own id on every project. pkg/query reads it as: the
`?source=` filter (librivox.go: `sourceParam` 400s an unknown type through
`model.KnownSourceType`; `worksWithSourceArm` inside the FTS query, the
correlated `workHasSourceArm(idCol)` inside the exact-title probe's window
(`exactTitleQuery`, over `search_fts.id`) and in `worksAdmitted` over the boosts
(over `works.id`); a filtered `works/latest` is `latestSourceHeadSQL` +
`latestSourceTailSQL`, grouped by `rs.work_id` in index order and ordered by the
newest added_at among the work's recordings of that source, the work's own as
the fallback; the combined
search turns works-only; an older artifact answers an empty list, never the
unfiltered one), `lookup?librivox_id=` (read only when `asin` and `isbn` are
absent), the RecordingDetail fields, `ChapterOut.AudioURL` and a leading free
`librivox` purchase link (`PurchaseLink.Free`). The LIBRIVOX-SHAPED FEED
(librivoxfeed.go, `GET /api/v1/librivox/audiobooks` and its `/{$}` twin) answers
LibriVox's audiobooks API from the mirror; its file comment lists every
parameter and every place the answer differs from LibriVox's (facts the mirror
does not keep), and `TestLibrivoxFeedGolden` compares four projects field by
field with the real LibriVox responses in the importer's fixture - every field
the mirror keeps, the title, section numbers, section readers, translators and
genre names included. Every
LibriVox fact the importer reads is stored: `link_text` is the project's
`url_text_source`, `copyright_year` its `copyright_year` (LibriVox's 0, not
stated, is never written), and `birth_year`/`death_year` an author's or
translator's `dob`/`dod` (`lifeYearsOf`: "alive" and a death before the birth
are nothing). The one part deliberately not stored is a FLOURISHED year
("fl. 1916"): it is neither a birth nor a death, so writing it as either would
state a fact LibriVox did not, and no reader needs it (it only dates a person
for the same-name rule within a run).

**The LIBRIVOX RECORDING layer (artifact schema_version 9,
`librivoxRecordingSchemaVersion`; meta#2752, meta#2761).** A LibriVox project's
own statements, which the work cannot hold: `recordings.librivox_title`,
`chapters.section_number` (NULL where the position is the number),
`recording_credits(work_id, recording_id, person_id, role, ord)` (the project's
translators), `chapter_readers(work_id, recording_id, chapter_idx, person_id,
ord)`, `recording_librivox_genres(work_id, recording_id, genre, ord)` and
`recording_sources.added_at` (the recording's own, addedAtOf's rule, carried
by `idx_recording_sources_type` so the source-filtered works/latest takes each
work's newest recording of the source off that index without reading
recordings: `latestSourceHeadV9SQL`; the version 8 join stays for an older
artifact), each new
table indexed on (work_id, recording_id) (chapter_readers' index runs on through
(chapter_idx, ord), the feed's order). loadStats proves the claim
(`librivoxRecordingShapeSQL`), and asks once whether it is FILLED
(`librivoxRecordingFilledSQL`: a LibriVox genre row, or a LibriVox recording
carrying its project title) - a saving only: a release cut before any backfill
data lands answers from the plain version 8 queries (`librivoxFeedLayer`). The
answer falls back PER RECORDING (`lvRestatedExpr`: a recording with no
`librivox_title` is one the pass has not reached), so a part-landed backfill
never empties the unrestated recordings' genres and translators - they answer
the work's, as version 8 did, and `genre=` matches them through the vocabulary
arm (`vocabularyGenreArm`). The feed reads the layer through
`librivoxFeedLayer`: `title=` matches the project's title
(`lvTitleExpr`), `genre=` its LibriVox names exactly (never widened through the
vocabulary mapping, which the old `librivoxGenreSlugs` did: `?genre=Mathematics`
answered every science work), a section's readers are its chapter readers (else
the one narrator, else none), translators the recording's credits and genres its
LibriVox names. A version 8 artifact answers the feed as before (the work's
title and translators, positions, the vocabulary genres and filter). The person
page lists a recording-level translator's recordings as `translated` /
`translated_total` (`translatedPageSQL`, `idx_recording_credits_person`), so a
translator credited only on a recording has a page that shows it. pkg/check
holds a chapter reader to the recording's narrators, refuses readers on every
chapter of a one-narrator recording (absence already says it), `librivox_title`,
`librivox_genres`, a recording's `credits` and a chapter's `section_number` and
`readers` to a `librivox_id` (so the readers rules only ever judge a LibriVox
recording), and a
`section_number` off its own position; recording credits and chapter readers
are person references (`forEachPersonRef`) and recording credits obey the
credit-pair rule.

**The STORE LINKS (artifact schema_version 11, `storeLinksSchemaVersion`).** A
recording's product page in a store the identifier-derived purchase links cannot
reach (`links.audiobookguild`, `links.graphicaudio`; the store vocabulary and
hosts are `pkg/model/storelinks.go`, with `TestStoreKeysMatchTheSchema` holding
it, the schema and `RecordingLinks` in step). pkg/check (`storelinks.go`) holds
each link to its store's host (`model.StoreLinkOK`: https, no port or
credentials, the bare or `www.` host, a path past the host, no query string
or fragment) and unique across the dataset by
`model.StoreLinkKey` (host case, a leading `www.` and a trailing `/` folded),
the same key the importer dedups on. internal/build writes
`recordings.link_audiobookguild` / `link_graphicaudio`; loadStats proves a
version 11 claim (`storeLinksShapeSQL`); pkg/query reads them into the recording's `links` and adds one purchase link per
page (`storePurchaseLinks`: `retailer` the store key, `id` the URL,
availability `unknown`), after the free LibriVox link and before the derived
Audible and Libro.fm ones. The labels are `html.go` `purchaseLabel` and the
site's `retailerLabel` ("Audiobook Guild", "GraphicAudio"). internal/rawentry's
`MergeRecordings` merges `links` per key (`mergeLinks`), so a merge keeps both
stores' pages and reports a key both sides state differently. The writer is
`metaimport store` (internal/importer `store.go`): a maintainer's reviewed file in
the libex row shape with `store` + `url` in place of an ASIN (`streamRows` keyed
on `store`, so a one-row file is a row), source type `store-listing`
(TierBulkMirror), create mode only (`--attach-editions`,
`--existing-series-only`, `--conflicts`), facts only - title, subtitle,
authors, narrators, series, `lengthMinutes`, `releaseDate`, `publisher`,
`imageUrl`, `language`; nothing else in the row is read, and a row carrying an
`asin` is refused for the libex import, and so is a `url` `model.StoreLinkOK`
refuses. A row whose page is held is a skip. A row with a same-narrator retail
recording of its work adds its page to that recording (`StoreLinksAdded`) only
when exactly ONE such recording is provably its production (both sides state a
runtime, the runtimes are compatible, no abridged or series-position conflict:
`productionDoubt`, the ISBN attach's per-recording test); none or several, or
the one stating another page for the store, refuses the row with a warning and
creates nothing - no work, person or series claim, since addBook asks
`refusedStoreRow` before the work's people are created (`storeProduction`,
`landStoreLink`). A row with no same-narrator retail sibling (none, or only
LibriVox projects) is a new recording or work through the ordinary identity,
duplicate and person rules.

**The RATE LIMIT and CACHE HEADERS (internal/serve ratelimit.go, cache.go).** Every API
route wears `Server.public` = gzip(CORS(limit(h))), so the limit is inside CORS
and a browser can read a 429's `Retry-After` (corsMW exposes it); `/healthz` does not. The limiter
is a per-client-address token bucket (an IPv6 address keyed as its /64, `bucketKey`; `Config.RateLimit`/`RateBurst`, metaserve
`--rate-limit 100 --rate-burst 400` and their `METASERVE_*` env twins, sized from
audiosilo-server internal/meta's concurrency so a bulk match never trips it and
checked by TestDefaultsHoldAnAudioSiloBulkMatch against copies of those numbers (a change on the server side is not caught; the test's comment names each source constant: internal/matchrun/runner.go `workers` and `maxRequestsPerSecond` (60, the pace a 2.6.0+ server holds a run to; an older one did not pace itself), internal/meta/service.go `maxConcurrentWorkFetches` and `maxConcurrentLookups`); a rate of zero is off, which is the
zero Config every test builds on, and New refuses a negative, non-finite or vanishingly small rate (a refill past a Duration) or
a limit with a burst under 1 (`validateRateLimit`) rather than defaulting it), idle full buckets swept each
minute. The client is the connection's address, or - only when that is one of
`Config.TrustedProxies` (`--trusted-proxy`) - the rightmost `X-Forwarded-For`
hop that is not itself a trusted proxy, so a spoofed header from anywhere else
is never read. Production behind a proxy MUST set it, or the whole site shares
the proxy's bucket. A 429 carries `Cache-Control: no-store`. `cacheMW` stamps a
200 that set no `Cache-Control` of its own with `public, max-age=600`, or
`max-age=60` for routes ending `/search` or `/match` (`cacheMaxAgeFor`); a
handler's own (watch feeds, the spec, a 301, a works/match whose expansion did not fit) wins. The HTML entity pages and
sitemaps are not rate limited.

**The INTAKE QUEUE (internal/serve intake.go, intake_queue.go).** The one place metaserve takes anything from an anonymous caller: `POST /api/v1/intake/unknown-asins` names Audible ASINs the catalogue does not hold, for the sync bot to look up, and `GET` on the same path returns the queue behind a bearer token. Both are registered only when configured, as the webhook is: `METASERVE_INTAKE_DB` for the POST (a queue that will not open or cannot be written is logged and leaves the routes off, the API stays up, and an unset env has no route, state, goroutine or file), and `METASERVE_INTAKE_TOKEN` of at least 32 bytes as well for the GET (shorter, once trimmed, is logged without its value and leaves only the GET off). With the env unset both answer 404. With the POST on and no token, a GET is the static site's 404, or the mux's 405 on a deployment with no site.

The file is the artifact's opposite and lives outside its lifecycle: `intake_asins(asin PK, count, first_day, last_day) WITHOUT ROWID` and nothing else (no client, no timestamp, UTC days only, so no row says who sent what, though same-day rows show which ASINs were reported that day and a day with one report is that report's whole list), `journal_mode=DELETE` so no WAL holds batches in arrival order, `secure_delete=ON`, `temp_store=MEMORY`, mode 0600, one connection. The layout is the schema's last gap: a leaf page's cell offsets list its rows as they arrived, so `intakeQueue.compact` (VACUUM) rewrites the file in key order on the first tick, on the tick after any report and on the way out, so at most about the last minute's reports are in arrival order on disk, for as long as the rewrite succeeds (a failure is logged and tried again on the next tick). Swaps and prune never touch it. Losing it costs nothing: servers re-report. Bounds: 8 KiB and 200 items a POST, 20,000 rows (at the cap a new ASIN evicts the lowest (count, last_day, asin) not in its own report), a row expires 90 days after its last report (`intakeLoop`, once a UTC day and at boot), and the POST limiter holds at most 100,000 clients (`rateLimiter.maxBuckets`; past that a new client costs an arbitrary one its bucket, since these live a day where the global limiter's live seconds). ASINs are exact (`^[A-Z0-9]{10}$`, pinned to the schema): a lower-case spelling is invalid, never normalized, and a repeat within one body counts once. Answers: 202 `{accepted, known, invalid}`; malformed JSON or a bad `asins` 400; over 200 items 400; over 8 KiB 413; not application/json 415; storage failure 503; refused reads 401 with `WWW-Authenticate: Bearer`.

It wears its own stack, never `Server.public`: no CORS and no gzip, `Cache-Control: no-store` on every answer, and no OPTIONS route, so the required JSON content type makes a browser's preflight fail. The POST has a second `rateLimiter` instance, 6 a day per client with a burst of 6, keyed exactly as the global one through `TrustedProxies` and with its own 429 wording (`rateLimiter.refusal`); it does not pass the global limiter, so a report's address has one place to be, and a refused report spends a token too, except a wrong `Content-Type`: `jsonOnlyMW` answers that 415 in front of the limiter, as a browser's cross-origin POST with no preflight (text/plain, a form) would otherwise let any page spend a visitor's six. The GET wears the global limiter when one is on. Nothing on this path logs an address, a user agent or an ASIN. `intakeLoop` is a goroutine that lives from `New` to `closeIntake` (Run calls it after requests drain) and does what no request can: `rateLimiter.sweepIdle` on a one-minute ticker, because `allow` only sweeps when called and the address must leave memory about a day after a client's last request even if nobody ever calls again (the bucket takes 24 h to refill, so dropping it then changes no answer); the daily expiry; the compact; and the PURGE. The tick compares `s.current()` with the snapshot it last purged against, so every way of installing one is reached with no hook on any of them (a purge can land up to a minute after an adopt, and several adopts between two ticks are one purge against the newest); it runs off the request path and outside `s.mu`, and a failure is only logged. A report and a purge each load `s.current()` once and read that snapshot throughout, as the query handler does; with no snapshot a report is taken whole and the first adopt filters it.

The embedded `openapi.json` describes both routes, so `TestOpenAPICoversEveryRoute` holds them as it does the webhook, but the DOCUMENT A SERVER ANSWERS is `Server.servedSpec`: the file less whatever this deployment does not serve (`unofferedSpecMembers`, cut byte-precisely by `cutJSONMember` so the pretty-printing and the rest of the document stay as written), so an unset env serves no intake path or schema and a POST-only one no GET. There is no ack route: a row leaves when the artifact knows it or when it expires.

**The SITE has a `/watching` page** (`site/src/pages/watching.astro` +
`components/watching/`): a reader watches a series from its detail page and
ticks the volumes they have, and this page lists, per series, the released
entries they are missing (badged `New` until they have been shown once) and the
entries still on preorder. It is ENTIRELY client-side state - one localStorage
key, `audiosilo-meta:watchlist`, read and written through the pure, tested
`site/src/lib/watchlist.ts` (versioned document, tolerant parse, every mutation
store-in/new-store-out) - so there is no account, nothing is sent to the server
and the page offers a JSON download/merge as the only backup there is
(`/privacy` says so). The page also turns its visible watchlist into Atom and
JSON Feed URLs; the series list lives in the URL, so changing the watchlist
means copying a new one. Dates render through `site/src/lib/dates.ts`
(`formatReleaseDate`, and `isFutureRelease`, which compares at the precision the
value states), replacing the year-only rendering on the work page: a web serial
ships several volumes a year, so a year says nothing. The page can also be
seeded from a library export, and that import shares EVERY matching rule with
`/import`: the sweep moved out of `ImportTool.tsx` into
`site/src/lib/resolve-books.ts` (identifier lookup, then the author-search
existing-work match) and both pages call it, so the two can never disagree about
which of a reader's books the catalogue holds. All four subscription URLs come
from `site/src/lib/feed-url.ts` (Atom, JSON Feed, the calendar, and the calendar
again under `webcal:`, which is what makes a calendar app offer to subscribe
where an https link makes a browser offer to download) and the CSV-or-compact
decision is made ONCE, measured on the LONGEST of them, so one watchlist can
never produce a CSV feed URL beside a compact calendar URL - two spellings of
one list read as two subscriptions. A browser with no `CompressionStream` gets
the plain CSV rather than a refusal: the compact form is a cosmetic shortening,
not a contract (the server bounds a CSV by the same 200 series, and 200 slugs of
at most 100 characters is about 20KB of URL). The Get notified tab offers BOTH
the Atom feed and the CALENDAR LINK as labelled, copyable fields - a `webcal:`
anchor alone does nothing on a machine with no calendar app registered for the
scheme, which is every reader adding it to Google Calendar in a browser tab -
and the three links are labelled from `FEED_LABELS` (`lib/notify-options.ts`),
shared with `/docs/notifications`, so a step saying "copy the Calendar link"
names a control spelled exactly that.

**The page is FOUR TABS**, each addressable by a URL hash and mapped by
`site/src/lib/watchnav.ts` alone (Available owns the EMPTY fragment): Available
is the FLAT cross-series view with one "Mark all seen", All is the per-series
panels, Get notified is the feed URLs plus the options picker, and Import &
backup is the export/import. Both tab bars - this one and the work page's -
share `components/use-hash-tab.ts`, which canonicalises a stale fragment on
mount AND listens for `hashchange`, canonicalising there too (a fragment the
mapping does not recognise falls back to the default tab, and the address bar
must not keep naming a tab nobody landed on). The listener is what makes
`/docs/notifications` linking back to `/watching#notify` move the page for a
reader already on it. The FLAT ORDERING is
`site/src/lib/watch-flat.ts`'s alone - it hands the caller sorted lists, so
there is no second ordering seam a component can get wrong: preorders soonest
first, released NEWEST first, an entry with no date LAST in either direction
(treating an absent date as infinitely old would be a guess, floating it to the
top would bury the releases), series name, then series slug (two watched
series can share a name, and the slug keeps each one's members together - the
server's feed sort takes the same key in the same place), then position as the
tie-break. Dates
compare as PLAIN STRINGS at the precision the catalogue states them - the rule
`workCard` picks a card's date by - because parsing would drag the reader's
timezone into a fact that has none, and `positionStart` is a hand-mirrored TWIN
of `seriesPositionStartSQL` in `pkg/query/queries.go` (SQLite's
`CAST(position AS REAL)`, the first key of the series member order and the RULE
OF RECORD; Go's `TestSeriesPositionStartKey` pins the schema-valid cases the
site's test pins, and only outside the grammar do the two differ). A work in SEVERAL watched series is ONE row here, under the
first of them - the server's feed applies the same rule - so the two marks on
that row are applied at PAGE level to every ready series that lists the book
(`markEverywhere` over the memo's work-to-series index), or ticking off an
omnibus would leave it sitting in the other series' panel.

**A per-book SKIP** ("not interested") is the third work-slug list beside
`owned` and `seen` in the stored watchlist (`setSkipped` in `watchlist.ts`),
ADDITIVE at storage version 1 - a stored document without it parses, an import
UNIONS it like the other two, so no reader's data needs migrating and the
version stays where it was. `classify`'s precedence is owned > skipped >
preorder/available: a book they went on to buy is no longer one they passed on,
and a skip is deliberately not a second meaning for `owned`, which is what the
"I have these" list and a library import read. It is a PAGE-SIDE filter and
nothing more - the feed URL carries series slugs and NOTHING ELSE, so a skipped
work still arrives in every feed and in the calendar, which `NOTIFY_INTRO_NOTES`
and `/privacy` both say out loud. Skipped entries sit behind an "N skipped"
disclosure in the series panel and are outside `missing()`, so "Mark all seen"
never sweeps them; the same `SkipButton` (`components/watching/entry-ui.tsx`)
also sits on the series page, where a row is never hidden.

**The header carries a COUNT PILL next to "Watching"** on every page of the site
(`components/Header.astro`'s bundled script is DOM glue only - every rule is the
pure, tested `site/src/lib/watch-badge.ts`, and nothing there loads React). It
fetches the reader's OWN `watch/feed.json` - the very URL `buildFeedURLs`
composes, carrying only the series slugs - at most once an hour
(`WATCH_BADGE_TTL_MS`, which is also the feed's own public cache lifetime, so a
tighter loop would mostly re-read a CDN copy of what we already have), and
caches the WORK IDS rather than a count, under `audiosilo-meta:watch-badge`.
That is the whole design: with the ids in hand `badgeCount` is a PURE FUNCTION
of the cache and the LIVE watchlist, so a book marked seen, owned or skipped
repaints the badge at once instead of leaving a stale number sitting there for
an hour, and the ids are read off each item's `url` rather than its `id`, whose
`preorder`/`released` suffix would count one book twice. Nothing watched means
no request at all, and EVERY failure degrades to no badge (offline, a mock API
with no feed route, more than 200 series, a browser without
more than 200 series). `save` dispatches `WATCHLIST_CHANGED_EVENT` for a mark
made in an island of this tab and `storage` covers another tab, and BOTH
listeners call `refresh`, not `paint`: watching or unwatching a series changes
the slug key, which makes the cached ids say nothing about this list, while an
ordinary mark leaves the key alone and `refresh` paints straight through with no
request. The pill carries the number for the eye plus a visually-hidden phrase,
so the link's accessible name is "Watching 3 new releases" rather than a static
label that said "new releases" however many there were, and the cache record is
built by `newBadgeCache` so the stored `version` is watch-badge.ts's to state
rather than a literal in the header. `watchedSlugs` and `markedWorkIDs` both
live in `lib/watchlist.ts`, the LEAF: reaching through `lib/feed-url.ts` for the
first of them put that whole module in the header's chunk and made its
`await import` no lazy boundary at all. KNOWN
LIMITATION, stated in both files: the feed's 90-day window means a never-seen
work catalogued before it is counted on `/watching` and NOT in the badge - the
badge is the cheap "anything new lately" number, the page is the complete
answer.

**`/docs/notifications`** is the step-by-step guide behind that Get notified
tab, and the two surfaces render ONE list - `site/src/lib/notify-options.ts`
(`NOTIFY_OPTIONS`: label, blurb, numbered steps, cadence notes and which of the
three URLs each one pastes, in recommendation order; plus `NOTIFY_INTRO_NOTES`
and `notifyDocHref`, whose anchor IS the option's id). A second copy would let
the tab offer an option the docs page has no instructions for, which is the
shape of every "how do I actually use this" complaint the vague list it replaced
got.

**The site's LANGUAGE SELECTOR** (Languages Phase 4) drives the server's `lang`
parameter. Every rule is the pure, tested `site/src/lib/languages.ts`, and
`components/languages/` (`use-languages.ts`, `LanguageMenu`, `LanguagePrompt`)
is glue over it. THE DEFAULT IS ALL LANGUAGES, and nothing narrows a list on a
guess. The browser's languages are only a SUGGESTION: a one-line prompt under
the header ("Show only Deutsch audiobooks?"), shown only while nothing is
stored (`promptEligible`). The stored record's EXISTENCE is the answer, so
"No thanks" stores `languages: []` and the prompt never returns. A guess MAY
decide a language CHIP (`needsBadge`, judged against the active filter or the
browser languages), because a chip hides nothing. The preference lives under
`audiosilo-meta:languages`, with every access in try/catch as in
`marketplace.ts`. `LANGUAGES_CHANGED_EVENT` plus `storage` make every island
refetch. A `?lang=` in a shared link applies to that view and shows in the
selector, but is NEVER stored unless the reader changes the selector, which then
removes it from the address bar. The `api.ts` fetchers take an explicit `lang`
with no default read from storage, because `lib/resolve-books.ts` (the import
dedupe sweep) must stay unfiltered, and a test pins that it passes none. Search
(header and hero), latest additions and the coverage browser follow the
preference. The ASIN/ISBN exact lookup and entity pages never do, and the search
panel offers a per-box "Search all languages" bypass that stores nothing.
A series row in the search panel says what the series IS beside its language
chip - "Translation of Harry Potter · 7 works", "Chronological order of Harry
Potter · 7 works" - worded by the pure, tested `lib/series-relation.ts` over the
hit's `translation_of`/`ordering`/`ordering_of_name` (an older metaserve sends
none, and the line is the member count it always was).
`/stats` is read once per page through `getStatsShared` (shared with
StatsBand), and only when the menu opens or the prompt is eligible. The
selector and prompt hydrate `client:idle`, and the phone-menu copy is
`client:visible` inside its closed `<details>`. `/docs/languages` is the reader
guide, and `audiobookshelf.astro` documents the per-language provider URL.

The importer maps one export entry to a work + recording (+ people + series),
importing **factual fields only** (LICENSING.md): it drops publisher copy, raw
retailer genre strings, ratings and personal state, deduplicates by ASIN against the catalogue,
and writes canonical files, then runs `pkg/check`. Every book's free text (titles,
subtitle, publisher, credit names, chapter titles, series names) has its HTML
character references DECODED before anything reads it (`entities.go`,
`DecodeHTMLEntities`: terminated references only, one pass, a decoded no-break
space read as a space) - libex serves its text with literal `&quot;`/`&amp;`,
and before the rule 969 works had minted slugs spelling the reference
("shopaholic-amp-sister"). runBooks decodes for every source, libex-select at
its own door, `makeSeriesRef` and the genre-claim builders where a claim is
built; the libex credit-LIST refusal still reads the escaped spelling (it must
tell an entity's ';' from a separator) while the vocabulary refusals judge the
decoded name, and internal/issueform's `sections.get` decodes an issue-form
value with the same helper (an attachment field is read raw - pasted JSON has
its own escaping, and the importer decodes an import's text itself). Identity rules: a
**person slug is the identity** (spelling/diacritic variants of one name merge
into the existing record; no numbered duplicates) - with two rules closing the
gaps that identity had, both measured over the full 1.13M-book dump
(`initials.go`, `studiotail.go`):

- **initials spellings are one person** (Class B). `Slugify` turns both the dot
  and the space into hyphens, so "A.B. Kovacs" (`a-b-kovacs`) and "AB Kovacs"
  (`ab-kovacs`) forked. Two spellings meet only when they share a **marked key**
  (a maximal single-letter run, a dotted cluster and an ALL-CAPS 2-4 letter
  cluster are one initials group `I:ab`; a mixed-case short token is a word
  `W:em`), and a cluster of EITHER spelling needs case evidence - so
  "E. M. Brown" stays off "Em Brown" and the dotted honorifics ("Mr.", "Dr.",
  "St.", "Jr.", "Ms.") key as words rather than as the initials they are spelled
  like. WHICH spelling survives is decided in a batch pre-pass
  (`initialsCensus`, `decideInitialsOf`): the catalogue's spelling if it already
  holds one, else the batch's majority, ties by slug order - so no id depends on
  row order or on where a `split -l` cut the input. `getOrCreatePerson` mints the
  slug exactly as before, consults the decision only when it would CREATE a
  record, and creates it under the DECIDED spelling; the variant slug is never
  written into `p.people` (it would be a dangling id), so every path that
  RESOLVES a credit rather than creating one goes through `resolvePerson`, the
  same decision `getOrCreatePerson` acts on - without which a merge silently
  dropped the role credit it had just resolved.
  No existing id changes and no migration: a slug that already names a record is
  always returned as-is.
- **studio concatenations are split off a name** (Class A) - a fourth step of the
  credit-cleaning fixpoint, in three tiers by how much evidence the string
  carries. The two tiers that need no census are the ones the public door
  (`CleanCreditName`/`SplitNames`) applies to unmeasured populations, so both are
  bounded to the shape the dump measured: a closed MULTI-WORD role-label tail
  over a **2+ token** head, and `<person, 2+ tokens> for <house, 2+ tokens ending
  in production(s)/studio(s)>` with no connector inside the head. Every other
  form (of/at connectors, a whitespace-delimited dash - EVERY dash form needs the
  whitespace, an en dash inside a surname is not a boundary - parens/brackets/
  slash/pipe, and the bare concatenation over a 2+ token tail) requires the
  person half to have been **independently seen as a credit**, and the bare form
  requires the removed tail to have been seen too. That evidence is the **credit
  census** (`creditCensusOf`): the catalogue's person slugs plus a census of the
  batch's credit names, snapshotted before planning so nothing depends on row
  order. It is deliberately NOT called "attested" - the trust-tier vocabulary
  (attest.go, LICENSING.md) owns that word for a different question. Single-word
  labels (vox/voz/voce/sprecher) are never in the vocabulary and the legal
  suffixes (llc/ltd/inc/gmbh) are excluded from the bare tier, so "John Voce",
  "Barry Press" and "Walt Disney Company Ltd." are untouched - as are the
  corporate names whose own name spans a connector ("The Foundation for Economic
  Education Press") and the one-token heads a role label alone cannot vouch for
  ("Aery Talento de Voz", "Producciones Talento de Voz"), both of which are
  hand-remediation items rather than rule targets. A role qualifier the source
  stacked in front of a separated studio ("Jane Doe - translator Punch Audio")
  survives the cut as a credit; the one construction left out of model is a
  two-token BRAND in front of a role label ("Cool Beans Voice Over"), pinned by
  a test.

Credit names are cleaned
by `CleanCreditName` (a bounded fixpoint over eight evidence-driven rules:
trailing `" - <role>"` qualifiers stripped iteratively against a multilingual
role list measured from the libex dump, with a separator whose whitespace is
OPTIONAL ON BOTH SIDES of the dash - "Gigi Rosa-traduttore" welds the role onto
the surname, and the closed role vocabulary is what makes that safe where
`dashSepRE`'s free-text tail is not (28 dump names change, all correct) -
tolerant of repeated hyphens and NFC-normalized case-insensitive role matching;
leading `Created by `/`Creato da `/`Read by ` prefix credits dropped (the first
two measured in the dump, the third off the user-library side, where a tag spells
the narrator field as a sentence - the dump attests neither it nor a German
`gelesen von ` as a credit prefix, and the required `by ` is what keeps the real
"Read Shepherd"/"Read Mercer Schuchardt" whole); exactly-doubled
names collapsed to one half, two-plus words per half so "Duran Duran" stays
(and, LIST-scoped, `dropListDoubles` in `sourceCredits`: within one credit list
"X X" is dropped onto the same list's "X" at any word count, halves compared
under `foldCredit` (`doubledFoldedHalf`), its roles moved onto the survivor and
the drop listed in `Summary.DoubledCreditMerges`; the batch census and the
initials pre-pass read the list the same way, so libex's ["XKarnation","XKarnation XKarnation"] is one
person while "Lang Lang" credited alone stays a name; a LibriVox row's lists
skip it, `cleanedCredits`, since its readers line up with their reader credits
by index and its authors are addressed by author id; internal/issueform's
`splitNames` reads its list through `SplitNames`, so it applies there too);
a concatenated studio credit removed, per the tiers above; and four
CENSUS-BACKED rules that mint no id of their own - a courtesy title folded onto
the bare twin the census already holds ("Dr. Jane Doe", `honorific.go`; never
a pair a reviewed merge-people REJECTION names - `Options.Distinct`, filled from
`audit.ReviewedDistinct()` by cmd/metaimport and internal/issueform, and
`SelectOptions.Distinct` so libex-select folds as its import will - every
Options literal in the module sets it or says why not,
`TestEveryOptionsLiteralCarriesDistinct` - the ids
resolved through redirects.json by `check.ResolveDistinct`, the census's own
resolution - so an import cannot re-merge Dr. Alex George onto `alex-george`
the novelist: `creditCensus.keptApart`, judged by every slug the two spellings can
LAND on - `planner.peopleKeptApart` over `creditSlugs`, a name's own slug and its
initials respellings, the only others the initials merge accepts - so "Dr. AB Kovacs"
cannot fold onto `a-b-kovacs` past a review of `a-b-kovacs` / `dr-a-b-kovacs`, whichever
of them is committed. It reads no batch state, so the pre-pass (which cleans the names
the initials decision is taken over) and the import judge one fold alike, and a merge
the run reports is one it made. The initials merge itself honours the review too
(`resolvePersonIn`), the credit staying on its own slug), the
SEPARATOR-LESS spelling
of a role qualifier ("Andrew Lang Editor", `barerole.go`, its own narrow
vocabulary because "Public Play Editora" and "Augustin Eugène Scribe" end in
role words too), a trailing CREDENTIAL folded onto the bare twin
("Philip Zimbardo Ph.D.", "Deb Dana LCSW", `credential.go` - the honorific
rule's mirror image, same same-side census and two-word floor, doctorate and
licensure spellings, never a generational or legal-entity suffix; never a
reviewed pair either, by the same `keptApart` check - `creditCensus.foldCredential`; with no bare
twin, an IDENTICAL repeated credential collapses onto the singly-credentialed spelling
when that is a same-side credit, `deRepeatedCredential`: "Andrew D. Huberman Ph.D. Ph.D."
onto "Andrew D. Huberman Ph.D.", libex B0D6828XPN), and a
DANGLING
leading conjunction ("and Melanie Mendez", `conjunction.go`), each of which
otherwise minted a second identity for somebody already in the catalogue) - and
then, ONCE and
after the fixpoint, folded onto a canonical **collective** record if that is
what the credit names (`collective.go`). A nameless credit is classified by what
it STATES, language-independently, in four buckets: collective statements
("Narratori Vari", "diverse Sprecher", "elenco", "Anónimo") fold onto
`full-cast`/`various`/`anonymous`/`uncredited`; unknown-identity statements
("N.N.", "auteur inconnu", "narratore sconosciuto") fold onto `unknown`
(anonymity is a choice, an unknown identity is a gap - two records, deliberately);
booking placeholders ("to be announced", tbd/tba/tbc, "n/a") stay REFUSED
whole-row (`placeholderCreditNames` plus `placeholderCreditPhrases`, whose SQL
twin in `scripts/libex-export-rows.sql` now carries that bucket only - the
flipped forms came off both lists in step); and branded ensembles (The Colonial Radio Players,
Museum Audiobooks cast, Linguistics Team) are real person-side records the table
never touches - matching is the WHOLE cleaned name, exact, case- and
accent-insensitive, never a pattern. The fold sits inside the shared cleaning
rather than at `getOrCreatePerson` so authors, narrators AND role credits pass
through it, every importer inherits it (not just libex), and the batch pre-passes
see the canonical: a variant never becomes evidence of its own spelling in the
credit census or the initials decision. Two ABBREVIATIONS were folded on a later
maintainer decision and carry their dump verification in the file header, because
a short opaque string could in principle be a real name: `div.`/`div` (2,101
credits, the German/Scandinavian "diverse", the table's largest fold) onto
`various`, and `anonymus` (16) onto `anonymous`. The fold is live AND the tree is
clean: the separate DATA change that migrated the minted twins (`n-n`,
`div`, `autori-vari`, ...) has landed, so no variant record remains on disk and
the fork risk the interim state carried - a work recorded under a variant AUTHOR
being addressed by a different author set than an incoming row states - is gone.
The importer's tolerance for an existing variant record is kept as a SAFETY
PROPERTY (a variant reappearing through a bad merge or a hand edit is inert, not
a crash or a re-fed twin), pinned by
`TestCollectiveFoldToleratesAnExistingVariantRecord`. Note that
the two tables still sit at different LAYERS - `placeholderCreditNames` refuses
the ROW at the libex parse layer, this one rewrites the CREDIT at the fixpoint
tail - but the layer GAP between them is closed: the placeholder refusal judges
the raw name and the cleaned one ("To Be Announced - narrator", "TBD - narrator"),
and carries a phrase tier for the placeholders that arrive with an imprint or a
studio welded on ("To Be Confirmed Audio", "To Be Confirmed Atria", "Holt Author
To Be Announced" - 10 names / 16 credits / 15 books dump-wide beyond the exact
list, zero of them real), plus a DOUBLED tier keyed off the same table (a
placeholder repeated - "TBD TBD" - is not the exact string, contains no phrase
and survives the doubled-name collapse, which needs two words a side so "Duran
Duran" stays; `doubledCreditHalf`, shared with `canonicalCreditName`, which
folds the doubled collectives "Anonymous Anonymous"/"unknown unknown" the same
way). The three-letter abbreviations stay exact-only on
purpose: "TBA Studios" is a real production company. Either way
the person stays in the credit list; a stripped qualifier is no longer
DISCARDED: `CreditWithRoles` returns the schema roles it stated (the
`roleQualifiers` table is both the strip vocabulary and the qualifier -> role
map; a nil value means "strip, state nothing", which is every qualifier with no
home in the enum), and `planner.workCredits` records them as the work's
`credits`, sorted by (person, role) and restricted to people the planner knows,
so the emitted list satisfies metacheck's credit-integrity rule by
construction - and NEVER naming the shared catch-all `person` record: a name
that slugs away to nothing (Korean/Cyrillic/CJK) would be a false claim, so the
create path drops such a credit before the work is decided (reported as a credit
not recorded, reason `unsluggable`), and `workCredits` drops and aggregates any
that still reach it. Credits fill-absent ACROSS runs (a recorded list is
somebody's account of the work and is never spliced into) and accrete WITHIN one
(`addRunCredits`: a work the run itself created or filled takes the pairs later
rows state, so a second region's row is not silently dropped). A trailing
credential/generational fragment that had to be trimmed for the role to match is
re-appended to the NAME ("X - editor Jr." is X Jr., an editor), never discarded.
The same holds one step EARLIER, at the list split (issue #2320): a piece that
is nothing but a credential, generational or legal-entity suffix ("David Posen,
MD" minted a person "Md") REJOINS the name before it in a joined list
(`SplitRawNames`, which internal/issueform's splitter calls too), is dropped when
it opens the list, and is dropped from a libex typed list, whose order states
nothing - but never when it is the side's only credit ("Ii" is a surname). The
cleaning then peels a PERSON's ", <suffix>" tail off (a credential or
generational one - never "Inc.", which stays on the credit so a studio half the
cleaning removes cannot leave it on the person), cleans the name (so "Jane Doe
(translator), PhD" still states its role) and puts the suffix back on it unless
the name slugs away to nothing (the suffix would become its identity). The
vocabulary and its measurement are in `suffixpiece.go`, hand-mirrored for the
/import preview in `site/src/lib/import-parse.ts` under a Go-side drift guard.
Credit lists dedupe by slug and the
schema's `uniqueItems` rejects doubled credits; a **work** is (title slug
+ author set), but series volumes that share a `title_short` (or a book mapping
onto an existing work at a different position in the same series) derive their
work from the **full title** instead, so distinct volumes never merge - a batch
pre-pass (grouping by title slug only, since Audible's author field varies per
volume) detects this before any slug is claimed; different-author title
collisions get an author suffix (numeric only as last resort); series collide to
numeric. Every composed slug is **bounded to `MaxSlugLen` by
`BoundedSlugTail`/`NumberedSlugAt`** (shared by the work, recording and series
chains, by `internal/issueform` and - through `model.BoundedSlugTail`, where the
implementation now lives - by the LibriVox reader slug): the TITLE (or narrator, or series name) is
shortened at a word boundary and the disambiguating credit/year/number always
survives, so a long name can never mint an invalid id - and because truncation
can make two long titles by one author meet on one slug, a walk counts a hit on
a shortened candidate only when the work there carries the walked title whole. A work title is **cleaned of a trailing
`(Unabridged)`/`(Abridged)` edition marker before identity**
(`cleanWorkTitle`), so "Mageling" and "Mageling
(Unabridged)" are the same work - the stripped marker is not lost: it seeds the
recording's tri-state `abridged` when the source did not state it
(`abridgedFromMarker`; the title printing the edition is a source statement, so
this stays facts-only). `cleanWorkTitle` also sees through a **narrator
qualifier embedded MID-title** in front of a volume marker ("... - gelesen von
Andreas Lange, Band 11" -> "..., Band 11", `stripTitleNarratorQualifier`) - the
same see-through `CleanSeriesName` performs one level up, bounded to the shape
that forked three works out of one book (13 of the dump's 1,058,981 distinct
titles, zero false positives) and reading the title lead-in vocabulary
`titlerule.NarratorLeadIns`, a pinned SUBSET of the series narrator vocabulary
(titlerule's title-only "read by" is deliberately not in it). It also strips the
three title QUALIFIERS through `titlerule.StripTitleQualifiers`, so a qualified row
("The Search: International Edition", "The Search, Read by Dee Reader", "Magic Bites
(Dramatized Adaptation)") attaches to the catalogued work, and a dramatized row founds
no work titled with its label (a dramatization of a book is a recording of that book;
a split-release part keeps the label, for internal/remediate, and so does a row with no GraphicAudio imprint and no full-cast credit, whose label is its only statement: `rowStatesDramatization`). `internal/audit` holds advisory every retitle taking a statement of a dramatization off a title, the label or a bare "(Dramatized)" (`adaptationLabelRetitlesHeld`, which the wave retitling them flips), and keeps a statement no recording backs (`adaptationLabelHold`); a title that is only a qualifier keeps itself, and a work
catalogued under its qualified title alone stays reachable - `resolveWork` and the
recordings-only matcher walk the pre-qualifier title (`qualifiedWorkTitle`) as a
merge target only, after the cleaned one, and then (in every mode, through an exact
cleaned-title index built on first use, `qualifiedCatalogueTitles`) the title of
every catalogued work whose own title cleans to exactly the row's
(`qualifiedCatalogueWalk`: "Jesus Listens (Narrated by Bill Russell)" from a row
naming another narrator); it takes a work only when exactly ONE clears the walk's
author, language and series tests - several matching works decide nothing, as the
duplicate guard's ambiguity rule counts only matching works. And a same-work, same-narrator entry whose
only new fact is another ASIN **merges that ASIN into the existing recording**,
with provenance (the merge appends a `sources[]` entry ref'ing the merged ASIN)
and two guards - runtime (a >10% gap between two known runtimes is a genuinely
different production and gets its own recording under the same work) and
abridged (a known-abridged entry never merges into an unabridged/unstated
recording) - rather than
minting a sibling work or dropping the ASIN (`Summary.MergedASINs`). **A
runtime the bulk mirror stated BEFORE release is an ESTIMATE** (`estimate.go`,
which states the rule, the A Bird Among Wolves case and the measurements;
"before" is judged by the day the row was CAPTURED - a libex row's `updatedAt`,
else `--rows-as-of`, else `--date`): its chapter timeline's total stands in for
it, and with none the guards that refuse a row compare it within 50% instead of
10% (the title corroboration keeps 10%); a released row of ANOTHER ASIN's
runtime replaces it on the ASIN merge (`correctEstimate`) unless the timeline or
that bound refutes the stated value. **A released row of the recording's OWN
ASIN REFRESHES it** (`refresh.go`, which states the rule and the measurement):
a PREORDER-ERA recording - `awaitingRefresh`: bulk-mirror-only, FIRST stated
before its release date, and its FIRST ASIN (`asin[0]`) not stated on or after it
(deliberately not `runtimeEstimated`: a regional ASIN merged after the release
stamps a new ref that ends the runtime's estimate status but refreshed nothing -
801 of the 1,342 such recordings on 2026-10-27) - met on `--enrich` by a row of
that FIRST ASIN only (`redates`: STATING its capture day, libex's `updatedAt`, no
earlier than the record's newest statement of it; any other ASIN's row is ordinary enrichment, since a regional
cover differs and a mis-merged ASIN would overwrite runtime and chapters past
the floor) with a full release
date on or before its capture day and, where the row carries one, libex
`productState` `AVAILABLE` (`rowReleased`, the one definition of released the
merge reads too) is the OVERWRITE posture for runtime, https cover, chapter list
and release date (`recordingPosture` beside `overwrites`; the existing fill
block writes them), with no contradiction guard and no estimate bound: the
runtime must clear a sanity floor (a fifth of the recorded estimate; measured
corrections run 0.247x-2.52x) and agree within 10% with the row's chapter list,
else with the recorded one (`judgeOwnASINRuntime`; the merge's twin is
`judgeMergedRuntime`); a chapter list THINNER than a recorded table (one
chapter, or under half as many, `thinnerChapters`) is never written, nor is it
the runtime's evidence (the kept table is), the other fields still refresh; and the run's day must be on or after the release date
the record carries once written, or its stamp would end nothing and be appended
again on every run. A row failing any of that is ordinary enrichment.
Narrators, abridged, publisher, `asin[]`, ISBNs and the work stay as enrichment
leaves them. The refresh always writes, and its stamp is the ONE that passes the
source deduplication (`stampSource` via `restates`): the restatement ends the
preorder era even when the row confirms every value, so a re-run is a no-op and
a later row ordinary fill-absent; an ordinary enrichment cannot end it. A
preorder-era record's release date is estimate evidence for the listing it came
from (`redates`): the guard's date half does not read it against such a row, and
a full date it states replaces it (in a non-refresh,
`Summary.MovedPreorderDates` - a postponement - with the record still
preorder-era; a coarser date keeps the extend-only rule). A merged regional
ASIN's row never moves the date (its marketplace's own, #2518), and the guard
still reads the date against it.
Counted as
`Summary.Refreshed{Recordings,Runtimes,Covers,Chapters,ReleaseDates}` from a
before/after compare (a refreshed runtime is not also `EstimatesReplaced`, which
is the merge's).
`metaimport libex-fill --released-preorders [--date D] [--dry-run]` runs it over
the catalogue: `SelectRefreshTargets` (the preorder-era recordings released by
D, first ASIN each, through `SelectFillTargets`' walker), the mirror record
(`/db/book/{asin}`, live fallback) and its chapters payload (`acceptChapters`;
asked when the recording has none or the fetched listing is released as of its
`updatedAt`, else the run's `--date` (`LibexClient.Day`),
`FillTarget.RefreshChapters`), then the enrichment; the fetched row
now keeps libex's `updatedAt` and `productState` (`libexFillRowKeys`). Measured
2026-10-27: see refresh.go's header. A
merged regional row stating NO runtime still ends the estimate for the guards -
the gap sources[] cannot close without a schema change, measured rare and pinned
in the file - but no longer leaves it uncorrected: the record stays preorder-era,
so the first ASIN's released row refreshes it. Series
positions accept omnibus ranges (`"1-3.5"`), spelled with or without whitespace
around the dash (`NormalizeSequence` tolerates it on INPUT and removes it on the
way to the canonical value, so what is stored still satisfies the schema's
whitespace-free pattern), and `recording.abridged` is optional
(emitted only when the source states it) - see the schema notes below. An
`audiosilo-books` envelope's `abridged: false` is NOT a statement: Audiobookshelf,
the envelope's source, forces an unset flag to false at scan time. So the importer
reads only a true, or else a title's "(Unabridged)"/"(Abridged)" marker, read off
the raw title (then subtitle) before the cleaning strips it. The site's ABS parser
reads the same way and puts only a true flag in its projection, leaving the title
and its marker for the importer. Its parser for a re-dropped envelope does the
same, and that download's next download (`newBooksPayload`) is the same envelope
again, not a bare array an OpenAudible reading would take. On the
intake side (`internal/issueform`): the bot **sniffs a self-identifying
`audiosilo-books` envelope and routes it to that importer regardless of the
form's export-type dropdown** (the file is trusted over the form). A
`duplicate` verdict requires `Skipped > 0` - an import that produced nothing AND
deduped nothing is `needs-human` (the file likely does not match the selected
export type), surfacing the importer warnings.

**Trust tiers / the user-overwrite rule** (`pkg/model/trust.go` +
`internal/importer/attest.go`; policy in LICENSING.md, governance consequence in
GOVERNANCE.md). Source types are ranked - user-library submissions (`user`,
`openaudible-import`, `libation-import`, `audiosilo-books-import`) outrank the
bulk mirror (`libex-import`, `librivox`), with everything else in an inert reference tier -
and a record is **bulk-mirror-only** iff it has sources and every one of them is
mirror-tier. `model.TierOfSource` / `model.BulkMirrorOnly(Types)` are the ONLY
place source-type strings are compared. When a user-library run matches such a
record by ASIN (the create/recordings-only dedup skip, and the ASIN-merge path,
which must attest BEFORE its own stamp ends the record's mirror-only status),
the facts the export states OVERWRITE the recorded ones and the run's source
entry is appended - the record is user-attested from then on, counted as
`Summary.Attested{Works,Recordings}`, and every later run is back to the
ordinary posture (existing wins, fill-only-absent, the runtime/date
contradiction guards, `added_at` never touched). A contradiction on a user run
is counted as `Summary.Conflicts` and warned: first writer wins, flagged for
review, never last-writer-wins churn - and a refused row writes NOTHING, not even
a stamp, so a mirror seed stays attestable by the next agreeing import.
`metaimport --conflicts <path>` additionally appends a durable **conflict
worklist** (`internal/importer/conflicts.go`): one NDJSON `Conflict` row per
refused contradiction (run/asin/work/recording/field/recorded/stated/
source_type/detected_at), written where the guard fires rather than re-derived
from the warning text, in EVERY tier - `Summary.Conflicts` counts only a user
run's, but a wrong RECORDED value (a recording stored at 81 minutes that the
dump and its own chapters both put at 492) hides in the mirror's disagreements.
Purely additive: an absent flag is the long-standing behaviour byte for byte,
and the file is appended to so a chunked wave accumulates one worklist.
`rowNamesAnotherBook` (`enrich.go`) is the third guard, asked before the two facts and
outside the merge scope: a row sharing no title word and no author who could be the same
person (`nearPerson`: the surname with suffixes off, or one edit apart, or the same words
reordered) with the work its ASIN sits on is another book (field `work`, the two titles as
the values), the shape a library tool's fuzzy retail match leaves. Either half alone is
ordinary (an author's spelling, a series-titled listing), so neither refuses. A side with
nothing to compare is no evidence: a title or name mostly in another script (the slug rule
keeps only its scraps), a collective credit, a row in another language than the work. The
genre regeneration asks the same two halves, and such a row casts no vote
(`GenreRowsAnotherBook`). It does not catch a chimera whose title happens to share a word;
those are found by comparing the libex rows, the method of the meta#256 repair. A retitled
book under a pen name is still refused, and reported: no person record holds other names.
`applyScope` in `enrich.go` is what keeps the three call paths honest - only
enrichment fills a record it may not overwrite, an exact-ASIN attestation still
flags contradictions, and the inferred ASIN-merge match is silent. The merge
scope is also the ONE place the release-date guard does not apply: a regional
re-release legitimately carries its own date, and the merge stamps the run's
provenance either way, so refusing the row there would end the record's
mirror-only status while freezing the mirror's facts in place (the runtime
guard, which is what tells a re-release from a different production, already ran
upstream). The merged edition's own DATE still never replaces the recorded one
(#2518): `fillReleaseDate` replaces a recorded date, in every posture and scope,
only with a value that EXTENDS it (a full date over the year it starts with), so
a stated date never coarsens a recorded one and a regional re-release's date
never moves it. A recording holds ONE release date, so a later exact-ASIN run of
the merged edition stating its own date is a real disagreement: the guard flags
it as a conflict on every such run and writes nothing. On the intake side
(`internal/issueform/takeover.go`) an add-work or
add-recording submission naming a bulk-mirror-only recording BY ASIN is not a
verdict but a TAKEOVER, and it is applied by the importer, not composed: the
ASIN gate returns the planned takeover, and `importer.AttestAt` plans the form
as a one-row user-library run over the composer's already-open store (`user`
source citing the form's Sources text, vocabulary genres through
`sourceBook.vocabGenres`, text decoded as every run's is) and hands it to the
very hook the create path calls at its ASIN-dedup skip (`attestExisting`), then
writes through the run's shared `commit` tail. `AttestAt` (the one exported
entry point) seeds only the three pieces of planner state that call graph reads
(its doc lists them) instead of a second catalogue load, and takes its text as
already decoded (the form door decodes once, in `sections.get`);
`TestAttestAtMatchesAWholeLoad` pins it to a whole-catalogue load's Summary and
tree. The composer's `asinRec` is first-wins like `locateASIN`, so both name one
record, and the ASIN gate classifies EVERY matched ASIN before deciding, so the
order a submitter lists them in never changes the verdict (any attested match =
duplicate, matches on two recordings = needs-human, all on one mirror-only
recording = takeover). Before anything is written the takeover must describe the
record its ASIN names - a mistyped ASIN would otherwise attest somebody else's
book - so differing authors (`check.IdentityAuthorsMatch`), narrators
(`importer.PeopleApart.SamePerson`, honouring the reviewed merge-people rejections) or language (primary subtag) are needs-human naming the
mismatch, as is a submitted ISBN recorded on a DIFFERENT recording; a title that
differs even after decoration is stripped is only a note.
The result is an ordinary bot-intake pull request carrying a MODIFIED record
(metadiff renders it field by field). What the rule does NOT cover stays with a
maintainer, each with a message naming why: a runtime/date disagreement (both
values named, nothing written), a match by ISBN, narrator set or title
(`failMirrorSeed`, whose add-form callers name the record's ASINs - adding one
to the issue turns it into a takeover; a correction's ISBN collision goes
through `failDuplicateUnhinted` without that advice), a second ASIN the record
does not carry (an attestation never adds an identifier), and an add-recording
form whose ASIN sits under another work. An import that only attested still
opens a pull request, and an import whose ONLY effect was a conflict is
`needs-human` with the adjudication note rather than a closed duplicate.

## Roadmap

- **Phase 0 (done)**: schemas, metacheck/metafmt/metabuild, governance docs,
  issue forms, CI, hand-curated seed data proving the model (multi-recording
  works, dual-narrator recording, decimal series positions).
- **Phase 1**: the Go API server (`cmd/metaserve`, `internal/serve`; consumes the
  release artifact, FTS search, `/lookup?asin=|isbn=`), the **Docker image**
  (`Dockerfile`, `image.yml`), works `added_at` (then derived from git history in
  `release.yml`; the storage migration moved it onto the records), the
  **OpenAudible and Libation importers**
  (`cmd/metaimport {openaudible,libation}`, `internal/importer` - a shared pipeline
  over a typed sourceBook), the **meta.audiosilo.app site** with search + the
  in-browser `/import` diff (OpenAudible / Libation / Audiobookshelf export /
  metascan folder-scan) plus the `/add` lookup assist (search libex from the
  browser -> whitelist-parsed facts, descriptions/ratings structurally excluded
  -> confirm card -> a prefilled add-work issue; `site/src/lib/libex.ts` +
  `libex-map.ts`, CORS-open, client-side only), and **issue-form-to-PR
  automation** (`cmd/metaissue` +
  `internal/issueform` + `intake.yml`) have all landed. Remaining: Open
  Library/Wikidata crosswalk seeding and per-title ASIN lookup assist.
- **Phase 1.5 (integration landed)**: AudioSilo server/player integration.
  audiosilo-server's `GET /libraries/{id}/meta` composes a book's enrichment from
  this project's `metaserve` (`lookup` -> `works/{id}` -> `series`) behind an admin
  off-switch and a cache, and the player renders it capability-gated. Consuming
  `metaserve`'s response shapes makes them a three-repo contract (audiosilo-meta ->
  audiosilo-server `internal/meta` -> the player only if the server's outward
  envelope changes; see workspace CROSS-REPO.md §17). The "before any ABS facade"
  ordering is now satisfied: the **Audiobookshelf metadata-provider facade**
  (`GET /abs/search`, `pkg/query/abs.go`) has since shipped on top of it.
- **Libex integration (in progress)**: libex (libexdb.com - the domain moved
  off libex.lostcartographer.xyz in 2026-08 and the old host goes dark around
  2026-11, so every reference here uses the new one; a
  public Audible-metadata mirror, ~1.1M books; scrape/export permitted by its
  developer) becomes a BOUNDED source per LICENSING.md's import posture - never
  a mirror. Landed: the normalized **genres** vocabulary end-to-end (schema
  `$defs/genre` enum -> `Work.Genres` -> `checkGenresSorted` -> artifact
  schema_version 4 `work_genres` -> `workDetail.genres` + ABS facade -> site
  chips) plus metabuild prepared statements; the site `/add` lookup assist
  (search libex -> confirm card -> prefilled add-work issue; whitelist-parsed,
  descriptions/ratings structurally excluded); and the `metaimport libex`
  source (JSON/NDJSON rows -> the shared sourceBook pipeline; Audible genre
  names/browse-node ids map onto the vocabulary via the embedded, drift-guarded
  `audiblegenres.json` - validated at 99.7% coverage against the full 1.13M-book
  dump, with per-node overrides disambiguating fiction/nonfiction name
  collisions via the browse-tree hierarchy. Book coverage was never the gap:
  CLAIM coverage is 83.1% (4.49M of 5.40M claims, 2,471 of 2,723 nodes, up from
  77.0% / 2,272 when Romance > Contemporary was found unmapped in every
  marketplace - 71k books had lost `contemporary-romance`, issue #2337), and
  what stays unmapped is deliberate: umbrella nodes naming no single genre
  ("Literature & Fiction", "Mystery, Thriller & Suspense", "Genre Fiction") and
  the children's leaves the children's rule suppresses. A third table,
  `by_path`, serves the sources that state a category LADDER of names instead
  of a node id (OpenAudible's `genre` field, "Romance:Contemporary"): keyed by
  MARKETPLACE then path, and DERIVED - never hand-authored - by
  `scripts/genrepaths` from libex's per-marketplace `/categories` taxonomies
  (one entry - holding the path's NODE ID, resolved like any node, so a by_asin
  re-pin reaches it with no regeneration - exactly where the chain below would
  answer differently from the path's node in that marketplace; a node that
  resolves to nothing is a suppression), so a path-stating row
  lands where a node-stating one does for the same marketplace. Lookup is
  node, then `by_path[region]`, then `by_path["us"]`, then name, with region the
  row's own; `testdata/genrepaths.json` is the generator's verification file and
  `TestGenrePathsMatchTheirNodes` re-checks every path in it against its node,
  and `TestChildrensPathsAvoidAdultAdviceGenres` runs the children's rule over
  every children's path of every marketplace. An OpenAudible ladder whose NO
  level maps is reported whole, once; its deliberately-unmapped umbrella levels
  are not. Two more keys carry the FORMAT rule (audiblegenres.go): `format`, the
  hand-curated browse-node ids that name how a book was PRODUCED rather than what
  it is about (Audio Performances & Dramatizations and its children, the Radio and
  Film & TV leaves, every marketplace's equivalent - pinned by path, per
  marketplace, in `TestFormatNodesArePinned`), and two keys `scripts/genrepaths`
  DERIVES from it through `importer.DeriveFormatTree`, already in the shape the
  rule consumes so the runtime (Go and the site) does lookups only:
  `format_tree` (every node of every root subtree holding a format node -> its
  format flag and its transitively closed, sorted ancestors) and `format_paths`
  (per marketplace, every path of those subtrees -> its node, for ladder claims;
  US fallback as by_path). `TestFormatTreeMatchesGenrePaths` re-derives both from
  the verification file, which carries every format-subtree path. Radio and Film
  & TV are a format ONLY BESIDE FICTION: the same leaves file books ABOUT film,
  television and radio ("Westworld and Philosophy", "Crack of the Bat: A History
  of Baseball on the Radio"), so those nodes - the curated `format_fiction_only`
  subset, every marketplace's equivalents, pinned by
  `TestFictionOnlyFormatNodesArePinned`, marked `fiction_only` in `format_tree` -
  are format nodes only in a row that also maps a fiction genre, and subject
  nodes otherwise; the Audio Performances & Dramatizations subtree is a format
  whatever the row maps (a dramatized Gospel is religion). Fiction is the table's
  hand-curated `genre_kinds`, every vocabulary genre classified fiction /
  nonfiction / neither (`TestGenreKindsCoverTheVocabulary` holds it to the schema
  enum; comedy-humor, drama-plays, poetry, childrens, young-adult and the
  two-sided espionage, mythology, occult and lgbtq are neither - a radio panel
  show keeps arts-entertainment). In the regeneration's measurement (below) it
  took arts-entertainment removals from 803 to 579, 3 of them left with
  nonfiction genres only.
  `mapGenres` drops a FORMAT-DERIVED claim's genre - a format node, or an ancestor
  of one the row states that the row reaches through no subject descendant -
  unless the row maps nothing else: a full-cast Christie dramatization is mystery
  and thriller, a radio panel show keeps arts-entertainment, and a row also
  stating Arts & Entertainment > Art keeps it through Art. Measured over the dump
  and the tree when it landed: 1,049 works carried arts-entertainment only through
  format ladders, 659 of them beside a fiction genre. The site's /add prefill
  (`site/src/lib/audible-genres.ts`) applies the same rule over the same keys); and `metaimport libex --enrich`
  (ASIN-matched backfill: fills ONLY absent facts on existing records with
  libex-import provenance, existing values always win - except the post-release
  REFRESH of a preorder-era recording by a released row of its own ASIN
  (`refresh.go`) - a runtime/date contradiction disqualifies the whole row,
  enrich never creates anything, and a second identical run is a byte-level no-op); `metaimport libex
  --regenerate-genres` (`regenerate.go`, `ModeRegenerateGenres`: the GENRE
  REPAIR. Every writer only ever adds to a recorded set and enrichment fills only
  an empty one, so a table fix (#2337's contemporary-romance), the format rule and the
  recording vote reached new works only. This mode reads the libex rows of every
  catalogued ASIN (scripts/README.md exports them), resolves each through the
  row loop it shares with enrichment (`forEachMatchedRow`, over the same ASIN
  index) to the recording it sits on and votes per work, deciding off what the
  load already put on each `workState` (its loaded genres, whether a source is
  user-library tier, which recordings carry an ASIN): a
  TRIM-ELIGIBLE work - no `model.TierUserLibrary` source on the work or any of
  its recordings (a user-library ASIN merge stamps only the recording; a
  reference-tier `community` source states no genre and does not block it) AND
  every ASIN-carrying recording met a row - takes the vote as its set, unless the
  vote states nothing; every other work only gains what the vote adds (LICENSING.md
  rule 5). It touches no other field, creates nothing and appends NO source - the
  genres are a derivation of rows the work already cites - so a second identical
  run is a byte-level no-op; it skips the credit censuses and series resolution a
  row set the size of the catalogue does not need (`Mode.plansRows`), and
  refuses non-mirror rows. `metaimport librivox import --regenerate-genres` is
  the same pass over a LibriVox snapshot (`RunLibrivox` admits this mode beside
  create): `forEachMatchedRow` matches a LibriVox row by its PROJECT ID
  (`librivoxState.held`) instead of an ASIN, the table is
  `model.LibrivoxGenres`, and the completeness test counts a recording carrying
  a LibriVox id (`recInfo.librivox`) as owing a row just as an ASIN-carrying one
  does - in BOTH runs, so a LibriVox run over a work that also holds a libex
  recording, and a libex run over one holding a LibriVox project, may only add;
  a recording carrying BOTH identifiers is never covered by either run alone
  (`recInfo.regenCovered`). The LibriVox run keys no credits and runs none of
  the author rules (`keyLibrivoxCredits` is a `plansRows` pass), and its
  `--rows-as-of` is the LAST day a tranche was imported from the snapshot,
  since a LibriVox record is stamped with its import day.
  `--genre-changes <path>` is the review worklist (one `{"work","removed",
  "added","mode"}` line per changed work, `trim` or `add-only`, through
  internal/atomicfile); the summary line counts works set / added to / unchanged /
  not reached and the genre instances added and removed (the first two and the
  instances counted off the worklist, `Summary.GenreTally`). Mutually exclusive with
  the other modes. A row its recording CONTRADICTS on the RUNTIME
  (`rowContradiction`, the one test enrichment's `recordingContradicts` reads
  too, asked in the ASIN-merge scope: the risk is an ASIN attached to the wrong
  recording, which the runtime catches, while a release date legitimately
  differs per regional re-release and says nothing about genres) casts no vote,
  and a recording every row of which was contradicted is not covered, so its
  work falls to add-only; `Summary.GenreRowsContradicted` and a note count them.
  The regeneration NEVER JUDGES A RECORD WITH EVIDENCE OLDER THAN THE RECORD:
  `--rows-as-of YYYY-MM-DD` is REQUIRED (refused in every other mode, and refused
  AFTER the run's own UTC day - a future cut-off, a 2062 typo, would hold nothing
  back; one rule, `importer.ValidateRowsAsOf`, which the CLI asks too), and a work a row reached
  whose newest provenance day - its added_at, every recording's, every
  sources[].imported_at on it and its recordings, ordered by `model.TimeKey`
  (metabuild's own key, in the leaf so the importer does not link the builder;
  build.TimeKey is gone and internal/audit reads it there too) - is later is left
  alone and counted and named in a note. Provenance dates are IMPORT dates, not evidence dates, so
  the flag is the last day the catalogue was written from rows no newer than the
  export: the snapshot date is the safe default, and a later day only when
  every import up to it used rows no newer than the export (scripts/README.md). Inert flags (`--date`, `--conflicts`, `--existing-series-only`,
  `--series-lookup(-limit)`, `--libex`, and `--skipped`, whose worklist drops a
  refused row whose ASIN is catalogued, so under this mode it could only list
  rows that matched nothing) are refused through the CLI's one
  mode-scoped flag table. MEASURED AT 342edbc ON THE MERGED ROWS (the
  2026-07-29 dump's 313,202 rows for the catalogue's 334,843 ASINs, with 408
  live rows for the #1513 works - 253 replacing dump rows, 155 added - so
  313,357 rows, every one matched, 398 contradicted on the runtime) over the
  282,260-work tree, at `--rows-as-of 2026-09-20` (the day before the sync bot's
  first live-row import): 27,313 works set to the vote, 857 added to, 239,916
  unchanged, 10,690 held back as newer than the rows, 3,484 reached by no row;
  +33,280 / -1,234 genre instances, the removals 589 off a format ladder
  (arts-entertainment 571, writing-publishing 18), 633 vote minorities, 5 stated
  only by a contradicted row and 7 by no row; arts-entertainment removed from 579
  works (570 keep a fiction or other genre, 6 are left with performance genres
  only, 3 with nonfiction only); 4,832 works add-only for a user-library source,
  2 for a recording no uncontradicted row covered, 969 left alone on a silent
  vote. At the snapshot date itself (`--rows-as-of 2026-07-29`) the same rows
  hold back 138,009 works - the August waves imported from this very dump, and
  every enrichment batch since stamped its sources - and set 19,298. Before the
  freshness guard existed, 325 of the 326 works with a removal no row stated had
  been imported by the sync bot from newer live rows (every spot-checked genre
  arrived in an import commit, none by hand). Five Little Pigs loses
  arts-entertainment and westerns; The Marvelous Land of Oz, whose stray genres
  one Colonial Radio Theatre ASIN gave it, is held back at this cut-off (the sync
  bot attached an edition to it on 2026-10-04); no work is left genre-less; metacheck and
  metafmt green; metaaudit identical over the real tree; the second run a no-op.
  ~3.5 min and ~16-18 GB peak RSS
  writing, 93s for the no-op - measured while the libex parse layer still
  slurped the file, which it no longer does); `metaimport libex
  --recordings-only` (the ALTERNATE-NARRATION pass: a row is resolved to a work
  the catalogue already holds by cleaned title slug + exact author set - seeing
  through a trailing `, Book N` volume marker and a trailing `(Full-Cast
  Edition)` production qualifier, but never an `(Excerpt)` or a companion title -
  and lands as a new recording under it, or merges its ASIN into a matching
  sibling recording; a row whose work is not here is counted as `SkippedNoWork`
  and dropped, so the mode never creates a work and never touches a series file.
  It closes the gap the other modes leave: a second narration matches no ASIN, so
  `--enrich` ignores it, fills no free series position, so `libex-select`
  excludes it (unless it can prove the row IS the work at that position - the
  attach rule below), and would mint a duplicate work on the create path. Mutually
  exclusive with `--enrich`. **`--copies-of <path>`** (with `--recordings-only`
  only, `internal/importer/copies.go`) is its DIRECT-ATTACHMENT door: one
  `{"asin":"<copy>","anchor":"<catalogued ASIN>"}` line per row the caller
  proved to be another marketplace's copy of the production its anchor ASIN sits
  on (the sync bot: one libex skuGroup), the rows read from the run's usual
  input; a listed row is kept out of the batch's credit decisions and series
  resolution and merged onto the anchor's recording (`asinLoc`,
  `mergeRecordingASIN`), so it mints no person, work or series whatever it
  credits, while the physical guards still refuse it, each under its own
  `--skipped` code: `copy-anchor-unknown` (anchor not catalogued, on two
  recordings (`sharedASINs`), on a LibriVox project, or the copy itself; a copy
  anchored on another copy the run attaches waits a round and attaches, and a
  listed copy with no row is a run-level warning), `copy-language`, `copy-runtime-mismatch` (`sameRuntime`),
  `copy-abridged` (`abridgedConflict`) and `copy-region-held` (the recording
  already carries another ASIN in that region); an unmapped region or language
  keeps its own code, and so do the credits that say the listing is not the
  anchor's production (refused at parse: an AI voice `ai-narrator`, a platform
  account `credit-platform-account`, a placeholder NARRATOR
  `credit-cast-placeholder`); the parse layer's other credit refusals (a
  placeholder author, a list, a name that slugs to nothing) are skipped for a
  listed row
  (`refuseLibexCopyCredits`), as the pass reads no credit; unlisted rows take
  the ordinary path and keep every refusal); `metaimport libex-select`
  (streams the full dump, keeps only series-completing rows with a free
  position slot and mappable language/region, per-series cap, verbatim-row
  output, a report that partitions every row read. A row is series-completing
  only when EVERY series claim the import would act on - every claim with a
  usable position - resolves to a catalogued series: the create path places the
  new work in each of them and `getOrCreateSeries` CREATES the series any of
  them resolved to but the catalogue does not hold, so accepting a row on its
  FIRST match minted a series and made the sync bot refuse its own pull request
  ("the import would create 1 new series"). A claim the importer only warns
  about - no usable position, or a name with no addressable slug - mints nothing
  and disqualifies nothing. **`--attach-editions`** (libex-select and the libex
  create path, `internal/importer/attach.go`) is the one exception to "a filled
  position is refused": a row whose completion claim names a position the
  catalogue already fills is attached to the work there - a new recording, or an
  ASIN on one - iff the importer's own identity machinery (resolveWork, or the
  duplicate guard's check.WorkIdentity) resolves it to exactly that LOADED
  occupant, both languages are known and equal, and none of attach's own title
  vetoes applies (product statements over both sides' title and subtitle - any
  part marker unless both name the same part, a derived edition, a collection -
  and a stated volume against the position; the duplicate decisions and
  internal/remediate keep their own measured rules); every other such row is
  refused by both, never a second work. `--reported` (`SelectOptions.Reported`, the sync bot's reported-ASIN lane, GOVERNANCE.md) keeps a row whose series field states nothing (`statesNoSeries`: absent, null, or an array whose entries state no name, series ASIN or position; anything else, a nameless entry with a position included, is a claim) as a standalone (`selectStandalone`), and stops with an error when the catalogue loaded no ASIN, since every such row would read as new: `refuseRowFacts` (language, region, credits) still refuses it, it claims no slot, it stays in `confirmBatch`'s credit census but outside its verdict, outside `applySeriesCap` and every per-series figure, and counts in `ProjectedWorks`, `StandaloneWorks` and `StandaloneRows` by (title, first author). A row with any claim, one with no addressable name included, takes the ordinary path, no refusal code was added, and without the flag the report is byte-identical. It bounds nothing itself: the caller caps new works and attached editions together. A standalone the create path resolves to a held work (`resolveWork`) lands there as another recording or ASIN; any other is refused as identity-duplicate by the STANDALONE GUARD (`reportedguard.go`, `planner.reportedDuplicate`, run in `confirmBatch` under the batch's credit context and the import's work titles, before the claims; the selector's one import-side code, printed as its own report line only when it fired) when a held work in a compatible language shares an identity author and `check.WorkIdentity.Key` agrees on the two full titles, the row's main title (before the first `: ` or ` - `, `titlerule.MainTitle`) against the held full title, or the row's full title against the held main title, never main against main ("Dune: House Atreides" / "Dune: House Harkonnen"); the collection status of the compared forms must agree, and a row whose title states a volume needs a held work stating the same one, in its title or, when its title states none, as a single series position it holds (`heldAtPosition`: "Circus of the Dead, Book 2" beside a held "Circus of the Dead" at position 2). A pair also keys alike once both sides' conjunctions are spelled one way (`foldConjunctions`: "&" and the German whole word "und" read as "and", in the title and the series it is cleaned against, and, for a held work in a series, in the title alone read against no series, `titleFolded`, since a series-less row keeps the series words the held key sheds: "Rivers and Roads: The Long Way" beside "Rivers & Roads: The Long Way" in series "Rivers & Roads", "Sky Saga: Lords and Ladies" beside "Sky Saga: Lords & Ladies" in series "Sky Saga", and either pair with the spellings swapped), a second comparison beside the plain keys and never in `titlerule.IdentityTitleKey` or `WorkIdentity.Key`, which every import path and the census share (#2890 keeps that wider change open); "and" stays a word, so "War and Peace" does not name a held "War Peace". The catalogue held 30 English "&"/"and" twins by one author and two German "&"/"und" ("et", "y", "e", "+" and "'n'" none), and the lane's first pull request (#2895) minted one, `daisy-jones-and-the-six` beside `daisy-jones-the-six`. It is wider than the create guard (no nesting rule, no ambiguity veto) because refusing is recoverable: the cost is a distinct book sharing a main title with a held one by the same author (a boxed set beside its first volume included). Measured on the 2026-11-05 queue (155 rows): 60 new works and 6 duplicates before, 55 and 1 after, no false refusal; the conjunction fold, over the same queue against main without the #2895 duplicate, refuses Daisy alone (99 kept and 7 duplicates before, 98 and 8 after). A key that differs in any other way still mints a work, and so do two spellings of one new book in one tranche (only held works are compared). It reads no content type: the lane in audiosilo-meta-sync keeps only `SinglePartBook` and `MultiPartBook` listings before selection, so anyone else running `--reported` must filter them first. The sync bot's contract is three NDJSON worklists with the stable codes of
  `internal/importer/refusalcodes.go` (the import adds identity-duplicate and
  missing-author/title/narrator): `--refusals` and `--attachments`
  (libex-select) and `--skipped` (libex; `librivox import` writes the same shape, a LibriVox row keyed by
  `librivox_id` in place of the ASIN, which a line then omits - planner.noteSkip). `--refusals` and `--skipped` stream one
  line per refused COPY, so an ASIN may repeat and one carrying a duplicate-asin
  line is not a clean refusal; neither names an ASIN the subset carries or the
  run imported. All are written through `internal/atomicfile`, the subset
  committed last after its old copy is removed. Summary and head lines are byte-identical when
  nothing attaches. `scripts/
  libex-export-rows.sql` + `scripts/README.md` document the dump-to-rows
  operator flow - the received dump is Postgres 16 custom format); the
  **AI-credit exclusion** (an AI is not a person, so a row crediting one is
  refused at the libex PARSE layer - `aiNarratorNames` / `aiNarratorPrefix` /
  `aiNarratorMarkers` for a synthetic VOICE and `aiSystemTokens` for a
  generative SYSTEM credited as the author ("CLAUDE.AI", "ChatGPT ChatGPT"),
  every entry an evidence-driven form measured over the full dump. Both
  vocabularies are applied to BOTH credit lists (`firstAICredit`): the dump is
  not tidy about which column its non-people land in, and gating narrators only
  put a language model in the people table. ANY AI credit disqualifies the row,
  which applies to every libex mode and reports as one aggregated warning.
  libex's own `is_vvab` flag cannot do this job: 145,558 dump books credit an AI
  voice and the flag is `false` on 145,550 of them, so
  `scripts/libex-export-rows.sql` filters on the credit too and the two lists
  are kept in step by cross-referenced comments. The VOCABULARY is applied twice
  over, at two layers with different jobs: libex's own parse layer, which also
  has to feed `libex-select`'s exclusion reasons, and `runBooks`' shared gate
  (`refuseAIBooks`, importer.go) which covers EVERY other source - all three
  user-library importers read Audible content and all three can carry a Virtual
  Voice title, so gating only one of them was arbitrary. The shared gate reads
  its names through `sourceNames`, the one place the typed-vs-comma-joined
  choice is made, so it judges the exact list `sourceCredits` will credit and an
  AI name INSIDE a comma-joined element cannot slip past it. Refusals are
  counted as `Summary.SkippedRows` and reported as one aggregated warning; for a
  libex run the shared gate is a no-op by construction. The gate's answer now
  DIFFERS BY TRUST TIER (`internal/importer/synthetic.go`): a USER-LIBRARY row
  whose NARRATION is synthetic is ADMITTED - the book is in somebody's library -
  and every spelling the voice vocabulary matches folds onto ONE canonical
  person, `virtual-voice` / "Virtual Voice" / kind `synthetic`, exactly the way
  `collective.go` folds "full cast" and "autori vari". The persona and the
  cloned narrator's name are deliberately NOT preserved (236 + 81 distinct
  free-text spellings in the dump; keeping them is the person-per-TTS-engine
  failure the rule exists to prevent), the fold happens at the tail of the
  cleaning fixpoint on the NARRATOR census alone, and the run reports an
  aggregated `Summary.Notes` line rather than a warning. What still REFUSES
  everywhere: any AI credited as the AUTHOR, a generative SYSTEM credited as
  the narrator, and every libex row - 145,558 dump rows credit an AI voice, so
  the bulk mirror keeps the filter it has and `scripts/libex-export-rows.sql`
  is unchanged. `internal/issueform` makes the same two decisions for a hand
  submission (`splitNarratorNames` folds, `refuseAIAuthors` refuses), which is
  also what reserves the canonical slug: every spelling that slugs to
  `virtual-voice` is in the vocabulary, so it either folds or refuses its row);
  its sibling the
  **unidentifiable-credit exclusion** (a row whose author or narrator list holds
  a name that slugs away to nothing - Korean, Cyrillic, CJK, Greek, Arabic - is
  refused whole at the same parse layer, `firstUnnamedCredit` in `libex.go`,
  judged on the CLEANED name the import would store; because `personSlug`
  otherwise substitutes the shared catch-all `person` record, which on a bulk
  seed would make ONE record the credited author or narrator of thousands of
  unrelated books - 2,075 of the 142,550 selected seed rows, 417 distinct names.
  An absent book is a gap; an invented shared author is a falsehood, and the
  refusal reverses cheaply once `Slugify` transliterates. The whole-row refusal
  is deliberately libex-only: the user-library importers keep a user's book, but
  never credit the catch-all either (meta#2778) - the credit is left off and
  reported as not recorded (reason `unsluggable`), and a book left with no
  individual author or no narrator is a `missing-author` / `missing-narrator`
  skip (unrecorded.go). No SQL twin - the rule is Unicode folding, not a name list);
  both refusals are applied through the one `refuseLibexCredits`, which
  `libex-select` calls too, so a row the import will refuse is never selected
  into a tranche and never claims a series slot ahead of an importable sibling.
  The same posture governs an unaddressable SERIES name, one step further in
  (`getOrCreateSeries`): a name that slugs away to nothing has no identity to
  mint, so the CLAIM is refused and aggregated rather than falling back to a
  `series`/`series-2`/... chain that addressed a series by the order its rows
  arrived - the row still imports, the work is simply not placed;
  and the
  intake features (typed `libex: <ASIN>` provenance sniffing, ASIN-backed only,
  and the add-work form's Genres field validated against the embedded schema
  enum, prefilled by /add through the shared audiblegenres.json); and the
  **trust tiers / user-overwrite rule** (`pkg/model/trust.go` +
  `internal/importer/attest.go`), landed BEFORE the seed so the takeover
  machinery exists the moment users start submitting against mirror-seeded
  records - see the importer section above and LICENSING.md; and
  **contributor-role modeling** (work `credits` + the `credit_role` enum +
  person `kind`), also landed BEFORE the seed and for the same reason: the
  qualifiers ride in on the libex credit names, `CleanCreditName` used to strip
  and DISCARD them, and re-deriving roles for 142k works after the fact means
  re-processing the whole dump. The importer now maps a stripped qualifier onto
  the enum (all measured language variants; combined strings like "editor and
  translator" emit two entries; an unmapped qualifier still just strips) on the
  create path and, fill-absent, on `--enrich`. A USER-tier attestation writes
  credits too: a personal export states a role whenever a credit name carries a
  qualifier, so `applyToWork`'s attest scope is live behaviour under the tier
  rule (mirror-only work takes it, attested work keeps what it has), not the
  inert guard the first draft described. GENRES are the exception to that
  rule (LICENSING.md rule 5): an OpenAudible export states ONE category ladder
  per book, so a user row's mapped genres are UNIONED into the work's set -
  mirror-only or attested, never removing one, counted as `Summary.GenreWorks`
  on an already-attested work - and within a run they accrete on every work the
  run created or filled (`workState.runGenres`, kept in memory so the common
  nothing-new row costs no store read - the genre twin of `runCredits`) - except
  a work a BULK-MIRROR run creates or (`--enrich`) fills, whose set is the
  RECORDING VOTE instead (`genrevote.go`: `VoteGenres` is the rule of record - per-recording
  sets, a recording's regional ASINs one vote, a recording whose rows map
  nothing no voter, and with n >= 3 voters a genre kept iff two state it, else
  the union, returning whether it STATED anything and the union when it did not;
  `mergeCreatedWorkFacts`, the ONE in-run accretion point for credits and genres,
  is called after `addRecording` for every row landing on a work and feeds the
  vote the recording the row landed on (`planner.landedRec`), storing the union
  when no genre reaches two votes so the outcome is independent of row order;
  `workFacts` resolves a row's genres and credits ONCE, so the creating row,
  which reaches it too, is a no-op; enrichment's fill of a genre-less work
  (`applyWorkGenres`) goes through the same `accrueRunGenres`, its row's matched
  recording the vote's, so the sync bot's daily `--enrich` and
  `--regenerate-genres` agree on the same rows; a set the work carried at load
  is still never touched) - while
  a later row of the run meeting a work an earlier row attested stamps its
  provenance too (`workState.runAttested`), so row ORDER changes nothing
  (`TestUserImportGenresDoNotDependOnRowOrder`). The ASIN-merge path still
  attests the recording only, so a merged row's ladder does not reach the work.
  `Summary.Credits` reports what a wave captured, and a run-level warning
  reports the role-qualified credits dropped for naming nobody identifiable. The artifact and the API deliberately do NOT surface credits
  yet - no schema_version bump - so the data accrues ahead of its readers.
  Remaining
  follow-ups tracked in the plan:
  surfacing genres in the player (three-repo seam), surfacing **credits** in the
  artifact/API/site (a later, separate change). The existing non-individual
  person records are classified with `kind` (CLAUDE.md, "person"); no importer
  infers it for a newly minted record.
  The libex parse layer STREAMS (`parseLibexStream`, over `streamLibexRows`,
  the one reader of the format, which libex-select calls with `keepRaw` for
  the row bytes it writes and the importer without, so its rows are decoded
  once): each row map is dropped once parsed, so the parse holds only the
  accepted rows' sourceBooks, their chapters typed (`sourceChapter`) and their
  genre strings interned. A non-object array element is a no-ASIN row in both
  tools. Relocation alone holds its rows, to sort them by their re-marshalled
  JSON before parsing (`parseLibexRelocation`). The run's peak is now planning's
  (catalogue + batch censuses, which read every accepted row by design, so a
  row that cannot apply is still evidence and is not dropped early).
  Measured over the 915k-row dump (`r5/full.ndjson`): the parse layer holds
  1.4GB against the 7.4GB the whole-file decode held (file + row maps +
  books); a full-dump `--recordings-only` dry run peaks at 9.9GB RSS (was
  13.4GB) and a create dry run at about 15.5GB (was 17.5-17.8GB), wall unchanged, reports
  byte-identical. The `split -l` workaround is withdrawn (it never saved the
  catalogue's share, and it shrinks the batch census each chunk is judged
  against).
  **The SERIES-COMPLETION SYNC BOT is the standing consumer of these modes**:
  `KodeStar/audiosilo-meta-sync`, a private sibling repository holding a daily
  service that reads libex's new-releases and coming-soon feeds, runs
  `libex-select --attach-editions` to keep only rows completing series this catalogue already
  holds, imports them with `metaimport libex --existing-series-only --attach-editions` (plus
  a `--recordings-only --copies-of` run attaching the other marketplaces' copies
  of catalogued recordings it proved by skuGroup, probed for before use, plus
  `--enrich` over the touched series' existing members; the flag drops any claim
  that would FOUND a series, so a kept row's second, uncatalogued series claim
  cannot add one - see the importer section), and opens ONE self-merging pull request per cycle -
  the one automation GOVERNANCE.md's "Series-completion bot" section lets
  auto-merge, under the bound and the ai-verify gate stated there and not
  restated here. That section's reported-ASIN lane reads metaserve's intake queue
  and selects with `libex-select --reported --attach-editions` instead, importing
  under the same flags plus `--intake` (`Options.Intake`: every stamp's ref is
  `intake:<ASIN>`, `IntakeRefPrefix`, which `sourceASIN` reads back for the refresh
  rules, so the lane's records are one query apart from the feeds', meta#2890; the
  bot passes it once its pin lists the flag) with no `--enrich`. Its code is that repository's, but its TOOLS are ours: it
  builds metaimport, metafmt and metacheck from a PINNED commit of this repo, so
  a CLI flag, a report shape or a selector rule changed here breaks it silently
  until the pin is bumped there - bumping it is part of making such a change.
- **Data quality (audit landed, PREVENTION landed, repairs next)**: `metaaudit`
  measured the seed's defects (4,596 near-duplicate work clusters, most of them
  retailer-decorated titles the bulk waves minted) and the prevention layer above
  closed the door on re-creating them - the intake gate, the importer's create
  guard and metacheck's advisory census (2,881 groups), all three over the one
  `titlerule.IdentityTitleKey`. Remaining: the REPAIR waves themselves (merges
  through `pkg/redirects`, whose tombstone table was built ahead of exactly this).
  A refused duplicate row is attached as a recording in exactly one case - its
  series claim names the position the matched work already fills
  (`--attach-editions`, internal/importer/attach.go); every other one stays
  refused, because a title match alone asserts "this IS that book" on the evidence
  the audit measured five merge vetoes for.
- **Serving at scale (pre-seed, landed)**: the measured serve/distribution fixes
  from the workspace's SCALE-RESEARCH.md (section D), all invisible at 9.5k works
  and real at 100k+. D1: the six covering indexes every request path was missing
  (guarded by `TestServeLookupsAreIndexed`), every membership list AND the search
  hit page batched through `cardsByID` (one implementation - `workCard` is a
  single-id call into it, so a card's composition rules exist once),
  `people/{id}`/`series/{id}` windowed additively with totals counted over the
  same join that produces the page, `works/latest` two-phase (series memberships
  for the candidates, full cards only for the winners), and the coverage
  browser's `?q=` moved off an unindexed `LIKE '%...%'` onto the FTS index (which
  widens it to narrators and series names and narrows it to word prefixes - the
  right trade, and stated that way everywhere it is described) plus
  a per-snapshot memo for the series-gap set. D2: release assets stream - the
  full refresh downloads, hashes and decompresses in ONE pass with no staged
  `.gz` - superseded cache files are pruned on every adopt and again after the
  swap grace (sparing every artifact still draining, not just the newest), and the
  patch path declines a base artifact over 1 GiB (the patch path and its release
  asset were removed altogether on 2026-11-20). D3: the image no
  longer bakes data - see the Dockerfile note above - and the cache volume is
  what makes that safe: a restart adopts the artifact it already holds after
  verifying it, and a boot that cannot reach GitHub serves it as stale rather
  than answering 503 with data on disk.
- **Phase 2**: characters and recaps (spoiler-tagged, position-keyed), the CC
  BY-SA layer, under the copyright rules in META-FEASIBILITY.md §7. The
  **schema + metacheck rules, the `metabuild`/`metaserve` wiring, and four
  fully-worked exemplar series have landed** (per-work characters/recaps
  members of the works-community family, `$defs/position`, the `$defs/license_content`
  share-alike enum, artifact schema_version 2 - plus the optional whole-book
  `in_short`/`ending` recap summaries in the `recap_summaries` table at
  schema_version 3, served as `recap_summary` - `GET /works/{id}` inline
  characters/recaps/recap_summary - see the data-model section above and
  the community repo's AUTHORING.md). **The DATA then moved out** (2026-08-21, the
  community-repo split): `data/works-community/` lives in
  `KodeStar/audiosilo-meta-community` and the release build composes the two
  checkouts, so everything above is unchanged from a consumer's side - same
  tables, same schema_version, same artifact. **The third member landed
  2026-08-24**: the spoiler-free `description` (schema, metacheck, the
  `work_descriptions` table at **artifact schema_version 6**,
  `workDetail.community_description`, the work page's meta description /
  intro paragraph / JSON-LD, the ABS facade's `description`, the island's
  above-the-fold intro) - the SEO campaign's missing content layer, and the
  one member with no issue form: it arrives by hand-authored PR or a generation
  wave. The DATA for it is the community repository's (this change ships the
  contract and the pipeline, and the tree here holds no descriptions).
  Still to come: the **site render**
  (in progress), the **player render** (the server `/meta` + frontend three-repo
  seam - Stage 2). The near-verbatim check landed as `metaextract ngram`
  (run locally against the source text, which never enters the repo - a
  CI-side check is impossible by design), and the extraction pipeline landed
  as Phase 3 (below).
- **Phase 3 (pipeline landed)**: the source -> characters/recaps extraction
  pipeline: `cmd/metaextract` (epub split + n-gram check) plus the documented
  agent process in **EXTRACTION.md** (AUTHORING.md's sibling: rolling fact pass ->
  notes-only synthesis -> adversarial spoiler audit), validated end-to-end on
  Killing Floor (Jack Reacher #1). The audio-only variant in
  **EXTRACTION-AUDIO.md** adds local, chapter-isolated ASR plus proper-noun
  verification and was validated on the 20-hour Silvers audiobook. Both documents
  now live in the community repo (stubs here); the tool did not move. Audio orchestration is documented rather than a
  `metaextract` subcommand. Source material and transcripts never enter the
  repo; only the derived CC BY-SA sidecars are committed. Possible follow-up:
  a friendlier packaged client (audiosilo-manager).
