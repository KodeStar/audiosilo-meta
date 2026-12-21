package check

import (
	"time"

	"github.com/kodestar/audiosilo-meta/pkg/model"
)

// releasedNoNarratorsMarker is the released-without-narrators advisory's marker
// (advisoryMarkers).
const releasedNoNarratorsMarker = "only a preorder may state no narrators"

// checkReleasedWithoutNarrators lists every recording that states no narrators
// and is not a PREORDER on now's UTC day: its release date is on or before that
// day (model.ReleasedAfter, the importer's own preorder rule, at the date's own
// precision), or it states none.
//
// The schema lets a recording omit its narrators so a preorder can be catalogued
// before its listing names the cast (internal/importer's preorder.go). Once the
// release comes the listing normally names them and a fill writes them
// (enrichment, libex-fill, the sync bot's refresh); one that is still empty is
// what this lists. It is an ADVISORY, never a problem, and that is the point:
// the condition arises from the passage of time alone, with no write, so a
// failing rule would turn a green tree red overnight and block every writer -
// the fill tools that would fix it included. The writers hold the line
// themselves: none writes a released recording without narrators.
//
// The day is not in the message, so an advisory's key (AdvisoryKey) is stable
// from one day to the next.
func checkReleasedWithoutNarrators(recs []recordWithPath, now func() time.Time, warn addFunc) {
	if now == nil {
		now = time.Now
	}
	day := now().UTC().Format(time.DateOnly)
	for _, r := range recs {
		if len(r.rec.Narrators) > 0 || model.ReleasedAfter(r.rec.ReleaseDate, day) {
			continue
		}
		when := "it states no release date"
		if r.rec.ReleaseDate != "" {
			when = "its release date " + r.rec.ReleaseDate + " has come"
		}
		warn(r.path, "recording %q states no narrators and %s: %s; a listing naming them fills them",
			r.rec.ID, when, releasedNoNarratorsMarker)
	}
}
