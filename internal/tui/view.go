package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fabcode246/deva/internal/tasks"
)

// --- palette & styles ------------------------------------------------------

var (
	colAccent = lipgloss.Color("#7aa2f7")
	colPink   = lipgloss.Color("#bb9af7")
	colGreen  = lipgloss.Color("#9ece6a")
	colYellow = lipgloss.Color("#e0af68")
	colRed    = lipgloss.Color("#f7768e")
	colCyan   = lipgloss.Color("#7dcfff")
	colDim    = lipgloss.Color("#565f89")
	colText   = lipgloss.Color("#c0caf5")
	colWhite  = lipgloss.Color("#ffffff")
	colSelBg  = lipgloss.Color("#283457")

	styleTitle   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleDim     = lipgloss.NewStyle().Foreground(colDim)
	styleDesc    = lipgloss.NewStyle().Foreground(colText)
	styleAccent  = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styleOK      = lipgloss.NewStyle().Foreground(colGreen)
	styleErr     = lipgloss.NewStyle().Foreground(colRed)
	styleHigh    = lipgloss.NewStyle().Foreground(colRed)
	styleLow     = lipgloss.NewStyle().Foreground(colDim)
	styleCardSel = lipgloss.NewStyle().Bold(true).Foreground(colWhite).Background(colSelBg)
)

func statusStyle(status string) lipgloss.Style {
	switch status {
	case "idea":
		return lipgloss.NewStyle().Foreground(colCyan)
	case "doing":
		return lipgloss.NewStyle().Foreground(colYellow)
	case "done":
		return lipgloss.NewStyle().Foreground(colGreen)
	default: // todo
		return lipgloss.NewStyle().Foreground(colText)
	}
}

func stateStyle(state string) lipgloss.Style {
	switch state {
	case "active":
		return lipgloss.NewStyle().Foreground(colGreen)
	case "paused":
		return lipgloss.NewStyle().Foreground(colYellow)
	case "idea":
		return lipgloss.NewStyle().Foreground(colCyan)
	case "done":
		return lipgloss.NewStyle().Foreground(colAccent)
	case "archived":
		return lipgloss.NewStyle().Foreground(colDim)
	default:
		return lipgloss.NewStyle().Foreground(colPink)
	}
}

// --- width helpers ---------------------------------------------------------

