package store

import (
	"path/filepath"
	"testing"
	"time"
)

func proj(name, path, state string) Project {
	return Project{Name: name, Path: path, State: state}
}

func TestResolveIndex(t *testing.T) {
	f := &File{Projects: []Project{
		proj("trellis", "/home/u/trellis", "active"),
		proj("trellis-cli", "/home/u/trellis-cli", "idea"),
		proj("observatory", "/home/u/observatory", "active"),
	}}

	cases := []struct {
		query string
		want  string
		err   bool
	}{
		{"trellis", "trellis", false},         // exact wins over prefix
		{"TRELLIS", "trellis", false},         // case-insensitive
		{"observatory", "observatory", false}, //
		{"/home/u/obs", "observatory", false}, // path substring
		{"trellis-", "trellis-cli", false},    // unique substring
		{"nope", "", true},                    // miss
		{"trelli", "", true},                  // ambiguous: trellis + trellis-cli
	}
	for _, c := range cases {
		i, err := f.ResolveIndex(c.query)
		if c.err {
			if err == nil {
				t.Errorf("ResolveIndex(%q): expected an error, got %q", c.query, f.Projects[i].Name)
			}
			continue
		}
		if err != nil {
			t.Errorf("ResolveIndex(%q): unexpected error %v", c.query, err)
			continue
		}
		if got := f.Projects[i].Name; got != c.want {
			t.Errorf("ResolveIndex(%q) = %q, want %q", c.query, got, c.want)
		}
	}
}

func TestUniqueName(t *testing.T) {
	f := &File{Projects: []Project{proj("app", "/a", "active"), proj("app-2", "/b", "active")}}
	if got := f.UniqueName("app"); got != "app-3" {
		t.Errorf("UniqueName(app) = %q, want app-3", got)
	}
	if got := f.UniqueName("fresh"); got != "fresh" {
		t.Errorf("UniqueName(fresh) = %q, want fresh", got)
	}
}

func TestByPath(t *testing.T) {
	f := &File{Projects: []Project{proj("a", "/x/a", "active"), proj("b", "/x/b", "active")}}
	if i := f.ByPath("/x/b"); i != 1 {
		t.Errorf("ByPath = %d, want 1", i)
	}
	if i := f.ByPath("/x/zzz"); i != -1 {
		t.Errorf("ByPath(missing) = %d, want -1", i)
	}
}

func TestSortIsStableByName(t *testing.T) {
	f := &File{Projects: []Project{
		proj("b", "/b", "active"),
		proj("a", "/a", "active"),
		proj("c", "/c", "active"),
	}}
	f.Sort("name")
	for i, want := range []string{"a", "b", "c"} {
		if f.Projects[i].Name != want {
			t.Fatalf("sort by name gave %s at %d, want %s", f.Projects[i].Name, i, want)
		}
	}
}

func TestSortByActivityNewestFirst(t *testing.T) {
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	f := &File{Projects: []Project{
		{Name: "old", LastActivity: old},
		{Name: "new", LastActivity: now},
		{Name: "mid", LastActivity: now.Add(-2 * time.Hour)},
	}}
	f.Sort("activity")
	for i, want := range []string{"new", "mid", "old"} {
		if f.Projects[i].Name != want {
			t.Fatalf("sort by activity gave %s at %d, want %s", f.Projects[i].Name, i, want)
		}
	}
}

func TestCounts(t *testing.T) {
	f := &File{Projects: []Project{
		proj("a", "/a", "active"),
		proj("b", "/b", "active"),
		proj("c", "/c", "idea"),
	}}
	got := map[string]string{}
	for _, c := range f.Counts() {
		got[c[0]] = c[1]
	}
	if got["active"] != "2" || got["idea"] != "1" {
		t.Errorf("Counts = %v, want active=2 idea=1", got)
	}
}

func TestLoadMissingFileGivesEmptyRegistry(t *testing.T) {
	f, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(f.Projects) != 0 {
		t.Errorf("expected empty registry, got %d projects", len(f.Projects))
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "projects.json")
	want := &File{Version: Version, Projects: []Project{{
		Name:         "trellis",
		Path:         "/home/u/trellis",
		Description:  "worktree gardener",
		State:        "active",
		Tags:         []string{"cli", "git"},
		Languages:    []LangStat{{Lang: "go", Bytes: 900, Pct: 90}, {Lang: "css", Bytes: 100, Pct: 10}},
		Git:          &GitInfo{Branch: "main", Dirty: true},
		LastActivity: time.Now().Truncate(time.Second),
		CreatedAt:    time.Now().Truncate(time.Second),
	}}}
	if err := want.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Projects) != 1 {
		t.Fatalf("got %d projects, want 1", len(got.Projects))
	}
	g := got.Projects[0]
	if g.Name != "trellis" || g.Description != "worktree gardener" ||
		g.State != "active" || len(g.Tags) != 2 {
		t.Errorf("round trip lost data: %+v", g)
	}
	if g.Git == nil || !g.Git.Dirty || g.Git.Branch != "main" {
		t.Errorf("round trip lost git info: %+v", g.Git)
	}
	if len(g.Languages) != 2 || g.Languages[0].Lang != "go" || g.Languages[0].Pct != 90 {
		t.Errorf("round trip lost languages: %+v", g.Languages)
	}
}

