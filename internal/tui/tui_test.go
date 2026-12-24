package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

func char(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func special(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func ctrlKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

func shiftTab() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift} }

func press(t *testing.T, m *Model, msg tea.Msg) *Model {
	t.Helper()
	next, _ := m.Update(msg)
	nm, ok := next.(*Model)
	if !ok {
		t.Fatalf("Update returned %T, want *Model", next)
	}
	return nm
}

func typeText(t *testing.T, m *Model, s string) *Model {
	t.Helper()
	for _, r := range s {
		m = press(t, m, char(r))
	}
	return m
}

func testModel(t *testing.T) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	storePath := filepath.Join(dir, "projects.json")
	tasksPath := filepath.Join(dir, "tasks.json")
	now := time.Now()
	reg := &store.File{Projects: []store.Project{
		{Name: "alpha", Path: dir, Description: "Alpha project description", State: "active", Tags: []string{"go"}, LastActivity: now, CreatedAt: now},
		{Name: "beta", Path: dir, Description: "Beta project description", State: "idea", Tags: []string{"lua"}, LastActivity: now.Add(-48 * time.Hour), CreatedAt: now},
	}}
	if err := reg.Save(storePath); err != nil {
		t.Fatal(err)
	}
	tf := &tasks.File{Tasks: []tasks.Task{
		{ID: 1, Project: "alpha", Title: "First task", Status: "todo", Priority: "high", CreatedAt: now, UpdatedAt: now},
		{ID: 2, Project: "alpha", Title: "Idea task", Status: "idea", Priority: "normal", CreatedAt: now, UpdatedAt: now},
	}}
	if err := tf.Save(tasksPath); err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{StorePath: storePath, TasksPath: tasksPath, WorkDir: dir}, reg, tf)
	m.width = 100
	m.height = 30
	return m, tasksPath
}

func checkFrame(t *testing.T, content string, w, h int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) != h {
		t.Errorf("frame has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if got := lipgloss.Width(l); got > w {
			t.Errorf("line %d is %d cols wide (max %d): %q", i, got, w, stripANSI(l))
		}
	}
}

