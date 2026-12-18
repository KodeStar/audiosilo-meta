package issueform

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeContentTypes is the offline stand-in for libex's content-type answer: a
// map from ASIN to the contentDeliveryType its record states ("" or absent:
// nothing stated). It records the ASINs asked, which is how "a duplicate spends
// no lookup" and the cap are pinned.
type fakeContentTypes struct {
	types map[string]string
	err   error
	asked []string
}

func (f *fakeContentTypes) ContentDeliveryType(_ context.Context, asin string) (string, error) {
	f.asked = append(f.asked, asin)
	if f.err != nil {
		return "", f.err
	}
	return f.types[asin], nil
}

// podcastASIN is meta#3582's ASIN, whose libex record states
// contentDeliveryType "PodcastEpisode" (and contentType "Podcast").
const podcastASIN = "B0HT7SRBDZ"

func addWorkWithASINs(asins string) string {
	return addWorkBody("Brand New Book", "Alice Author", "en", "Bob Reader", asins, "Audible product page", true)
}

// The meta#3582 shape: an add-work whose ASIN is a podcast episode is refused
// `invalid`, naming the ASIN and the type, and nothing is written.
func TestAddWorkRefusesAPodcastEpisode(t *testing.T) {
	dir := seedTree(t)
	lookup := &fakeContentTypes{types: map[string]string{podcastASIN: "PodcastEpisode"}}
	res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: " + podcastASIN), ContentTypes: lookup})
	if res.Status != StatusInvalid {
		t.Fatalf("status = %q, want invalid; messages = %v", res.Status, res.Messages)
	}
	msg := strings.Join(res.Messages, "\n")
	if !strings.Contains(msg, "ASIN "+podcastASIN+" is listed on Audible as a PodcastEpisode, not an audiobook") {
		t.Errorf("messages do not name the ASIN and its type: %v", res.Messages)
	}
	if len(res.Files) != 0 || recordExists(t, dir, "works/br/brand-new-book/work.json") {
		t.Errorf("a refused submission wrote records: files %v", res.Files)
	}
}

// A book composes: both book types, and an ASIN whose record states no type
// (or that libex does not hold), since a book is never refused on missing
// evidence.
func TestAddWorkPassesABookOrAnUnstatedType(t *testing.T) {
	for _, tc := range []struct{ name, stated string }{
		{"single-part book", "SinglePartBook"},
		{"multi-part book", "MultiPartBook"},
		{"no type stated", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := seedTree(t)
			lookup := &fakeContentTypes{types: map[string]string{"B111111111": tc.stated}}
			res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: B111111111"), ContentTypes: lookup})
			if res.Status != StatusOK {
				t.Fatalf("status = %q, messages = %v", res.Status, res.Messages)
			}
			if len(lookup.asked) != 1 || lookup.asked[0] != "B111111111" {
				t.Errorf("asked %v, want the one submitted ASIN", lookup.asked)
			}
			work := readFile(t, dir, "works/br/brand-new-book/work.json")
			if strings.Contains(work, "PartBook") || strings.Contains(work, "contentDeliveryType") {
				t.Errorf("the content type was written to the record:\n%s", work)
			}
		})
	}
}

// Any submitted ASIN with a stated non-book type refuses, not only the first;
// the same ASIN in two marketplaces is asked once.
func TestAddWorkRefusesWhenAnyASINIsNotABook(t *testing.T) {
	dir := seedTree(t)
	lookup := &fakeContentTypes{types: map[string]string{
		"B111111111": "SinglePartBook",
		podcastASIN:  "PodcastEpisode",
	}}
	body := addWorkWithASINs("US: B111111111\nUK: B111111111\nCA: " + podcastASIN)
	res := Process(Options{DataDir: dir, Template: "add-work", Body: body, ContentTypes: lookup})
	if res.Status != StatusInvalid || !strings.Contains(strings.Join(res.Messages, "\n"), podcastASIN) {
		t.Fatalf("status = %q, messages = %v; want invalid naming %s", res.Status, res.Messages, podcastASIN)
	}
	if got := strings.Join(lookup.asked, ","); got != "B111111111,"+podcastASIN {
		t.Errorf("asked %s, want each distinct ASIN once", got)
	}
}

