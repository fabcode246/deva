package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fabcode246/deva/internal/store"
)

// refreshSuggestions rebuilds the suggestion list for the focused form
// field from its current value.
func (m *Model) refreshSuggestions() {
	f := m.form
	if f == nil {
		return
	}
	value := f.fields[f.focus].input.String()
	var sugs []string
	idx := -1
	switch f.focus {
	case fieldPath:
		sugs = suggestPaths(value, m.workDir)
	case fieldState:
		sugs = m.stateSuggestions()
		for i, s := range sugs {
			if s == value {
				idx = i
				break
			}
		}
	case fieldTags:
		sugs = m.tagSuggestions(value)
	}
	f.suggestions = sugs
	f.suggIdx = idx
}

func (m *Model) stateSuggestions() []string {
	out := append([]string(nil), store.States...)
	seen := map[string]bool{}
	for _, s := range out {
		seen[s] = true
	}
	for _, p := range m.reg.Projects {
		if p.State != "" && !seen[p.State] {
			seen[p.State] = true
			out = append(out, p.State)
		}
	}
	return out
}

// tagSuggestions returns existing catalog tags matching the token being
// typed in the tags field, excluding tags already used earlier in the value.
func (m *Model) tagSuggestions(input string) []string {
	catalog := store.NormalizeTags(m.reg.TagCatalog)
	prefix, token := "", input
	if i := strings.LastIndex(input, ","); i >= 0 {
		prefix = input[:i]
		token = strings.TrimSpace(input[i+1:])
	}
	used := map[string]bool{}
	for _, t := range strings.Split(prefix, ",") {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			used[t] = true
		}
	}
	token = strings.ToLower(strings.TrimSpace(token))
	var out []string
	for _, t := range catalog {
		if used[t] {
			continue
		}
		if token != "" && !strings.HasPrefix(t, token) {
			continue
		}
		out = append(out, t)
		if len(out) == 8 {
			break
		}
	}
	return out
}

// applySuggestion writes suggestions[idx] into the focused field.
func (m *Model) applySuggestion(idx int) {
	f := m.form
	if f == nil || idx < 0 || idx >= len(f.suggestions) {
		return
	}
	sug := f.suggestions[idx]
	field := &f.fields[f.focus]
	switch f.focus {
	case fieldPath, fieldState:
		field.input.set(sug)
	case fieldTags:
		raw := field.input.String()
		if cut := strings.LastIndex(raw, ","); cut >= 0 {
			field.input.set(raw[:cut+1] + " " + sug)
		} else {
			field.input.set(sug)
		}
	}
	f.suggIdx = idx
}

// readDirNames returns sorted non-hidden subdirectory names.
func readDirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		if e.IsDir() {
			out = append(out, name)
			continue
		}
		if fi, err := os.Stat(full); err == nil && fi.IsDir() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// suggestPaths lists directories relevant to the current path input:
// children of the directory when the input names one, otherwise sibling
// directories matching the last partial segment.
func suggestPaths(input, workDir string) []string {
	raw := strings.TrimSpace(input)
	if workDir == "" {
		workDir = "."
	}
	var resolved, displayBase string
	if raw == "" {
		resolved = workDir
		displayBase = ""
	} else if filepath.IsAbs(raw) {
		resolved = raw
		displayBase = raw
	} else {
		resolved = filepath.Join(workDir, raw)
		displayBase = raw
	}

	const limit = 8
	if fi, err := os.Stat(resolved); err == nil && fi.IsDir() {
		base := displayBase
		if base == "." {
			base = ""
		}
		trimmed := strings.TrimRight(base, string(filepath.Separator))
		if trimmed == "" && filepath.IsAbs(base) {
			trimmed = string(filepath.Separator)
		}
		var out []string
		for _, name := range readDirNames(resolved) {
			if trimmed == "" {
				out = append(out, name)
			} else {
				out = append(out, filepath.Join(trimmed, name))
			}
			if len(out) == limit {
				break
			}
		}
		return out
	}

	// Partial path: match subdirectories of the parent directory.
	dirPart := filepath.Dir(raw)
	basePrefix := filepath.Base(raw)
	resolveDir := dirPart
	if !filepath.IsAbs(raw) {
		resolveDir = filepath.Join(workDir, dirPart)
	}
	displayDir := dirPart
	if displayDir == "." {
		displayDir = ""
	}
	lowerPrefix := strings.ToLower(basePrefix)
	var out []string
	for _, name := range readDirNames(resolveDir) {
		if !strings.HasPrefix(strings.ToLower(name), lowerPrefix) {
			continue
		}
		if displayDir == "" {
			out = append(out, name)
		} else {
			out = append(out, filepath.Join(displayDir, name))
		}
		if len(out) == limit {
			break
		}
	}
	return out
}
