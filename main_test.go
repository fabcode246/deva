package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

func TestVisibleLenIgnoresAnsi(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"hello", 5},
		{"", 0},
		{"\x1b[1mNAME\x1b[0m", 4},
		{"\x1b[31m*\x1b[0m", 1},
		{"main \x1b[31m*\x1b[0m", 6},
		{"zapkit — thing", 14}, // em dash counts as one cell
		{"\x1b[90m—\x1b[0m", 1},
	}
	for _, c := range cases {
		if got := visibleLen(c.in); got != c.want {
			t.Errorf("visibleLen(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// Table alignment is the whole point of visibleLen: rows with different
// colour overhead must still line up.
func TestRenderTableAlignsMixedColour(t *testing.T) {
	rows := [][]string{
		{"\x1b[1mNAME\x1b[0m", "\x1b[1mBRANCH\x1b[0m"},
		{"zapkit", "\x1b[90m-\x1b[0m"}, // coloured, 1 visible char
		{"trellis", "main"},            // plain, 4 visible chars
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for c, cell := range r {
			if w := visibleLen(cell); w > widths[c] {
				widths[c] = w
			}
		}
	}
	// NAME must be padded to 7 ("trellis"), BRANCH to 6 ("BRANCH")
	if widths[0] != 7 || widths[1] != 6 {
		t.Errorf("widths = %v, want [7 6]", widths)
	}
}

func TestParseAgo(t *testing.T) {
	ok := []struct {
		in   string
		want string
	}{
		{"30d", "720h0m0s"},
		{"12w", "2016h0m0s"},
		{"6mo", "4320h0m0s"},
		{"2y", "17520h0m0s"},
		{"90m", "1h30m0s"},
		{"72h", "72h0m0s"},
		{" 14d ", "336h0m0s"},
	}
	for _, c := range ok {
		d, err := parseAgo(c.in)
		if err != nil {
			t.Errorf("parseAgo(%q): %v", c.in, err)
			continue
		}
		if d.String() != c.want {
			t.Errorf("parseAgo(%q) = %s, want %s", c.in, d, c.want)
		}
	}
	for _, bad := range []string{"", "soon", "30x", "-3d", "d"} {
		if _, err := parseAgo(bad); err == nil {
			t.Errorf("parseAgo(%q): expected an error", bad)
		}
	}
}

func newTestFlagSet() (*flag.FlagSet, *bool, *string, *stringList) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	dry := fs.Bool("dry-run", false, "")
	state := fs.String("state", "", "")
	var tags stringList
	fs.Var(&tags, "tag", "")
	return fs, dry, state, &tags
}

func TestParseFlagsAllowsFlagsAfterPositionals(t *testing.T) {
	fs, dry, _, _ := newTestFlagSet()
	set, code := parseFlags(fs, []string{".", "--dry-run"})
	if code != -1 {
		t.Fatalf("code = %d, want -1", code)
	}
	if !*dry {
		t.Error("--dry-run was not applied")
	}
	if !set["dry-run"] {
		t.Error("set[\"dry-run\"] should be true")
	}
	if fs.NArg() != 1 || fs.Arg(0) != "." {
		t.Errorf("NArg = %d (%q), want 1 (.)", fs.NArg(), fs.Arg(0))
	}
}

func TestParseFlagsInterleaved(t *testing.T) {
	fs, _, state, tags := newTestFlagSet()
	if _, code := parseFlags(fs, []string{"--state", "active", "mydir", "--tag", "cli", "--tag", "git"}); code != -1 {
		t.Fatalf("code = %d, want -1", code)
	}
	if *state != "active" {
		t.Errorf("state = %q, want active", *state)
	}
	if len(*tags) != 2 || (*tags)[0] != "cli" || (*tags)[1] != "git" {
		t.Errorf("tags = %v, want [cli git]", *tags)
	}
	if fs.NArg() != 1 || fs.Arg(0) != "mydir" {
		t.Errorf("positional lost: %v", fs.Args())
	}
}

func TestParseFlagsUnknownAndHelp(t *testing.T) {
	fs, _, _, _ := newTestFlagSet()
	if _, code := parseFlags(fs, []string{"--nope"}); code != 2 {
		t.Errorf("unknown flag code = %d, want 2", code)
	}
	fs2, _, _, _ := newTestFlagSet()
	if _, code := parseFlags(fs2, []string{"--help"}); code != 0 {
		t.Errorf("help code = %d, want 0", code)
	}
}

func TestFormatPct(t *testing.T) {
	cases := map[float64]string{
		0: "0%", 94: "94%", 100: "100%",
		88.23: "88.2%", 6.9: "6.9%", 0.04: "0%", 99.06: "99.1%",
	}
	for in, want := range cases {
		if got := formatPct(in); got != want {
			t.Errorf("formatPct(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestPadToCountsVisibleWidth(t *testing.T) {
	old := colorOn
	defer func() { colorOn = old }()

	colorOn = false
	if got := padTo("stack", 13); visibleLen(got) != 13 {
		t.Errorf("plain padTo = %d visible chars, want 13", visibleLen(got))
	}

	colorOn = true
	if got := padTo(grey("stack"), 13); visibleLen(got) != 13 {
		t.Errorf("coloured padTo = %d visible chars, want 13", visibleLen(got))
	}
	// never truncates a label that is already too long
	if got := padTo("averylonglabel", 13); visibleLen(got) != 14 {
		t.Errorf("long padTo = %d visible chars, want 14", visibleLen(got))
	}
}

// The breakdown lines must all be the same visible width, otherwise the
// percentages zig-zag when colour is on.
func TestRenderLanguagesAlignment(t *testing.T) {
	old := colorOn
	colorOn = true
	defer func() { colorOn = old }()

	out, _ := captureStdout(t, func() int {
		renderLanguages([]store.LangStat{
			{Lang: "go", Pct: 90.5},
			{Lang: "css", Pct: 6.9},
			{Lang: "objective-c", Pct: 2.6},
		})
		return 0
	})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3: %q", len(lines), out)
	}
	const want = 2 + 13 + 1 + 12 + 1 + 24 + 1 + 5
	for _, l := range lines {
		if w := visibleLen(l); w != want {
			t.Errorf("line is %d visible chars, want %d: %q", w, want, l)
		}
	}
	if !strings.Contains(out, "\x1b[38;2;") {
		t.Error("expected 24-bit Linguist colours in the bar")
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote("/home/u/my project"); got != "'/home/u/my project'" {
		t.Errorf("shellQuote = %s", got)
	}
	if got := shellQuote("/home/u/it's"); got != `'/home/u/it'\''s'` {
		t.Errorf("shellQuote apostrophe = %s", got)
	}
}

// --- end to end ------------------------------------------------------------

func runWithConfig(t *testing.T, args ...string) int {
	t.Helper()
	return run(append([]string{}, args...))
}

func TestRunLifecycle(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/demo\n\nrequire github.com/spf13/cobra v1.8.0\n")
	writeFile(t, filepath.Join(dir, "README.md"), "# demo\n\nDoes the demo thing.\n")
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))

	if code := runWithConfig(t, "add", dir, "--name", "demo", "--desc", "a demo", "--state", "active", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	if code := runWithConfig(t, "show", "demo"); code != 0 {
		t.Fatalf("show exit = %d", code)
	}
	if code := runWithConfig(t, "state", "demo", "paused"); code != 0 {
		t.Fatalf("state exit = %d", code)
	}
	if code := runWithConfig(t, "edit", "demo", "--tag", "cli", "--tag", "tools"); code != 0 {
		t.Fatalf("edit exit = %d", code)
	}
	if code := runWithConfig(t, "find", "demo"); code != 0 {
		t.Fatalf("find exit = %d", code)
	}
	if code := runWithConfig(t, "path", "demo"); code != 0 {
		t.Fatalf("path exit = %d", code)
	}
	if code := runWithConfig(t, "refresh"); code != 0 {
		t.Fatalf("refresh exit = %d", code)
	}
	if code := runWithConfig(t, "list", "--json"); code != 0 {
		t.Fatalf("list --json exit = %d", code)
	}
	if code := runWithConfig(t, "rm", "demo"); code != 0 {
		t.Fatalf("rm exit = %d", code)
	}
	// after rm, the project is gone
	if code := runWithConfig(t, "show", "demo"); code == 0 {
		t.Error("show after rm should fail")
	}
}

func TestRunExitCodes(t *testing.T) {
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))
	if code := runWithConfig(t, "help"); code != 0 {
		t.Errorf("help exit = %d", code)
	}
	if code := runWithConfig(t, "--version"); code != 0 {
		t.Errorf("version exit = %d", code)
	}
	if code := runWithConfig(t, "definitely-not-a-command"); code != 2 {
		t.Errorf("unknown command exit = %d, want 2", code)
	}
	if code := runWithConfig(t, "list"); code != 0 {
		t.Errorf("list exit = %d", code)
	}
}

// captureStdout runs fn with os.Stdout redirected to a pipe.
func captureStdout(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	code := fn()
	os.Stdout = old
	w.Close()
	b, _ := io.ReadAll(r)
	r.Close()
	return string(b), code
}

// A filter that matches nothing must not claim the registry is empty.
func TestListFilterMissMessage(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module x/y\n")
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))
	if code := runWithConfig(t, "add", dir, "--name", "demo", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	out, code := captureStdout(t, func() int { return runWithConfig(t, "list", "--state", "nonexistent") })
	if code != 0 {
		t.Fatalf("list exit = %d", code)
	}
	if !strings.Contains(out, "no projects match those filters") {
		t.Errorf("filtered-empty message wrong, got %q", out)
	}
	// and the real empty registry still gets the onboarding message
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "other.json"))
	out, _ = captureStdout(t, func() int { return runWithConfig(t, "list") })
	if !strings.Contains(out, "no projects tracked yet") {
		t.Errorf("empty-registry message wrong, got %q", out)
	}
}

