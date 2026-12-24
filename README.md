# deva

**deva** — *dev assistant*, and the keeper of your project universe.

You have made far too many projects. You have zero clue what each one is.
deva lives in your terminal and remembers: what it is, where it lives, what
state it is in, and when you last touched it.

```
$ deva list

NAME         STATE   TAGS                           LAST ACTIVE  BRANCH  DESCRIPTION
observatory  active  typescript, javascript, css    6m ago       main    Real-time metrics dashboards for homelab folks
trellis      active  go, bubbletea                  12m ago      main *  A tiny git worktree gardener for messy branch habits
tideline     paused  python, pandas                 3d ago       -       Tidal model ingestion pipeline
zapkit       idea    zig                            2w ago       -       A slightly faster arena allocator experiment

4 projects · 2 active · 1 idea · 1 paused
```

Run plain `deva` on a terminal and you get the full-screen TUI instead;
`deva list` prints the table above (and is also what `deva` falls back to
when piped). Everything on that line is either typed by you or read off the
disk — deva never phones home, never runs a daemon, and never asks for a
login.

## Install

```sh
go install github.com/fabcode246/deva@latest   # or, from a checkout:
go build -o ~/go/bin/deva .
```

Single binary. Requires Go 1.26+ (the main TUI dependencies use it; Go
toolchain auto-download handles it). The TUI uses Bubble Tea v2 + Lip
Gloss v2; everything else is Go's standard library.

## The loop

```sh
deva scan ~/dev            # point it at your project folder, once
deva                      # open the TUI (piped: list projects)
deva show trellis         # what is this thing, exactly?
deva find dashboards      # which one was the graphs one?
deva state tideline paused # it is half-finished, admit it
deva list --older-than 90d # what have I abandoned?
deva show dishpit         # and the breakdown of what it is made of
```

### The breakdown

`deva show` measures a project the way GitHub measures a repository: bytes
per language, summed across the source tree and drawn with Linguist's own
colours. Build output, `node_modules`, `vendor` and dot-directories are
excluded, so generated files do not lie about what you actually wrote.

![deva show — project details with language breakdown](command-show.png)

```
$ deva show dishpit

dishpit  [active]
/home/you/dishpit

  The same dish pit, in three.js.  Same rules, same numbers, one rack, a six-deep

  tags          javascript, css, html
  languages     javascript   █████████████████████    88.2%
                css          ██                        6.9%
                html         █                         3%
                shell        █                         1.1%
                python       █                         0.8%
  branch        main (clean)
  last commit   2026-12-14 14:22  dev server: no-store headers; sponge home falls back…
  last active   2d ago
```

Percentages live in the registry too (`languages` in the JSON), so
`deva list --json` can be piped straight into whatever you like.

## Commands

| command | what it does |
| --- | --- |
| `deva` | open the TUI on a terminal; lists projects when piped |
| `deva add [path]` | track a directory; prompts for description and state on a TTY |
| `deva scan [dir]` | track that project, or every project under a directory (`--depth 2`, `--dry-run`) |
| `deva show <project>` | full detail: language breakdown, tags, branch, last commit |
| `deva find <query>` | search names, descriptions, tags, languages and paths |
| `deva list` | with `--state`, `--tag`, `--older-than 90d`, `--sort`, `--json` |
| `deva edit <project>` | `--desc`, `--state`, `--tag`, `--untag`, `--rename`, `--path` |
| `deva state <project> <state>` | move it through idea → active → paused → done → archived |
| `deva refresh [project]` | re-read languages, tags, git status and last activity (`--redesc`) |
| `deva rm <project>` | stop tracking — your files are never touched (`--force` also deletes its tasks) |
| `deva path` / `deva cd` | print the directory / a `cd` line for `eval` |
| `deva states` | how many projects are in each state |
| `deva tasks [project]` | a project's tasks grouped by status (`--all`, `--status`, `--json`) |
| `deva task add "title"` | add a task (`--status`, `--priority`, `-p`) |
| `deva task move <id> <status>` | move a task between idea / todo / doing / done |
| `deva task done <id>` | shorthand for `move <id> done` |
| `deva task edit <id>` | change `--title`, `--priority`, `--status` |
| `deva task rm <id>` | remove a task |
| `deva tui [project]` | interactive project browser + kanban task board (`board` / `kanban` aliases) |