func truncatePlain(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > max-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

// padRight pads s with spaces to visible width w. Strings passed here are
// already truncated where needed; styled strings are never cut.
func padRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := lipgloss.Width(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

func joinLR(left, right string, width int) string {
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	if lw+rw+1 > width {
		// Keep the left side; right side is a nice-to-have summary.
		return truncateStyled(left, width)
	}
	return left + strings.Repeat(" ", width-lw-rw) + right
}

// truncateStyled is a last resort for header strings that contain ANSI;
// it strips styling if the line has to be cut.
func truncateStyled(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	plain := stripANSI(s)
	return truncatePlain(plain, width)
}

func stripANSI(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\x1b' {
			i++
			if i < len(rs) && rs[i] == '[' {
				i++
				for i < len(rs) && !(rs[i] >= '@' && rs[i] <= '~') {
					i++
				}
			}
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// --- View ------------------------------------------------------------------

// View implements tea.Model. It returns a full-screen view.
func (m *Model) View() tea.View {
	w, h := m.dims()
	var lines []string
	switch {
	case m.form != nil:
		lines = m.renderForm(w, h)
	case m.view == viewProjects:
		lines = m.renderProjects(w, h)
	default:
		lines = m.renderBoard(w, h)
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

// --- project add/edit form -------------------------------------------------

// inputDisplay renders an input with its cursor, sliding the window so the
// cursor stays visible in long values.
func inputDisplay(in textInput, width int) string {
	if width <= 0 {
		return ""
	}
	rs := []rune(in.withCursor())
	if len(rs) <= width {
		return string(rs)
	}
	pos := in.pos
	if pos < 0 {
		pos = 0
	}
	if pos > len(in.value) {
		pos = len(in.value)
	}
	start := 0
	if pos >= width-1 {
		start = pos - width + 1
	}
	end := start + width
	if end > len(rs) {
		end = len(rs)
		start = end - width
		if start < 0 {
			start = 0
		}
	}
	view := append([]rune(nil), rs[start:end]...)
	if start > 0 && len(view) > 0 {
		view[0] = '…'
	}
	if end < len(rs) && len(view) > 0 {
		view[len(view)-1] = '…'
	}
	return string(view)
}

func (m *Model) renderForm(w, h int) []string {
	f := m.form
	if f == nil {
		return nil
	}
	title := "add project"
	if f.kind == formEditProject {
		title = "edit " + f.orig
	}
	left := styleTitle.Render("deva") + styleDim.Render("  ·  ") + styleBold.Render(title)
	right := styleDim.Render("esc cancel")
	lines := []string{joinLR(left, right, w), ""}

	const labelW = 12
	valueW := w - 2 - labelW - 2
	if valueW < 4 {
		valueW = 4
	}
	for i := range f.fields {
		fld := &f.fields[i]
		selected := i == f.focus
		prefix := "  "
		label := truncatePlain(fld.label, labelW)
		var labelCell string
		if selected {
			prefix = styleAccent.Render("▸ ")
			labelCell = styleAccent.Render(padRight(label, labelW))
		} else {
			labelCell = styleDim.Render(padRight(label, labelW))
		}
		var value string
		if selected && f.editing {
			value = inputDisplay(fld.input, valueW)
		} else {
			value = truncatePlain(fld.input.String(), valueW)
			if value == "" {
				value = "(empty)"
			}
		}
		lines = append(lines, prefix+labelCell+"  "+value)
	}
	lines = append(lines, "")
	lines = append(lines, m.renderSuggestionLine(f.suggestions, f.suggIdx, w))

	contentEnd := h - 2
	if contentEnd < len(lines) {
		contentEnd = len(lines)
	}
	for len(lines) < contentEnd {
		lines = append(lines, "")
	}

	// Footer: focused field's hint (or an error), then key help.
	line1 := styleDim.Render(truncatePlain(f.fields[f.focus].hint, w))
	if m.statusMsg != "" {
		if m.statusErr {
			line1 = styleErr.Render(truncatePlain(m.statusMsg, w))
		} else {
			line1 = styleOK.Render(truncatePlain(m.statusMsg, w))
		}
	}
	help := "↑↓ field · enter edit · tab suggestion · ctrl+s save · esc cancel"
	if f.editing {
		help = "enter done · ←→ cursor · ctrl+u clear · tab suggestion · ctrl+s save · esc cancel"
	}
	lines = append(lines, line1, styleDim.Render(truncatePlain(help, w)))
	return lines
}

// renderSuggestionLine draws the suggestions for the focused field, with
// the currently selected candidate highlighted. Path suggestions are shown
// by their final component so long temp/home prefixes do not hide the
// distinguishing part.
func (m *Model) renderSuggestionLine(sugs []string, idx, w int) string {
	if len(sugs) == 0 {
		return ""
	}
	const label = "suggest: "
	display := func(s string) string {
		if m.form != nil && m.form.focus == fieldPath {
			base := filepath.Base(s)
			if base != "" && base != "." && base != string(filepath.Separator) {
				return base + "/"
			}
		}
		return s
	}
	start := 0
	if idx >= 2 {
		start = idx - 2
	}
	if start > len(sugs)-1 {
		start = len(sugs) - 1
	}
	var b strings.Builder
	b.WriteString(styleDim.Render(label))
	curW := lipgloss.Width(label)
	shown := 0
	for i := start; i < len(sugs); i++ {
		tok := truncatePlain(display(sugs[i]), 28)
		pieceW := lipgloss.Width(tok) + 2
		sepW := 0
		if shown > 0 {
			sepW = 2
		}
		if curW+sepW+pieceW > w {
			break
		}
		if shown > 0 {
			b.WriteString("  ")
		}
		if i == idx {
			b.WriteString(styleCardSel.Render(" " + tok + " "))
		} else {
			b.WriteString(styleDim.Render(tok))
		}
		curW += sepW + pieceW
		shown++
	}
	if shown == 0 {
		sel := 0
		if idx >= 0 && idx < len(sugs) {
			sel = idx
		}
		avail := w - curW - 2
		if avail < 1 {
			return styleDim.Render(truncatePlain(label, w))
		}
		return b.String() + styleCardSel.Render(" "+truncatePlain(display(sugs[sel]), avail)+" ")
	}
	return b.String()
}

// --- projects view ---------------------------------------------------------

func (m *Model) renderProjects(w, h int) []string {
	projects := m.sortedProjects()
	total := len(projects)

	left := styleTitle.Render("deva") + styleDim.Render("  ·  ") + styleBold.Render("projects")
	label := "projects"
	if total == 1 {
		label = "project"
	}
	right := styleDim.Render(fmt.Sprintf("%d %s", total, label))
	lines := []string{joinLR(left, right, w)}

	// column widths
	nameW, stateW, tagsW, lastW := 4, 5, 4, 6
	for _, p := range projects {
		if n := lipgloss.Width(p.Name); n > nameW {
			nameW = n
		}
		if n := lipgloss.Width(p.State); n > stateW {
			stateW = n
		}
		if n := lipgloss.Width(strings.Join(tagsForProject(p), ", ")); n > tagsW {
			tagsW = n
		}
		if n := lipgloss.Width(ago(p.LastActivity)); n > lastW {
			lastW = n
		}
	}
	if nameW > 18 {
		nameW = 18
	}
	if stateW > 10 {
		stateW = 10
	}
	if tagsW > 22 {
		tagsW = 22
	}
	if lastW > 10 {
		lastW = 10
	}
	fixed := 2 + nameW + 2 + stateW + 2 + tagsW + 2 + lastW
	descW := w - fixed - 2
	if descW < 6 {
		// Drop the description and shrink tags so the row still fits.
		maxTags := w - (2 + nameW + 2 + stateW + 2 + 2 + lastW)
		if maxTags < 4 {
			maxTags = 4
		}
		if tagsW > maxTags {
			tagsW = maxTags
		}
		descW = 0
	}

	header := "  " + padRight(styleDim.Render("NAME"), nameW) +
		"  " + padRight(styleDim.Render("STATE"), stateW) +
		"  " + padRight(styleDim.Render("TAGS"), tagsW) +
		"  " + padRight(styleDim.Render("ACTIVE"), lastW)
	if descW > 0 {
		header += "  " + styleDim.Render(truncatePlain("DESCRIPTION", descW))
	}
	lines = append(lines, header)

	rows := m.contentHeight()
	offset := m.projOffset
	if offset > total-rows {
		offset = total - rows
	}
	if offset < 0 {
		offset = 0
	}
	end := offset + rows
	if end > total {
		end = total
	}

	if total == 0 {
		lines = append(lines, styleDim.Render("  no projects tracked — try `deva add .`"))
	} else {
		for i := offset; i < end; i++ {
			p := projects[i]
			selected := i == m.projCursor
			prefix := "  "
			name := truncatePlain(p.Name, nameW)
			if selected {
				prefix = styleAccent.Render("▸ ")
				name = styleAccent.Render(name)
			} else {
				name = styleBold.Render(name)
			}
			state := stateStyle(p.State).Render(truncatePlain(p.State, stateW))
			tags := truncatePlain(strings.Join(tagsForProject(p), ", "), tagsW)
			last := truncatePlain(ago(p.LastActivity), lastW)
			row := prefix + padRight(name, nameW) +
				"  " + padRight(state, stateW) +
				"  " + padRight(styleDim.Render(tags), tagsW) +
				"  " + padRight(styleDim.Render(last), lastW)
			if descW > 0 {
				row += "  " + styleDesc.Render(truncatePlain(p.Description, descW))
			}
			lines = append(lines, row)
		}
	}
	// pad content to rows so footer stays at the bottom
	for len(lines) < 2+rows {
		lines = append(lines, "")
	}

	lines = append(lines, m.statusLine(w))
	lines = append(lines, styleDim.Render(truncatePlain("j/k select · enter board · a add · e edit · s state · r reload · q quit", w)))
	return lines
}

// --- board view ------------------------------------------------------------

const boardHelp = "j/k card · h/l col · H/L move · a add · e edit · p prio · s state · d del · tab proj · esc back · q quit"

func (m *Model) renderBoard(w, h int) []string {
	proj := m.currentProject()
	if proj == nil {
		lines := []string{styleErr.Render("project no longer tracked — press esc"), "", styleDim.Render("q quit")}
		return lines
	}
	cols := m.cols()
	total := 0
	for c := range cols {
		total += len(cols[c])
	}
	done := len(cols[3])

	left := styleTitle.Render("deva") + styleDim.Render("  ·  ") + styleBold.Render(proj.Name) +
		" " + stateStyle(proj.State).Render("["+proj.State+"]")
	if tags := tagsForProject(*proj); len(tags) > 0 {
		left += styleDim.Render("  ·  ") + styleDim.Render(truncatePlain(strings.Join(tags, ", "), 40))
	}
	rightText := "no tasks"
	if total > 0 {
		rightText = fmt.Sprintf("%d/%d done", done, total)
	}
	lines := []string{joinLR(left, styleDim.Render(rightText), w)}

	desc := proj.Description
	if desc == "" {
		desc = proj.Path
	}
	lines = append(lines, styleDim.Render(truncatePlain(desc, w)))

	contentH := m.contentHeight()
	if w < 48 || contentH < 6 {
		msg := "terminal too small for the board — widen it or press esc"
		lines = append(lines, "", styleDim.Render(truncatePlain(msg, w)))
		for len(lines) < 2+contentH {
			lines = append(lines, "")
		}
	} else {
		gap := 1
		colOuterW := (w - gap*3) / 4
		innerW := colOuterW - 2
		innerH := contentH - 2
		blocks := make([][]string, 4)
		for c := 0; c < 4; c++ {
			selCol := c == m.col
			borderColor := colDim
			if selCol {
				borderColor = colAccent
			}
			border := lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(borderColor)
			inner := m.renderColumnInner(c, cols[c], innerW, innerH, selCol)
			block := border.Render(strings.Join(inner, "\n"))
			blocks[c] = strings.Split(block, "\n")
		}
		for r := 0; r < contentH; r++ {
			parts := make([]string, 0, 4)
			for c := 0; c < 4; c++ {
				line := ""
				if r < len(blocks[c]) {
					line = blocks[c][r]
				}
				parts = append(parts, line)
			}
			lines = append(lines, strings.Join(parts, strings.Repeat(" ", gap)))
		}
	}

	lines = append(lines, m.boardStatusLine(w))
	lines = append(lines, styleDim.Render(truncatePlain(boardHelp, w)))
	return lines
}

func (m *Model) renderColumnInner(c int, list []tasks.Task, innerW, innerH int, selCol bool) []string {
	out := make([]string, 0, innerH)
	status := tasks.Statuses[c]
	head := " " + statusStyle(status).Bold(true).Render(strings.ToUpper(status)) +
		styleDim.Render(fmt.Sprintf(" (%d)", len(list)))
	out = append(out, padRight(head, innerW))
	out = append(out, strings.Repeat(" ", innerW))

	rows := innerH - 2
	if rows < 0 {
		rows = 0
	}
	cur := m.cursors[c]
	if cur < 0 {
		cur = 0
	}
	if len(list) > 0 && cur >= len(list) {
		cur = len(list) - 1
	}
	vis, indicator := cardWindow(len(list), rows)
	if rows > 0 {
		if len(list) == 0 {
			out = append(out, padRight(styleDim.Render("  (empty)"), innerW))
		} else {
			off := m.offsets[c]
			if off > len(list)-vis {
				off = len(list) - vis
			}
			if off < 0 {
				off = 0
			}
			if cur < off {
				off = cur
			}
			if cur >= off+vis {
				off = cur - vis + 1
			}
			end := off + vis
			if end > len(list) {
				end = len(list)
			}
			for j := off; j < end; j++ {
				out = append(out, m.renderCard(list[j], innerW, selCol && j == cur))
			}
			if indicator {
				above := off
				below := len(list) - end
				ind := " "
				if above > 0 {
					ind += fmt.Sprintf("↑%d ", above)
				}
				if below > 0 {
					ind += fmt.Sprintf("↓%d", below)
				}
				out = append(out, padRight(styleDim.Render(ind), innerW))
			}
		}
	}
	for len(out) < innerH {
		out = append(out, strings.Repeat(" ", innerW))
	}
	if len(out) > innerH {
		out = out[:innerH]
	}
	return out
}

func (m *Model) renderCard(t tasks.Task, innerW int, selected bool) string {
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	id := fmt.Sprintf("#%d", t.ID)
	prio := ""
	if t.Priority == "high" {
		prio = " high"
	} else if t.Priority == "low" {
		prio = " low"
	}
	avail := innerW - lipgloss.Width(prefix) - lipgloss.Width(id) - 2 - lipgloss.Width(prio)
	if avail < 1 {
		avail = 1
	}
	title := truncatePlain(t.Title, avail)
	plain := prefix + id + "  " + title
	if prio != "" {
		plain += prio
	}
	if selected {
		return styleCardSel.Render(padRight(plain, innerW))
	}
	line := prefix + styleBold.Render(id) + "  " + title
	if prio != "" {
		if t.Priority == "high" {
			line += styleHigh.Render(prio)
		} else {
			line += styleLow.Render(prio)
		}
	}
	return padRight(line, innerW)
}

// --- footer lines ----------------------------------------------------------

func (m *Model) statusLine(w int) string {
	if m.statusMsg == "" {
		return ""
	}
	if m.statusErr {
		return styleErr.Render(truncatePlain(m.statusMsg, w))
	}
	return styleOK.Render(truncatePlain(m.statusMsg, w))
}

func (m *Model) boardStatusLine(w int) string {
	const hint = "  ctrl+s save · esc cancel"
	switch {
	case m.mode == modeAdd:
		label := "new task in " + strings.ToUpper(tasks.Statuses[m.col]) + ": "
		avail := w - lipgloss.Width(label) - lipgloss.Width(hint)
		if avail < 4 {
			avail = 4
		}
		plain := label + inputDisplay(m.input, avail) + hint
		return styleAccent.Render(truncatePlain(plain, w))
	case m.mode == modeEdit:
		label := fmt.Sprintf("edit #%d title: ", m.editID)
		avail := w - lipgloss.Width(label) - lipgloss.Width(hint)
		if avail < 4 {
			avail = 4
		}
		plain := label + inputDisplay(m.input, avail) + hint
		return styleAccent.Render(truncatePlain(plain, w))
	case m.confirmDelete:
		plain := fmt.Sprintf("Delete #%d %q?  y confirm · n/esc cancel", m.deleteID, m.deleteTitle)
		return styleErr.Render(truncatePlain(plain, w))
	default:
		return m.statusLine(w)
	}
}
