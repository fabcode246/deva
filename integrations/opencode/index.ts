/**
 * opencode-deva — let OpenCode keep track of the user's projects with deva.
 *
 * Registers a `deva` tool namespace that wraps the deva CLI:
 *   projects: list, show, find, add, edit, refresh, scan, rm
 *   tasks:    tasks, task_add, task_move, task_edit, task_rm
 *
 * Every tool shells out to the deva binary with an argv array (no shell),
 * from the OpenCode location directory, so cwd inference for tasks works
 * when OpenCode is opened inside a tracked project.
 */
import { spawn } from "node:child_process"
import { existsSync } from "node:fs"
import { homedir } from "node:os"
import { join } from "node:path"
import { Plugin } from "@opencode/plugin"

type Options = {
  /** Path to the deva binary. Defaults to DEVA_BIN, ~/go/bin/deva, then "deva". */
  binary?: string
  /** Registry file to use instead of deva's default (~/.config/deva/projects.json). */
  registry?: string
  /** Task store to use instead of tasks.json beside the registry. */
  tasks?: string
  /** Working directory for spawned commands. Defaults to ctx.location.directory. */
  cwd?: string
}

type RunResult = {
  code: number | null
  stdout: string
  stderr: string
  error?: string
}

const TASK_STATUSES = ["idea", "todo", "doing", "done"]
const PRIORITIES = ["high", "normal", "low"]
const SORTS = ["activity", "name", "state", "created", "path"]

function defaultBinary(): string {
  const gobin = join(homedir(), "go", "bin", "deva")
  return existsSync(gobin) ? gobin : "deva"
}

function runDeva(
  binary: string,
  globalArgs: string[],
  args: string[],
  cwd: string,
  signal?: AbortSignal,
): Promise<RunResult> {
  return new Promise((resolve) => {
    const child = spawn(binary, [...globalArgs, ...args], {
      cwd,
      env: process.env,
      stdio: ["ignore", "pipe", "pipe"],
    })
    let stdout = ""
    let stderr = ""
    let settled = false
    const finish = (r: RunResult) => {
      if (settled) return
      settled = true
      if (signal) signal.removeEventListener("abort", onAbort)
      resolve(r)
    }
    const onAbort = () => {
      try {
        child.kill("SIGTERM")
      } catch {
        /* already gone */
      }
    }
    if (signal) {
      if (signal.aborted) onAbort()
      else signal.addEventListener("abort", onAbort, { once: true })
    }
    child.stdout.on("data", (b) => {
      stdout += b.toString()
    })
    child.stderr.on("data", (b) => {
      stderr += b.toString()
    })
    child.on("error", (e) => finish({ code: -1, stdout, stderr, error: String(e) }))
    child.on("close", (code) => finish({ code, stdout, stderr }))
  })
}

function formatResult(r: RunResult): string {
  const out = [r.stdout.trim(), r.stderr.trim()].filter(Boolean).join("\n")
  if (r.error) {
    return `deva failed to run: ${r.error}\n(is deva installed and on PATH, or set the plugin's binary option?)`
  }
  if (r.code !== 0) return `deva exited with code ${r.code}\n${out}`.trim()
  return out || "(no output)"
}

function projectArgs(project?: string): string[] {
  return project ? ["-p", project] : []
}

const projectField = {
  type: "string",
  description: "Project name (loose names work: 'trel' matches 'trellis'). Omit to use the tracked project containing the current workspace.",
}

const taskStatusField = {
  type: "string",
  enum: TASK_STATUSES,
  description: "Task status: idea, todo, doing or done.",
}

const priorityField = {
  type: "string",
  enum: PRIORITIES,
  description: "Task priority: high, normal or low.",
}