// The leading language becomes a tag on add, and refresh swaps it for
// the new leading language without disturbing the user's own tags.
func TestAddTagsLanguagesAndRefreshSwapsThem(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "main.py"), strings.Repeat("x", 2000))
	writeFile(t, filepath.Join(dir, "util.py"), strings.Repeat("x", 500))
	cfg := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("DEVA_CONFIG", cfg)

	if code := runWithConfig(t, "add", dir, "--name", "demo", "--tags", "cli", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	f, err := store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Projects) != 1 {
		t.Fatalf("got %d projects, want 1", len(f.Projects))
	}
	p := f.Projects[0]
	if !contains(p.Tags, "python") || !contains(p.Tags, "cli") {
		t.Fatalf("tags after add = %v, want python and cli", p.Tags)
	}

	// Rewrite the project in Go, then refresh.
	for _, n := range []string{"main.py", "util.py"} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(dir, "main.go"), strings.Repeat("x", 3000))
	if code := runWithConfig(t, "refresh"); code != 0 {
		t.Fatalf("refresh exit = %d", code)
	}
	f, err = store.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p = f.Projects[0]
	if contains(p.Tags, "python") {
		t.Errorf("stale language tag survived refresh: %v", p.Tags)
	}
	if !contains(p.Tags, "go") || !contains(p.Tags, "cli") {
		t.Errorf("tags after refresh = %v, want go and cli", p.Tags)
	}

	// Filtering by the derived language tag works too.
	out, code := captureStdout(t, func() int { return runWithConfig(t, "list", "--tag", "go") })
	if code != 0 || !strings.Contains(out, "demo") {
		t.Errorf("list --tag go: code=%d out=%q", code, out)
	}
}

