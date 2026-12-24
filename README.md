# deva

**deva** — your dev assistant, and the keeper of your project universe.

You have made far too many projects, and you have zero clue what half of them
are anymore. deva lives in your terminal and remembers for you: what each
project is, where it lives, what state it is in, when you last touched it,
and what still needs doing on it.

It gives you a full-screen terminal UI with a kanban board for tasks, plus
plain CLI commands when you just want to script something. Everything stays
on your own disk.

Run `deva` on a terminal to open the TUI. `deva list` prints a plain table
instead, and is also what plain `deva` falls back to when its output is piped.

## Install

```sh
go install github.com/fabcode246/deva@latest
```

Or from a checkout:

```sh
go build -o ~/go/bin/deva .
```

Go 1.26 or newer is required (Go's automatic toolchain download will fetch it
if needed). The TUI uses Bubble Tea v2 and Lip Gloss v2; everything else is
from the standard library.

## Quick start

```sh
deva scan ~/dev              # register projects under a directory
deva                         # open the TUI
deva show dishpit            # details and language breakdown
deva find dashboards         # search names, descriptions, tags, languages, paths
deva state tideline paused
deva list --older-than 90d   # projects untouched for 90+ days
```

### Language breakdown

`deva show` reports how much of a project is written in each language,
measured by source bytes like GitHub's repository language bar, and colours
the bars with Linguist's palette. Build output, dependency directories
(`node_modules`, `vendor`, `target`, ...) and dot-directories are skipped so
generated code does not skew the result.

![deva show — project details with language breakdown](command-show.png)

The same numbers are stored in the project's JSON (`languages`), so they are
available through `deva list --json` as well.

## Commands

| command | description |
| --- | --- |
| `deva` | open the TUI on a terminal; print the project table when piped |
| `deva add [path]` | track a directory (prompts for description and state on a TTY) |
| `deva scan [dir]` | track that project, or every project under a directory (`--depth 2`, `--dry-run`) |
| `deva show <project>` | details: language breakdown, tags, branch, last commit |
| `deva find <query>` | search names, descriptions, tags, languages and paths |
| `deva list` | supports `--state`, `--tag`, `--older-than 90d`, `--sort`, `--json` |
| `deva edit <project>` | `--desc`, `--state`, `--tag`, `--untag`, `--rename`, `--path` |
| `deva state <project> <state>` | change state: `idea`, `active`, `paused`, `done`, `archived` |
| `deva refresh [project]` | re-read languages, tags, git status and activity (`--redesc`) |
| `deva rm <project>` | stop tracking (files are untouched; `--force` also removes tasks) |
| `deva path` / `deva cd` | print the directory / a `cd` command for `eval` |
| `deva states` | count projects in each state |
| `deva tasks [project]` | task list grouped by status (`--all`, `--status`, `--json`) |
| `deva task add "title"` | add a task (`--status`, `--priority`, `-p`) |
| `deva task move <id> <status>` | move a task between `idea`, `todo`, `doing` and `done` |
| `deva task done <id>` | shorthand for `move <id> done` |
| `deva task edit <id>` | change `--title`, `--priority`, `--status` |
| `deva task rm <id>` | remove a task |
| `deva tui [project]` | interactive project browser and task board (`board`, `kanban` aliases) |

Project names do not have to be exact: `deva trel` finds `trellis` and
`deva obs` finds `observatory`. `deva <name>` is shorthand for
`deva show <name>`.

## Tasks

Each project has its own task list with four statuses, in order: `idea`,
`todo`, `doing`, `done`. New tasks start in `todo` with `normal` priority;
priority can be `high`, `normal` or `low`.

```sh
cd ~/chronos
deva task add "Naval combat prototype" --priority high
deva task add "Trade UI expansion" --status idea --priority low
deva task add "Save/load system"
deva task done 3
deva tasks
```

```
chronos — 3 tasks · 1 idea · 1 todo · 1 done

IDEA (1)
    #2  Trade UI expansion      low

TODO (1)
    #1  Naval combat prototype  high

DONE (1)
  ✓ #3  Save/load system        normal
```

- Task commands run inside a tracked project pick that project from the
  current directory. Use `-p <project>` to target another one, for example
  `deva task add -p chronos "Naval combat prototype"`.
- `deva tasks <project>` works from anywhere, `deva tasks --all` lists tasks
  across all projects with a `PROJECT` column, and `--status doing` (repeatable
  or comma-separated) filters by status.
- Task IDs are per-project integers and deleted IDs are not reused. Marking a
  task `done` sets `done_at`; moving it out of `done` clears it again.
- Renaming a project with `deva edit <project> --rename <new>` moves its tasks
  with it. `deva rm` refuses to remove a project that still has tasks unless
  `--force` is given, which removes both the project and its tasks.
- `deva tasks --json` (and `--all --json`) outputs the raw task objects.

## TUI

