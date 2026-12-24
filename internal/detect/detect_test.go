package detect

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHasManifest(t *testing.T) {
	cases := []struct {
		file string
		want bool
	}{
		{"go.mod", true},
		{"package.json", true},
		{"Cargo.toml", true},
		{"Makefile", true},
		{"README.md", false},
		{"main.lua", false},
	}
	for _, c := range cases {
		dir := t.TempDir()
		write(t, dir, c.file, "x")
		if got := HasManifest(dir); got != c.want {
			t.Errorf("HasManifest(%s) = %v, want %v", c.file, got, c.want)
		}
	}
	if HasManifest(t.TempDir()) {
		t.Error("HasManifest(empty dir) = true, want false")
	}
}

func TestFromReadme(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"prose after heading", "# trellis\n\nA tiny worktree gardener.\n\nMore text.\n", "A tiny worktree gardener"},
		{"skips badges", "# x\n\n[![CI](https://img.shields.io/badge/ci-passing-green)](https://x)\n\nReal metrics.\n", "Real metrics"},
		{"skips images", "![logo](logo.png)\n\n# observatory\n\nDashboards for homelab folks.\n", "Dashboards for homelab folks"},
		{"heading only", "# zapkit\n", "zapkit"},
		{"strips links", "A [git](https://git.io) worktree tool.\n", "A git worktree tool"},
		{"strips multiple links", "See [docs](https://a.io) and [code](https://b.io) for more.\n", "See docs and code for more"},
		{"truncates long lines", longLine(), string([]rune(longLine())[:159]) + "…"},
		{"empty", "\n\n   \n", ""},
	}
	for _, c := range cases {
		if got := fromReadme(c.text); got != c.want {
			t.Errorf("%s: fromReadme() = %q, want %q", c.name, got, c.want)
		}
	}
}

func longLine() string {
	s := ""
	for len(s) < 300 {
		s += "word "
	}
	return s
}

func TestDescriptionFindsReadmeVariants(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Readme.md", "# hi\n\nA lowercase-r readme.\n")
	if got := Description(dir); got != "A lowercase-r readme" {
		t.Errorf("Description = %q", got)
	}
	empty := t.TempDir()
	if got := Description(empty); got != "" {
		t.Errorf("Description(no readme) = %q, want empty", got)
	}
}

func TestNewestMtimeIgnoresBuildOutput(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-72 * time.Hour)
	src := write(t, dir, "main.go", "package main\n")
	if err := os.Chtimes(src, old, old); err != nil {
		t.Fatal(err)
	}
	// node_modules is newer but must not count
	deps := write(t, dir, "node_modules/pkg/index.js", "x")
	if err := os.Chtimes(deps, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	got := newestMtime(dir)
	if got.After(time.Now().Add(-time.Hour)) {
		t.Errorf("newestMtime picked up node_modules: %v", got)
	}
	if !got.Before(old.Add(time.Hour)) {
		t.Errorf("newestMtime = %v, want around %v", got, old)
	}
}

func TestDetectGitOnPlainDirectory(t *testing.T) {
	if g := DetectGit(t.TempDir()); g != nil {
		t.Errorf("DetectGit(dir without repo) = %+v, want nil", g)
	}
}

func TestDetectNeverPanicsOnMissingDir(t *testing.T) {
	r := Detect(filepath.Join(t.TempDir(), "does-not-exist"))
	if len(r.Languages) != 0 || r.Description != "" || r.Git != nil {
		t.Errorf("unexpected result for missing dir: %+v", r)
	}
}