func TestRunAddRejectsNonDirectory(t *testing.T) {
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))
	if code := runWithConfig(t, "add", filepath.Join(t.TempDir(), "missing")); code == 0 {
		t.Error("add of a missing path should fail")
	}
}

func TestRunAddIsIdempotentOnPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))
	if code := runWithConfig(t, "add", dir, "--name", "one", "--no-prompt"); code != 0 {
		t.Fatalf("first add exit = %d", code)
	}
	if code := runWithConfig(t, "add", dir, "--name", "two", "--no-prompt"); code == 0 {
		t.Error("adding the same path twice should fail")
	}
}

func TestStripGlobals(t *testing.T) {
	cfg := &config{storePath: "default"}
	got := stripGlobals([]string{"--config", "/x/y.json", "list", "--no-color"}, cfg)
	if cfg.storePath != "/x/y.json" {
		t.Errorf("storePath = %q", cfg.storePath)
	}
	if !cfg.noColor {
		t.Error("noColor not set")
	}
	if len(got) != 1 || got[0] != "list" {
		t.Errorf("args = %v, want [list] (globals are stripped)", got)
	}

	cfg2 := &config{storePath: "default"}
	got2 := stripGlobals([]string{"--config=/a/b.json", "show", "x"}, cfg2)
	if cfg2.storePath != "/a/b.json" || len(got2) != 2 {
		t.Errorf("inline config: path=%q args=%v", cfg2.storePath, got2)
	}
}

