// Command metaissue turns a GitHub issue-form submission into canonical data-
// tree records (or a single-field correction, or a placed community sidecar),
// deduplicating against the existing catalog. It is the tool CONTRIBUTING.md
// promises: the bridge from an issue form to a validated bot pull request.
//
// Usage:
//
//	metaissue (--template <id> | --labels <json-array>) --body <file|-> [--data data] [--date YYYY-MM-DD]
//	          [--profile all|core|community] [--works-db meta.sqlite] [--series-lookup]
//	          [--content-check]
//
// --template is the issue-form template id (add-work, add-recording,
// correct-data, correction-batch, characters, recaps, import; a leading "data:" is accepted so a
// routing label can be passed verbatim). --labels is the JSON array of the
// issue's label names (github.event.issue.labels.*.name); the routing template
// is derived from its data:<template> label, so the intake workflow does not
// re-implement the routing allowlist. When both are given, --labels wins.
// --body reads the rendered issue-form markdown from a file, or from stdin when
// "-".
//
// --profile is the TREE PROFILE of --data (pack.Profile): which families that
// root holds. It defaults to "all" - one tree holding the whole database, which
// is this repository - and the community repository, holding works-community
// alone, runs "community". Under a profile a form's families are not in, the
// verdict is needs-human naming the repository the form belongs on.
//
// --works-db is the path to a built meta.sqlite release artifact. It answers the
// one question a root without the works family cannot - is this sidecar's entry
// key a live core work slug - and is REQUIRED for a community-profile sidecar
// run: the bot never composes a key it could not verify. Passing it alongside a
// profile that holds the works family is a usage error, because the tree itself
// is the better answer and two sources would be a staler second opinion.
//
// --series-lookup applies to an IMPORT submission only. A library export names
// the series a file is tagged with and very often no part number, so the work
// is left out of its series with a warning; the flag lets the importer look the
// row's ASIN up on the live libex service and use the position when libex names
// the SAME series. It is off by default because it reaches the network, and
// best-effort when on - a libex outage leaves the warnings exactly as they were.
// --series-lookup-limit caps the lookups per submission.
//
// --content-check applies to the two ADD forms (add-work, add-recording): each
// submitted ASIN is looked up on the live libex service, and one whose listing
// states a content type other than a book (a podcast episode, a periodical
// issue) refuses the submission as invalid. A listing stating no type, an ASIN
// libex does not hold and a libex outage all leave the verdict unchanged.
//
// It writes a machine-readable JSON result to stdout so the intake workflow can
// branch on it:
//
//	{"status":"ok"|"duplicate"|"needs-human"|"invalid","files":[...],"messages":[...]}
//
// A correction-batch verdict adds "changes" (one outcome per change) and, on an
// ok verdict that left some for a maintainer, "needs_human" (the remainder the
// workflow comments on the issue).
//
// SECURITY: the issue body and any attachment are untrusted data. Nothing in a
// submission is executed; attachments are fetched HTTPS-only from GitHub's
// user-attachment hosts with a size cap. The CLI exits 0 whenever it produced a
// result (any status) and only non-zero on a usage/IO error, so the workflow
// always gets a JSON verdict to act on.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"

	"github.com/kodestar/audiosilo-meta/internal/importer"
	"github.com/kodestar/audiosilo-meta/internal/issueform"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

var dateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func main() {
	data := flag.String("data", "data", "path to the data directory")
	template := flag.String("template", "", "issue-form template id (add-work, add-recording, correct-data, correction-batch, characters, recaps, import)")
	labelsJSON := flag.String("labels", "", "JSON array of the issue's label names; the routing template is derived from its data:<template> label (overrides --template)")
	bodyPath := flag.String("body", "-", "path to the rendered issue-form body, or - for stdin")
	date := flag.String("date", "", "imported_at stamp (YYYY-MM-DD); defaults to today (UTC)")
	profileName := flag.String("profile", string(pack.ProfileAll), pack.ProfileFlagUsage)
	worksDB := flag.String("works-db", "", "path to a built meta.sqlite release artifact, used to verify a sidecar's work slug against the core catalogue (required under --profile community)")
	seriesLookup := flag.Bool("series-lookup", false, "on an import submission, fill a series position the export did not state by looking the row's ASIN up on the live libex service")
	seriesLookupLimit := flag.Int("series-lookup-limit", 0, "cap those lookups per submission, counting only the rows that need one (0 = the default cap)")
	contentCheck := flag.Bool("content-check", false, "on an add-work or add-recording submission, refuse an ASIN whose live libex listing is not a book (a podcast episode, a periodical issue)")
	libexBase := flag.String("libex", importer.LibexBase, "libex base URL for --series-lookup and --content-check")
	flag.Parse()

	if *date != "" && !dateRE.MatchString(*date) {
		fmt.Fprintf(os.Stderr, "metaissue: --date %q must be YYYY-MM-DD\n", *date)
		os.Exit(2)
	}

	profile, err := pack.ParseProfile(*profileName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "metaissue:", err)
		os.Exit(2)
	}
	// A usage error rather than a silently ignored flag: the artifact stands in
	// for a works family this root does not hold, so naming one for a root that
	// does is a mistake about which tree is being processed.
	if *worksDB != "" && profile.Has(pack.FamilyWorks) {
		fmt.Fprintf(os.Stderr, "metaissue: --works-db is for a data root without the works family; --profile %s holds it, and the tree is the answer\n", profile)
		os.Exit(2)
	}

	tmpl := *template
	if *labelsJSON != "" {
		labels, err := parseLabels(*labelsJSON)
		if err != nil {
			fmt.Fprintln(os.Stderr, "metaissue:", err)
			os.Exit(2)
		}
		// Derive the routing template from the issue's labels. An absent routing
		// label is a data error, not a usage error: emit an invalid verdict (exit
		// 0) so the intake workflow comments it back instead of ending silently.
		tmpl = issueform.TemplateFromLabels(labels)
		if tmpl == "" {
			emitResult(issueform.Result{
				Status:   issueform.StatusInvalid,
				Messages: []string{"no data-routing template label on the issue (expected a data:<template> label such as data:add-work)"},
			})
			return
		}
	}
	if tmpl == "" {
		fmt.Fprintln(os.Stderr, "metaissue: --template or --labels is required")
		os.Exit(2)
	}

	body, err := readBody(*bodyPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "metaissue:", err)
		os.Exit(2)
	}

	opts := issueform.Options{
		DataDir:  *data,
		Profile:  profile,
		WorksDB:  *worksDB,
		Template: tmpl,
		Body:     body,
		Date:     *date,
	}
	// Built here rather than inside issueform so the network client is the CLI's
	// decision and the library keeps taking an interface (a test passes a map).
	// The series lookup reaches the IMPORT template alone and the content check
	// the two add forms alone, so one client serves both.
	if *seriesLookup || *contentCheck {
		client := importer.NewLibexClient()
		client.BaseURL = *libexBase
		if *seriesLookup {
			opts.SeriesLookup = client
			opts.SeriesLookupLimit = *seriesLookupLimit
		}
		if *contentCheck {
			opts.ContentTypes = client
		}
	}

	emitResult(issueform.Process(opts))
}

// parseLabels decodes the --labels JSON array of issue label names.
func parseLabels(s string) ([]string, error) {
	var labels []string
	if err := json.Unmarshal([]byte(s), &labels); err != nil {
		return nil, fmt.Errorf("parse --labels JSON array: %w", err)
	}
	return labels, nil
}

// emitResult writes the JSON verdict to stdout. A write failure is the only
// non-zero exit from here; every processing outcome is a status in the JSON.
func emitResult(r issueform.Result) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		fmt.Fprintln(os.Stderr, "metaissue: encode result:", err)
		os.Exit(1)
	}
}

func readBody(pathArg string) (string, error) {
	if pathArg == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(pathArg)
	if err != nil {
		return "", fmt.Errorf("read body: %w", err)
	}
	return string(data), nil
}
