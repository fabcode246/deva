// Package store holds the project registry: the types, the on-disk JSON
// file, and the lookup/sort helpers used by the CLI.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Version is the current schema version of the on-disk file.
const Version = 1

// States are the default lifecycle states. Custom states are allowed;
// this list only drives suggestions and warnings.
var States = []string{"idea", "active", "paused", "done", "archived"}

// KnownState reports whether s is one of the default states.
func KnownState(s string) bool {
	for _, k := range States {
		if k == s {
			return true
		}
	}
	return false
}

// GitInfo is a snapshot of the project's repository, captured at detect
// or refresh time.
type GitInfo struct {
	Branch       string    `json:"branch,omitempty"`
	Dirty        bool      `json:"dirty,omitempty"`
	LastCommit   string    `json:"last_commit,omitempty"`
	LastCommitAt time.Time `json:"last_commit_at,omitempty"`
	Remote       string    `json:"remote,omitempty"`
}

// LangStat is one language's share of a project's source bytes, the
// same measurement GitHub's repository overview uses.
type LangStat struct {
	Lang  string  `json:"lang"`
	Bytes int64   `json:"bytes"`
	Pct   float64 `json:"pct"`
}

// Project is one tracked directory.
type Project struct {
	Name         string     `json:"name"`
	Path         string     `json:"path"`
	Description  string     `json:"description,omitempty"`
	State        string     `json:"state"`
	Tags         []string   `json:"tags,omitempty"`
	Languages    []LangStat `json:"languages,omitempty"`
	Git          *GitInfo   `json:"git,omitempty"`
	LastActivity time.Time  `json:"last_activity,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

const (
	langTagMinPct = 2.0
	langTagMax    = 3
)

// LangTags returns the tag labels a set of language stats implies: the
// leading languages (largest first, at most three) that each account for
// at least 2% of the code. A stray shell script does not earn a tag.
func LangTags(langs []LangStat) []string {
	sorted := append([]LangStat(nil), langs...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Bytes != sorted[j].Bytes {
			return sorted[i].Bytes > sorted[j].Bytes
		}
		return sorted[i].Lang < sorted[j].Lang
	})
	var out []string
	for _, l := range sorted {
		if l.Pct < langTagMinPct || l.Lang == "" {
			continue
		}
		out = append(out, l.Lang)
		if len(out) == langTagMax {
			break
		}
	}
	return out
}

// NormalizeTags trims, lowercases and deduplicates tags, preserving order.
// Tags are always stored lowercase.
func NormalizeTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// MergeTags returns a followed by any of b not already present,
// preserving order. Tags are lowercased and deduplicated.
func MergeTags(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	seen := map[string]bool{}
	for _, list := range [][]string{a, b} {
		for _, t := range list {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// WithoutTags returns list with every tag in drop removed. Comparison is
// case-insensitive.
func WithoutTags(list, drop []string) []string {
	if len(drop) == 0 {
		return list
	}
	dropSet := map[string]bool{}
	for _, d := range drop {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			dropSet[d] = true
		}
	}
	var out []string
	for _, t := range list {
		if !dropSet[strings.ToLower(strings.TrimSpace(t))] {
			out = append(out, t)
		}
	}
	return out
}

// File is the whole registry as stored on disk. TagCatalog is the sorted
// vocabulary of every tag ever used (plus manually added ones), so the TUI
// can suggest existing tags even after they stop being used on a project.
type File struct {
	Version    int       `json:"version"`
	Projects   []Project `json:"projects"`
	TagCatalog []string  `json:"tag_catalog,omitempty"`
}

// Normalize lowercases and deduplicates all project tags and refreshes the
// tag catalog: the sorted union of the previous catalog and every project
// tag currently in use. Tags removed from projects stay in the catalog.
func (f *File) Normalize() {
	catalog := append([]string(nil), f.TagCatalog...)
	for i := range f.Projects {
		f.Projects[i].Tags = NormalizeTags(f.Projects[i].Tags)
		catalog = append(catalog, f.Projects[i].Tags...)
	}
	catalog = NormalizeTags(catalog)
	sort.Strings(catalog)
	f.TagCatalog = catalog
}

// DefaultPath returns the registry location, honouring $DEVA_CONFIG.
func DefaultPath() string {
	if p := os.Getenv("DEVA_CONFIG"); p != "" {
		return p
	}
	if d, err := os.UserConfigDir(); err == nil && d != "" {
		return filepath.Join(d, "deva", "projects.json")
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, ".config", "deva", "projects.json")
	}
	return "projects.json"
}

// Load reads the registry. A missing file yields an empty registry.
func Load(path string) (*File, error) {
	f := &File{Version: Version}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return f, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, fmt.Errorf("corrupt registry %s: %w", path, err)
	}
	if f.Version == 0 {
		f.Version = Version
	}
	f.Normalize()
	return f, nil
}

// Save writes the registry atomically (temp file + rename).
func (f *File) Save(path string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f.Version = Version
	f.Normalize()
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Index returns the position of the project registered under an exact name,
// or -1.
func (f *File) Index(name string) int {
	for i := range f.Projects {
		if f.Projects[i].Name == name {
			return i
		}
	}
	return -1
}

// ByPath returns the position of the project registered at an absolute path,
// or -1.
func (f *File) ByPath(path string) int {
	for i := range f.Projects {
		if f.Projects[i].Path == path {
			return i
		}
	}
	return -1
}

// ResolveIndex turns a user-supplied name into an index. It tries, in order:
// exact name, case-insensitive name, then a unique substring of the name or
// path. Ambiguity and misses produce errors that list the candidates.
func (f *File) ResolveIndex(query string) (int, error) {
	if i := f.Index(query); i >= 0 {
		return i, nil
	}
	lower := strings.ToLower(query)
	for i := range f.Projects {
		if strings.ToLower(f.Projects[i].Name) == lower {
			return i, nil
		}
	}
	var matches []int
	for i := range f.Projects {
		p := &f.Projects[i]
		if strings.Contains(strings.ToLower(p.Name), lower) ||
			strings.Contains(strings.ToLower(p.Path), lower) {
			matches = append(matches, i)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return -1, fmt.Errorf("no project matches %q (try `deva list`)", query)
	default:
		names := make([]string, 0, len(matches))
		for _, i := range matches {
			names = append(names, f.Projects[i].Name)
		}
		return -1, fmt.Errorf("%q is ambiguous: %s", query, strings.Join(names, ", "))
	}
}

// UniqueName returns name, or name-2, name-3... until it is free.
func (f *File) UniqueName(name string) string {
	if f.Index(name) < 0 {
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", name, i)
		if f.Index(candidate) < 0 {
			return candidate
		}
	}
}

// Sort orders the projects in place.
// field: activity (default), name, state, created, path.
func (f *File) Sort(field string) { SortProjects(f.Projects, field) }

// SortProjects orders a slice of projects in place without requiring a
// File, so callers can sort a filtered copy without mutating the registry.
// field: activity (default), name, state, created, path.
func SortProjects(ps []Project, field string) {
	less := func(i, j int) bool { return ps[i].LastActivity.After(ps[j].LastActivity) }
	switch field {
	case "name":
		less = func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) }
	case "state":
		less = func(i, j int) bool {
			if ps[i].State != ps[j].State {
				return ps[i].State < ps[j].State
			}
			return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name)
		}
	case "created":
		less = func(i, j int) bool { return ps[i].CreatedAt.After(ps[j].CreatedAt) }
	case "path":
		less = func(i, j int) bool { return ps[i].Path < ps[j].Path }
	}
	// Simple insertion sort keeps the sort stable, which matters for
	// same-second timestamps and repeated names.
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			ps[j], ps[j-1] = ps[j-1], ps[j]
		}
	}
}

// Counts returns how many projects are in each state, in first-seen order.
func (f *File) Counts() [][2]string {
	var out [][2]string
	for _, p := range f.Projects {
		found := false
		for _, c := range out {
			if c[0] == p.State {
				found = true
				break
			}
		}
		if !found {
			out = append(out, [2]string{p.State, "0"})
		}
	}
	for i := range out {
		n := 0
		for _, p := range f.Projects {
			if p.State == out[i][0] {
				n++
			}
		}
		out[i][1] = fmt.Sprint(n)
	}
	return out
}
