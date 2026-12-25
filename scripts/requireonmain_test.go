package scripts_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestRequireOnMain runs require-on-main.sh in shallow checkouts, as the image and
// release workflows do, with main one commit past the tag. That is the state in
// which the runner's git crashed for v0.29.1. file:// with allowFilter makes the
// local origin honour --filter like GitHub.
func TestRequireOnMain(t *testing.T) {
	requireTools(t, "bash", "git")
	origin, git, write := gitFixture(t)
	commit := func(name string) {
		t.Helper()
		write(name, name)
		git("add", name)
		git("commit", "-m", name)
	}
	git("config", "uploadpack.allowFilter", "true")
	commit("one")
	commit("two")
	git("tag", "v1")
	git("tag", "-m", "annotated", "v1-annotated")
	git("checkout", "-b", "side")
	commit("side")
	git("tag", "v2-side")
	git("checkout", "main")
	commit("three")

	for _, tc := range []struct {
		name, ref, origin string
		code              int
		want              string
	}{
		{name: "a tag main has moved past", ref: "v1"},
		{name: "an annotated tag", ref: "v1-annotated"},
		{name: "main itself", ref: "main"},
		{name: "a tag on an unmerged branch", ref: "v2-side", code: 1, want: "is not on origin/main. Merge it."},
		{name: "main cannot be read", ref: "v1", origin: "file:///nonexistent", code: 128},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "checkout")
			git("clone", "--depth", "1", "--branch", tc.ref, "file://"+origin, dir)
			if tc.origin != "" {
				git("-C", dir, "remote", "set-url", "origin", tc.origin)
			}
			out, code := runScript(t, dir, "require-on-main.sh", nil, nil, "Merge it.")
			if code != tc.code {
				t.Fatalf("exit %d, want %d\n%s", code, tc.code, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output %q, want it to say %q", out, tc.want)
			}
		})
	}
}
