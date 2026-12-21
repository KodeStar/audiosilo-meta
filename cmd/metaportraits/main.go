// Command metaportraits applies fanart.tv's people-portrait feed to the people
// family: an approved portrait sets the person's `portraits.<style>` URL, a
// removed or rejected one deletes it. It writes nothing else, creates no record
// (an id this catalogue does not hold is skipped and reported) and is idempotent.
//
//	metaportraits --state portraits-state.json --limit-people 100   # the next batch, about one pull request
//	metaportraits --since 1766188800 --dry-run                     # what a batch from a date would change
//	metaportraits --from-file feed.json                            # a saved feed response, offline
//
// The feed is GET <base>/v3/people/latest?date=<unix>[&cursor=], authenticated
// with the Api-Key header from $FANART_API_KEY. --state holds where the next run
// starts (the date and cursor; written only after a successful, non-dry run, so it
// never runs ahead of the data); --since overrides it. --limit-people caps how many
// people one run changes, so a batch is a reviewable pull request. The logic is in
// internal/portraits; this is flag wiring.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/kodestar/audiosilo-meta/internal/portraits"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("metaportraits", flag.ContinueOnError)
	data := fs.String("data", "data", "path to the data directory")
	profileName := fs.String("profile", pack.ProfileCore.String(), pack.ProfileFlagUsage)
	fromFile := fs.String("from-file", "", "read one saved feed response instead of fetching the feed (no --state)")
	since := fs.Int64("since", 0, "read the feed from this unix time (overrides --state; 0 = the whole feed)")
	statePath := fs.String("state", "", "a JSON file holding where the next run starts; read, and written after a successful run")
	limit := fs.Int("limit-people", 0, "change at most this many people in one run (0 = no cap)")
	dryRun := fs.Bool("dry-run", false, "report what would change without writing anything")
	base := fs.String("base", portraits.DefaultFeedBase, "the fanart.tv webservice base URL")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0 // -h/--help is a successful outcome, not a usage error
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "metaportraits: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	profile, err := pack.ParseProfile(*profileName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "metaportraits:", err)
		return 2
	}
	if *limit < 0 {
		fmt.Fprintln(os.Stderr, "metaportraits: --limit-people must not be negative")
		return 2
	}
	if *since < 0 {
		fmt.Fprintln(os.Stderr, "metaportraits: --since must not be negative")
		return 2
	}
	// --since 0 is the feed's full sync, so whether it was GIVEN is the question,
	// not whether it is non-zero.
	sinceSet := false
	fs.Visit(func(f *flag.Flag) { sinceSet = sinceSet || f.Name == "since" })

	var src portraits.Source
	var start portraits.State
	if *fromFile != "" {
		if *statePath != "" {
			fmt.Fprintln(os.Stderr, "metaportraits: --from-file is one saved page, so it neither reads nor writes --state")
			return 2
		}
		fsrc, err := portraits.ReadFile(*fromFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "metaportraits:", err)
			return 1
		}
		src = fsrc
	} else {
		key := os.Getenv("FANART_API_KEY")
		if key == "" {
			fmt.Fprintln(os.Stderr, "metaportraits: FANART_API_KEY is not set (or pass --from-file)")
			return 2
		}
		src = portraits.Feed{Base: *base, APIKey: key}
		if *statePath != "" {
			start, err = portraits.ReadState(*statePath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "metaportraits:", err)
				return 1
			}
		}
		if sinceSet {
			start = portraits.State{Date: *since}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	sum, next, err := portraits.Run(ctx, src, start, portraits.Options{
		DataDir: *data, Profile: profile, DryRun: *dryRun, LimitPeople: *limit,
	})
	if err != nil {
		if errors.Is(err, pack.ErrLegacyLayout) {
			err = fmt.Errorf("%w (metaportraits writes the pack layout only)", err)
		}
		fmt.Fprintln(os.Stderr, "metaportraits:", err)
		return 1
	}
	printSummary(sum, next, *dryRun)
	if *statePath != "" && !*dryRun {
		if err := portraits.WriteState(*statePath, next); err != nil {
			fmt.Fprintln(os.Stderr, "metaportraits: write state:", err)
			return 1
		}
	}
	return 0
}

func printSummary(sum portraits.Summary, next portraits.State, dryRun bool) {
	verb := "changed"
	if dryRun {
		verb = "would change"
	}
	fmt.Printf("metaportraits: %s %d people (%d styles set, %d styles removed) from %d feed rows; %d rows skipped\n",
		verb, len(sum.PeopleChanged), sum.StylesSet, sum.StylesRemoved, sum.Rows, len(sum.Skipped))
	for _, s := range sum.Skipped {
		fmt.Printf("  skipped %s (%q, %s): %s\n", s.ID, s.Name, s.Style, s.Reason)
	}
	if sum.Limited {
		fmt.Println("  stopped at --limit-people with feed rows left; the next run resumes there")
	}
	if next.Cursor != "" {
		fmt.Printf("  next run starts at date %d, cursor %s\n", next.Date, next.Cursor)
	} else {
		fmt.Printf("  next run starts at date %d\n", next.Date)
	}
	for _, f := range sum.Files {
		fmt.Println("  wrote", f)
	}
}
