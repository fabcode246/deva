# opencode-deva

OpenCode plugin that gives the agent a `deva` tool namespace for keeping
track of the user's projects and their tasks through the `deva` CLI.

Installed as a global local plugin at
`~/.config/opencode/plugins/deva/`; OpenCode discovers it automatically.
Verify with `opencode plugin list` (it should list `deva`).

## Tools

Projects:

| tool | what it does |
| --- | --- |
| `deva_list` | list tracked projects (`state`, `tag`, `older_than`, `sort`, `json`) |
| `deva_show` | full detail for one project |
| `deva_find` | search projects |
| `deva_add` | track a directory (non-interactive; auto-detects languages/git/README) |
| `deva_edit` | change description, state, tags, name or path |
| `deva_refresh` | re-read languages, tags, git status and last activity |
| `deva_scan` | discover projects under a directory (`depth`, `state`, `dry_run`) |
| `deva_rm` | stop tracking (`force` also deletes the project's tasks) |

Tasks:

| tool | what it does |
| --- | --- |
| `deva_tasks` | list tasks for a project (`all`, `statuses`, `json`) |
| `deva_task_add` | add a task (`title`, optional `project`, `status`, `priority`) |
| `deva_task_move` | move a task to `idea` / `todo` / `doing` / `done` |
| `deva_task_edit` | change a task's title, priority or status |
| `deva_task_rm` | remove a task |

Task tools omit `project` to use the tracked project containing the
current OpenCode location (the plugin spawns deva with that directory as
cwd). Pass `project` explicitly from anywhere else.

## How it runs

Every tool spawns the deva binary directly with an argv array (no shell),
with `--no-color`, and returns its stdout/stderr. Errors include the
non-zero exit code and deva's message. Tools run with `codemode: false` so
they are directly callable by the agent.

Binary resolution: `options.binary` → `DEVA_BIN` → `~/go/bin/deva` if it
exists → `deva` on `PATH`.

## Options

Defaults work with no configuration. To override, add the plugin to
`~/.config/opencode/opencode.jsonc`:

```jsonc
{
  "plugins": [
    {
      "package": "./plugins/deva",
      "options": {
        "binary": "/home/me/go/bin/deva",
        "registry": "/home/me/.config/deva/projects.json",
        "tasks": "/home/me/.config/deva/tasks.json"
      }
    }
  ]
}
```

`DEVA_CONFIG` / `DEVA_TASKS` from the server environment are inherited too.
