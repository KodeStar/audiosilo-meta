package check

import (
	"strings"
	"testing"
	"time"

	"github.com/kodestar/audiosilo-meta/pkg/pack"
)

// narratorlessTree is the valid pack tree with rec-one replaced by a recording
// stating no narrators (the field ABSENT) and the given release date ("" for
// none).
func narratorlessTree(t *testing.T, release string) string {
	t.Helper()
	rec := strings.Replace(pkRecOne, `"narrators":["narrator-one"],`, "", 1)
	if release != "" {
		rec = strings.Replace(rec, `"language":"en"`, `"language":"en","release_date":"`+release+`"`, 1)
	}
	files := packValid()
	files["works/0/0.json"] = packOf(map[string]string{"book-one": composite(pkWorkOne, map[string]string{"rec-one": rec})})
	return mustWrite(t, files)
}

func loadOn(dir, day string) Result {
	now, _ := time.Parse(time.DateOnly, day)
	return LoadProfileWith(dir, pack.ProfileAll, LoadOptions{Now: func() time.Time { return now }})
}

func narratorAdvisories(res Result) []Problem {
	var out []Problem
	for _, w := range res.Warnings {
		if AdvisoryClass(w) == AdvisoryReleasedNoNarrators {
			out = append(out, w)
		}
	}
	return out
}

// The schema admits a recording with its narrators ABSENT (a preorder whose
// listing names none yet) and refuses one stating an empty list.
func TestNarratorsMayBeAbsentButNeverEmpty(t *testing.T) {
	if res := loadOn(narratorlessTree(t, "2027-03-16"), "2026-12-21"); !res.OK() {
		t.Errorf("an absent narrators field was refused: %v", res.Problems)
	}
	files := packValid()
	files["works/0/0.json"] = packOf(map[string]string{"book-one": composite(pkWorkOne, map[string]string{
		"rec-one": strings.Replace(pkRecOne, `"narrators":["narrator-one"],`, `"narrators":[],`, 1),
	})})
	if res := Load(mustWrite(t, files)); res.OK() {
		t.Error("an empty narrators list was accepted")
	}
}

// A recording with no narrators is an ADVISORY once its release has come (or it
// states no release date), never while it is a preorder on the clock's UTC day,
// and never a problem: the load stays OK whatever the clock says.
func TestReleasedWithoutNarratorsIsAnAdvisory(t *testing.T) {
	for _, tc := range []struct {
		release, day string
		want         bool
	}{
		{"2027-03-16", "2026-12-21", false}, // a preorder: allowed
		{"2027-03-16", "2027-03-15", false},
		{"2027-03-16", "2027-03-16", true}, // released on the day
		{"2027-03-16", "2027-04-01", true},
		{"2027", "2026-12-21", false}, // read at the date's own precision
		{"2026", "2026-12-21", true},
		{"", "2026-12-21", true}, // no release date: no preorder
	} {
		res := loadOn(narratorlessTree(t, tc.release), tc.day)
		if !res.OK() {
			t.Errorf("release %q on %s: problems %v, want none (an advisory never fails a load)", tc.release, tc.day, res.Problems)
		}
		got := narratorAdvisories(res)
		if (len(got) == 1) != tc.want || len(got) > 1 {
			t.Errorf("release %q on %s: advisories %v, want listed=%v", tc.release, tc.day, got, tc.want)
		}
		if len(got) == 1 && (!strings.Contains(got[0].Msg, `"rec-one"`) || (tc.day != tc.release && strings.Contains(got[0].Msg, tc.day))) {
			t.Errorf("advisory %q: want it to name the recording and not the day (a stable key)", got[0].Msg)
		}
	}
	// A narrated recording is never listed, released or not.
	files := packValid()
	if got := narratorAdvisories(loadOn(mustWrite(t, files), "2030-01-01")); len(got) != 0 {
		t.Errorf("a narrated recording was listed: %v", got)
	}
	if !strings.Contains(AdvisoryCensus(narratorAdvisories(loadOn(narratorlessTree(t, "2020-01-01"), "2026-12-21"))),
		"1 released recordings without narrators") {
		t.Error("the census line does not count the class")
	}
}
