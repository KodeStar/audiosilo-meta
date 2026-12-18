package importer

import (
	"context"
	"testing"
)

// The live client reads the record's contentDeliveryType and nothing else, and
// answers "" without an error for a record stating none and for an ASIN libex
// does not hold: nothing known is not a refusal.
func TestLibexClientContentDeliveryType(t *testing.T) {
	srv := libexFillServer(t, &libexFill{records: map[string]string{
		// meta#3582's listing, in the shape libex serves it.
		"B0HT7SRBDZ": `{"asin":"B0HT7SRBDZ","title":"An Episode","region":"us",
			"contentDeliveryType":"PodcastEpisode","contentType":"Podcast"}`,
		"B0BOOK0001": `{"asin":"B0BOOK0001","title":"A Book","contentDeliveryType":"SinglePartBook"}`,
		"B0UNTYPED1": `{"asin":"B0UNTYPED1","title":"No Type Stated"}`,
	}})
	c := fillClient(t, srv)

	for asin, want := range map[string]string{
		"B0HT7SRBDZ": "PodcastEpisode",
		"B0BOOK0001": "SinglePartBook",
		"B0UNTYPED1": "",
		"B0NOTHING1": "",
	} {
		got, err := c.ContentDeliveryType(context.Background(), asin)
		if err != nil || got != want {
			t.Errorf("ContentDeliveryType(%s) = (%q, %v), want (%q, nil)", asin, got, err, want)
		}
	}
}

func TestLibexIsBook(t *testing.T) {
	for typ, want := range map[string]bool{
		"SinglePartBook": true,
		"MultiPartBook":  true,
		"PodcastEpisode": false,
		"Issue":          false,
		"":               false,
	} {
		if got := LibexIsBook(typ); got != want {
			t.Errorf("LibexIsBook(%q) = %v, want %v", typ, got, want)
		}
	}
}
