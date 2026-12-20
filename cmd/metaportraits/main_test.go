package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/testpack"
)

func TestRunRefusesBadFlags(t *testing.T) {
	t.Setenv("FANART_API_KEY", "")
	for name, args := range map[string][]string{
		"from-file with state": {"--from-file", "feed.json", "--state", "s.json"},
		"no api key":           {"--since", "1"},
		"negative limit":       {"--limit-people", "-1", "--from-file", "feed.json"},
		"a stray argument":     {"extra"},
		"an unknown profile":   {"--profile", "nope"},
	} {
		if code := run(args); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}

func TestRunFromFile(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	testpack.Seed(t, data, map[string]string{"people/ne/neil-gaiman.json": testpack.PersonJSON(t, "neil-gaiman", "Neil Gaiman")})
	url := "https://assets.fanart.tv/people/flat/neil-gaiman.webp?v=bf88609d"
	feed := filepath.Join(t.TempDir(), "feed.json")
	body := `{"people":[{"id":"neil-gaiman","name":"Neil Gaiman","style":"flat","status":"approved","sha8":"bf88609d","url":"` + url + `","updated":9}],"next_cursor":null}`
	if err := os.WriteFile(feed, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--data", data, "--from-file", feed}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	raw, _ := testpack.Raw(t, data, "people/ne/neil-gaiman.json")
	if !strings.Contains(string(raw), url) {
		t.Errorf("neil-gaiman = %s, want the flat portrait", raw)
	}
}