// The lookup is best-effort: an outage leaves the verdict as it was, and with
// no lookup configured (every caller before this rule) nothing changes.
func TestAddWorkContentCheckIsBestEffort(t *testing.T) {
	dir := seedTree(t)
	lookup := &fakeContentTypes{err: errors.New("libex: 503")}
	res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: " + podcastASIN), ContentTypes: lookup})
	if res.Status != StatusOK {
		t.Fatalf("a lookup error changed the verdict: status = %q, messages = %v", res.Status, res.Messages)
	}

	dir = seedTree(t)
	res = Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: " + podcastASIN)})
	if res.Status != StatusOK {
		t.Fatalf("with no lookup: status = %q, messages = %v", res.Status, res.Messages)
	}
}

// A duplicate is judged before the lookup, so it spends none.
func TestAddWorkDuplicateSpendsNoLookup(t *testing.T) {
	dir := seedTree(t)
	lookup := &fakeContentTypes{types: map[string]string{"B000000001": "PodcastEpisode"}}
	res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: B000000001"), ContentTypes: lookup})
	if res.Status != StatusDuplicate {
		t.Fatalf("status = %q, want duplicate; messages = %v", res.Status, res.Messages)
	}
	if len(lookup.asked) != 0 {
		t.Errorf("a duplicate asked libex about %v", lookup.asked)
	}
}

// The cap bounds the lookups one submission spends.
func TestAddWorkContentCheckIsCapped(t *testing.T) {
	var lines []string
	types := map[string]string{}
	for i := range contentTypeLookupCap + 2 {
		asin := "B1111111" + string(rune('A'+i/26)) + string(rune('A'+i%26))
		lines = append(lines, "US: "+asin)
		types[asin] = "SinglePartBook"
	}
	dir := seedTree(t)
	lookup := &fakeContentTypes{types: types}
	res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs(strings.Join(lines, "\n")), ContentTypes: lookup})
	if res.Status != StatusOK {
		t.Fatalf("status = %q, messages = %v", res.Status, res.Messages)
	}
	if len(lookup.asked) != contentTypeLookupCap {
		t.Errorf("asked %d ASINs, want the cap %d", len(lookup.asked), contentTypeLookupCap)
	}
}

// Add a recording asks the same question: a podcast episode is no more a
// recording of a work than it is a work.
func TestAddRecordingRefusesAPodcastEpisode(t *testing.T) {
	dir := seedTree(t)
	lookup := &fakeContentTypes{types: map[string]string{podcastASIN: "PodcastEpisode"}}
	body := addRecordingBody("https://meta.audiosilo.app/work?id=existing-work", "New Voice", "US: "+podcastASIN, true)
	res := Process(Options{DataDir: dir, Template: "add-recording", Body: body, ContentTypes: lookup})
	if res.Status != StatusInvalid || !strings.Contains(strings.Join(res.Messages, "\n"), podcastASIN) {
		t.Fatalf("status = %q, messages = %v; want invalid naming %s", res.Status, res.Messages, podcastASIN)
	}
	if len(res.Files) != 0 {
		t.Errorf("a refused recording wrote %v", res.Files)
	}
}

// The type is quoted in a comment on the contributor's issue, so a value that
// is not shaped like a content type is described rather than echoed, and the
// article follows the type.
func TestNonBookMessageQuotesOnlyATypeShapedValue(t *testing.T) {
	for _, tc := range []struct{ stated, want, notWant string }{
		{"Issue", "listed on Audible as an Issue,", ""},
		{"<img src=x> @everyone", "listed on Audible as a non-book product,", "@everyone"},
	} {
		dir := seedTree(t)
		lookup := &fakeContentTypes{types: map[string]string{podcastASIN: tc.stated}}
		res := Process(Options{DataDir: dir, Template: "add-work", Body: addWorkWithASINs("US: " + podcastASIN), ContentTypes: lookup})
		msg := strings.Join(res.Messages, "\n")
		if res.Status != StatusInvalid || !strings.Contains(msg, tc.want) {
			t.Errorf("stated %q: status = %q, messages = %v; want %q", tc.stated, res.Status, res.Messages, tc.want)
		}
		if tc.notWant != "" && strings.Contains(msg, tc.notWant) {
			t.Errorf("stated %q was echoed: %v", tc.stated, res.Messages)
		}
	}
}
