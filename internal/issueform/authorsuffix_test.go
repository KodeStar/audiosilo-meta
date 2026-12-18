package issueform

import (
	"strings"
	"testing"
)

// A store's page title pasted whole ("<title> | <author>") is composed under the
// book's own title, and the slug follows it: the live case that parked an intake PR.
func TestAddWorkStripsAnAuthorSuffix(t *testing.T) {
	dir := dupSeedTree(t)
	res := processAddWork(t, dir, dupWorkBody(
		"Scramble For The Skies: The 2nd Space Race | Namrata Goswami", "Namrata Goswami", "Luke Daniels", "", ""))

	if res.Status != StatusOK {
		t.Fatalf("status = %q, want ok; messages = %v", res.Status, res.Messages)
	}
	if recordExists(t, dir, "works/sc/scramble-for-the-skies-the-2nd-space-race-namrata-goswami/work.json") {
		t.Error("the work was composed under the author-suffixed slug")
	}
	work := readFile(t, dir, "works/sc/scramble-for-the-skies-the-2nd-space-race/work.json")
	if !strings.Contains(work, `"title": "Scramble For The Skies: The 2nd Space Race"`) {
		t.Errorf("the author suffix was not stripped from the title:\n%s", work)
	}
	if !anyContains(res.Messages, "ends in its author's name") {
		t.Errorf("the verdict must say what was removed: %v", res.Messages)
	}
}

// A pipe followed by anyone but a submitted author is part of the title.
func TestAddWorkKeepsAPipeThatIsNotAnAuthor(t *testing.T) {
	dir := dupSeedTree(t)
	res := processAddWork(t, dir, dupWorkBody(
		"Virtues of the Sons | Sins of the Fathers", "Andy Smillie", "Luke Daniels", "", ""))

	if res.Status != StatusOK {
		t.Fatalf("status = %q, want ok; messages = %v", res.Status, res.Messages)
	}
	work := readFile(t, dir, "works/vi/virtues-of-the-sons-sins-of-the-fathers/work.json")
	if !strings.Contains(work, `"title": "Virtues of the Sons | Sins of the Fathers"`) {
		t.Errorf("a legitimate pipe was stripped from the title:\n%s", work)
	}
	if anyContains(res.Messages, "ends in its author's name") {
		t.Errorf("nothing was stripped, so nothing may be reported: %v", res.Messages)
	}
}

// The takeover reads the title as addWork does: the record's own title with its
// author appended is not a differing title.
func TestAddWorkASINTakeoverReadsTheTitleWithoutTheAuthorSuffix(t *testing.T) {
	for _, tc := range []struct {
		title    string
		differs  bool
		scenario string
	}{
		{"Existing Work | Jane Doe", false, "the author's name"},
		{"Existing Work | John Smith", true, "the narrator's name"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			dir := seedTierTree(t)
			body := addWorkBody(tc.title, "Jane Doe", "en-gb", "John Smith", "US: B000000001", "my own copy", true)
			body = setField(t, body, fRecRuntime, "410")
			res := Process(Options{DataDir: dir, Template: "add-work", Body: body})
			if res.Status != StatusOK {
				t.Fatalf("status = %q, want ok; messages = %v", res.Status, res.Messages)
			}
			if got := anyContains(res.Messages, "your Title differs from the record's"); got != tc.differs {
				t.Errorf("title-differs note = %v, want %v: %v", got, tc.differs, res.Messages)
			}
		})
	}
}