// --- tasks -----------------------------------------------------------------

func TestProjectForDir(t *testing.T) {
	f := &store.File{Projects: []store.Project{
		{Name: "outer", Path: "/home/u/dev"},
		{Name: "inner", Path: "/home/u/dev/inner"},
		{Name: "other", Path: "/home/u/other"},
	}}
	cases := []struct {
		dir  string
		want string
	}{
		{"/home/u/dev", "outer"},
		{"/home/u/dev/sub", "outer"},
		{"/home/u/dev/inner", "inner"},
		{"/home/u/dev/inner/src/pkg", "inner"}, // deepest match wins
		{"/home/u/dev2", ""},                   // prefix must be a path boundary
		{"/home/u/other", "other"},
		{"/tmp", ""},
	}
	for _, c := range cases {
		got := projectForDir(f, c.dir)
		name := ""
		if got != nil {
			name = got.Name
		}
		if name != c.want {
			t.Errorf("projectForDir(%q) = %q, want %q", c.dir, name, c.want)
		}
	}
}

func TestTaskLifecycle(t *testing.T) {
	root := t.TempDir()
	projA := filepath.Join(root, "projA")
	writeFile(t, filepath.Join(projA, "main.go"), "package main\n")
	t.Setenv("DEVA_TASKS", "")
	t.Setenv("DEVA_CONFIG", filepath.Join(root, "projects.json"))
	if code := runWithConfig(t, "add", projA, "--name", "projA", "--no-prompt"); code != 0 {
		t.Fatalf("add project exit = %d", code)
	}
	t.Chdir(projA)

	out, code := captureStdout(t, func() int {
		return runWithConfig(t, "task", "add", "Naval combat prototype", "--priority", "high")
	})
	if code != 0 || !strings.Contains(out, "projA #1") {
		t.Fatalf("task add: code=%d out=%q", code, out)
	}
	if code := runWithConfig(t, "task", "add", "Trade UI", "--status", "idea", "--priority", "low"); code != 0 {
		t.Fatalf("task add idea exit = %d", code)
	}
	if code := runWithConfig(t, "task", "add", "Save/load system"); code != 0 {
		t.Fatalf("task add default exit = %d", code)
	}
	if code := runWithConfig(t, "task", "done", "3"); code != 0 {
		t.Fatalf("task done exit = %d", code)
	}

	tasksPath := filepath.Join(root, "tasks.json")
	tf, err := tasks.Load(tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(tf.Tasks) != 3 {
		t.Fatalf("got %d tasks, want 3", len(tf.Tasks))
	}
	if i := tf.Find("projA", 3); i < 0 || tf.Tasks[i].DoneAt == nil {
		t.Errorf("done task #3 has no done_at: %+v", tf.Tasks)
	}

	// moving out of done clears done_at
	if code := runWithConfig(t, "task", "move", "3", "doing"); code != 0 {
		t.Fatalf("task move exit = %d", code)
	}
	tf, _ = tasks.Load(tasksPath)
	if i := tf.Find("projA", 3); tf.Tasks[i].Status != "doing" || tf.Tasks[i].DoneAt != nil {
		t.Errorf("after move out of done: %+v", tf.Tasks[i])
	}

	if code := runWithConfig(t, "task", "edit", "1", "--title", "Naval combat", "--priority", "low", "--status", "doing"); code != 0 {
		t.Fatalf("task edit exit = %d", code)
	}
	tf, _ = tasks.Load(tasksPath)
	if i := tf.Find("projA", 1); tf.Tasks[i].Title != "Naval combat" || tf.Tasks[i].Priority != "low" || tf.Tasks[i].Status != "doing" {
		t.Errorf("after edit: %+v", tf.Tasks[i])
	}

	out, code = captureStdout(t, func() int { return runWithConfig(t, "tasks") })
	if code != 0 {
		t.Fatalf("tasks exit = %d", code)
	}
	for _, want := range []string{"projA — 3 tasks", "IDEA (1)", "DOING (2)", "Trade UI", "Naval combat", "Save/load system"} {
		if !strings.Contains(out, want) {
			t.Errorf("tasks output missing %q:\n%s", want, out)
		}
	}

	out, _ = captureStdout(t, func() int { return runWithConfig(t, "tasks", "--status", "idea") })
	if !strings.Contains(out, "Trade UI") || strings.Contains(out, "Naval combat") {
		t.Errorf("status filter wrong:\n%s", out)
	}

	out, _ = captureStdout(t, func() int { return runWithConfig(t, "tasks", "--all") })
	if !strings.Contains(out, "PROJECT") || !strings.Contains(out, "projA") || !strings.Contains(out, "Naval combat") {
		t.Errorf("tasks --all wrong:\n%s", out)
	}

	out, _ = captureStdout(t, func() int { return runWithConfig(t, "tasks", "--json") })
	var got []tasks.Task
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("tasks --json is not valid JSON: %v\n%s", err, out)
	}
	if len(got) != 3 || got[0].Project != "projA" {
		t.Errorf("tasks --json = %+v", got)
	}

	// rm then add: the deleted ID is not reused
	if code := runWithConfig(t, "task", "rm", "3"); code != 0 {
		t.Fatalf("task rm exit = %d", code)
	}
	if code := runWithConfig(t, "task", "add", "Fourth"); code != 0 {
		t.Fatalf("task add after rm exit = %d", code)
	}
	tf, _ = tasks.Load(tasksPath)
	last := tf.Tasks[len(tf.Tasks)-1]
	if last.ID != 4 {
		t.Errorf("new task id = %d, want 4 (deleted IDs are not reused)", last.ID)
	}
}

