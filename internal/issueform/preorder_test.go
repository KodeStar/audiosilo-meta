package issueform

import (
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/testpack"
)

// narratorlessRecording is a libex seed of existing-work catalogued as a
// PREORDER before its listing named a narrator: no narrators field, the
// importer's unknown-narrator-<year> id.
const narratorlessRecording = `{
  "asin": [{"asin": "B000000001", "region": "us"}],
  "id": "unknown-narrator-2021",
  "language": "en",
  "license": "CC0-1.0",
  "release_date": "2021",
  "runtime_min": 400,
  "sources": [{"type": "libex-import", "ref": "B000000001", "imported_at": "2020-07-01"}],
  "work": "existing-work"
}`

const narratorlessAddr = "works/ex/existing-work/recordings/unknown-narrator-2021.json"

func seedNarratorless(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := seedFiles()
	delete(files, "works/ex/existing-work/recordings/john-smith-2020.json")
	files[narratorlessAddr] = narratorlessRecording
	testpack.Seed(t, dir, files)
	return dir
}

// A takeover by ASIN of a recording that records NO narrators fills them from
// the submission (creating the new person), keeps the recording's id, and says
// so; an empty recorded list is no identity mismatch.
func TestTakeoverFillsTheNarratorsOfANarratorlessRecording(t *testing.T) {
	dir := seedNarratorless(t)
	res := Process(Options{DataDir: dir, Template: "add-recording",
		Body: addRecordingBody("existing-work", "Jane Voice", "US: B000000001", true)})
	if res.Status != StatusOK {
		t.Fatalf("status = %q, want ok; messages = %v", res.Status, res.Messages)
	}
	rec := readFile(t, dir, narratorlessAddr)
	if !strings.Contains(rec, "\"narrators\": [\n    \"jane-voice\"\n  ]") || !strings.Contains(rec, `"type": "user"`) {
		t.Errorf("the recording must take the submission's narrators and its attestation:\n%s", rec)
	}
	if !testpack.Exists(t, dir, "people/ja/jane-voice.json") {
		t.Error("the new narrator's person record was not written")
	}
	if !anyContains(res.Messages, "your narrators were recorded on it") || anyContains(res.Messages, "may be mistyped") {
		t.Errorf("messages = %v, want the narrator fill named and no mismatch", res.Messages)
	}
	if got := testpack.Recordings(t, dir, "existing-work"); len(got) != 1 || got[0] != "unknown-narrator-2021" {
		t.Errorf("recordings = %v, want the one recording under its own id", got)
	}
}

// A recorded narrator list is still identity: a submission naming others is a
// mismatch, and nothing is applied.
func TestTakeoverStillRefusesOtherNarratorsOfANarratedRecording(t *testing.T) {
	dir := seedTierTree(t) // the recording is narrated by John Smith
	res := Process(Options{DataDir: dir, Template: "add-recording",
		Body: addRecordingBody("existing-work", "Jane Voice", "US: B000000001", true)})
	if res.Status != StatusNeedsHuman || !anyContains(res.Messages, "narrators (Jane Voice; recorded John Smith)") {
		t.Fatalf("status = %q, want needs-human naming the narrators; messages = %v", res.Status, res.Messages)
	}
	if testpack.Exists(t, dir, "people/ja/jane-voice.json") {
		t.Error("a person was written for a refused submission")
	}
}

// The duplicate gate never reads a narrator-less recording as a duplicate by
// narrators: without its ASIN nothing says the submission is that production,
// so the narration is composed as its own and the preorder is left as it is.
func TestNarratorlessRecordingIsNoDuplicateByNarrators(t *testing.T) {
	dir := seedNarratorless(t)
	res := Process(Options{DataDir: dir, Template: "add-recording",
		Body: addRecordingBody("existing-work", "Jane Voice", "US: B222222222", true)})
	if res.Status != StatusOK {
		t.Fatalf("status = %q, want ok; messages = %v", res.Status, res.Messages)
	}
	if got := testpack.Recordings(t, dir, "existing-work"); len(got) != 2 {
		t.Errorf("recordings = %v, want the preorder and the new narration", got)
	}
	if rec := readFile(t, dir, narratorlessAddr); strings.Contains(rec, `"narrators"`) {
		t.Errorf("the preorder took narrators without its ASIN:\n%s", rec)
	}
}
