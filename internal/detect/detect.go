// Package detect inspects a directory and reports what the project is:
// what languages it is made of, its one-line description, its git state,
// and when it was last touched.
package detect

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fabcode246/deva/internal/store"
)

// Result is everything we can learn about a directory without asking.
type Result struct {
	Languages    []store.LangStat
	Description  string
	Git          *store.GitInfo
	LastActivity time.Time
}

// Detect inspects path with a single pass over its files. It never
// fails: unknown things are simply absent.
func Detect(path string) Result {
	g := DetectGit(path)
	s := scanSource(path)
	return Result{
		Languages:    langStats(s.bytes),
		Description:  Description(path),
		Git:          g,
		LastActivity: activity(s.newest, g),
	}
}

// manifestFiles are the project files whose presence marks a directory
// as a project even when it has no repository and no README. Globs are
// allowed (e.g. "*.csproj").
var manifestFiles = []string{
	"go.mod", "Cargo.toml", "package.json", "deno.json", "deno.jsonc",
	"pyproject.toml", "requirements.txt", "setup.py", "Pipfile",
	"environment.yml", "pom.xml", "build.gradle", "build.gradle.kts",
	"settings.gradle.kts", "composer.json", "Gemfile", "mix.exs",
	"rebar.config", "pubspec.yaml", "Package.swift", "shard.yml",
	"v.mod", "build.zig", "CMakeLists.txt", "meson.build",
	"configure.ac", "*.csproj", "*.fsproj", "*.cabal", "stack.yaml",
	"dune-project", "tsconfig.json", "Dockerfile", "docker-compose.yml",
	"docker-compose.yaml", "compose.yaml", "flake.nix", "shell.nix",
	"Makefile", "makefile", "justfile", "Justfile", "Taskfile.yml",
	".gitlab-ci.yml", ".github",
}

// HasManifest reports whether any known project file is present. It is
// a few stats instead of a tree walk, which matters when scan is
// deciding whether a directory is a project.
func HasManifest(path string) bool {
	for _, f := range manifestFiles {
		if exists(path, f) {
			return true
		}
	}
	return false
}

// langForExt maps file extensions to language labels.
var langForExt = map[string]string{
	".go": "go", ".rs": "rust", ".py": "python",
	".js": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".jsx": "javascript", ".ts": "typescript", ".tsx": "typescript",
	".lua": "lua", ".c": "c", ".h": "c", ".cpp": "c++", ".cc": "c++",
	".cxx": "c++", ".hpp": "c++", ".java": "java", ".kt": "kotlin",
	".kts": "kotlin", ".rb": "ruby", ".php": "php", ".swift": "swift",
	".zig": "zig", ".odin": "odin", ".cs": "c#", ".fs": "f#", ".hs": "haskell",
	".ex": "elixir", ".exs": "elixir", ".erl": "erlang", ".ml": "ocaml",
	".r": "r", ".jl": "julia", ".dart": "dart", ".scala": "scala",
	".nim": "nim", ".cr": "crystal", ".pl": "perl",
	".sh": "shell", ".bash": "shell", ".html": "html", ".css": "css",
	".scss": "css", ".vue": "vue", ".svelte": "svelte", ".sql": "sql",
	".m": "objective-c", ".mm": "objective-c", ".clj": "clojure",
	".vb": "vb.net", ".asm": "assembly", ".sol": "solidity",
}

// toolingLangs are real languages that are almost never the point of the
// project: a repo full of JavaScript with three deploy scripts is a
// JavaScript project, not a shell project.
var toolingLangs = map[string]bool{"shell": true, "latex": true}

// Activity is the most recent sign of life: the last commit, or the
// newest file mtime (whichever is later).
func Activity(path string, g *store.GitInfo) time.Time {
	return activity(scanSource(path).newest, g)
}

func activity(newest time.Time, g *store.GitInfo) time.Time {
	var t time.Time
	if g != nil && !g.LastCommitAt.IsZero() {
		t = g.LastCommitAt
	}
	if newest.After(t) {
		t = newest
	}
	return t
}

// newestMtime is the file half of Activity, kept as its own entry point
// for tests.
func newestMtime(root string) time.Time { return scanSource(root).newest }

// Languages reports byte counts per language as percentages, sorted
// largest first — the same shape as GitHub's repository overview.
func Languages(path string) []store.LangStat {
	return langStats(scanSource(path).bytes)
}

