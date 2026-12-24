package main

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

// --- colour ---------------------------------------------------------------

var colorOn = false

func initColor(noColorFlag bool) {
	colorOn = !noColorFlag &&
		os.Getenv("NO_COLOR") == "" &&
		os.Getenv("TERM") != "dumb" &&
		isTerminal(os.Stdout)
}

func paint(code, s string) string {
	if !colorOn || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string    { return paint("1", s) }
func dim(s string) string     { return paint("2", s) }
func red(s string) string     { return paint("31", s) }
func green(s string) string   { return paint("32", s) }
func yellow(s string) string  { return paint("33", s) }
func blue(s string) string    { return paint("34", s) }
func magenta(s string) string { return paint("35", s) }
func cyan(s string) string    { return paint("36", s) }
func grey(s string) string    { return paint("90", s) }

func stateColor(state, s string) string {
	switch state {
	case "active":
		return green(s)
	case "paused":
		return yellow(s)
	case "idea":
		return cyan(s)
	case "done":
		return blue(s)
	case "archived":
		return grey(s)
	default:
		return magenta(s)
	}
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// --- table ----------------------------------------------------------------

// padTo extends s with spaces until its visible width reaches n. Padding
// must ignore ANSI escapes or every coloured cell throws the column off.
func padTo(s string, n int) string {
	if w := visibleLen(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

// visibleLen counts runes a terminal would actually draw, ignoring ANSI
// escape sequences. text/tabwriter counts escape bytes as cell width,
// which drifts as soon as one row is coloured and another is not.
func visibleLen(s string) int {
	n := 0
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\x1b' {
			i++ // ESC
			if i < len(rs) && rs[i] == '[' {
				i++ // CSI
				for i < len(rs) && !(rs[i] >= '@' && rs[i] <= '~') {
					i++
				}
			}
			continue
		}
		n++
	}
	return n
}

// renderTable left-aligns every column except the last, which is left to
// the terminal to wrap.
func renderTable(rows [][]string) {
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	widths := make([]int, cols)
	for _, r := range rows {
		for c, cell := range r {
			if w := visibleLen(cell); w > widths[c] {
				widths[c] = w
			}
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for c, cell := range r {
			if c == cols-1 {
				b.WriteString(cell)
				continue
			}
			b.WriteString(cell)
			b.WriteString(strings.Repeat(" ", widths[c]-visibleLen(cell)))
			b.WriteString("  ") // gutter
		}
		fmt.Println(strings.TrimRight(b.String(), " "))
	}
}

// --- time -----------------------------------------------------------------

// parseAgo understands both Go durations ("72h") and human ones:
// 30d, 12w, 6mo, 2y, 90m.
func parseAgo(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, fmt.Errorf("empty duration (try 30d, 12w, 6mo, 2y)")
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	unit, numStr := s[len(s)-1:], s[:len(s)-1]
	if strings.HasSuffix(s, "mo") {
		unit, numStr = "mo", s[:len(s)-2]
	}
	n, err := strconv.ParseFloat(numStr, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("unknown duration %q (try 30d, 12w, 6mo, 2y, 72h)", s)
	}
	var mult time.Duration
	switch unit {
	case "m":
		mult = time.Minute
	case "h":
		mult = time.Hour
	case "d":
		mult = 24 * time.Hour
	case "w":
		mult = 7 * 24 * time.Hour
	case "mo":
		mult = 30 * 24 * time.Hour
	case "y":
		mult = 365 * 24 * time.Hour
	default:
		return 0, fmt.Errorf("unknown duration %q (try 30d, 12w, 6mo, 2y, 72h)", s)
	}
	return time.Duration(n * float64(mult)), nil
}

// ago renders a duration as "2m ago", "3d ago", "Jan 5" and so on.
func ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
	case d < 0:
		return "just now"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%dy ago", int(d.Hours()/24/365))
	}
}

// --- output ---------------------------------------------------------------

// pad/truncate helpers keep table columns tidy without a dependency.
func trunc(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

// renderList prints the projects as a table plus a one-line summary.
// filtered tells it whether the registry has entries that the filters
// excluded, so an empty result gets the right message.
func renderList(projects []store.Project, missing []string, filtered bool) {
	if len(projects) == 0 {
		if filtered {
			fmt.Println(dim("no projects match those filters"))
		} else {
			fmt.Println(dim("no projects tracked yet — try `deva add .` or `deva scan ~/dev`"))
		}
		return
	}
	rows := [][]string{{
		bold("NAME"), bold("STATE"), bold("TAGS"),
		bold("LAST ACTIVE"), bold("BRANCH"), bold("DESCRIPTION"),
	}}
	for i := range projects {
		p := &projects[i]
		branch := grey("-")
		if p.Git != nil && p.Git.Branch != "" {
			branch = p.Git.Branch
			if p.Git.Dirty {
				branch += " " + red("*")
			}
		}
		tags := strings.Join(tagsFor(*p), ", ")
		if tags == "" {
			tags = grey("-")
		}
		desc := p.Description
		if desc == "" {
			desc = grey("—")
		}
		rows = append(rows, []string{
			bold(p.Name),
			stateColor(p.State, p.State),
			tags,
			ago(p.LastActivity),
			branch,
			desc,
		})
	}
	renderTable(rows)

	// summary
	parts := make([]string, 0, 4)
	for _, c := range sortedCounts(counts(projects)) {
		parts = append(parts, fmt.Sprintf("%s %s", c[1], stateColor(c[0], c[0])))
	}
	label := "projects"
	if len(projects) == 1 {
		label = "project"
	}
	line := bold(fmt.Sprint(len(projects))) + " " + dim(label)
	if len(parts) > 0 {
		line += dim(" · ") + strings.Join(parts, dim(" · "))
	}
	fmt.Println("\n" + line)
	if len(missing) > 0 {
		fmt.Println(yellow("  ⚠ missing: ") + strings.Join(missing, ", "))
	}
}

func counts(projects []store.Project) map[string]int {
	m := map[string]int{}
	for _, p := range projects {
		m[p.State]++
	}
	return m
}

func sortedCounts(m map[string]int) [][2]string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(m))
	for _, k := range keys {
		out = append(out, [2]string{k, fmt.Sprint(m[k])})
	}
	return out
}

