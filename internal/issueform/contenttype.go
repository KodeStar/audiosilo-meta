package issueform

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/importer"
)

// contenttype.go refuses an add form whose ASIN is not a book. Audible sells
// podcast episodes and periodical issues under ordinary ASINs, and a contributor
// who pastes one into Add a work gets every field the form asks for filled in -
// title, author, narrator, runtime - so nothing else in the compose notices
// (meta#3582: B0HT7SRBDZ, a PodcastEpisode). libex's record states the listing's
// content type, and the sync bot's reported-ASIN lane already keeps only a book
// by it (GOVERNANCE.md); this is the same rule on the intake.
//
// The type is read for the decision alone and never written to a record
// (LICENSING.md: a retailer's classification is not a fact about the book).

// ContentTypeLookup answers what kind of product an ASIN is, as libex's record
// states it (importer.LibexClient implements it). "" with no error means
// nothing is stated, which never refuses: a book is not turned away on missing
// evidence.
type ContentTypeLookup interface {
	ContentDeliveryType(ctx context.Context, asin string) (string, error)
}

// contentTypeLookupCap bounds the lookups one submission may spend. An add form
// carries one ASIN per marketplace, so real submissions sit far below it; it
// keeps a form pasted full of ASINs from holding the intake job on somebody
// else's free service.
const contentTypeLookupCap = 10

// contentTypeLookupBudget bounds the whole check, so a slow libex costs a
// submission this long at most and leaves the verdict as it would have been.
const contentTypeLookupBudget = 2 * time.Minute

// deliveryTypeRE is the shape a contentDeliveryType has (PodcastEpisode,
// SinglePartBook). The value comes from a third-party service and is quoted in
// a comment on the contributor's issue, so anything else is not echoed.
var deliveryTypeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,39}$`)

// refuseNonBook looks each distinct submitted ASIN up and fails the submission
// `invalid` on the first one whose listing states a type that is not a book.
// It reports whether it refused. Off (nil lookup), a lookup error and an
// unstated type all leave the compose as it was; the first error ends the check,
// since an outage fails every ASIN alike and each lookup can wait out a timeout.
func (c *composer) refuseNonBook(asins []outASIN) bool {
	if c.contentTypes == nil || len(asins) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), contentTypeLookupBudget)
	defer cancel()
	asked := map[string]bool{}
	for _, a := range asins {
		if asked[a.ASIN] {
			continue
		}
		if len(asked) == contentTypeLookupCap {
			break
		}
		asked[a.ASIN] = true
		t, err := c.contentTypes.ContentDeliveryType(ctx, a.ASIN)
		if err != nil {
			return false
		}
		if t == "" || importer.LibexIsBook(t) {
			continue
		}
		kind := "a non-book product"
		if deliveryTypeRE.MatchString(t) {
			kind = "a " + t
			if strings.ContainsRune("AEIOUaeiou", rune(t[0])) {
				kind = "an " + t
			}
		}
		c.fail(StatusInvalid, "ASIN %s is listed on Audible as %s, not an audiobook: the catalogue records audiobooks only, so this was not composed. Remove that ASIN if it was pasted by mistake.", a.ASIN, kind)
		return true
	}
	return false
}
