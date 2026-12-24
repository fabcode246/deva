package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fabcode246/deva/internal/detect"
	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

// in is shared so consecutive prompts never swallow each other's input.
var in = bufio.NewReader(os.Stdin)

func load(cfg *config) (*store.File, error) { return store.Load(cfg.storePath) }

func save(cfg *config, f *store.File) error { return f.Save(cfg.storePath) }

func newFlagSet(name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: deva %s\n\nflags:\n", usage)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags accepts flags before or after positional arguments (Go's
// flag package alone stops at the first non-flag), then reports which
// flags the user actually set, so we can tell an explicit --state active
// from the default. The second return is an exit code: -1 means continue.
func parseFlags(fs *flag.FlagSet, args []string) (map[string]bool, int) {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			positional = append(positional, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			flags = append(flags, a)
			continue
		}
		f := fs.Lookup(name)
		flags = append(flags, a)
		if f == nil {
			continue // unknown: let flag.Parse report it
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	if err := fs.Parse(append(flags, append([]string{"--"}, positional...)...)); err != nil {
		if err == flag.ErrHelp {
			return nil, 0
		}
		return nil, 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	return set, -1
}

// stringList is a repeatable, comma-splitting flag value: --tag cli --tag git
// or --tag cli,git both work.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" && !contains(*s, part) {
			*s = append(*s, part)
		}
	}
	return nil
}

// tagsFor returns a project's tags with the language tags always
// up to date. Stored tags already include them; merging again keeps
// entries written before language tags existed (or before the last
// refresh) honest without a write.
func tagsFor(p store.Project) []string {
	return store.MergeTags(p.Tags, store.LangTags(p.Languages))
}

func splitTags(s string) []string {
	return store.NormalizeTags(strings.Split(s, ","))
}

func promptLine(label string) string {
	// prompts go to stderr so `deva add > log` stays parseable
	fmt.Fprint(os.Stderr, label)
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr)
		return ""
	}
	return strings.TrimSpace(line)
}

func warnUnknownState(state string) {
	if !store.KnownState(state) {
		fmt.Fprintf(os.Stderr, "warning: unknown state %q (known: %s)\n",
			state, strings.Join(store.States, ", "))
	}
}

// --- add ------------------------------------------------------------------

