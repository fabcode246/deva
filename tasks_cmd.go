package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

func loadTasks(cfg *config) (*tasks.File, error) { return tasks.Load(cfg.tasksPath) }

func saveTasks(cfg *config, f *tasks.File) error { return f.Save(cfg.tasksPath) }

func addProjectFlag(fs *flag.FlagSet, dst *string) {
	fs.StringVar(dst, "project", "", "project name (default: project containing cwd)")
	fs.StringVar(dst, "p", "", "alias for --project")
}

// projectForDir returns the tracked project containing dir, preferring
// the deepest match when projects are nested.
func projectForDir(f *store.File, dir string) *store.Project {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	abs = filepath.Clean(abs)
	var best *store.Project
	bestLen := 0
	for i := range f.Projects {
		p := &f.Projects[i]
		if p.Path == "" {
			continue
		}
		pp := filepath.Clean(p.Path)
		if abs == pp || strings.HasPrefix(abs, pp+string(filepath.Separator)) {
			if best == nil || len(pp) > bestLen {
				best = p
				bestLen = len(pp)
			}
		}
	}
	return best
}

// resolveTaskProject picks the project for a task command: the -p flag
// when given, otherwise the project containing the current directory.
func resolveTaskProject(f *store.File, name string) (*store.Project, error) {
	if name != "" {
		i, err := f.ResolveIndex(name)
		if err != nil {
			return nil, err
		}
		return &f.Projects[i], nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if p := projectForDir(f, wd); p != nil {
		return p, nil
	}
	return nil, fmt.Errorf("not inside a tracked project — run from inside one or pass -p <project>")
}

func parseTaskID(s string) (int, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid task id %q (expected a number like 3)", s)
	}
	return n, nil
}

func taskByID(tf *tasks.File, project string, id int) (*tasks.Task, int, error) {
	i := tf.Find(project, id)
	if i < 0 {
		return nil, -1, fmt.Errorf("%s has no task #%d (try `deva tasks %s`)", project, id, project)
	}
	return &tf.Tasks[i], i, nil
}

// --- deva tasks -----------------------------------------------------------

func cmdTasks(cfg *config, args []string) int {
	fs := newFlagSet("tasks", "tasks [project] [flags]\n  list tasks for one project, or all projects with --all")
	all := fs.Bool("all", false, "list tasks across every project")
	var statuses stringList
	fs.Var(&statuses, "status", "filter by status (idea|todo|doing|done; repeatable)")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() > 1 {
		return usageErr("tasks takes at most one project (or --all)")
	}
	if *all && fs.NArg() == 1 {
		return usageErr("use either a project name or --all, not both")
	}

	var wanted []string
	for _, s := range statuses {
		n, err := tasks.NormalizeStatus(s)
		if err != nil {
			return fail(err)
		}
		wanted = append(wanted, n)
	}
	match := func(t tasks.Task) bool {
		if len(wanted) == 0 {
			return true
		}
		for _, s := range wanted {
			if t.Status == s {
				return true
			}
		}
		return false
	}

	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}

	if *all {
		shown := make([]tasks.Task, 0, len(tf.Tasks))
		for _, t := range tf.Tasks {
			if match(t) {
				shown = append(shown, t)
			}
		}
		tasks.SortAll(shown)
		if *asJSON {
			return printJSON(shown)
		}
		if len(tf.Tasks) == 0 {
			fmt.Println(dim("no tasks tracked yet — run `deva task add \"...\"` inside a project"))
			return 0
		}
		if len(shown) == 0 {
			fmt.Println(dim("no tasks match those filters"))
			return 0
		}
		reg, err := load(cfg)
		if err != nil {
			return fail(err)
		}
		known := map[string]bool{}
		for _, p := range reg.Projects {
			known[p.Name] = true
		}
		renderAllTasks(shown, known)
		return 0
	}

	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	var proj *store.Project
	if fs.NArg() == 1 {
		i, err := reg.ResolveIndex(fs.Arg(0))
		if err != nil {
			return fail(err)
		}
		proj = &reg.Projects[i]
	} else {
		wd, err := os.Getwd()
		if err != nil {
			return fail(err)
		}
		proj = projectForDir(reg, wd)
		if proj == nil {
			return failf("not inside a tracked project — name one (`deva tasks <project>`) or pass --all")
		}
	}

	var projTasks []tasks.Task
	for _, t := range tf.Tasks {
		if t.Project == proj.Name {
			projTasks = append(projTasks, t)
		}
	}
	shown := make([]tasks.Task, 0, len(projTasks))
	for _, t := range projTasks {
		if match(t) {
			shown = append(shown, t)
		}
	}
	tasks.Sort(shown)
	if *asJSON {
		return printJSON(shown)
	}
	if len(projTasks) == 0 {
		fmt.Printf("%s no tasks for %s — try `deva task add \"...\"`\n", dim("·"), bold(proj.Name))
		return 0
	}
	if len(shown) == 0 {
		fmt.Println(dim("no tasks match those filters"))
		return 0
	}
	renderProjectTasks(proj.Name, shown, len(wanted) > 0)
	return 0
}