export default Plugin.define({
  id: "deva",
  async setup(ctx) {
    const opts = (ctx.options ?? {}) as Options
    const binary = opts.binary || process.env.DEVA_BIN || defaultBinary()
    const globalArgs = ["--no-color"]
    if (opts.registry) globalArgs.push("--config", opts.registry)
    if (opts.tasks) globalArgs.push("--tasks-config", opts.tasks)
    const cwd = opts.cwd || ctx.location.directory

    await ctx.tool.transform((editor) => {
      editor.namespace({
        name: "deva",
        description: "Keep track of projects and their tasks with deva, the user's project keeper",
      })

      const add = (
        name: string,
        description: string,
        input: any,
        build: (raw: any) => string[],
      ) => {
        editor.add({
          name,
          description,
          options: { namespace: "deva", codemode: false },
          input,
          execute: async (raw: any, context: any) => {
            const args = build(raw ?? {})
            const r = await runDeva(binary, globalArgs, args, cwd, context?.signal)
            return { content: formatResult(r) }
          },
        })
      }

      // --- projects -------------------------------------------------------

      add(
        "list",
        "List projects tracked by deva: name, state, tags, last activity, git branch and description. Use this to see the user's project universe before adding, editing, or when the user asks what they have going on.",
        {
          type: "object",
          properties: {
            state: { type: "string", description: "Only projects in this state (e.g. active, paused, idea, done)." },
            tag: { type: "string", description: "Only projects carrying this tag (language tags such as 'lua' count)." },
            older_than: { type: "string", description: "Only projects untouched for at least this long (e.g. 30d, 12w, 6mo, 2y)." },
            sort: { type: "string", enum: SORTS, description: "Sort order (default: activity)." },
            json: { type: "boolean", description: "Return raw JSON instead of a table." },
          },
          additionalProperties: false,
        },
        (input) => {
          const args = ["list"]
          if (input.state) args.push("--state", String(input.state))
          if (input.tag) args.push("--tag", String(input.tag))
          if (input.older_than) args.push("--older-than", String(input.older_than))
          if (input.sort) args.push("--sort", String(input.sort))
          if (input.json) args.push("--json")
          return args
        },
      )

      add(
        "show",
        "Show deva's full details for one project: path, description, tags, language breakdown, git branch and last commit, last activity.",
        {
          type: "object",
          properties: { project: { type: "string", description: "Project name or unique fragment." } },
          required: ["project"],
          additionalProperties: false,
        },
        (input) => ["show", String(input.project)],
      )

      add(
        "find",
        "Search deva projects by name, description, tag, language, state or path.",
        {
          type: "object",
          properties: {
            query: { type: "string", description: "Text to search for." },
            json: { type: "boolean", description: "Return raw JSON instead of a table." },
          },
          required: ["query"],
          additionalProperties: false,
        },
        (input) => {
          const args = ["find", String(input.query)]
          if (input.json) args.push("--json")
          return args
        },
      )

      add(
        "add",
        "Start tracking a directory in deva. Auto-detects languages, git state, last activity and the README description; desc/state/tags override detection. Non-interactive.",
        {
          type: "object",
          properties: {
            path: { type: "string", description: "Directory to track (default: the current workspace directory)." },
            name: { type: "string", description: "Name to register under (default: directory name)." },
            desc: { type: "string", description: "One-line description (default: taken from the README)." },
            state: { type: "string", description: "Lifecycle state (default: active; e.g. idea, active, paused, done, archived)." },
            tags: { type: "array", items: { type: "string" }, description: "Extra tags to attach (language tags are added automatically)." },
          },
          additionalProperties: false,
        },
        (input) => {
          const args = ["add", input.path ? String(input.path) : ".", "--no-prompt"]
          if (input.name) args.push("--name", String(input.name))
          if (input.desc !== undefined) args.push("--desc", String(input.desc))
          if (input.state) args.push("--state", String(input.state))
          if (Array.isArray(input.tags) && input.tags.length) args.push("--tags", input.tags.join(","))
          return args
        },
      )

      add(
        "edit",
        "Update a tracked project's description, state, tags, name or path. Use add_tags/remove_tags for incremental tag changes, or tags to replace the whole list.",
        {
          type: "object",
          properties: {
            project: { type: "string", description: "Project to edit." },
            desc: { type: "string", description: "New one-line description." },
            clear_desc: { type: "boolean", description: "Remove the description." },
            state: { type: "string", description: "New lifecycle state." },
            tags: { type: "array", items: { type: "string" }, description: "Replace all tags with this list." },
            add_tags: { type: "array", items: { type: "string" }, description: "Add these tags." },
            remove_tags: { type: "array", items: { type: "string" }, description: "Remove these tags." },
            rename: { type: "string", description: "New project name (tasks follow along)." },
            path: { type: "string", description: "Point the project at a different directory." },
          },
          required: ["project"],
          additionalProperties: false,
        },
        (input) => {
          const args = ["edit", String(input.project)]
          if (input.clear_desc) args.push("--clear-desc")
          else if (input.desc !== undefined) args.push("--desc", String(input.desc))
          if (input.state) args.push("--state", String(input.state))
          if (Array.isArray(input.tags)) args.push("--tags", input.tags.join(","))
          if (Array.isArray(input.add_tags)) {
            for (const t of input.add_tags) args.push("--tag", String(t))
          }
          if (Array.isArray(input.remove_tags)) {
            for (const t of input.remove_tags) args.push("--untag", String(t))
          }
          if (input.rename) args.push("--rename", String(input.rename))
          if (input.path) args.push("--path", String(input.path))
          return args
        },
      )

      add(
        "refresh",
        "Re-read a project's languages, language tags, git status and last activity. Omit project to refresh every tracked project.",
        {
          type: "object",
          properties: {
            project: { type: "string", description: "Project to refresh (default: all projects)." },
            redesc: { type: "boolean", description: "Also re-read the description from the README." },
          },
          additionalProperties: false,
        },
        (input) => {
          const args = ["refresh"]
          if (input.project) args.push(String(input.project))
          if (input.redesc) args.push("--redesc")
          return args
        },
      )

      add(
        "scan",
        "Discover and track projects under a directory (default: current workspace). A child counts as a project when it has .git, a known manifest, or a README beside source files. Use dry_run to preview without saving.",
        {
          type: "object",
          properties: {
            dir: { type: "string", description: "Directory to scan (default: current workspace)." },
            depth: { type: "integer", minimum: 1, description: "How deep to look (default 1 = direct children)." },
            state: { type: "string", description: "State for newly tracked projects (default: active)." },
            dry_run: { type: "boolean", description: "Show what would be tracked without saving." },
          },
          additionalProperties: false,
        },
        (input) => {
          const args = ["scan", input.dir ? String(input.dir) : "."]
          if (input.depth !== undefined) args.push("--depth", String(input.depth))
          if (input.state) args.push("--state", String(input.state))
          if (input.dry_run) args.push("--dry-run")
          return args
        },
      )

      add(
        "rm",
        "Stop tracking a project in deva. This never deletes files. If the project has tasks, the command refuses unless force=true, which also deletes its tasks.",
        {
          type: "object",
          properties: {
            project: { type: "string", description: "Project to stop tracking." },
            force: { type: "boolean", description: "Also delete the project's tasks." },
          },
          required: ["project"],
          additionalProperties: false,
        },
        (input) => {
          const args = ["rm", String(input.project)]
          if (input.force) args.push("--force")
          return args
        },
      )

      // --- tasks ----------------------------------------------------------

      add(
        "tasks",
        "List a project's deva tasks grouped by status (idea, todo, doing, done). Omit project to use the tracked project containing the current workspace; set all=true to list tasks across every project.",
        {
          type: "object",
          properties: {
            project: { ...projectField, description: "Project whose tasks to list. Omit to use the tracked project containing the current workspace." },
            all: { type: "boolean", description: "List tasks across every project instead of one project." },
            statuses: { type: "array", items: { type: "string", enum: TASK_STATUSES }, description: "Only show tasks with these statuses." },
            json: { type: "boolean", description: "Return raw JSON instead of the grouped list." },
          },
          additionalProperties: false,
        },
        (input) => {
          const args = ["tasks"]
          if (input.all) args.push("--all")
          else if (input.project) args.push(String(input.project))
          if (Array.isArray(input.statuses)) {
            for (const s of input.statuses) args.push("--status", String(s))
          }
          if (input.json) args.push("--json")
          return args
        },
      )

      add(
        "task_add",
        "Add a task to a deva project. project defaults to the tracked project containing the current workspace; status defaults to todo, priority to normal.",
        {
          type: "object",
          properties: {
            title: { type: "string", description: "What needs to be done." },
            project: projectField,
            status: { ...taskStatusField, description: "Initial status (default: todo)." },
            priority: { ...priorityField, description: "Priority (default: normal)." },
          },
          required: ["title"],
          additionalProperties: false,
        },
        (input) => {
          const args = ["task", "add", ...projectArgs(input.project)]
          if (input.status) args.push("--status", String(input.status))
          if (input.priority) args.push("--priority", String(input.priority))
          args.push("--", String(input.title))
          return args
        },
      )

      add(
        "task_move",
        "Move a deva task to another status: idea, todo, doing or done. Use status 'done' to complete it (sets done_at; moving out clears it).",
        {
          type: "object",
          properties: {
            id: { type: "integer", minimum: 1, description: "Task ID (the # number shown in deva tasks)." },
            status: taskStatusField,
            project: projectField,
          },
          required: ["id", "status"],
          additionalProperties: false,
        },
        (input) => [
          "task",
          "move",
          ...projectArgs(input.project),
          String(input.id),
          String(input.status),
        ],
      )

      add(
        "task_edit",
        "Edit a deva task's title, priority or status.",
        {
          type: "object",
          properties: {
            id: { type: "integer", minimum: 1, description: "Task ID (the # number shown in deva tasks)." },
            project: projectField,
            title: { type: "string", description: "New title." },
            priority: priorityField,
            status: taskStatusField,
          },
          required: ["id"],
          additionalProperties: false,
        },
        (input) => {
          const args = ["task", "edit", ...projectArgs(input.project), String(input.id)]
          if (input.title !== undefined) args.push("--title", String(input.title))
          if (input.priority) args.push("--priority", String(input.priority))
          if (input.status) args.push("--status", String(input.status))
          return args
        },
      )

      add(
        "task_rm",
        "Remove a task from a deva project.",
        {
          type: "object",
          properties: {
            id: { type: "integer", minimum: 1, description: "Task ID (the # number shown in deva tasks)." },
            project: projectField,
          },
          required: ["id"],
          additionalProperties: false,
        },
        (input) => ["task", "rm", ...projectArgs(input.project), String(input.id)],
      )
    })
  },
})