// renderShow prints the detail view for a single project.
func renderShow(p *store.Project) {
	fmt.Printf("%s  %s\n", bold(p.Name), stateColor(p.State, "["+p.State+"]"))
	fmt.Println(dim(p.Path))
	if p.Description != "" {
		fmt.Printf("\n  %s\n", p.Description)
	}
	fmt.Println()
	row := func(label, value string) {
		if value == "" || value == "-" {
			return
		}
		fmt.Printf("  %s %s\n", padTo(grey(label), 13), value)
	}

	if tags := tagsFor(*p); len(tags) > 0 {
		row("tags", strings.Join(tags, ", "))
	}
	renderLanguages(p.Languages)
	if p.Git != nil {
		branch := p.Git.Branch
		if p.Git.Dirty {
			branch += " " + yellow("(dirty)")
		} else if branch != "" {
			branch += " " + green("(clean)")
		}
		row("branch", branch)
		if !p.Git.LastCommitAt.IsZero() {
			row("last commit", fmt.Sprintf("%s  %s",
				p.Git.LastCommitAt.Format("2006-01-02 15:04"), dim(p.Git.LastCommit)))
		}
		if p.Git.Remote != "" {
			row("remote", p.Git.Remote)
		}
	}
	row("last active", ago(p.LastActivity))
	if !p.CreatedAt.IsZero() {
		row("created", p.CreatedAt.Format("2006-01-02"))
	}
	if _, err := os.Stat(p.Path); err != nil {
		fmt.Printf("\n  %s\n", red("⚠ directory no longer exists"))
	}
}

// --- language breakdown ---------------------------------------------------

// langColors are GitHub Linguist's language colours, so the breakdown
// reads like the one on a repository page.
var langColors = map[string][3]int{
	"typescript": {49, 120, 198}, "javascript": {241, 224, 90},
	"python": {53, 114, 165}, "go": {0, 173, 216},
	"rust": {222, 165, 132}, "c++": {243, 75, 125},
	"c": {85, 85, 85}, "c#": {23, 134, 0}, "java": {176, 114, 25},
	"kotlin": {169, 123, 255}, "ruby": {112, 21, 22},
	"php": {79, 93, 149}, "swift": {240, 81, 56},
	"zig": {236, 145, 92}, "odin": {96, 175, 254}, "html": {227, 76, 38},
	"css": {86, 61, 124}, "shell": {137, 224, 81},
	"lua": {0, 0, 128}, "haskell": {94, 80, 134},
	"elixir": {110, 74, 126}, "erlang": {184, 57, 152},
	"ocaml": {239, 122, 8}, "r": {25, 140, 231},
	"julia": {162, 112, 186}, "dart": {0, 180, 171},
	"scala": {194, 45, 64}, "nim": {255, 194, 0},
	"crystal": {0, 1, 119}, "perl": {2, 152, 195},
	"vue": {65, 184, 131}, "svelte": {255, 62, 0},
	"sql": {227, 140, 0}, "objective-c": {67, 142, 255},
	"clojure": {219, 88, 85}, "f#": {184, 69, 252},
	"assembly": {110, 76, 19}, "solidity": {170, 103, 70},
	"vb.net": {148, 49, 38},
}

func langColor(lang string) [3]int {
	if c, ok := langColors[lang]; ok {
		return c
	}
	return [3]int{150, 150, 150}
}

// rgb paints s with a 24-bit foreground colour when colour is enabled.
func rgb(c [3]int, s string) string {
	if !colorOn || s == "" {
		return s
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c[0], c[1], c[2], s)
}

// formatPct rounds to one decimal, then drops the ".0" when the result
// is a whole number: 94 / 6.9 / 100.
func formatPct(p float64) string {
	one := math.Round(p*10) / 10
	if one == math.Round(one) {
		return fmt.Sprintf("%.0f%%", one)
	}
	return fmt.Sprintf("%.1f%%", one)
}