// --- deva task ... --------------------------------------------------------

func cmdTask(cfg *config, args []string) int {
	if len(args) == 0 {
		return usageErr("task needs a subcommand: add, move, done, edit, rm")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "add":
		return cmdTaskAdd(cfg, rest)
	case "move":
		return cmdTaskMove(cfg, rest)
	case "done":
		return cmdTaskDone(cfg, rest)
	case "edit":
		return cmdTaskEdit(cfg, rest)
	case "rm", "remove", "delete":
		return cmdTaskRm(cfg, rest)
	case "help", "-h", "--help":
		usage()
		return 0
	default:
		return usageErr("unknown task subcommand %q (add|move|done|edit|rm)", sub)
	}
}

func cmdTaskAdd(cfg *config, args []string) int {
	fs := newFlagSet("task add", "task add \"title\" [flags]\n  add a task to a project")
	var project string
	addProjectFlag(fs, &project)
	status := fs.String("status", "todo", "initial status (idea|todo|doing|done)")
	priority := fs.String("priority", "normal", "priority (high|normal|low)")
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	title, err := tasks.CleanTitle(strings.Join(fs.Args(), " "))
	if err != nil {
		return usageErr("%v", err)
	}
	st, err := tasks.NormalizeStatus(*status)
	if err != nil {
		return fail(err)
	}
	pr, err := tasks.NormalizePriority(*priority)
	if err != nil {
		return fail(err)
	}
	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	proj, err := resolveTaskProject(reg, project)
	if err != nil {
		return fail(err)
	}
	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}

	now := time.Now().Local()
	t := tasks.Task{
		ID:        tf.AllocateID(proj.Name),
		Project:   proj.Name,
		Title:     title,
		Status:    st,
		Priority:  pr,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if st == "done" {
		d := now
		t.DoneAt = &d
	}
	tf.Tasks = append(tf.Tasks, t)
	if err := saveTasks(cfg, tf); err != nil {
		return fail(err)
	}
	fmt.Printf("%s %s  %s  %s %s\n",
		green("✓"), bold(fmt.Sprintf("%s #%d", proj.Name, t.ID)), t.Title,
		taskStatusColor(t.Status, "["+t.Status+"]"), dim("("+t.Priority+")"))
	return 0
}