func cmdAdd(cfg *config, args []string) int {
	fs := newFlagSet("add", "add [path] [flags]\n  track a directory")
	name := fs.String("name", "", "name to register under (default: directory name)")
	desc := fs.String("desc", "", "one-line description")
	state := fs.String("state", "", "lifecycle state (default: active)")
	tags := fs.String("tags", "", "comma-separated tags")
	noPrompt := fs.Bool("no-prompt", false, "never prompt, even on a terminal")
	set, code := parseFlags(fs, args)
	if code >= 0 {
		return code
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return fail(err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fail(err)
	}
	if !info.IsDir() {
		return failf("%s is not a directory", abs)
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	if i := f.ByPath(abs); i >= 0 {
		return failf("already tracked as %q (%s)", f.Projects[i].Name, abs)
	}

	res := detect.Detect(abs)

	// Interactive: ask for the things detection cannot know.
	description := *desc
	chosenState := *state
	if !*noPrompt && isTerminal(os.Stdin) {
		if !set["desc"] {
			if res.Description != "" {
				description = promptLine(fmt.Sprintf("description [%s]: ", res.Description))
				if description == "" {
					description = res.Description
				}
			} else {
				description = promptLine("description (one line): ")
			}
		}
		if !set["state"] {
			chosenState = promptLine("state [active]: ")
			if chosenState == "" {
				chosenState = "active"
			}
		}
	}
	if description == "" {
		description = res.Description
	}
	if chosenState == "" {
		chosenState = "active"
	}
	warnUnknownState(chosenState)

	base := filepath.Base(abs)
	if base == "." || base == string(filepath.Separator) || base == "" {
		base = strings.ReplaceAll(strings.Trim(abs, string(filepath.Separator)), string(filepath.Separator), "-")
	}
	chosenName := *name
	if chosenName == "" {
		chosenName = f.UniqueName(base)
	} else if f.Index(chosenName) >= 0 {
		return failf("name %q is already taken", chosenName)
	}

	now := time.Now().Local()
	p := store.Project{
		Name:         chosenName,
		Path:         abs,
		Description:  description,
		State:        chosenState,
		Tags:         store.MergeTags(splitTags(*tags), store.LangTags(res.Languages)),
		Languages:    res.Languages,
		Git:          res.Git,
		LastActivity: res.LastActivity,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	f.Projects = append(f.Projects, p)
	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	if !set["name"] && chosenName != base {
		fmt.Fprintf(os.Stderr, "note: %q was taken, registered as %q\n", base, chosenName)
	}
	fmt.Printf("%s  %s\n", green("✓"), bold(chosenName))
	fmt.Println(dim(abs))
	printDetection(&p)
	return 0
}

func printDetection(p *store.Project) {
	line := func(label, value string) {
		fmt.Printf("  %s %s\n", padTo(grey(label), 13), value)
	}
	if len(p.Tags) > 0 {
		line("tags", strings.Join(p.Tags, ", "))
	}
	if p.Description != "" {
		line("description", p.Description)
	}
	if p.Git != nil {
		branch := p.Git.Branch
		if p.Git.Dirty {
			branch += yellow(" *")
		}
		line("branch", branch)
	}
	line("last active", ago(p.LastActivity))
}

// --- list -----------------------------------------------------------------

func cmdList(cfg *config, args []string) int {
	fs := newFlagSet("list", "list [flags]\n  list every tracked project")
	state := fs.String("state", "", "filter by state")
	tag := fs.String("tag", "", "filter by tag")
	older := fs.String("older-than", "", "only projects untouched for at least this long (30d, 12w, 6mo, 2y)")
	sortBy := fs.String("sort", "activity", "activity | name | state | created | path")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	projects := filter(f.Projects, *state, strings.ToLower(strings.TrimSpace(*tag)))
	if *older != "" {
		d, err := parseAgo(*older)
		if err != nil {
			return fail(err)
		}
		cutoff := time.Now().Add(-d)
		var kept []store.Project
		for _, p := range projects {
			if p.LastActivity.Before(cutoff) {
				kept = append(kept, p)
			}
		}
		projects = kept
	}
	switch *sortBy {
	case "activity", "name", "state", "created", "path":
		store.SortProjects(projects, *sortBy)
	default:
		return failf("unknown sort field %q (activity|name|state|created|path)", *sortBy)
	}

	if *asJSON {
		if projects == nil {
			projects = []store.Project{}
		}
		return printJSON(projects)
	}
	renderList(projects, missingPaths(projects), len(f.Projects) > 0)
	return 0
}

func filter(projects []store.Project, state, tag string) []store.Project {
	if state == "" && tag == "" {
		return projects
	}
	var out []store.Project
	for _, p := range projects {
		if state != "" && p.State != state {
			continue
		}
		if tag != "" && !contains(tagsFor(p), tag) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func missingPaths(projects []store.Project) []string {
	var out []string
	for _, p := range projects {
		if _, err := os.Stat(p.Path); err != nil {
			out = append(out, p.Name)
		}
	}
	return out
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail(err)
	}
	fmt.Println(string(b))
	return 0
}

// --- show -----------------------------------------------------------------

func cmdShow(cfg *config, args []string) int {
	if len(args) != 1 {
		return usageErr("show needs exactly one project")
	}
	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	i, err := f.ResolveIndex(args[0])
	if err != nil {
		return fail(err)
	}
	return showProject(f, i)
}

// showProject is the detail view shared by `deva show <x>` and the
// `deva <x>` shortcut.
func showProject(f *store.File, i int) int {
	p := &f.Projects[i]
	if len(p.Languages) == 0 {
		if _, err := os.Stat(p.Path); err == nil {
			p.Languages = detect.Languages(p.Path)
			p.Tags = store.MergeTags(p.Tags, store.LangTags(p.Languages))
		}
	}
	renderShow(p)
	return 0
}

// --- find -----------------------------------------------------------------

func cmdFind(cfg *config, args []string) int {
	fs := newFlagSet("find", "find <query>\n  search names, descriptions, tags, languages and paths")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	query := strings.ToLower(strings.Join(fs.Args(), " "))
	if query == "" {
		return usageErr("find needs a query")
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	var out []store.Project
	for _, p := range f.Projects {
		langs := make([]string, 0, len(p.Languages))
		for _, l := range p.Languages {
			langs = append(langs, l.Lang)
		}
		hay := strings.ToLower(strings.Join(append(append([]string{
			p.Name, p.Path, p.Description, p.State,
		}, langs...), tagsFor(p)...), " "))
		if strings.Contains(hay, query) {
			out = append(out, p)
		}
	}
	if *asJSON {
		if out == nil {
			out = []store.Project{}
		}
		return printJSON(out)
	}
	if len(out) == 0 {
		fmt.Printf("%s nothing matches %q\n", dim("·"), query)
		return 0
	}
	renderList(out, missingPaths(out), true)
	return 0
}

// --- scan -----------------------------------------------------------------

func cmdScan(cfg *config, args []string) int {
	fs := newFlagSet("scan", "scan [dir] [flags]\n  track every project under a directory")
	depth := fs.Int("depth", 1, "how deep to look (1 = direct children)")
	state := fs.String("state", "active", "state for newly tracked projects")
	dryRun := fs.Bool("dry-run", false, "show what would be tracked")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	} else if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return fail(err)
	}
	if *depth < 1 {
		*depth = 1
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	known := map[string]bool{}
	for _, p := range f.Projects {
		known[p.Path] = true
	}

	var found, added, skipped int
	var addedNames []string
	for _, path := range discover(root, *depth) {
		found++
		if known[path] {
			skipped++
			continue
		}
		res := detect.Detect(path)
		name := f.UniqueName(filepath.Base(path))
		now := time.Now().Local()
		p := store.Project{
			Name:         name,
			Path:         path,
			Description:  res.Description,
			State:        *state,
			Tags:         store.LangTags(res.Languages),
			Languages:    res.Languages,
			Git:          res.Git,
			LastActivity: res.LastActivity,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if !*dryRun {
			f.Projects = append(f.Projects, p)
			known[path] = true
		}
		added++
		line := name
		if len(p.Tags) > 0 {
			line += " " + grey("·") + " " + strings.Join(p.Tags, ", ")
		}
		if p.Description != "" {
			line += "  " + dim(trunc(p.Description, 60))
		}
		addedNames = append(addedNames, line)
	}

	if *dryRun {
		fmt.Printf("%s %d project(s) under %s (%d already tracked)\n\n",
			cyan("scan"), found, root, skipped)
		for _, n := range addedNames {
			fmt.Println("  +", n)
		}
		return 0
	}
	if found == 0 {
		fmt.Printf("%s nothing under %s looks like a project\n", yellow("·"), root)
		fmt.Fprintln(os.Stderr, "  looked for: a .git repo, a manifest (go.mod, package.json,")
		fmt.Fprintln(os.Stderr, "  pyproject.toml, Cargo.toml, …), or a README beside source files")
		fmt.Fprintf(os.Stderr, "  if %s is itself a project, track it with: deva add %s\n", root, root)
		return 0
	}
	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	fmt.Printf("%s %d added, %d already tracked, %d found in %s\n",
		green("✓"), added, skipped, found, root)
	for _, n := range addedNames {
		fmt.Println("  +", n)
	}
	return 0
}

// discover returns the directories under root that look like projects.
// If root itself is a project it is included first, so
// `deva scan ./myproject` tracks the project instead of hunting for
// projects inside it.
func discover(root string, depth int) []string {
	var out []string
	if isProject(root) {
		out = append(out, root)
	}
	var walk func(dir string, level int)
	walk = func(dir string, level int) {
		if level > depth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, n := range names {
			if strings.HasPrefix(n, ".") || skipScan[n] {
				continue
			}
			p := filepath.Join(dir, n)
			fi, err := os.Stat(p)
			if err != nil || !fi.IsDir() {
				continue
			}
			if isProject(p) {
				out = append(out, p)
				continue // do not descend into a project
			}
			if level < depth {
				walk(p, level+1)
			}
		}
	}
	walk(root, 1)
	return out
}

// skipScan keeps dependency and build directories from being mistaken
// for nested projects.
var skipScan = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "dist": true,
	"build": true, "out": true, "venv": true, "__pycache__": true,
	"coverage": true, "_build": true, "Pods": true, "site": true,
}

// isProject decides whether a directory is worth tracking. Three signals,
// from strongest to weakest: a repository, a manifest the detector
// recognises, or a README sitting next to source files (a project that
// never bothered with either of the first two).
func isProject(path string) bool {
	if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
		return true
	}
	if detect.HasManifest(path) {
		return true
	}
	return detect.HasReadme(path) && detect.HasSourceFile(path)
}

// --- refresh --------------------------------------------------------------

func cmdRefresh(cfg *config, args []string) int {
	fs := newFlagSet("refresh", "refresh [project] [flags]\n  re-read languages, git state and last activity")
	reDesc := fs.Bool("redesc", false, "also re-read the description from the README")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}

	var targets []int
	if fs.NArg() == 1 {
		i, err := f.ResolveIndex(fs.Arg(0))
		if err != nil {
			return fail(err)
		}
		targets = []int{i}
	} else {
		for i := range f.Projects {
			targets = append(targets, i)
		}
	}

	var gone int
	for _, i := range targets {
		p := &f.Projects[i]
		if _, err := os.Stat(p.Path); err != nil {
			gone++
			continue
		}
		// The language tags from the old breakdown are replaced, not
		// accumulated; any other tag on the project is the user's and
		// stays.
		oldLangTags := store.LangTags(p.Languages)
		res := detect.Detect(p.Path)
		p.Languages = res.Languages
		p.Tags = store.MergeTags(store.WithoutTags(p.Tags, oldLangTags), store.LangTags(res.Languages))
		p.Git = res.Git
		p.LastActivity = res.LastActivity
		if *reDesc || p.Description == "" {
			if res.Description != "" {
				p.Description = res.Description
			}
		}
		p.UpdatedAt = time.Now().Local()
	}
	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	fmt.Printf("%s refreshed %d project(s)", green("✓"), len(targets))
	if gone > 0 {
		fmt.Printf(" %s", yellow(fmt.Sprintf("(%d missing on disk)", gone)))
	}
	fmt.Println()
	return 0
}

// --- edit / state / rm ----------------------------------------------------

func cmdEdit(cfg *config, args []string) int {
	fs := newFlagSet("edit", "edit <project> [flags]\n  change a project's metadata")
	desc := fs.String("desc", "", "one-line description")
	clearDesc := fs.Bool("clear-desc", false, "remove the description")
	state := fs.String("state", "", "lifecycle state")
	tags := fs.String("tags", "", "replace tags with this comma-separated list")
	var addTags, rmTags stringList
	fs.Var(&addTags, "tag", "add a tag (repeatable)")
	fs.Var(&rmTags, "untag", "remove a tag (repeatable)")
	rename := fs.String("rename", "", "rename the project")
	path := fs.String("path", "", "point at a different directory")
	set, code := parseFlags(fs, args)
	if code >= 0 {
		return code
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	if len(set) == 0 {
		return failf("nothing to change — try --desc, --state, --tag, --rename")
	}

	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	i, err := f.ResolveIndex(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	p := &f.Projects[i]

	var renamedTasks *tasks.File
	if set["rename"] {
		if *rename == "" {
			return failf("--rename needs a value")
		}
		if other := f.Index(*rename); other >= 0 && other != i {
			return failf("name %q is already taken", *rename)
		}
		if *rename != p.Name {
			tf, err := loadTasks(cfg)
			if err != nil {
				return fail(err)
			}
			if n := tf.RenameProject(p.Name, *rename); n > 0 {
				renamedTasks = tf
			}
			p.Name = *rename
		}
	}
	if set["path"] {
		abs, err := filepath.Abs(*path)
		if err != nil {
			return fail(err)
		}
		if other := f.ByPath(abs); other >= 0 && other != i {
			return failf("%s is already tracked as %q", abs, f.Projects[other].Name)
		}
		p.Path = abs
	}
	if *clearDesc {
		p.Description = ""
	} else if set["desc"] {
		p.Description = *desc
	}
	if set["state"] {
		warnUnknownState(*state)
		p.State = *state
	}
	if set["tags"] {
		p.Tags = splitTags(*tags)
	}
	if set["tag"] {
		p.Tags = store.MergeTags(p.Tags, addTags)
	}
	if set["untag"] {
		p.Tags = store.WithoutTags(p.Tags, rmTags)
	}
	p.UpdatedAt = time.Now().Local()

	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	if renamedTasks != nil {
		if err := saveTasks(cfg, renamedTasks); err != nil {
			return fail(err)
		}
	}
	fmt.Printf("%s %s\n", green("✓"), bold(p.Name))
	renderShow(p)
	return 0
}

func cmdState(cfg *config, args []string) int {
	if len(args) != 2 {
		return usageErr("state needs a project and a state (%s)", strings.Join(store.States, "|"))
	}
	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	i, err := f.ResolveIndex(args[0])
	if err != nil {
		return fail(err)
	}
	warnUnknownState(args[1])
	p := &f.Projects[i]
	p.State = args[1]
	p.UpdatedAt = time.Now().Local()
	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	fmt.Printf("%s %s is now %s\n", green("✓"), bold(p.Name), stateColor(p.State, p.State))
	return 0
}

func cmdRm(cfg *config, args []string) int {
	fs := newFlagSet("rm", "rm <project> [flags]\n  stop tracking a project (never deletes its files)")
	force := fs.Bool("force", false, "also delete the project's tasks")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() != 1 {
		return usageErr("rm needs exactly one project")
	}
	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	i, err := f.ResolveIndex(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	p := f.Projects[i]
	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}
	n := tf.CountForProject(p.Name)
	if n > 0 && !*force {
		return failf("%q has %d task(s); rerun with --force to delete the project and its tasks", p.Name, n)
	}
	f.Projects = append(f.Projects[:i], f.Projects[i+1:]...)
	if err := save(cfg, f); err != nil {
		return fail(err)
	}
	if n > 0 {
		tf.RemoveProject(p.Name)
		if err := saveTasks(cfg, tf); err != nil {
			return fail(err)
		}
	}
	fmt.Printf("%s stopped tracking %s %s\n", green("✓"), bold(p.Name), dim("(files untouched)"))
	if n > 0 {
		fmt.Printf("  %s removed %d task(s)\n", dim("·"), n)
	}
	return 0
}

// --- navigation -----------------------------------------------------------

func cmdPath(cfg *config, args []string) int {
	p, code := resolveOne(cfg, args)
	if code != 0 {
		return code
	}
	fmt.Println(p.Path)
	return 0
}

func cmdCd(cfg *config, args []string) int {
	p, code := resolveOne(cfg, args)
	if code != 0 {
		return code
	}
	fmt.Printf("cd -- %s\n", shellQuote(p.Path))
	return 0
}

func resolveOne(cfg *config, args []string) (*store.Project, int) {
	if len(args) != 1 {
		return nil, usageErr("%s needs exactly one project", "path/cd")
	}
	f, err := load(cfg)
	if err != nil {
		return nil, fail(err)
	}
	i, err := f.ResolveIndex(args[0])
	if err != nil {
		return nil, fail(err)
	}
	return &f.Projects[i], 0
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// --- states ---------------------------------------------------------------

func cmdStates(cfg *config, args []string) int {
	f, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	if len(f.Projects) == 0 {
		fmt.Println(dim("nothing tracked yet"))
		return 0
	}
	counts := map[string]int{}
	order := []string{}
	for _, p := range f.Projects {
		if _, ok := counts[p.State]; !ok {
			order = append(order, p.State)
		}
		counts[p.State]++
	}
	sort.Strings(order)
	for _, s := range order {
		fmt.Printf("  %s %s\n", padTo(stateColor(s, s), 13), bold(fmt.Sprint(counts[s])))
	}
	total := "projects"
	if len(f.Projects) == 1 {
		total = "project"
	}
	fmt.Printf("\n%s %s\n", bold(fmt.Sprint(len(f.Projects))), dim(total))
	return 0
}
