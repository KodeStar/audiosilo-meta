package importer

import (
	"context"
	"errors"
	"strings"
	"time"
)

// libexcontent.go answers one question about a libex listing: what kind of
// product it is. Audible sells podcast episodes, periodical issues and other
// non-book products under ordinary ASINs, and libex's record states which one
// a listing is as `contentDeliveryType`. The sync bot's reported-ASIN lane keeps
// only a book (GOVERNANCE.md), and the issue-form intake asks the same question
// of a submitted ASIN (internal/issueform, contenttype.go).
//
// The value is read for that decision alone and is never written to a record:
// it is a retailer's product classification, not a fact about the book.

// libexBookTypes are the contentDeliveryType values that name a book: the bulk
// export's own rule, and the sync bot's `Record.IsBook`.
var libexBookTypes = map[string]bool{
	"SinglePartBook": true,
	"MultiPartBook":  true,
}

// LibexIsBook reports whether a stated contentDeliveryType names a book. An
// empty type is not a book here; a caller that must not refuse on missing
// evidence checks for "" first.
func LibexIsBook(deliveryType string) bool {
	return libexBookTypes[deliveryType]
}

// ContentDeliveryType returns the contentDeliveryType libex's record for asin
// states, from the same record the fill pass fetches (fetchOne, mirror first,
// then the live Audible path). An ASIN libex does not hold, and a record stating
// no type, are both "" with no error: nothing is known, which is not a refusal.
//
// Like SeriesRefs it is asked one ASIN at a time from inside a caller with no
// loop of its own, so the Pause is slept before every request.
func (c *LibexClient) ContentDeliveryType(ctx context.Context, asin string) (string, error) {
	if err := c.pauseFirst(ctx); err != nil {
		return "", err
	}
	rec, err := c.fetchOne(ctx, asin)
	if errors.Is(err, errLibexNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	t, _ := rec["contentDeliveryType"].(string)
	return strings.TrimSpace(t), nil
}

// pauseFirst sleeps the client's Pause before a one-off lookup, returning early
// with the context's error when it is cancelled first.
func (c *LibexClient) pauseFirst(ctx context.Context) error {
	if c.Pause <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(c.Pause):
		return nil
	}
}
