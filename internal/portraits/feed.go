package portraits

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kodestar/audiosilo-meta/internal/atomicfile"
)

// DefaultFeedBase is fanart.tv's webservice, which serves the feed at
// /v3/people/latest.
const DefaultFeedBase = "https://webservice.fanart.tv"

// Feed reads fanart.tv's people-portrait feed over HTTP, sending the project's
// API key in the Api-Key header.
type Feed struct {
	Base   string // DefaultFeedBase unless a test or a staging host says otherwise
	APIKey string
	Client *http.Client // nil = a client with a 60s timeout
}

// maxFeedBody caps one response, so a misbehaving server cannot exhaust memory.
const maxFeedBody = 32 << 20

// Page fetches one page of the feed.
func (f Feed) Page(ctx context.Context, date int64, cursor string) (Page, error) {
	q := url.Values{"date": {strconv.FormatInt(date, 10)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	u := strings.TrimRight(f.Base, "/") + "/v3/people/latest?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Page{}, err
	}
	req.Header.Set("Api-Key", f.APIKey)
	req.Header.Set("Accept", "application/json")
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Page{}, fmt.Errorf("fanart.tv feed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBody))
	if err != nil {
		return Page{}, fmt.Errorf("fanart.tv feed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		return Page{}, fmt.Errorf("fanart.tv feed: %s: %s", resp.Status, snippet)
	}
	return parsePage(body)
}

// FileSource is a saved feed response (`--from-file`): one page, served for
// whatever is asked. A saved page cannot be followed, so its next_cursor is
// dropped and the run ends with it.
type FileSource struct{ page Page }

// ReadFile reads a saved feed response.
func ReadFile(path string) (FileSource, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return FileSource{}, err
	}
	p, err := parsePage(raw)
	if err != nil {
		return FileSource{}, fmt.Errorf("%s: %w", path, err)
	}
	p.NextCursor = nil
	return FileSource{page: p}, nil
}

// Page returns the saved page.
func (s FileSource) Page(context.Context, int64, string) (Page, error) { return s.page, nil }

func parsePage(raw []byte) (Page, error) {
	var p Page
	if err := json.Unmarshal(raw, &p); err != nil {
		return Page{}, fmt.Errorf("fanart.tv feed: decode: %w", err)
	}
	return p, nil
}

// ReadState reads a state file; a file that does not exist yet reads as
// (State{}, false).
func ReadState(path string) (State, bool, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return st, true, nil
}

// WriteState writes st to path atomically (a reader never sees half a state).
func WriteState(path string, st State) error {
	f, err := atomicfile.Stage(path)
	if err != nil {
		return err
	}
	f.Encode(st)
	return atomicfile.CommitInOrder(f)
}