func cmdTaskMove(cfg *config, args []string) int {
	fs := newFlagSet("task move", "task move <id> <status> [flags]\n  change a task's status")
	var project string
	addProjectFlag(fs, &project)
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() != 2 {
		return usageErr("task move needs an id and a status (%s)", strings.Join(tasks.Statuses, "|"))
	}
	id, err := parseTaskID(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	st, err := tasks.NormalizeStatus(fs.Arg(1))
	if err != nil {
		return fail(err)
	}
	return moveTask(cfg, project, id, st)
}

func cmdTaskDone(cfg *config, args []string) int {
	fs := newFlagSet("task done", "task done <id> [flags]\n  mark a task done")
	var project string
	addProjectFlag(fs, &project)
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() != 1 {
		return usageErr("task done needs exactly one id")
	}
	id, err := parseTaskID(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	return moveTask(cfg, project, id, "done")
}

func moveTask(cfg *config, projectName string, id int, status string) int {
	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	proj, err := resolveTaskProject(reg, projectName)
	if err != nil {
		return fail(err)
	}
	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}
	t, _, err := taskByID(tf, proj.Name, id)
	if err != nil {
		return fail(err)
	}
	now := time.Now().Local()
	t.Status = status
	t.UpdatedAt = now
	if status == "done" {
		if t.DoneAt == nil {
			d := now
			t.DoneAt = &d
		}
	} else {
		t.DoneAt = nil
	}
	if err := saveTasks(cfg, tf); err != nil {
		return fail(err)
	}
	fmt.Printf("%s %s %s → %s\n", green("✓"), bold(fmt.Sprintf("#%d", t.ID)), t.Title,
		taskStatusColor(t.Status, t.Status))
	return 0
}

func cmdTaskEdit(cfg *config, args []string) int {
	fs := newFlagSet("task edit", "task edit <id> [flags]\n  change a task's title, priority or status")
	var project string
	addProjectFlag(fs, &project)
	title := fs.String("title", "", "new title")
	priority := fs.String("priority", "", "priority (high|normal|low)")
	status := fs.String("status", "", "status (idea|todo|doing|done)")
	set, code := parseFlags(fs, args)
	if code >= 0 {
		return code
	}
	if fs.NArg() != 1 {
		return usageErr("task edit needs exactly one id")
	}
	if !set["title"] && !set["priority"] && !set["status"] {
		return failf("nothing to change — try --title, --priority, --status")
	}
	id, err := parseTaskID(fs.Arg(0))
	if err != nil {
		return fail(err)
	}

	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	proj, err := resolveTaskProject(reg, project)
	if err != nil {
		return fail(err)
	}
	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}
	t, _, err := taskByID(tf, proj.Name, id)
	if err != nil {
		return fail(err)
	}

	if set["title"] {
		clean, err := tasks.CleanTitle(*title)
		if err != nil {
			return fail(err)
		}
		t.Title = clean
	}
	if set["priority"] {
		pr, err := tasks.NormalizePriority(*priority)
		if err != nil {
			return fail(err)
		}
		t.Priority = pr
	}
	if set["status"] {
		st, err := tasks.NormalizeStatus(*status)
		if err != nil {
			return fail(err)
		}
		t.Status = st
		now := time.Now().Local()
		if st == "done" {
			if t.DoneAt == nil {
				t.DoneAt = &now
			}
		} else {
			t.DoneAt = nil
		}
	}
	t.UpdatedAt = time.Now().Local()
	if err := saveTasks(cfg, tf); err != nil {
		return fail(err)
	}
	fmt.Printf("%s %s  %s  %s %s\n",
		green("✓"), bold(fmt.Sprintf("#%d", t.ID)), t.Title,
		taskStatusColor(t.Status, "["+t.Status+"]"), dim("("+t.Priority+")"))
	return 0
}

func cmdTaskRm(cfg *config, args []string) int {
	fs := newFlagSet("task rm", "task rm <id> [flags]\n  remove a task")
	var project string
	addProjectFlag(fs, &project)
	if _, code := parseFlags(fs, args); code >= 0 {
		return code
	}
	if fs.NArg() != 1 {
		return usageErr("task rm needs exactly one id")
	}
	id, err := parseTaskID(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	reg, err := load(cfg)
	if err != nil {
		return fail(err)
	}
	proj, err := resolveTaskProject(reg, project)
	if err != nil {
		return fail(err)
	}
	tf, err := loadTasks(cfg)
	if err != nil {
		return fail(err)
	}
	t, i, err := taskByID(tf, proj.Name, id)
	if err != nil {
		return fail(err)
	}
	title := t.Title
	tf.Tasks = append(tf.Tasks[:i], tf.Tasks[i+1:]...)
	if err := saveTasks(cfg, tf); err != nil {
		return fail(err)
	}
	fmt.Printf("%s removed %s %s\n", green("✓"), bold(fmt.Sprintf("#%d", id)), title)
	return 0
}
