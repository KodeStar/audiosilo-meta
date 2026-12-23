// Command metapersondesc handles people's descriptions: it lists the people who
// have none, and applies a reviewed batch of written ones. PEOPLE-DESCRIPTIONS.md
// is the rule for what a description says and the whole process (list, gather,
// write, read, apply).
//
//	metapersondesc list --out pages.json                      # people with a portrait and no description
//	metapersondesc list --all --out pages.json                # everyone without one
//	metapersondesc apply --from out --dry-run                 # what applying a directory would change
//	metapersondesc apply --from out --limit-people 100        # the next batch, about one pull request
//
// list writes the pages.json skeleton scripts/people-descriptions reads: a person's
// id, name and (when the record states one) Wikidata id. apply reads the
// <id>.json files those scripts write, sets the description of each person that has
// none (--replace: also of one that has) and adds the page its facts came from to
// the record's sources. It creates no record and is idempotent. The logic is in
// internal/persondesc; this is flag wiring.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/atomicfile"
	"github.com/kodestar/audiosilo-meta/internal/persondesc"
	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout)) }

const usage = `usage:
  metapersondesc list  [--data data] [--profile p] [--all] [--out pages.json]
  metapersondesc apply --from <dir> [--data data] [--profile p] [--limit-people N] [--replace] [--date YYYY-MM-DD] [--dry-run]
`

func run(args []string, stdout io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "list":
		return runList(args[1:], stdout)
	case "apply":
		return runApply(args[1:], stdout)
	case "-h", "--help", "help":
		fmt.Fprint(os.Stderr, usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "metapersondesc: unknown command %q\n%s", args[0], usage)
	return 2
}

// flags is the flag set both commands start from.
type flags struct {
	*flag.FlagSet
	data, profileName *string
}

func newFlags(name string) flags {
	fs := flag.NewFlagSet("metapersondesc "+name, flag.ContinueOnError)
	return flags{
		FlagSet:     fs,
		data:        fs.String("data", "data", "path to the data directory"),
		profileName: fs.String("profile", pack.ProfileCore.String(), pack.ProfileFlagUsage),
	}
}

// parse parses args and the profile. done reports that the command ends here, with
// code: a usage error, or -h (which is a successful outcome).
func (f flags) parse(args []string) (profile pack.Profile, code int, done bool) {
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return profile, 0, true
		}
		return profile, 2, true
	}
	if f.NArg() > 0 {
		return profile, usageError("unexpected argument %q", f.Arg(0)), true
	}
	profile, err := pack.ParseProfile(*f.profileName)
	if err != nil {
		return profile, usageError("%v", err), true
	}
	return profile, 0, false
}

func usageError(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "metapersondesc: "+format+"\n", args...)
	return 2
}

func failed(err error) int {
	if errors.Is(err, pack.ErrLegacyLayout) {
		err = fmt.Errorf("%w (metapersondesc reads and writes the pack layout only)", err)
	}
	fmt.Fprintln(os.Stderr, "metapersondesc:", err)
	return 1
}

func runList(args []string, stdout io.Writer) int {
	fs := newFlags("list")
	all := fs.Bool("all", false, "list everyone without a description, not only people with a portrait")
	out := fs.String("out", "", "write the list to this file instead of standard output")
	profile, code, done := fs.parse(args)
	if done {
		return code
	}
	pages, err := persondesc.List(*fs.data, profile, *all)
	if err != nil {
		return failed(err)
	}
	// Indented, because a maintainer adds each person's pages to it by hand.
	var list bytes.Buffer
	enc := json.NewEncoder(&list)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(pages); err != nil {
		return failed(err)
	}
	if *out == "" {
		if _, err := list.WriteTo(stdout); err != nil {
			return failed(err)
		}
		return 0
	}
	f, err := atomicfile.Stage(*out)
	if err != nil {
		return failed(err)
	}
	f.Write(list.Bytes())
	if err := atomicfile.CommitInOrder(f); err != nil {
		return failed(err)
	}
	_, _ = fmt.Fprintf(stdout, "metapersondesc: listed %d people without a description in %s\n", len(pages), *out)
	return 0
}

func runApply(args []string, stdout io.Writer) int {
	fs := newFlags("apply")
	from := fs.String("from", "", "the directory of <id>.json files to apply (required)")
	limit := fs.Int("limit-people", 0, "change at most this many people in one run (0 = no cap)")
	replace := fs.Bool("replace", false, "also overwrite a description a person already has")
	date := fs.String("date", "", "the added source's imported_at, YYYY-MM-DD (default today, UTC)")
	dryRun := fs.Bool("dry-run", false, "report what would change without writing anything")
	profile, code, done := fs.parse(args)
	if done {
		return code
	}
	if *from == "" {
		return usageError("--from is required")
	}
	if *limit < 0 {
		return usageError("--limit-people must not be negative")
	}
	if *date != "" {
		if _, err := time.Parse(time.DateOnly, *date); err != nil {
			return usageError("--date %q must be YYYY-MM-DD", *date)
		}
	}
	sum, err := persondesc.Apply(persondesc.Options{
		DataDir: *fs.data, Profile: profile, From: *from, Date: *date,
		Replace: *replace, LimitPeople: *limit, DryRun: *dryRun,
	})
	if err != nil {
		return failed(err)
	}
	printSummary(stdout, sum, *dryRun)
	return 0
}

func printSummary(w io.Writer, sum persondesc.Summary, dryRun bool) {
	verb := "described"
	if dryRun {
		verb = "would describe"
	}
	_, _ = fmt.Fprintf(w, "metapersondesc: %s %d people (%d replaced); %d already described, %d with no text written, %d skipped\n",
		verb, len(sum.Changed), sum.Replaced, sum.Held, sum.NotWritten, len(sum.Skipped))
	for _, s := range sum.Skipped {
		_, _ = fmt.Fprintf(w, "  skipped %s: %s\n", s.ID, s.Reason)
	}
	if sum.Limited {
		_, _ = fmt.Fprintln(w, "  stopped at --limit-people with texts left; run again for the next batch")
	}
	for _, f := range sum.Files {
		_, _ = fmt.Fprintln(w, "  wrote", f)
	}
}