func TestProjectsView(t *testing.T) {
	m, _ := testModel(t)
	v := m.View()
	if !v.AltScreen {
		t.Error("View should use the alt screen")
	}
	out := v.Content
	checkFrame(t, out, 100, 30)
	for _, want := range []string{"deva", "projects", "alpha", "beta", "Alpha project description", "active", "idea", "▸"} {
		if !strings.Contains(out, want) {
			t.Errorf("projects view missing %q:\n%s", want, stripANSI(out))
		}
	}
	if !strings.Contains(out, "2 projects") {
		t.Errorf("projects view missing count:\n%s", stripANSI(out))
	}
	// selection starts on the most recent project (alpha) and moves with j/k
	m = press(t, m, char('j'))
	if m.projCursor != 1 {
		t.Errorf("projCursor after j = %d, want 1", m.projCursor)
	}
	m = press(t, m, char('k'))
	if m.projCursor != 0 {
		t.Errorf("projCursor after k = %d, want 0", m.projCursor)
	}
	// window resize is respected
	m = press(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	checkFrame(t, m.View().Content, 80, 24)
}

func TestOpenBoardAndMoveTask(t *testing.T) {
	m, tasksPath := testModel(t)
	m = press(t, m, special(tea.KeyEnter))
	if m.view != viewBoard || m.projectName != "alpha" {
		t.Fatalf("enter did not open alpha board: view=%v project=%q", m.view, m.projectName)
	}
	if m.col != 1 {
		t.Errorf("board opened on col %d, want todo (1)", m.col)
	}
	out := m.View().Content
	checkFrame(t, out, 100, 30)
	for _, want := range []string{"alpha", "IDEA", "TODO", "DOING", "DONE", "First task", "Idea task", "0/2 done"} {
		if !strings.Contains(out, want) {
			t.Errorf("board missing %q:\n%s", want, stripANSI(out))
		}
	}

	// h/l change column
	m = press(t, m, char('h'))
	if m.col != 0 {
		t.Errorf("col after h = %d, want 0", m.col)
	}
	m = press(t, m, char('l'))
	if m.col != 1 {
		t.Errorf("col after l = %d, want 1", m.col)
	}

	// L moves the selected card todo -> doing
	m = press(t, m, char('L'))
	if m.col != 2 {
		t.Errorf("col after L = %d, want doing (2)", m.col)
	}
	tf, err := tasks.Load(tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	if i := tf.Find("alpha", 1); tf.Tasks[i].Status != "doing" || tf.Tasks[i].DoneAt != nil {
		t.Errorf("after L: %+v", tf.Tasks[i])
	}

	// L again -> done sets done_at
	m = press(t, m, char('L'))
	tf, _ = tasks.Load(tasksPath)
	if i := tf.Find("alpha", 1); tf.Tasks[i].Status != "done" || tf.Tasks[i].DoneAt == nil {
		t.Errorf("after L to done: %+v", tf.Tasks[i])
	}

	// H back to doing clears done_at
	m = press(t, m, char('H'))
	tf, _ = tasks.Load(tasksPath)
	if i := tf.Find("alpha", 1); tf.Tasks[i].Status != "doing" || tf.Tasks[i].DoneAt != nil {
		t.Errorf("after H from done: %+v", tf.Tasks[i])
	}

	// boundary: H from idea stays in idea
	m = press(t, m, char('h'))
	m = press(t, m, char('h'))
	if m.col != 0 {
		t.Errorf("col = %d, want 0", m.col)
	}
	m = press(t, m, char('H'))
	if tf, _ = tasks.Load(tasksPath); tf.Tasks[tf.Find("alpha", 2)].Status != "idea" {
		t.Error("moving left from idea should be a no-op")
	}
}

func TestAddEditPriorityDelete(t *testing.T) {
	m, tasksPath := testModel(t)
	m = press(t, m, special(tea.KeyEnter)) // board alpha, col todo (1)

	// add task in current column
	m = press(t, m, char('a'))
	if m.mode != modeAdd {
		t.Fatal("a did not enter add mode")
	}
	out := m.View().Content
	checkFrame(t, out, 100, 30)
	if !strings.Contains(out, "new task in TODO") {
		t.Errorf("add prompt missing:\n%s", stripANSI(out))
	}
	m = typeText(t, m, "New task")
	m = press(t, m, special(tea.KeyBackspace))
	m = typeText(t, m, "k")
	m = press(t, m, ctrlKey('s'))
	if m.mode != modeNormal {
		t.Fatal("enter did not leave add mode")
	}
	tf, _ := tasks.Load(tasksPath)
	if len(tf.Tasks) != 3 {
		t.Fatalf("got %d tasks, want 3", len(tf.Tasks))
	}
	var added tasks.Task
	for _, tk := range tf.Tasks {
		if tk.Title == "New task" {
			added = tk
		}
	}
	if added.ID != 3 || added.Project != "alpha" || added.Status != "todo" || added.Priority != "normal" {
		t.Errorf("added task = %+v", added)
	}

	// empty title is rejected and stays in input mode
	m = press(t, m, char('a'))
	m = press(t, m, ctrlKey('s'))
	if m.mode != modeAdd || !m.statusErr {
		t.Errorf("empty title: mode=%v statusErr=%v", m.mode, m.statusErr)
	}
	m = press(t, m, special(tea.KeyEscape))
	if m.mode != modeNormal {
		t.Error("esc did not cancel add")
	}

	// edit selected task title (new task is selected after add)
	m = press(t, m, char('e'))
	if m.mode != modeEdit || m.editID != 3 {
		t.Fatalf("edit: mode=%v id=%d", m.mode, m.editID)
	}
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "Edited title")
	m = press(t, m, ctrlKey('s'))
	tf, _ = tasks.Load(tasksPath)
	if i := tf.Find("alpha", 3); tf.Tasks[i].Title != "Edited title" {
		t.Errorf("after edit: %+v", tf.Tasks[i])
	}

	// priority cycle normal -> high -> low -> normal
	m = press(t, m, char('p'))
	tf, _ = tasks.Load(tasksPath)
	if tf.Tasks[tf.Find("alpha", 3)].Priority != "high" {
		t.Error("priority should cycle to high")
	}
	m = press(t, m, char('p'))
	tf, _ = tasks.Load(tasksPath)
	if tf.Tasks[tf.Find("alpha", 3)].Priority != "low" {
		t.Error("priority should cycle to low")
	}

	// delete requires confirmation
	m = press(t, m, char('d'))
	if !m.confirmDelete {
		t.Fatal("d did not ask for confirmation")
	}
	if out := m.View().Content; !strings.Contains(out, "Delete #3") {
		t.Errorf("confirm prompt missing:\n%s", stripANSI(out))
	}
	m = press(t, m, char('n'))
	if m.confirmDelete {
		t.Error("n did not cancel delete")
	}
	m = press(t, m, char('d'))
	m = press(t, m, char('y'))
	if m.confirmDelete {
		t.Error("y did not leave confirm mode")
	}
	tf, _ = tasks.Load(tasksPath)
	if tf.Find("alpha", 3) >= 0 {
		t.Error("task 3 was not deleted")
	}
	// deleted ID is not reused
	m = press(t, m, char('a'))
	m = typeText(t, m, "After delete")
	m = press(t, m, ctrlKey('s'))
	tf, _ = tasks.Load(tasksPath)
	last := tf.Tasks[len(tf.Tasks)-1]
	if last.ID != 4 {
		t.Errorf("new task id = %d, want 4", last.ID)
	}
}

func TestBoardNavigationAndProjectSwitch(t *testing.T) {
	m, _ := testModel(t)
	m = press(t, m, special(tea.KeyEnter))
	// idea column has one task; move cursor then back
	m = press(t, m, char('h'))
	m = press(t, m, char('j')) // only 1 card: stays
	if m.cursors[0] != 0 {
		t.Errorf("cursor in idea = %d, want 0", m.cursors[0])
	}
	// tab switches to the next project
	m = press(t, m, special(tea.KeyTab))
	if m.projectName != "beta" {
		t.Errorf("tab switched to %q, want beta", m.projectName)
	}
	out := m.View().Content
	checkFrame(t, out, 100, 30)
	if !strings.Contains(out, "no tasks") || !strings.Contains(out, "(empty)") {
		t.Errorf("empty beta board wrong:\n%s", stripANSI(out))
	}
	// add a task in beta's doing column
	m = press(t, m, char('l')) // todo -> doing
	m = press(t, m, char('a'))
	m = typeText(t, m, "Beta task")
	m = press(t, m, ctrlKey('s'))
	if out := stripANSI(m.View().Content); !strings.Contains(out, "Beta task") || !strings.Contains(out, "DOING (1)") {
		t.Errorf("beta task not in doing:\n%s", stripANSI(out))
	}
	// esc returns to projects view
	m = press(t, m, special(tea.KeyEscape))
	if m.view != viewProjects {
		t.Error("esc did not return to projects view")
	}
	checkFrame(t, m.View().Content, 100, 30)
	// tab in board doesn't affect projects; q quits handled by tea.Quit cmd
}

func TestNarrowProjectsView(t *testing.T) {
	m, _ := testModel(t)
	m.reg.Projects[0].Name = "a-very-long-project-name"
	m.reg.Projects[0].Tags = []string{"typescript", "javascript", "css"}
	for _, w := range []int{50, 60, 70, 80, 120} {
		m.width = w
		m.height = 20
		m.adjustProjOffset(len(m.sortedProjects()))
		checkFrame(t, m.View().Content, w, 20)
	}
}

func TestOverflowScrolling(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "projects.json")
	tasksPath := filepath.Join(dir, "tasks.json")
	now := time.Now()
	reg := &store.File{Projects: []store.Project{{Name: "big", Path: dir, State: "active", LastActivity: now, CreatedAt: now}}}
	if err := reg.Save(storePath); err != nil {
		t.Fatal(err)
	}
	var list []tasks.Task
	for i := 1; i <= 20; i++ {
		list = append(list, tasks.Task{ID: i, Project: "big", Title: "Task " + string(rune('A'+i-1)), Status: "todo", Priority: "normal", CreatedAt: now, UpdatedAt: now})
	}
	tf := &tasks.File{Tasks: list}
	if err := tf.Save(tasksPath); err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{StorePath: storePath, TasksPath: tasksPath, Project: "big"}, reg, tf)
	m.width = 100
	m.height = 20 // content 16, column inner 14, rows 12 -> overflow
	m.openBoard("big")
	checkFrame(t, m.View().Content, 100, 20)
	out := m.View().Content
	if !strings.Contains(out, "↓") {
		t.Errorf("overflow indicator missing:\n%s", stripANSI(out))
	}
	// move to bottom; selection stays visible and offset advances
	for i := 0; i < 19; i++ {
		m = press(t, m, char('j'))
	}
	if m.cursors[1] != 19 {
		t.Errorf("cursor = %d, want 19", m.cursors[1])
	}
	if m.offsets[1] == 0 {
		t.Error("offset did not advance while scrolling")
	}
	checkFrame(t, m.View().Content, 100, 20)
	if out := m.View().Content; !strings.Contains(out, "Task T") || !strings.Contains(out, "↑") {
		t.Errorf("bottom of list missing:\n%s", stripANSI(out))
	}
}