func langStats(bytes map[string]int64) []store.LangStat {
	var total int64
	for _, b := range bytes {
		total += b
	}
	if total == 0 {
		return nil
	}
	out := make([]store.LangStat, 0, len(bytes))
	for lang, b := range bytes {
		pct := float64(b) / float64(total) * 100
		out = append(out, store.LangStat{
			Lang:  lang,
			Bytes: b,
			Pct:   math.Round(pct*100) / 100, // 88.23, not 88.23139247739749
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Lang < out[j].Lang
	})
	return out
}

// sourceScan is one pass over a project tree. It records the most
// recent modification time of any file (activity) and the bytes per
// language (the language breakdown).
type sourceScan struct {
	newest time.Time
	files  int
	bytes  map[string]int64
}

// scanSource walks root once, skipping dependency, build and
// dot-directories, and stops after maxWalkFiles.
func scanSource(root string) sourceScan {
	s := sourceScan{bytes: map[string]int64{}}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: keep going
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr == nil && strings.Count(rel, string(filepath.Separator)) >= maxWalkDepth {
				return filepath.SkipDir
			}
			return nil
		}
		s.files++
		if s.files > maxWalkFiles {
			return fs.SkipAll
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if info.ModTime().After(s.newest) {
			s.newest = info.ModTime()
		}
		if lang, ok := langForExt[strings.ToLower(filepath.Ext(name))]; ok {
			s.bytes[lang] += info.Size()
		}
		return nil
	})
	return s
}

// skipDirs are directories that never represent project activity.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "dist": true,
	"build": true, "out": true, "venv": true, "__pycache__": true,
	"coverage": true, "_build": true, "bin": true, "obj": true,
	"Pods": true, ".git": true,
}

const (
	maxWalkDepth = 12
	maxWalkFiles = 30000
)

// readmeNames are checked in order by Description and HasReadme.
var readmeNames = []string{
	"README.md", "README.markdown", "README.rst", "README.txt",
	"Readme.md", "readme.md", "README", "Readme",
}

// HasReadme reports whether path contains a README.
func HasReadme(path string) bool {
	for _, name := range readmeNames {
		if _, err := os.Stat(filepath.Join(path, name)); err == nil {
			return true
		}
	}
	return false
}

// HasSourceFile reports whether the top level of path holds a source
// file. Notes, assets and lone shell scripts do not count, so a folder
// of documentation with a stray build.sh is not mistaken for a project.
func HasSourceFile(path string) bool {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		lang, ok := langForExt[strings.ToLower(filepath.Ext(e.Name()))]
		if ok && !toolingLangs[lang] {
			return true
		}
	}
	return false
}

// Description pulls a one-liner out of the README: the first line that
// looks like prose, falling back to the title heading.
func Description(path string) string {
	for _, name := range readmeNames {
		b, err := os.ReadFile(filepath.Join(path, name))
		if err != nil {
			continue
		}
		if s := fromReadme(string(b)); s != "" {
			return s
		}
	}
	return ""
}

func fromReadme(text string) string {
	title := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || len(line) > 400 {
			continue
		}
		// fenced code blocks
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			break
		}
		heading := strings.TrimLeft(line, "#")
		heading = strings.TrimSpace(heading)
		if strings.HasPrefix(line, "#") && title == "" && heading != "" {
			title = cleanProse(heading)
		}
		if line == "" || strings.HasPrefix(line, "<") ||
			strings.HasPrefix(line, "[![") || strings.HasPrefix(line, "![") ||
			strings.HasPrefix(line, "<!--") || strings.HasPrefix(line, ">") ||
			strings.HasPrefix(line, "===") || strings.HasPrefix(line, "---") ||
			strings.Contains(line, "img.shields.io") ||
			strings.Contains(line, "travis-ci.org") ||
			strings.Contains(line, "badge.fury.io") {
			continue
		}
		if strings.HasPrefix(line, "|") { // table row
			continue
		}
		if s := cleanProse(line); s != "" && !strings.HasPrefix(line, "#") {
			return s
		}
	}
	return title
}

// cleanProse normalises a candidate line into a usable one-liner.
func cleanProse(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "*_`")
	// [text](url) -> text
	for {
		i := strings.Index(s, "](")
		if i < 0 {
			break
		}
		open := strings.LastIndex(s[:i], "[")
		if open < 0 {
			break
		}
		close := strings.Index(s[i:], ")")
		if close < 0 {
			break
		}
		s = s[:open] + s[open+1:i] + s[i+close+1:]
	}
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, " .:|")
	rs := []rune(s)
	if len(rs) > 160 {
		cut := string(rs[:160])
		if i := strings.LastIndex(cut, " "); i > 60 {
			cut = cut[:i]
		}
		s = strings.TrimRight(cut, " ,.;:-") + "…"
	}
	return s
}

func exists(root, name string) bool {
	if strings.Contains(name, "*") {
		m, err := filepath.Glob(filepath.Join(root, name))
		return err == nil && len(m) > 0
	}
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}