const (
	langBarWidth  = 24
	langMaxLines  = 8
	langLabelWide = 13
	langNameWide  = 12
)

// renderLanguages draws the GitHub-style breakdown: a bar per language
// in Linguist's colour, sized by its share of the project's bytes.
func renderLanguages(stats []store.LangStat) {
	if len(stats) == 0 {
		return
	}
	shown := stats
	if len(shown) > langMaxLines {
		shown = shown[:langMaxLines]
	}
	for i, s := range shown {
		n := 0
		if s.Pct > 0 {
			n = int(math.Round(s.Pct / 100 * langBarWidth))
			if n < 1 {
				n = 1
			}
		}
		bar := strings.Repeat("█", n) + strings.Repeat(" ", langBarWidth-n)
		label := grey("languages")
		if i > 0 {
			label = strings.Repeat(" ", langLabelWide)
		}
		fmt.Printf("  %s %s %s %5s\n",
			padTo(label, langLabelWide),
			padTo(s.Lang, langNameWide),
			rgb(langColor(s.Lang), bar),
			formatPct(s.Pct))
	}
	if rest := len(stats) - len(shown); rest > 0 {
		fmt.Printf("  %s %s\n", strings.Repeat(" ", langLabelWide),
			grey(fmt.Sprintf("+%d more", rest)))
	}
}

// --- tasks ----------------------------------------------------------------

func taskStatusColor(status, s string) string {
	switch status {
	case "idea":
		return cyan(s)
	case "doing":
		return yellow(s)
	case "done":
		return green(s)
	default: // todo
		return s
	}
}

func priorityColor(priority, s string) string {
	switch priority {
	case "high":
		return red(s)
	case "low":
		return grey(s)
	default: // normal
		return s
	}
}

// renderProjectTasks prints one project's tasks grouped by status.
// shown is already filtered and sorted; filtered only tweaks the header.
func renderProjectTasks(project string, shown []tasks.Task, filtered bool) {
	counts := map[string]int{}
	for _, t := range shown {
		counts[t.Status]++
	}
	label := "tasks"
	if len(shown) == 1 {
		label = "task"
	}
	parts := make([]string, 0, len(tasks.Statuses))
	for _, s := range tasks.Statuses {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], taskStatusColor(s, s)))
		}
	}
	header := bold(project) + dim(" — ") + bold(fmt.Sprint(len(shown))) + " " + dim(label)
	if len(parts) > 0 {
		header += dim(" · ") + strings.Join(parts, dim(" · "))
	}
	if filtered {
		header += dim(" · filtered")
	}
	fmt.Println(header)

	// widths are computed across every group so rows line up
	idW, titleW := 0, 0
	for _, t := range shown {
		if w := len(fmt.Sprintf("#%d", t.ID)); w > idW {
			idW = w
		}
		if w := visibleLen(t.Title); w > titleW {
			titleW = w
		}
	}
	for _, st := range tasks.Statuses {
		var group []tasks.Task
		for _, t := range shown {
			if t.Status == st {
				group = append(group, t)
			}
		}
		if len(group) == 0 {
			continue
		}
		fmt.Printf("\n%s\n", bold(strings.ToUpper(st))+" "+dim(fmt.Sprintf("(%d)", len(group))))
		for _, t := range group {
			prefix := " "
			if st == "done" {
				prefix = green("✓")
			}
			fmt.Printf("  %s %s  %s  %s\n",
				prefix,
				padTo(bold(fmt.Sprintf("#%d", t.ID)), idW),
				padTo(t.Title, titleW),
				priorityColor(t.Priority, t.Priority))
		}
	}
}

// renderAllTasks prints the cross-project table. Projects that are no
// longer in the registry are flagged with a trailing "?".
func renderAllTasks(shown []tasks.Task, known map[string]bool) {
	rows := [][]string{{
		bold("PROJECT"), bold("STATUS"), bold("PRI"), bold("ID"), bold("TITLE"),
	}}
	for _, t := range shown {
		proj := bold(t.Project)
		if !known[t.Project] {
			proj = yellow(t.Project + "?")
		}
		rows = append(rows, []string{
			proj,
			taskStatusColor(t.Status, t.Status),
			priorityColor(t.Priority, t.Priority),
			bold(fmt.Sprintf("#%d", t.ID)),
			t.Title,
		})
	}
	renderTable(rows)

	counts := map[string]int{}
	for _, t := range shown {
		counts[t.Status]++
	}
	parts := make([]string, 0, len(tasks.Statuses))
	for _, s := range tasks.Statuses {
		if counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[s], taskStatusColor(s, s)))
		}
	}
	label := "tasks"
	if len(shown) == 1 {
		label = "task"
	}
	line := bold(fmt.Sprint(len(shown))) + " " + dim(label)
	if len(parts) > 0 {
		line += dim(" · ") + strings.Join(parts, dim(" · "))
	}
	fmt.Println("\n" + line)
}
