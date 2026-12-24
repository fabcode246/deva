// deva tracks the projects scattered across your disk: what each one is,
// where it lives, what state it is in, and when you last touched it.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

const version = "0.1.0"

type config struct {
	storePath     string
	tasksPath     string
	tasksExplicit bool
	noColor       bool
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(argv []string) int {
	cfg := &config{storePath: store.DefaultPath()}
	args := stripGlobals(argv, cfg)
	if !cfg.tasksExplicit {
		cfg.tasksPath = tasks.DefaultPath(cfg.storePath)
	}
	initColor(cfg.noColor)

	if len(args) == 0 {
		// Plain `deva` opens the TUI on a terminal. When piped or
		// scripted, fall back to the list so shell pipelines keep working.
		if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
			return cmdTUI(cfg, nil)
		}
		return cmdList(cfg, nil)
	}
	cmd, rest := args[0], args[1:]

	switch cmd {
	case "add":
		return cmdAdd(cfg, rest)
	case "list", "ls":
		return cmdList(cfg, rest)
	case "show", "info":
		return cmdShow(cfg, rest)
	case "find", "search", "grep":
		return cmdFind(cfg, rest)
	case "scan", "discover":
		return cmdScan(cfg, rest)
	case "refresh", "sync":
		return cmdRefresh(cfg, rest)
	case "edit", "set":
		return cmdEdit(cfg, rest)
	case "state":
		return cmdState(cfg, rest)
	case "rm", "remove", "delete":
		return cmdRm(cfg, rest)
	case "path":
		return cmdPath(cfg, rest)
	case "cd":
		return cmdCd(cfg, rest)
	case "states":
		return cmdStates(cfg, rest)
	case "tasks":
		return cmdTasks(cfg, rest)
	case "task", "todo":
		return cmdTask(cfg, rest)
	case "tui", "board", "kanban":
		return cmdTUI(cfg, rest)
	case "help", "-h", "--help":
		usage()
		return 0
	case "version", "-v", "--version":
		fmt.Println("deva", version)
		return 0
	}

	// Not a command: maybe it is a project name (`deva mything`).
	f, err := store.Load(cfg.storePath)
	if err != nil {
		return fail(err)
	}
	if len(f.Projects) > 0 {
		if i, rerr := f.ResolveIndex(cmd); rerr == nil {
			return renderOne(f, i)
		}
	}
	fmt.Fprintf(os.Stderr, "deva: unknown command %q\n\n", cmd)
	usage()
	return 2
}

// renderOne is the `deva <project>` shortcut.
func renderOne(f *store.File, i int) int {
	return showProject(f, i)
}

// stripGlobals pulls global flags out of argv, leaving the subcommand
// and its own flags untouched.
func stripGlobals(argv []string, cfg *config) []string {
	out := make([]string, 0, len(argv))
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--no-color":
			cfg.noColor = true
		case a == "--config" && i+1 < len(argv):
			cfg.storePath = argv[i+1]
			i++
		case strings.HasPrefix(a, "--config="):
			cfg.storePath = strings.TrimPrefix(a, "--config=")
		case a == "--tasks-config" && i+1 < len(argv):
			cfg.tasksPath = argv[i+1]
			cfg.tasksExplicit = true
			i++
		case strings.HasPrefix(a, "--tasks-config="):
			cfg.tasksPath = strings.TrimPrefix(a, "--tasks-config=")
			cfg.tasksExplicit = true
		default:
			out = append(out, a)
		}
	}
	return out
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "error:", err)
	return 1
}

func failf(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", a...)
	return 1
}

// usageErr reports a malformed invocation. Exit code 2 follows the
// getopt convention for usage errors.
func usageErr(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "deva: "+format+"\n", a...)
	fmt.Fprintln(os.Stderr, "run `deva help` for usage")
	return 2
}

func usage() {
	fmt.Print(`deva — the keeper of your project universe

deva is your dev assistant: it remembers what every project on your disk
actually is, so you stop opening twelve folders to rediscover twelve
half-finished ideas.

usage:
  deva                       open the TUI (when piped: list projects)
  deva list                  list all projects in the terminal
  deva add [path]            track a directory (auto-detects languages, git, activity)
  deva scan [dir]            track every project directly under a directory
  deva show <project>        full detail for one project
  deva find <query>          search names, descriptions, tags, languages, paths
  deva list [--state s] [--tag t] [--older-than 30d] [--sort field] [--json]

  deva edit <project> --desc "..." --state active --tag cli
  deva state <project> <state>
  deva refresh [project]     re-read languages, git status and last activity
  deva rm <project>          stop tracking (never deletes files)

  deva path <project>        print the directory
  deva cd <project>          print a cd line: eval "$(deva cd <project>)"
  deva states                count projects per state

tasks:
  deva tasks [project]       this project's tasks, grouped by status
  deva tasks --all           every project's tasks, with a PROJECT column
  deva tasks --status doing  filter by status (repeatable or comma-separated)
  deva tasks --json          raw task objects for scripting

  deva task add "title"      add a task (default: todo, normal priority)
  deva task add -p chronos "title" --status idea --priority high
  deva task move <id> <status>
  deva task done <id>        shorthand for move <id> done
  deva task edit <id> --title "..." --priority low --status doing
  deva task rm <id>

  task commands infer the project from the current directory; pass
  -p <project> to target another one.

tui:
  deva tui [project]         interactive project browser + kanban board
                             (also: deva board, deva kanban)

global flags:
  --config <file>            registry location (default ~/.config/deva/projects.json)
  --tasks-config <file>      task store location (default: tasks.json beside the registry)
  --no-color                 disable ANSI colour

states:   idea, active, paused, done, archived (custom states allowed)
statuses: idea, todo, doing, done
priority: high, normal, low
env:      DEVA_CONFIG, DEVA_TASKS, NO_COLOR
`)
}