Project names resolve loosely: `deva trel` finds `trellis`, `deva obs`
finds `observatory`, and `deva <name>` is a shortcut for `deva show <name>`.

## Tasks

Every project can carry its own to-do / feature list:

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

- Statuses, in order: `idea` → `todo` → `doing` → `done`. New tasks
  default to `todo`; priority defaults to `normal` (`high`, `normal`, `low`).
- Task commands infer the project from the current directory when run
  inside a tracked one; pass `-p <project>` to target another:
  `deva task add -p chronos "Naval combat prototype"`.
- `deva tasks <project>` works from anywhere, `deva tasks --all` shows every
  project with a `PROJECT` column, and `--status doing` (repeatable or
  comma-separated) filters.
- IDs are per-project integers; deleted IDs are not handed out again.
  `done_at` is set on completion and cleared when moved out of `done`.
- Renaming a project with `deva edit <project> --rename <new>` moves its
  tasks along. `deva rm` refuses to remove a project that still has tasks
  unless you pass `--force`, which deletes the project and its tasks.
- `deva tasks --json` (and `--all --json`) prints raw task objects.

## TUI

`deva tui` (or plain `deva`, or `deva board` / `deva kanban`) opens a
full-screen terminal UI built with [Bubble Tea v2](https://charm.land) and
Lip Gloss v2.

![deva TUI — projects view](TUI-menu.png)

- **Projects view** — every tracked project with state, tags, last activity
  and description. `j/k` or arrows select, `enter` opens its board, `a`
  opens the add-project form, `e` opens the edit form for the selected
  project, `s` cycles its state (`idea → active → paused → done → archived`),
  `r` reloads from disk, `q` quits.
  - **Add project** — path (prefilled with the launch directory), name,
    description, state and tags. Blank name defaults to the directory name;
    blank description comes from the README; languages, git and last
    activity are detected automatically.
  - **Edit project** — change path, name (tasks follow a rename),
    description, state or tags.
  - **Suggestions** — the focused field shows a `suggest:` line: matching
    directories for `path` (type `/` after a suggestion to descend into it),
    known states for `state` (including custom states already in use), and
    catalog tags for `tags` (matching what you have typed, skipping tags
    already in the list). `tab` cycles and applies the next suggestion,
    `shift+tab` cycles backward.
  - **Form keys** — `↑`/`↓` select a field; `enter` toggles editing for
    the selected field (press it once to type, again to stop editing while
    staying on that field). Typing, `←`/`→`/`home`/`end`, `backspace`,
    `delete` and `ctrl+u` only act while editing. `tab`/`shift+tab` cycle
    suggestions (falling back to field movement when the focused field has
    none), **`ctrl+s` saves**, `esc` cancels the form. `enter` never saves.
- **Board view** — the selected project's tasks as four kanban columns:
  `idea`, `todo`, `doing`, `done`. `s` also cycles the project's state here.

```
deva  ·  fewtiles [active]  ·  zig, javascript, python                  1/3 done
Generate UI on the fly, build good looking interfaces without any efforts.
╭──────────────────────╮ ╭──────────────────────╮ ╭──────────────────────╮ ╭──────────────────────╮
│ IDEA (0)             │ │ TODO (1)             │ │ DOING (1)            │ │ DONE (1)             │
│                      │ │                      │ │                      │ │                      │
│  (empty)             │ │▸ #2  Polish layout   │ │  #1  Wire TUI high   │ │  #3  Ship kanban     │
╰──────────────────────╯ ╰──────────────────────╯ ╰──────────────────────╯ ╰──────────────────────╯
```

![deva TUI — kanban task board](TUI-tasks.png)

Board keys:

| key | action |
| --- | --- |
| `h` / `l` (or `←` / `→`) | switch column |
| `j` / `k` (or `↓` / `↑`) | move between cards |
| `H` / `L` (or `[` / `]`) | move the selected card one column left/right |
| `a` | add a task in the current column (inline input, `ctrl+s` saves) |
| `e` | edit the selected task's title (`ctrl+s` saves) |
| `p` | cycle priority normal → high → low |
| `s` | cycle the project's state |
| `d` then `y` | delete the selected task (with confirmation) |
| `tab` / `shift+tab` | next / previous project's board |
| `r` | reload projects and tasks from disk |
| `esc` | back to projects view |
| `q` / `ctrl+c` | quit |

`deva tui` starts on the projects view; `deva tui <project>` opens that
project's board directly, and running `deva tui` inside a tracked project
directory opens its board too. Changes are saved to `tasks.json`
immediately. If the terminal is too narrow for four columns, the board asks
you to widen it.

## What it auto-detects

- **Languages & tags** — byte share per language, largest first, the same
  measurement as GitHub's repository overview. The top 2–3 languages
  (each at least 2% of the code) are added to the project's tags
  automatically, so `deva list --tag lua` works out of the box. Your own
  `--tag`s sit alongside them, and `refresh` swaps old language tags for
  new ones instead of piling them up. Tags are always lowercase (existing
  mixed-case tags are migrated on load/save), and every tag ever used is
  remembered in the registry's sorted `tag_catalog` for TUI suggestions.
- **Git** — branch, dirty/clean, last commit message and time, `origin` URL.
- **Last activity** — the later of the last commit and the newest file
  mtime, skipping `node_modules`, `target`, `.git` and friends.
- **Description** — the first line of prose in your README, badges and
  images skipped, truncated to one line. You can always override it:
  `deva edit x --desc "the real description"`.

Detection is best effort and never fails: a corrupt `package.json` or an
absent repository just means fewer fields.

## States

`idea`, `active`, `paused`, `done`, `archived` — plus any custom state you
type. The default states get colours; anything else is magenta, so typos
stand out (deva warns but does not stop you).

## Storage

Two JSON files you can read, grep, diff and commit to your dotfiles:

```
~/.config/deva/projects.json   # the project registry (+ tag_catalog)
~/.config/deva/tasks.json      # task lists, one file for all projects
```

Override the registry with `--config <file>` or `DEVA_CONFIG`; the task
store follows as `tasks.json` beside it, or set `--tasks-config <file>` /
`DEVA_TASKS` explicitly. Colour is disabled automatically when stdout is
not a terminal, or with `NO_COLOR` / `--no-color`.

## Shell integration

```sh
# ~/.zshrc or ~/.bashrc
d() { eval "$(deva cd "$@")"; }   # d trellis
```

`deva cd` prints `cd -- '/path/to/project'`, so it survives spaces and
apostrophes in paths.

## OpenCode plugin

`integrations/opencode/` is an OpenCode v2 plugin that gives the agent a
`deva` tool namespace (project browser + task management) by wrapping this
CLI. Copy or symlink it to `~/.config/opencode/plugins/deva`; OpenCode
discovers global plugins there automatically. See
[`integrations/opencode/README.md`](integrations/opencode/README.md) for
the tool list and options.

## Development

```sh
go test ./...      # unit + end-to-end tests
go vet ./...
```

The code is split four ways: `internal/detect` reads directories,
`internal/store` owns the project registry, `internal/tasks` owns the
task store, `internal/tui` is the Bubble Tea interface, and the root
package is the CLI (dispatch in `main.go`, project commands in
`commands.go`, task commands in `tasks_cmd.go`, `cmdTUI` in `tui_cmd.go`,
output in `render.go`).

## Licence

MIT — see [LICENSE](LICENSE).