func TestSmallTerminalAndQuit(t *testing.T) {
	m, _ := testModel(t)
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.WindowSizeMsg{Width: 30, Height: 10})
	checkFrame(t, m.View().Content, 30, 10)
	if out := m.View().Content; !strings.Contains(out, "too small") {
		t.Errorf("expected too-small message:\n%s", stripANSI(out))
	}
	_, cmd := m.Update(char('q'))
	if cmd == nil {
		t.Error("q should return a command (tea.Quit)")
	}
}

func TestReloadPicksUpExternalChanges(t *testing.T) {
	m, tasksPath := testModel(t)
	m = press(t, m, special(tea.KeyEnter))
	tf, _ := tasks.Load(tasksPath)
	tf.Tasks = append(tf.Tasks, tasks.Task{ID: 9, Project: "alpha", Title: "External", Status: "todo", Priority: "normal"})
	if err := tf.Save(tasksPath); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, char('r'))
	if out := m.View().Content; !strings.Contains(out, "External") {
		t.Errorf("reload did not pick up external task:\n%s", stripANSI(out))
	}
	if m.statusMsg != "reloaded" {
		t.Errorf("status = %q, want reloaded", m.statusMsg)
	}
}

func TestTextInputEditing(t *testing.T) {
	in := newTextInput("hello")
	in.left()
	in.left()
	in.insert("X")
	if in.String() != "helXlo" || in.pos != 4 {
		t.Fatalf("insert at cursor: %q pos=%d", in.String(), in.pos)
	}
	in.backspace()
	if in.String() != "hello" || in.pos != 3 {
		t.Fatalf("backspace: %q pos=%d", in.String(), in.pos)
	}
	in.delete()
	if in.String() != "helo" {
		t.Fatalf("delete: %q", in.String())
	}
	in.home()
	in.insert(">")
	in.end()
	in.insert("<")
	if in.String() != ">helo<" {
		t.Fatalf("home/end insert: %q", in.String())
	}
	in.set("")
	if in.String() != "" || in.pos != 0 {
		t.Fatalf("set empty: %q pos=%d", in.String(), in.pos)
	}
	if got := inputDisplay(newTextInput("abc"), 10); got != "abc▌" {
		t.Errorf("inputDisplay short = %q", got)
	}
	long := newTextInput(strings.Repeat("x", 20))
	disp := inputDisplay(long, 10)
	if lipgloss.Width(disp) != 10 || !strings.Contains(disp, "▌") {
		t.Errorf("inputDisplay long = %q (width %d)", disp, lipgloss.Width(disp))
	}
}