`deva tui` (or plain `deva`, `deva board`, `deva kanban`) opens a full-screen
terminal UI built with [Bubble Tea v2](https://charm.land) and Lip Gloss v2.
It starts on a list of tracked projects. If you run it inside a tracked
project directory, or pass a project name (`deva tui fewtiles`), it opens that
project's task board directly.

### Projects view

The projects screen shows every tracked project with its state, tags, last
activity and description. Use `j`/`k` or the arrow keys to move the selection
and `enter` to open the selected project's task board. `a` opens the
add-project form, `e` edits the selected project, `s` cycles its state
(`idea → active → paused → done → archived`), `r` reloads from disk, and `q`
quits.

![deva TUI — projects view](TUI-menu.png)

### Task board

The board shows the project's tasks in four kanban columns: `idea`, `todo`,
`doing`, `done`.

![deva TUI — kanban task board](TUI-tasks.png)

| key | action |
| --- | --- |
| `h` / `l` or `←` / `→` | switch column |
| `j` / `k` or `↓` / `↑` | move between cards |
| `H` / `L` or `[` / `]` | move the selected card one column left or right |
| `a` | add a task in the current column (inline input, `ctrl+s` saves) |
| `e` | edit the selected task's title (`ctrl+s` saves) |
| `p` | cycle priority: normal → high → low |
| `s` | cycle the project's state |
| `d` then `y` | delete the selected task (asks for confirmation) |
| `tab` / `shift+tab` | next / previous project's board |
| `r` | reload projects and tasks from disk |
| `esc` | return to the projects view |
| `q` / `ctrl+c` | quit |

### Project forms

Pressing `a` or `e` on the projects view opens a form with fields for path,
name, description, state and tags. When adding a project, the path defaults
to the directory `deva` was started from, a blank name uses the directory
name, and a blank description is taken from the README. Languages, git state
and last activity are detected automatically. Editing a project's name moves
its tasks along with it.

- `↑` / `↓` select a field.
- `enter` toggles editing for the selected field: press it once to start
  typing, and again to stop editing while staying on the same field. Typing,
  cursor movement, backspace, delete and `ctrl+u` only do something while
  editing.
- `tab` and `shift+tab` cycle through suggestions for the focused field
  (falling back to moving between fields when there are none).
- `ctrl+s` saves the form. `esc` cancels it. `enter` never saves.

The focused field shows a `suggest:` line. For `path`, it lists matching
directories (type `/` after applying one to step into it). For `state`, it
lists the built-in states plus any custom states already used by projects.
For `tags`, it lists tags from the catalog that match what you have typed so
far, skipping tags already earlier in the list.

Changes in the TUI are written to `tasks.json` or `projects.json`
immediately. If the terminal is too narrow for four columns, the board asks
you to widen it.

## Detection

`deva add`, `deva scan` and `deva refresh` inspect the directory and fill in:

- **Languages and tags.** Byte share per language, largest first. The top
  2–3 languages (each at least 2% of the code) become project tags
  automatically, which is why `deva list --tag lua` works without any manual
  tagging. Your own `--tag` values sit alongside them, and `refresh` replaces
  old language tags rather than adding duplicates. Tags are always lowercase
  (existing mixed-case tags are converted when the registry is loaded or
  saved), and every tag ever used is kept in the registry's sorted
  `tag_catalog` so the TUI can suggest it later.
- **Git.** Current branch, whether the working tree is dirty, the last commit
  message and time, and the `origin` URL.
- **Last activity.** The later of the last commit time and the newest file
  modification time, ignoring `node_modules`, `target`, `.git` and similar
  directories.
- **Description.** The first line of prose in the README, skipping badges and
  images and truncating to one line. You can override it with
  `deva edit <project> --desc "..."`.

Detection is best-effort: a missing README, an absent git repository or a
malformed manifest only means fewer fields are filled in.

## States

The default states are `idea`, `active`, `paused`, `done` and `archived`, and
you can also type your own. Default states have their own colours; custom
states are shown in magenta so typos are easy to spot. deva warns about
unknown states on the CLI but does not reject them.

## Storage

Two JSON files hold everything:

```
~/.config/deva/projects.json   # project registry and tag_catalog
~/.config/deva/tasks.json      # all task lists
```

Use `--config <file>` or `DEVA_CONFIG` to point the registry somewhere else;
the task file follows as `tasks.json` next to it, or can be set directly with
`--tasks-config <file>` or `DEVA_TASKS`. Colour is turned off automatically
when stdout is not a terminal, or with `NO_COLOR` / `--no-color`.

## Shell integration

```sh
# ~/.zshrc or ~/.bashrc
d() { eval "$(deva cd "$@")"; }   # d trellis
```

`deva cd` prints `cd -- '/path/to/project'`, which handles spaces and
apostrophes in paths.

## OpenCode plugin

`integrations/opencode/` contains an OpenCode v2 plugin that exposes deva to
an OpenCode agent as a `deva` tool namespace for browsing projects and
managing tasks. Copy or symlink the directory to
`~/.config/opencode/plugins/deva`; OpenCode loads global plugins from there
automatically. See
[`integrations/opencode/README.md`](integrations/opencode/README.md) for the
tool list and options.

## Development

```sh
go test ./...      # unit and end-to-end tests
go vet ./...
```

The code is organised by responsibility: `internal/detect` inspects
directories, `internal/store` handles projects, `internal/tasks` handles
tasks, and `internal/tui` is the Bubble Tea interface. The root package is
the CLI itself: `main.go` handles dispatch, `commands.go` has project
commands, `tasks_cmd.go` has task commands, `tui_cmd.go` launches the TUI and
`render.go` contains the terminal output helpers.

## Licence

MIT. See [LICENSE](LICENSE).