func TestTaskProjectFlagAndErrors(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	writeFile(t, filepath.Join(proj, "main.go"), "package main\n")
	t.Setenv("DEVA_TASKS", "")
	t.Setenv("DEVA_CONFIG", filepath.Join(root, "projects.json"))
	if code := runWithConfig(t, "add", proj, "--name", "proj", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	t.Chdir(t.TempDir()) // outside any tracked project

	if code := runWithConfig(t, "task", "add", "orphan"); code == 0 {
		t.Error("task add outside a project should fail")
	}
	if code := runWithConfig(t, "task", "add", "-p", "proj", "Via flag", "--status", "todo"); code != 0 {
		t.Fatalf("task add -p exit = %d", code)
	}
	out, code := captureStdout(t, func() int { return runWithConfig(t, "tasks", "proj", "--json") })
	if code != 0 {
		t.Fatalf("tasks proj --json exit = %d", code)
	}
	var got []tasks.Task
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 || got[0].Title != "Via flag" {
		t.Errorf("tasks --json = %q (err %v)", out, err)
	}
	if code := runWithConfig(t, "tasks"); code == 0 {
		t.Error("tasks outside a project without a name should fail")
	}

	// empty project prints [] for --json and a hint for text
	other := filepath.Join(root, "other")
	writeFile(t, filepath.Join(other, "main.go"), "package main\n")
	if code := runWithConfig(t, "add", other, "--name", "other", "--no-prompt"); code != 0 {
		t.Fatalf("add other exit = %d", code)
	}
	out, code = captureStdout(t, func() int { return runWithConfig(t, "tasks", "other", "--json") })
	if code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("empty tasks --json = %q, code %d", out, code)
	}
	out, _ = captureStdout(t, func() int { return runWithConfig(t, "tasks", "other") })
	if !strings.Contains(out, "no tasks for other") {
		t.Errorf("empty tasks hint = %q", out)
	}

	bad := [][]string{
		{"task", "add", "-p", "proj", "   "},
		{"task", "add", "-p", "proj", "x", "--status", "nope"},
		{"task", "add", "-p", "proj", "x", "--priority", "urgent"},
		{"task", "move", "-p", "proj", "1", "nope"},
		{"task", "move", "-p", "proj", "99", "done"},
		{"task", "move", "-p", "proj", "abc", "done"},
		{"task", "edit", "-p", "proj", "1"},
		{"task", "rm", "-p", "proj", "99"},
		{"task", "add", "-p", "nope", "x"},
		{"tasks", "nope"},
		{"tasks", "--all", "proj"},
		{"task"},
		{"task", "wat"},
	}
	for _, args := range bad {
		if code := runWithConfig(t, args...); code == 0 {
			t.Errorf("expected failure for %v", args)
		}
	}
}