func TestAddProjectForm(t *testing.T) {
	m, _ := testModel(t)
	root := m.workDir
	newDir := filepath.Join(root, "newproj")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "README.md"), []byte("# newproj\n\nA freshly detected project.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m = press(t, m, char('a'))
	if m.form == nil || m.form.kind != formAddProject {
		t.Fatal("a did not open the add-project form")
	}
	out := m.View().Content
	checkFrame(t, out, 100, 30)
	if !strings.Contains(stripANSI(out), "add project") || !strings.Contains(stripANSI(out), "description") {
		t.Errorf("add form view wrong:\n%s", stripANSI(out))
	}
	// path field is prefilled with the launch directory; replace it
	if m.form.fields[fieldPath].input.String() != root {
		t.Errorf("path prefill = %q, want %q", m.form.fields[fieldPath].input.String(), root)
	}
	m = press(t, m, special(tea.KeyEnter)) // enter editing
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, newDir)
	m = press(t, m, special(tea.KeyEnter)) // leave editing, stay on path
	// name
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = typeText(t, m, "newproj")
	m = press(t, m, special(tea.KeyEnter))
	// description left blank -> README
	m = press(t, m, special(tea.KeyDown))
	// state left active
	m = press(t, m, special(tea.KeyDown))
	// tags
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = typeText(t, m, "cli, tool")
	m = press(t, m, special(tea.KeyEnter))
	checkFrame(t, m.View().Content, 100, 30)
	m = press(t, m, ctrlKey('s'))

	if m.form != nil {
		t.Fatalf("form still open after save: %q", m.statusMsg)
	}
	if m.statusErr {
		t.Fatalf("save error: %s", m.statusMsg)
	}
	reg, err := store.Load(m.storePath)
	if err != nil {
		t.Fatal(err)
	}
	i := reg.Index("newproj")
	if i < 0 {
		t.Fatalf("newproj not saved; projects=%v", reg.Projects)
	}
	p := reg.Projects[i]
	if p.Path != newDir || p.Description != "A freshly detected project" || p.State != "active" {
		t.Errorf("saved project = %+v", p)
	}
	if !containsStr(p.Tags, "cli") || !containsStr(p.Tags, "tool") || !containsStr(p.Tags, "go") {
		t.Errorf("tags = %v, want cli, tool and go", p.Tags)
	}
	if len(p.Languages) == 0 || p.Languages[0].Lang != "go" {
		t.Errorf("languages not detected: %+v", p.Languages)
	}
	if m.projCursor != 0 {
		t.Errorf("cursor should select the newly added project (0), got %d", m.projCursor)
	}
	if out := stripANSI(m.View().Content); !strings.Contains(out, "newproj") || !strings.Contains(out, "added newproj") {
		t.Errorf("projects view after add wrong:\n%s", out)
	}
}

