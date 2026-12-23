package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kodestar/audiosilo-meta/internal/persondesc"
	"github.com/kodestar/audiosilo-meta/internal/testpack"
)

func seed(t *testing.T) string {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	testpack.Seed(t, data, map[string]string{"people/ne/neil-gaiman.json": testpack.PersonJSON(t, "neil-gaiman", "Neil Gaiman")})
	return data
}

func TestRunRefusesBadFlags(t *testing.T) {
	for name, args := range map[string][]string{
		"no command":         nil,
		"an unknown command": {"write"},
		"a stray argument":   {"list", "extra"},
		"an unknown profile": {"list", "--profile", "nope"},
		"apply without from": {"apply"},
		"a negative limit":   {"apply", "--from", "out", "--limit-people", "-1"},
		"a bad date":         {"apply", "--from", "out", "--date", "23/12/2026"},
	} {
		if code := run(args, io.Discard); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
	if code := run([]string{"apply", "-h"}, io.Discard); code != 0 {
		t.Errorf("-h: exit %d, want 0", code)
	}
}

func TestRunListThenApply(t *testing.T) {
	data := seed(t)
	out := filepath.Join(t.TempDir(), "pages.json")
	if code := run([]string{"list", "--data", data, "--all", "--out", out}, io.Discard); code != 0 {
		t.Fatalf("list: exit %d", code)
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	if code := run([]string{"list", "--data", data, "--all"}, &stdout); code != 0 {
		t.Fatalf("list: exit %d", code)
	}
	if !bytes.Equal(written, stdout.Bytes()) {
		t.Errorf("--out wrote %s, standard output got %s", written, stdout.Bytes())
	}
	var pages map[string]persondesc.Page
	if err := json.Unmarshal(written, &pages); err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages["neil-gaiman"].Name != "Neil Gaiman" {
		t.Errorf("pages = %v", pages)
	}
	stdout.Reset()
	if code := run([]string{"list", "--data", data}, &stdout); code != 0 || strings.TrimSpace(stdout.String()) != "{}" {
		t.Errorf("list without --all = exit %d %q, want nobody: no portrait", code, stdout.String())
	}

	const text = "Neil Gaiman (born 1960) is an English author of fantasy. He wrote Coraline and Stardust."
	from := t.TempDir()
	body := `{"id":"neil-gaiman","status":"ok","description":"` + text + `","source_url":"https://example.com/about"}`
	if err := os.WriteFile(filepath.Join(from, "neil-gaiman.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	described := func() bool {
		raw, _ := testpack.Raw(t, data, "people/ne/neil-gaiman.json")
		return strings.Contains(string(raw), text)
	}
	stdout.Reset()
	if code := run([]string{"apply", "--data", data, "--from", from, "--dry-run"}, &stdout); code != 0 || described() ||
		!strings.Contains(stdout.String(), "would describe 1 people") {
		t.Errorf("dry run: exit %d, described %v, output %q", code, described(), stdout.String())
	}
	if code := run([]string{"apply", "--data", data, "--from", from, "--date", "2026-12-23"}, io.Discard); code != 0 || !described() {
		t.Errorf("apply: exit %d, described %v", code, described())
	}
	if raw, _ := testpack.Raw(t, data, "people/ne/neil-gaiman.json"); !strings.Contains(string(raw), "2026-12-23") {
		t.Errorf("record = %s, want the source dated by --date", raw)
	}
	if code := run([]string{"apply", "--data", data, "--from", filepath.Join(from, "gone")}, io.Discard); code != 1 {
		t.Errorf("a missing directory: exit %d, want 1", code)
	}
}
