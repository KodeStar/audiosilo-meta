package scripts_test

import (
	"os"
	"os/exec"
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
	script, err := filepath.Abs("../.github/scripts/require-on-main.sh")
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
			"-c", "commit.gpgSign=false", "-c", "tag.gpgSign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	origin := t.TempDir()
	commit := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(origin, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		git(origin, "add", name)
		git(origin, "commit", "-m", name)
	}
	git(origin, "init", "-b", "main")
	git(origin, "config", "uploadpack.allowFilter", "true")
	commit("one")
	commit("two")
	git(origin, "tag", "v1")
	git(origin, "checkout", "-b", "side")
	commit("side")
	git(origin, "tag", "v2-side")
	git(origin, "checkout", "main")
	commit("three")

	for _, tc := range []struct {
		name, ref, origin string
		ok                bool
		want              string
	}{
		{name: "a tag main has moved past", ref: "v1", ok: true},
		{name: "main itself", ref: "main", ok: true},
		{name: "a tag on an unmerged branch", ref: "v2-side", want: "is not on origin/main. Merge it."},
		{name: "main cannot be read", ref: "v1", origin: "file:///nonexistent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "checkout")
			git(origin, "clone", "--depth", "1", "--branch", tc.ref, "file://"+origin, dir)
			if tc.origin != "" {
				git(dir, "remote", "set-url", "origin", tc.origin)
			}
			cmd := exec.Command("bash", script, "Merge it.")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want allowed %v\n%s", err, tc.ok, out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("output %q, want it to say %q", out, tc.want)
			}
		})
	}
}