func TestAddProjectFormValidation(t *testing.T) {
	m, _ := testModel(t)
	// nonexistent path
	m = press(t, m, char('a'))
	m = press(t, m, special(tea.KeyEnter)) // edit path
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, filepath.Join(m.workDir, "does-not-exist"))
	m = press(t, m, ctrlKey('s'))
	if m.form == nil || !m.statusErr {
		t.Fatalf("expected error for missing path: form=%v err=%v msg=%q", m.form != nil, m.statusErr, m.statusMsg)
	}
	// duplicate path
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, m.workDir) // alpha's path is workDir
	m = press(t, m, ctrlKey('s'))
	if m.form == nil || !m.statusErr || !strings.Contains(m.statusMsg, "already tracked") {
		t.Errorf("expected duplicate-path error, got form=%v msg=%q", m.form != nil, m.statusMsg)
	}
	// esc cancels without adding
	m = press(t, m, special(tea.KeyEscape))
	if m.form != nil {
		t.Error("esc did not close the form")
	}
	reg, _ := store.Load(m.storePath)
	if len(reg.Projects) != 2 {
		t.Errorf("cancelled form changed registry: %d projects", len(reg.Projects))
	}
}

func TestEditProjectFormAndRename(t *testing.T) {
	m, tasksPath := testModel(t)
	other := filepath.Join(m.workDir, "moved")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	// cursor starts on alpha
	m = press(t, m, char('e'))
	if m.form == nil || m.form.kind != formEditProject || m.form.orig != "alpha" {
		t.Fatal("e did not open the edit form for alpha")
	}
	out := stripANSI(m.View().Content)
	if !strings.Contains(out, "edit alpha") || !strings.Contains(out, "Alpha project description") || !strings.Contains(out, "active") {
		t.Errorf("edit form not prefilled:\n%s", out)
	}
	checkFrame(t, m.View().Content, 100, 30)

	// path -> moved dir
	m = press(t, m, special(tea.KeyEnter)) // edit path
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, other)
	m = press(t, m, special(tea.KeyEnter)) // stop editing
	// name stays alpha
	m = press(t, m, special(tea.KeyDown))
	// description
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "Updated description")
	m = press(t, m, special(tea.KeyEnter))
	// state
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "paused")
	m = press(t, m, special(tea.KeyEnter))
	// tags
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "go, cli")
	m = press(t, m, ctrlKey('s'))
	if m.form != nil || m.statusErr {
		t.Fatalf("edit save failed: form=%v msg=%q", m.form != nil, m.statusMsg)
	}
	reg, _ := store.Load(m.storePath)
	i := reg.Index("alpha")
	if i < 0 {
		t.Fatal("alpha missing after edit")
	}
	p := reg.Projects[i]
	if p.Path != other || p.Description != "Updated description" || p.State != "paused" {
		t.Errorf("edited project = %+v", p)
	}
	if len(p.Tags) != 2 || p.Tags[0] != "go" || p.Tags[1] != "cli" {
		t.Errorf("edited tags = %v", p.Tags)
	}

	// rename alpha -> gamma and confirm tasks follow
	m = press(t, m, char('e'))
	m = press(t, m, special(tea.KeyDown)) // name field
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "gamma")
	m = press(t, m, ctrlKey('s'))
	if m.form != nil || m.statusErr {
		t.Fatalf("rename failed: form=%v msg=%q", m.form != nil, m.statusMsg)
	}
	reg, _ = store.Load(m.storePath)
	if reg.Index("alpha") >= 0 || reg.Index("gamma") < 0 {
		t.Errorf("rename not saved: %+v", reg.Projects)
	}
	tf, err := tasks.Load(tasksPath)
	if err != nil {
		t.Fatal(err)
	}
	if tf.CountForProject("alpha") != 0 || tf.CountForProject("gamma") != 2 {
		t.Errorf("tasks did not follow rename: %+v", tf.Tasks)
	}
	if out := stripANSI(m.View().Content); !strings.Contains(out, "gamma") || !strings.Contains(out, "renamed alpha → gamma") {
		t.Errorf("projects view after rename wrong:\n%s", out)
	}

	// validation: empty name rejected and form stays open
	m = press(t, m, char('e'))
	m = press(t, m, special(tea.KeyDown))
	m = press(t, m, special(tea.KeyEnter))
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = press(t, m, ctrlKey('s'))
	if m.form == nil || !m.statusErr || !strings.Contains(m.statusMsg, "name cannot be empty") {
		t.Errorf("expected name validation error, got form=%v msg=%q", m.form != nil, m.statusMsg)
	}
	// duplicate name of another project
	m = press(t, m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = typeText(t, m, "beta")
	m = press(t, m, ctrlKey('s'))
	if m.form == nil || !m.statusErr || !strings.Contains(m.statusMsg, "already taken") {
		t.Errorf("expected duplicate-name error, got form=%v msg=%q", m.form != nil, m.statusMsg)
	}
	m = press(t, m, special(tea.KeyEscape))
	if m.form != nil {
		t.Error("esc did not cancel edit form")
	}
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestFormSuggestionsAndStateCycle(t *testing.T) {
	m, _ := testModel(t)
	for _, d := range []string{"dirA", "dirB", "dirC"} {
		if err := os.MkdirAll(filepath.Join(m.workDir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// quick state cycling from the projects view
	m = press(t, m, char('s'))
	reg, _ := store.Load(m.storePath)
	if got := reg.Projects[reg.Index("alpha")].State; got != "paused" {
		t.Errorf("state after s = %q, want paused", got)
	}
	if m.statusMsg != "alpha state: paused" {
		t.Errorf("status = %q", m.statusMsg)
	}
	m = press(t, m, char('s'))
	reg, _ = store.Load(m.storePath)
	if got := reg.Projects[reg.Index("alpha")].State; got != "done" {
		t.Errorf("state after second s = %q, want done", got)
	}

	// add form: path suggestions
	m = press(t, m, char('a'))
	f := m.form
	if f == nil {
		t.Fatal("form did not open")
	}
	dirA := filepath.Join(m.workDir, "dirA")
	dirB := filepath.Join(m.workDir, "dirB")
	dirC := filepath.Join(m.workDir, "dirC")
	if len(f.suggestions) < 3 || f.suggestions[0] != dirA || f.suggestions[1] != dirB || f.suggestions[2] != dirC {
		t.Fatalf("path suggestions = %v, want %s %s %s", f.suggestions, dirA, dirB, dirC)
	}
	if out := stripANSI(m.View().Content); !strings.Contains(out, "suggest:") || !strings.Contains(out, "dirA") {
		t.Errorf("suggestion line missing:\n%s", out)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldPath].input.String(); got != dirA {
		t.Errorf("path after down = %q, want %q", got, dirA)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldPath].input.String(); got != dirB {
		t.Errorf("path after second down = %q, want %q", got, dirB)
	}
	m = press(t, m, shiftTab())
	if got := f.fields[fieldPath].input.String(); got != dirA {
		t.Errorf("path after up = %q, want %q", got, dirA)
	}

	// state suggestions: active -> paused -> done
	m = press(t, m, special(tea.KeyDown)) // name
	m = press(t, m, special(tea.KeyDown)) // description
	m = press(t, m, special(tea.KeyDown)) // state
	if f.focus != fieldState {
		t.Fatalf("focus = %d, want state", f.focus)
	}
	if len(f.suggestions) != len(store.States) {
		t.Fatalf("state suggestions = %v", f.suggestions)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldState].input.String(); got != "paused" {
		t.Errorf("state after down = %q, want paused", got)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldState].input.String(); got != "done" {
		t.Errorf("state after second down = %q, want done", got)
	}
	m = press(t, m, shiftTab())
	if got := f.fields[fieldState].input.String(); got != "paused" {
		t.Errorf("state after up = %q, want paused", got)
	}

	// tag suggestions from the catalog
	m = press(t, m, special(tea.KeyDown)) // tags
	if f.focus != fieldTags {
		t.Fatalf("focus = %d, want tags", f.focus)
	}
	if len(f.suggestions) != 2 || f.suggestions[0] != "go" || f.suggestions[1] != "lua" {
		t.Fatalf("tag suggestions = %v, want [go lua]", f.suggestions)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldTags].input.String(); got != "go" {
		t.Errorf("tags after down = %q, want go", got)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldTags].input.String(); got != "lua" {
		t.Errorf("tags after second down = %q, want lua", got)
	}
	// Typing only works after Enter enters editing mode.
	m = typeText(t, m, "zz")
	if got := f.fields[fieldTags].input.String(); got != "lua" {
		t.Errorf("typing outside edit mode changed value: %q", got)
	}
	m = press(t, m, special(tea.KeyEnter)) // start editing tags
	if !f.editing {
		t.Fatal("Enter did not enter editing mode")
	}
	// prefix filtering + excluding already-used tags
	m = press(t, m, ctrlKey('u'))
	m = typeText(t, m, "l")
	if len(f.suggestions) != 1 || f.suggestions[0] != "lua" {
		t.Fatalf("prefix tag suggestions = %v, want [lua]", f.suggestions)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldTags].input.String(); got != "lua" {
		t.Errorf("tags after apply = %q, want lua", got)
	}
	m = typeText(t, m, ", ")
	if len(f.suggestions) != 1 || f.suggestions[0] != "go" {
		t.Fatalf("second tag suggestions = %v, want [go]", f.suggestions)
	}
	m = press(t, m, special(tea.KeyTab))
	if got := f.fields[fieldTags].input.String(); got != "lua, go" {
		t.Errorf("tags after second apply = %q, want 'lua, go'", got)
	}

	// Enter toggles editing off but stays on the same field.
	before, _ := store.Load(m.storePath)
	m = press(t, m, special(tea.KeyEnter))
	if m.form == nil || m.form.editing || m.form.focus != fieldTags {
		t.Fatalf("Enter did not exit editing on the same field: form=%v editing=%v focus=%d", m.form != nil, m.form.editing, m.form.focus)
	}
	after, _ := store.Load(m.storePath)
	if len(after.Projects) != len(before.Projects) {
		t.Error("Enter changed the registry")
	}
	// Enter again re-enters editing; down does not leave an editing field.
	m = press(t, m, special(tea.KeyEnter))
	if !m.form.editing {
		t.Error("second Enter did not re-enter editing")
	}
	m = press(t, m, special(tea.KeyDown))
	if m.form.focus != fieldTags {
		t.Errorf("down while editing moved focus to %d", m.form.focus)
	}
	m = press(t, m, special(tea.KeyEnter)) // exit editing
	m = press(t, m, special(tea.KeyDown))  // now moves to the next field (wraps to path)
	if m.form.focus != fieldPath {
		t.Errorf("down after leaving edit mode: focus=%d, want path", m.form.focus)
	}
	// esc cancels
	m = press(t, m, special(tea.KeyEscape))
	if m.form != nil {
		t.Error("esc did not cancel")
	}
}

func TestEnterDoesNotSaveTaskAndTagsLowercase(t *testing.T) {
	m, tasksPath := testModel(t)
	m = press(t, m, special(tea.KeyEnter)) // open alpha board
	m = press(t, m, char('a'))
	m = typeText(t, m, "Accidental enter")
	m = press(t, m, special(tea.KeyEnter))
	if m.mode != modeAdd {
		t.Fatal("Enter should not save the task input")
	}
	tf, _ := tasks.Load(tasksPath)
	if len(tf.Tasks) != 2 {
		t.Fatalf("Enter created a task: %d tasks", len(tf.Tasks))
	}
	m = press(t, m, ctrlKey('s'))
	if m.mode != modeNormal {
		t.Fatal("ctrl+s did not save the task")
	}

	// tags entered with mixed case become lowercase and join the catalog
	m = press(t, m, special(tea.KeyEscape))
	m = press(t, m, char('e')) // edit alpha (cursor should be on alpha)
	if m.form == nil || m.form.orig != "alpha" {
		t.Fatalf("edit form for alpha not open (orig=%q)", func() string {
			if m.form != nil {
				return m.form.orig
			}
			return ""
		}())
	}
	for i := 0; i < 4; i++ { // path, name, description, state -> tags
		m = press(t, m, special(tea.KeyDown))
	}
	if m.form.focus != fieldTags {
		t.Fatalf("focus = %d, want tags", m.form.focus)
	}
	m = press(t, m, special(tea.KeyEnter)) // edit tags
	m = press(t, m, ctrlKey('u'))
	m = typeText(t, m, "Zig, CLI, zig")
	m = press(t, m, ctrlKey('s'))
	if m.form != nil || m.statusErr {
		t.Fatalf("edit failed: %q", m.statusMsg)
	}
	reg, _ := store.Load(m.storePath)
	p := reg.Projects[reg.Index("alpha")]
	if len(p.Tags) != 2 || p.Tags[0] != "zig" || p.Tags[1] != "cli" {
		t.Errorf("tags = %v, want [zig cli]", p.Tags)
	}
	catalogHas := func(tag string) bool {
		for _, t := range reg.TagCatalog {
			if t == tag {
				return true
			}
		}
		return false
	}
	if !catalogHas("zig") || !catalogHas("cli") || !catalogHas("go") {
		t.Errorf("catalog = %v, want zig, cli, go", reg.TagCatalog)
	}
	// remove zig/cli from the project; catalog keeps them for suggestions
	m = press(t, m, char('e'))
	for i := 0; i < 4; i++ {
		m = press(t, m, special(tea.KeyDown))
	}
	m = press(t, m, special(tea.KeyEnter)) // edit tags
	m = press(t, m, ctrlKey('u'))
	m = press(t, m, ctrlKey('s'))
	reg, _ = store.Load(m.storePath)
	if len(reg.Projects[reg.Index("alpha")].Tags) != 0 {
		t.Errorf("tags not cleared: %v", reg.Projects[reg.Index("alpha")].Tags)
	}
	if !catalogHas("zig") || !catalogHas("cli") {
		t.Errorf("catalog lost unused tags: %v", reg.TagCatalog)
	}
}