func TestTaskRenameAndRmForce(t *testing.T) {
	root := t.TempDir()
	p1 := filepath.Join(root, "p1")
	p2 := filepath.Join(root, "p2")
	writeFile(t, filepath.Join(p1, "main.go"), "package main\n")
	writeFile(t, filepath.Join(p2, "main.go"), "package main\n")
	t.Setenv("DEVA_TASKS", "")
	cfgPath := filepath.Join(root, "projects.json")
	t.Setenv("DEVA_CONFIG", cfgPath)
	runWithConfig(t, "add", p1, "--name", "p1", "--no-prompt")
	runWithConfig(t, "add", p2, "--name", "p2", "--no-prompt")
	if code := runWithConfig(t, "task", "add", "-p", "p1", "one"); code != 0 {
		t.Fatalf("add task p1 exit = %d", code)
	}
	if code := runWithConfig(t, "task", "add", "-p", "p2", "two"); code != 0 {
		t.Fatalf("add task p2 exit = %d", code)
	}
	tasksPath := filepath.Join(root, "tasks.json")

	// rename migrates tasks
	if code := runWithConfig(t, "edit", "p1", "--rename", "p1new"); code != 0 {
		t.Fatalf("rename exit = %d", code)
	}
	tf, err := tasks.Load(tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	if tf.CountForProject("p1new") != 1 || tf.CountForProject("p1") != 0 {
		t.Errorf("rename did not migrate tasks: %+v", tf.Tasks)
	}

	// rm refuses while tasks exist
	if code := runWithConfig(t, "rm", "p1new"); code == 0 {
		t.Error("rm with tasks and no --force should fail")
	}
	reg, err := store.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if reg.Index("p1new") < 0 {
		t.Error("refused rm still removed the project")
	}

	// rm --force removes project and its tasks, leaves the other project's
	if code := runWithConfig(t, "rm", "p1new", "--force"); code != 0 {
		t.Fatalf("rm --force exit = %d", code)
	}
	reg, _ = store.Load(cfgPath)
	if reg.Index("p1new") >= 0 {
		t.Error("rm --force left the project in the registry")
	}
	tf, _ = tasks.Load(tasksPath)
	if tf.CountForProject("p1new") != 0 || tf.CountForProject("p2") != 1 {
		t.Errorf("rm --force task cleanup wrong: %+v", tf.Tasks)
	}

	// corrupt task store: task commands and rm refuse instead of dropping data
	if err := os.WriteFile(tasksPath, []byte("{ bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runWithConfig(t, "tasks", "--all"); code == 0 {
		t.Error("tasks --all on corrupt store should fail")
	}
	if code := runWithConfig(t, "rm", "p2"); code == 0 {
		t.Error("rm on corrupt store should fail")
	}
	if code := runWithConfig(t, "edit", "p2", "--rename", "p2new"); code == 0 {
		t.Error("rename on corrupt store should fail")
	}
	reg, _ = store.Load(cfgPath)
	if reg.Index("p2") < 0 {
		t.Error("failed operations should not have removed p2")
	}
}

func TestBareDevaFallsBackToListWhenNotATerminal(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	writeFile(t, filepath.Join(proj, "README.md"), "# proj\n")
	t.Setenv("DEVA_TASKS", "")
	t.Setenv("DEVA_CONFIG", filepath.Join(dir, "projects.json"))
	if code := runWithConfig(t, "add", proj, "--name", "proj", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	out, code := captureStdout(t, func() int { return runWithConfig(t) })
	if code != 0 || !strings.Contains(out, "proj") || !strings.Contains(out, "NAME") {
		t.Errorf("bare deva non-tty: code=%d out=%q", code, out)
	}
}

func TestTagsLowercaseAndCatalogCLI(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "proj")
	writeFile(t, filepath.Join(proj, "README.md"), "# proj\n")
	cfgPath := filepath.Join(t.TempDir(), "projects.json")
	t.Setenv("DEVA_TASKS", "")
	t.Setenv("DEVA_CONFIG", cfgPath)
	if code := runWithConfig(t, "add", proj, "--name", "proj", "--tags", "Zig, CLI", "--no-prompt"); code != 0 {
		t.Fatalf("add exit = %d", code)
	}
	reg, err := store.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	p := reg.Projects[0]
	if len(p.Tags) != 2 || p.Tags[0] != "zig" || p.Tags[1] != "cli" {
		t.Errorf("add tags = %v, want [zig cli]", p.Tags)
	}
	if len(reg.TagCatalog) != 2 || reg.TagCatalog[0] != "cli" || reg.TagCatalog[1] != "zig" {
		t.Errorf("catalog = %v, want [cli zig]", reg.TagCatalog)
	}
	if code := runWithConfig(t, "edit", "proj", "--tag", "NewTag"); code != 0 {
		t.Fatalf("edit tag exit = %d", code)
	}
	if code := runWithConfig(t, "edit", "proj", "--untag", "CLI"); code != 0 {
		t.Fatalf("untag exit = %d", code)
	}
	reg, _ = store.Load(cfgPath)
	p = reg.Projects[0]
	if len(p.Tags) != 2 || p.Tags[0] != "zig" || p.Tags[1] != "newtag" {
		t.Errorf("tags after edits = %v, want [zig newtag]", p.Tags)
	}
	// catalog keeps unused tags for suggestions
	hasCLI := false
	for _, tag := range reg.TagCatalog {
		if tag == "cli" {
			hasCLI = true
		}
	}
	if !hasCLI {
		t.Errorf("catalog lost unused tag: %v", reg.TagCatalog)
	}
	// filtering by a tag is case-insensitive
	out, code := captureStdout(t, func() int { return runWithConfig(t, "list", "--tag", "ZIG") })
	if code != 0 || !strings.Contains(out, "proj") {
		t.Errorf("list --tag ZIG: code=%d out=%q", code, out)
	}
}

func TestStripGlobalsTasksConfig(t *testing.T) {
	cfg := &config{storePath: "default"}
	got := stripGlobals([]string{"--tasks-config", "/t/tasks.json", "tasks"}, cfg)
	if cfg.tasksPath != "/t/tasks.json" || !cfg.tasksExplicit {
		t.Errorf("tasksPath=%q explicit=%v", cfg.tasksPath, cfg.tasksExplicit)
	}
	if len(got) != 1 || got[0] != "tasks" {
		t.Errorf("args = %v, want [tasks]", got)
	}
	cfg2 := &config{storePath: "default"}
	stripGlobals([]string{"--tasks-config=/x/t.json", "tasks"}, cfg2)
	if cfg2.tasksPath != "/x/t.json" || !cfg2.tasksExplicit {
		t.Errorf("inline tasks config: %q explicit=%v", cfg2.tasksPath, cfg2.tasksExplicit)
	}
}

func TestEmptyJSONIsArray(t *testing.T) {
	t.Setenv("DEVA_CONFIG", filepath.Join(t.TempDir(), "projects.json"))
	t.Setenv("DEVA_TASKS", "")
	for _, args := range [][]string{
		{"list", "--json"},
		{"find", "nope", "--json"},
		{"tasks", "--all", "--json"},
	} {
		out, code := captureStdout(t, func() int { return runWithConfig(t, args...) })
		if code != 0 || strings.TrimSpace(out) != "[]" {
			t.Errorf("%v on empty registry = %q (code %d), want []", args, out, code)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