func TestLangTags(t *testing.T) {
	cases := []struct {
		name  string
		langs []LangStat
		want  []string
	}{
		{
			"takes top three over 2%",
			[]LangStat{
				{Lang: "javascript", Bytes: 880, Pct: 88},
				{Lang: "css", Bytes: 70, Pct: 7},
				{Lang: "html", Bytes: 30, Pct: 3},
				{Lang: "shell", Bytes: 11, Pct: 1.1},
			},
			[]string{"javascript", "css", "html"},
		},
		{
			"drops the noise",
			[]LangStat{
				{Lang: "lua", Bytes: 991, Pct: 99.1},
				{Lang: "shell", Bytes: 9, Pct: 0.9},
			},
			[]string{"lua"},
		},
		{
			"unsorted input still yields largest first",
			[]LangStat{
				{Lang: "css", Bytes: 10, Pct: 10},
				{Lang: "go", Bytes: 90, Pct: 90},
			},
			[]string{"go", "css"},
		},
		{"empty", nil, nil},
	}
	for _, c := range cases {
		got := LangTags(c.langs)
		if len(got) != len(c.want) {
			t.Errorf("%s: LangTags = %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: LangTags = %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}

func TestMergeAndWithoutTags(t *testing.T) {
	got := MergeTags([]string{"cli", "lua"}, []string{"lua", "shell"})
	want := []string{"cli", "lua", "shell"}
	if len(got) != len(want) {
		t.Fatalf("MergeTags = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("MergeTags = %v, want %v", got, want)
		}
	}
	if got := WithoutTags([]string{"cli", "lua", "shell"}, []string{"lua", "shell"}); len(got) != 1 || got[0] != "cli" {
		t.Errorf("WithoutTags = %v, want [cli]", got)
	}
	if got := WithoutTags([]string{"cli"}, nil); len(got) != 1 {
		t.Errorf("WithoutTags(nil) = %v, want untouched", got)
	}
	// hand-written spelling wins over the derived one
	got = MergeTags([]string{"Zig"}, []string{"zig", "javascript"})
	if len(got) != 2 || got[0] != "zig" || got[1] != "javascript" {
		t.Errorf("merge should lowercase = %v, want [zig javascript]", got)
	}
	if got := NormalizeTags([]string{" Zig ", "ZIG", "cli", "", "CLI"}); len(got) != 2 || got[0] != "zig" || got[1] != "cli" {
		t.Errorf("NormalizeTags = %v, want [zig cli]", got)
	}
	if got := WithoutTags([]string{"zig", "lua"}, []string{"ZIG"}); len(got) != 1 || got[0] != "lua" {
		t.Errorf("WithoutTags case-insensitive = %v, want [lua]", got)
	}
}

func TestNormalizeAndTagCatalog(t *testing.T) {
	f := &File{
		TagCatalog: []string{"Legacy", "zig"},
		Projects: []Project{
			{Name: "a", Tags: []string{"Zig", "CLI", "cli"}},
			{Name: "b", Tags: []string{"Lua"}},
		},
	}
	f.Normalize()
	if got := f.Projects[0].Tags; len(got) != 2 || got[0] != "zig" || got[1] != "cli" {
		t.Errorf("project tags = %v, want [zig cli]", got)
	}
	if got := f.Projects[1].Tags; len(got) != 1 || got[0] != "lua" {
		t.Errorf("project tags = %v, want [lua]", got)
	}
	// sorted union: legacy, zig, cli, lua
	want := []string{"cli", "legacy", "lua", "zig"}
	if len(f.TagCatalog) != len(want) {
		t.Fatalf("catalog = %v, want %v", f.TagCatalog, want)
	}
	for i := range want {
		if f.TagCatalog[i] != want[i] {
			t.Fatalf("catalog = %v, want %v", f.TagCatalog, want)
		}
	}
}

func TestLoadMigratesLegacyTagsAndCatalogPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	legacy := `{
  "version": 1,
  "projects": [
    {"name": "a", "path": "/a", "tags": ["Zig", "CLI"], "state": "active"},
    {"name": "b", "path": "/b", "tags": ["zig"], "state": "active"}
  ]
}`
	if err := writeFile(path, legacy); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Projects[0].Tags; len(got) != 2 || got[0] != "zig" || got[1] != "cli" {
		t.Errorf("loaded tags not normalized: %v", got)
	}
	for _, want := range []string{"cli", "zig"} {
		found := false
		for _, t := range f.TagCatalog {
			if t == want {
				found = true
			}
		}
		if !found {
			t.Errorf("catalog %v missing %q", f.TagCatalog, want)
		}
	}
	// A catalog-only tag survives save even when no project uses it.
	f.TagCatalog = append(f.TagCatalog, "orphan")
	if err := f.Save(path); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, t := range again.TagCatalog {
		if t == "orphan" {
			found = true
		}
	}
	if !found {
		t.Errorf("catalog tag lost on save/load: %v", again.TagCatalog)
	}
}

func TestLoadCorruptFileErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	if err := writeFile(path, "{ not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("expected an error for a corrupt registry")
	}
}
