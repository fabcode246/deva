// Package tui implements deva's interactive terminal UI: a project browser
// and a kanban task board, built on Bubble Tea v2.
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fabcode246/deva/internal/detect"
	"github.com/fabcode246/deva/internal/store"
	"github.com/fabcode246/deva/internal/tasks"
)

// Options configures a TUI run.
type Options struct {
	StorePath string
	TasksPath string
	// Project opens the board directly for this project. Empty starts on
	// the projects view.
	Project string
	// WorkDir is the directory the TUI was launched from. It is the
	// default path when adding a project and the base for relative paths.
	WorkDir string
}

type viewKind int

const (
	viewProjects viewKind = iota
	viewBoard
)

type inputMode int

const (
	modeNormal inputMode = iota
	modeAdd
	modeEdit
)

type formKind int

const (
	formNone formKind = iota
	formAddProject
	formEditProject
)

const (
	fieldPath = iota
	fieldName
	fieldDescription
	fieldState
	fieldTags
)

type formField struct {
	key   string
	label string
	hint  string
	input textInput
}

type projectForm struct {
	kind        formKind
	orig        string // original project name when editing
	focus       int
	editing     bool
	fields      []formField
	suggestions []string
	suggIdx     int
}

func (f *projectForm) value(i int) string { return f.fields[i].input.String() }

// Model is the Bubble Tea model for the whole TUI.
type Model struct {
	storePath string
	tasksPath string
	workDir   string
	width     int
	height    int

	reg *store.File
	tf  *tasks.File

	view viewKind

	// projects view
	projCursor int
	projOffset int

	// board view
	projectName string
	col         int // selected column, index into tasks.Statuses
	cursors     [4]int
	offsets     [4]int

	// inline add/edit task input
	mode   inputMode
	input  textInput
	editID int

	// project add/edit form
	form *projectForm

	// delete confirmation
	confirmDelete bool
	deleteID      int
	deleteTitle   string

	statusMsg string
	statusErr bool
}

// Run loads the stores and starts the interactive program.
func Run(opts Options) error {
	if opts.WorkDir == "" {
		if wd, err := os.Getwd(); err == nil {
			opts.WorkDir = wd
		}
	}
	reg, err := store.Load(opts.StorePath)
	if err != nil {
		return err
	}
	tf, err := tasks.Load(opts.TasksPath)
	if err != nil {
		return err
	}
	m := newModel(opts, reg, tf)
	if opts.Project != "" {
		m.openBoard(opts.Project)
	}
	_, err = tea.NewProgram(m).Run()
	return err
}

func newModel(opts Options, reg *store.File, tf *tasks.File) *Model {
	return &Model{
		storePath: opts.StorePath,
		tasksPath: opts.TasksPath,
		workDir:   opts.WorkDir,
		reg:       reg,
		tf:        tf,
		width:     100,
		height:    30,
	}
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.view == viewProjects {
			m.adjustProjOffset(len(m.sortedProjects()))
		} else {
			m.adjustOffsets()
		}
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.form != nil {
			return m, m.handleFormKey(msg)
		}
		if m.mode != modeNormal {
			return m, m.handleInput(msg)
		}
		if m.confirmDelete {
			return m, m.handleConfirm(msg)
		}
		if m.view == viewProjects {
			return m, m.handleProjectsKey(msg)
		}
		return m, m.handleBoardKey(msg)
	}
	return m, nil
}

// --- view helpers ----------------------------------------------------------

func (m *Model) sortedProjects() []store.Project {
	if m.reg == nil {
		return nil
	}
	out := append([]store.Project(nil), m.reg.Projects...)
	store.SortProjects(out, "activity")
	return out
}

func (m *Model) currentProject() *store.Project {
	if m.reg == nil {
		return nil
	}
	for i := range m.reg.Projects {
		if m.reg.Projects[i].Name == m.projectName {
			return &m.reg.Projects[i]
		}
	}
	return nil
}

// cols returns the selected project's tasks sorted into the four status
// columns (idea, todo, doing, done), each sorted by priority then ID.
func (m *Model) cols() [4][]tasks.Task {
	var out [4][]tasks.Task
	if m.tf == nil {
		return out
	}
	all := make([]tasks.Task, 0, len(m.tf.Tasks))
	for _, t := range m.tf.Tasks {
		if t.Project == m.projectName {
			all = append(all, t)
		}
	}
	tasks.Sort(all)
	idx := map[string]int{"idea": 0, "todo": 1, "doing": 2, "done": 3}
	for _, t := range all {
		if i, ok := idx[t.Status]; ok {
			out[i] = append(out[i], t)
		}
	}
	return out
}

func (m *Model) taskPos(id int) int {
	if m.tf == nil {
		return -1
	}
	for i := range m.tf.Tasks {
		if m.tf.Tasks[i].Project == m.projectName && m.tf.Tasks[i].ID == id {
			return i
		}
	}
	return -1
}

func (m *Model) selectedTask(cols [4][]tasks.Task) *tasks.Task {
	if m.col < 0 || m.col >= 4 {
		return nil
	}
	list := cols[m.col]
	cur := m.cursors[m.col]
	if cur < 0 || cur >= len(list) {
		return nil
	}
	return &list[cur]
}

func (m *Model) openBoard(name string) {
	m.view = viewBoard
	m.projectName = name
	m.mode = modeNormal
	m.input.set("")
	m.editID = 0
	m.confirmDelete = false
	m.deleteID = 0
	m.deleteTitle = ""
	m.statusMsg = ""
	m.statusErr = false
	m.cursors = [4]int{}
	m.offsets = [4]int{}

	// Prefer todo, then the first non-empty column; otherwise stay on todo.
	cols := m.cols()
	start := 1
	if len(cols[start]) == 0 {
		for i := range cols {
			if len(cols[i]) > 0 {
				start = i
				break
			}
		}
	}
	m.col = start
	m.adjustOffsets()
}

func (m *Model) reload() {
	reg, err := store.Load(m.storePath)
	if err != nil {
		m.setErr(err)
		return
	}
	tf, err := tasks.Load(m.tasksPath)
	if err != nil {
		m.setErr(err)
		return
	}
	m.reg = reg
	m.tf = tf
	if m.view == viewBoard {
		if m.reg.Index(m.projectName) < 0 {
			m.view = viewProjects
		} else {
			m.adjustOffsets()
		}
	}
	m.adjustProjOffset(len(m.sortedProjects()))
	m.statusMsg = "reloaded"
	m.statusErr = false
}

func (m *Model) setErr(err error) {
	m.statusMsg = "error: " + err.Error()
	m.statusErr = true
}

func (m *Model) saveTasks() error { return m.tf.Save(m.tasksPath) }

// --- projects view keys ----------------------------------------------------

func (m *Model) handleProjectsKey(msg tea.KeyPressMsg) tea.Cmd {
	m.statusMsg = ""
	m.statusErr = false
	projects := m.sortedProjects()
	switch msg.String() {
	case "q":
		return tea.Quit
	case "j", "down":
		if m.projCursor < len(projects)-1 {
			m.projCursor++
		}
		m.adjustProjOffset(len(projects))
	case "k", "up":
		if m.projCursor > 0 {
			m.projCursor--
		}
		m.adjustProjOffset(len(projects))
	case "g", "home":
		m.projCursor = 0
		m.adjustProjOffset(len(projects))
	case "G", "end":
		if len(projects) > 0 {
			m.projCursor = len(projects) - 1
		}
		m.adjustProjOffset(len(projects))
	case "r":
		m.reload()
	case "a":
		m.openAddForm()
	case "e":
		if len(projects) > 0 {
			m.openEditForm(projects[m.projCursor])
		}
	case "s":
		if len(projects) > 0 {
			m.cycleState(projects[m.projCursor].Name)
		}
	case "enter":
		if len(projects) > 0 {
			m.openBoard(projects[m.projCursor].Name)
		}
	}
	return nil
}

// --- project add/edit form ------------------------------------------------

func (m *Model) openAddForm() {
	path := m.workDir
	if path == "" {
		path = "."
	}
	m.form = &projectForm{
		kind:  formAddProject,
		focus: 0,
		fields: []formField{
			{key: "path", label: "path", hint: "directory to track (absolute, or relative to the launch directory)", input: newTextInput(path)},
			{key: "name", label: "name", hint: "blank = directory name (a suffix is added if taken)", input: newTextInput("")},
			{key: "description", label: "description", hint: "blank = taken from the README", input: newTextInput("")},
			{key: "state", label: "state", hint: "default: active (idea, active, paused, done, archived or custom)", input: newTextInput("active")},
			{key: "tags", label: "tags", hint: "comma-separated extra tags (language tags are added automatically)", input: newTextInput("")},
		},
	}
	m.statusMsg = ""
	m.statusErr = false
	m.refreshSuggestions()
}

func (m *Model) openEditForm(p store.Project) {
	m.form = &projectForm{
		kind:  formEditProject,
		orig:  p.Name,
		focus: 0,
		fields: []formField{
			{key: "path", label: "path", hint: "directory the project points at", input: newTextInput(p.Path)},
			{key: "name", label: "name", hint: "project name (renaming moves its tasks along)", input: newTextInput(p.Name)},
			{key: "description", label: "description", hint: "one-line description (clear to remove)", input: newTextInput(p.Description)},
			{key: "state", label: "state", hint: "idea, active, paused, done, archived or a custom state", input: newTextInput(p.State)},
			{key: "tags", label: "tags", hint: "comma-separated tags (replaces the list)", input: newTextInput(strings.Join(p.Tags, ", "))},
		},
	}
	m.statusMsg = ""
	m.statusErr = false
	m.refreshSuggestions()
}

func (m *Model) handleFormKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.form
	if f == nil {
		return nil
	}
	key := msg.String()
	if key != "ctrl+s" {
		m.statusMsg = ""
		m.statusErr = false
	}
	field := &f.fields[f.focus]
	moveFocus := func(delta int) {
		f.editing = false
		f.focus = (f.focus + delta + len(f.fields)) % len(f.fields)
		m.refreshSuggestions()
	}
	cycleSuggestion := func(delta int) {
		if len(f.suggestions) == 0 {
			return
		}
		idx := 0
		if f.suggIdx < 0 {
			if delta < 0 {
				idx = len(f.suggestions) - 1
			}
		} else {
			idx = (f.suggIdx + delta + len(f.suggestions)) % len(f.suggestions)
		}
		m.applySuggestion(idx)
	}
	switch key {
	case "esc":
		m.form = nil
		m.statusMsg = "cancelled"
		m.statusErr = false
	case "ctrl+s":
		m.saveProjectForm()
	case "enter":
		// Enter toggles editing for the selected field and stays on it.
		f.editing = !f.editing
	case "down":
		if !f.editing {
			moveFocus(1)
		}
	case "up":
		if !f.editing {
			moveFocus(-1)
		}
	case "tab":
		if len(f.suggestions) > 0 {
			cycleSuggestion(1)
		} else if !f.editing {
			moveFocus(1)
		}
	case "shift+tab":
		if len(f.suggestions) > 0 {
			cycleSuggestion(-1)
		} else if !f.editing {
			moveFocus(-1)
		}
	case "backspace", "ctrl+h":
		if f.editing {
			field.input.backspace()
			m.refreshSuggestions()
		}
	case "delete":
		if f.editing {
			field.input.delete()
			m.refreshSuggestions()
		}
	case "left":
		if f.editing {
			field.input.left()
		}
	case "right":
		if f.editing {
			field.input.right()
		}
	case "home":
		if f.editing {
			field.input.home()
		}
	case "end":
		if f.editing {
			field.input.end()
		}
	case "ctrl+u":
		if f.editing {
			field.input.set("")
			m.refreshSuggestions()
		}
	default:
		if f.editing && msg.Text != "" {
			field.input.insert(msg.Text)
			m.refreshSuggestions()
		}
	}
	return nil
}

func (m *Model) formErr(format string, a ...any) {
	m.statusMsg = fmt.Sprintf(format, a...)
	m.statusErr = true
}

// resolveFormPath turns the form's path value into a clean absolute path.
// Relative paths are resolved against the TUI's launch directory.
func (m *Model) resolveFormPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("path cannot be empty")
	}
	if !filepath.IsAbs(raw) {
		base := m.workDir
		if base == "" {
			base = "."
		}
		raw = filepath.Join(base, raw)
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func parseTags(s string) []string {
	return store.NormalizeTags(strings.Split(s, ","))
}

func (m *Model) saveProjectForm() {
	f := m.form
	if f == nil {
		return
	}
	abs, err := m.resolveFormPath(f.value(fieldPath))
	if err != nil {
		m.formErr("%v", err)
		return
	}
	name := strings.TrimSpace(f.value(fieldName))
	desc := strings.TrimSpace(f.value(fieldDescription))
	state := strings.TrimSpace(f.value(fieldState))
	tags := parseTags(f.value(fieldTags))
	now := time.Now().Local()

	switch f.kind {
	case formAddProject:
		info, err := os.Stat(abs)
		if err != nil {
			m.formErr("%v", err)
			return
		}
		if !info.IsDir() {
			m.formErr("%s is not a directory", abs)
			return
		}
		if i := m.reg.ByPath(abs); i >= 0 {
			m.formErr("already tracked as %q", m.reg.Projects[i].Name)
			return
		}
		if name != "" {
			if m.reg.Index(name) >= 0 {
				m.formErr("name %q is already taken", name)
				return
			}
		} else {
			base := filepath.Base(abs)
			if base == "." || base == string(filepath.Separator) || base == "" {
				base = strings.ReplaceAll(strings.Trim(abs, string(filepath.Separator)), string(filepath.Separator), "-")
			}
			name = m.reg.UniqueName(base)
		}
		res := detect.Detect(abs)
		if desc == "" {
			desc = res.Description
		}
		if state == "" {
			state = "active"
		}
		p := store.Project{
			Name:         name,
			Path:         abs,
			Description:  desc,
			State:        state,
			Tags:         store.MergeTags(tags, store.LangTags(res.Languages)),
			Languages:    res.Languages,
			Git:          res.Git,
			LastActivity: res.LastActivity,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		newReg := cloneRegistry(m.reg)
		newReg.Projects = append(newReg.Projects, p)
		if err := newReg.Save(m.storePath); err != nil {
			m.formErr("save failed: %v", err)
			return
		}
		m.reg = newReg
		m.form = nil
		m.selectProject(name)
		m.statusMsg = fmt.Sprintf("added %s", name)
		m.statusErr = false

	case formEditProject:
		idx := m.reg.Index(f.orig)
		if idx < 0 {
			m.formErr("project %q is no longer tracked", f.orig)
			return
		}
		if info, err := os.Stat(abs); err != nil || !info.IsDir() {
			if err == nil {
				err = fmt.Errorf("%s is not a directory", abs)
			}
			m.formErr("%v", err)
			return
		}
		if other := m.reg.ByPath(abs); other >= 0 && other != idx {
			m.formErr("%s is already tracked as %q", abs, m.reg.Projects[other].Name)
			return
		}
		if name == "" {
			m.formErr("name cannot be empty")
			return
		}
		if other := m.reg.Index(name); other >= 0 && other != idx {
			m.formErr("name %q is already taken", name)
			return
		}
		if state == "" {
			m.formErr("state cannot be empty")
			return
		}
		newReg := cloneRegistry(m.reg)
		p := newReg.Projects[idx]
		oldName := p.Name
		p.Name = name
		p.Path = abs
		p.Description = desc
		p.State = state
		p.Tags = tags
		p.UpdatedAt = now
		newReg.Projects[idx] = p
		if err := newReg.Save(m.storePath); err != nil {
			m.formErr("save failed: %v", err)
			return
		}
		m.reg = newReg

		var taskErr error
		if oldName != name {
			newTf := &tasks.File{Version: m.tf.Version, Tasks: append([]tasks.Task(nil), m.tf.Tasks...)}
			if len(m.tf.NextIDs) > 0 {
				newTf.NextIDs = make(map[string]int, len(m.tf.NextIDs))
				for k, v := range m.tf.NextIDs {
					newTf.NextIDs[k] = v
				}
			}
			if newTf.RenameProject(oldName, name) > 0 {
				taskErr = newTf.Save(m.tasksPath)
			}
			m.tf = newTf
			if m.projectName == oldName {
				m.projectName = name
			}
		}
		m.form = nil
		m.selectProject(name)
		if taskErr != nil {
			m.setErr(taskErr)
		} else if oldName != name {
			m.statusMsg = fmt.Sprintf("renamed %s → %s", oldName, name)
			m.statusErr = false
		} else {
			m.statusMsg = fmt.Sprintf("updated %s", name)
			m.statusErr = false
		}
	}
}

// selectProject moves the projects-view cursor onto name.
func (m *Model) selectProject(name string) {
	projects := m.sortedProjects()
	for i := range projects {
		if projects[i].Name == name {
			m.projCursor = i
			break
		}
	}
	m.adjustProjOffset(len(projects))
}

// --- board view keys -------------------------------------------------------

func (m *Model) handleBoardKey(msg tea.KeyPressMsg) tea.Cmd {
	m.statusMsg = ""
	m.statusErr = false
	cols := m.cols()
	key := msg.String()
	switch key {
	case "q":
		return tea.Quit
	case "esc":
		projects := m.sortedProjects()
		for i := range projects {
			if projects[i].Name == m.projectName {
				m.projCursor = i
				break
			}
		}
		m.view = viewProjects
		m.adjustProjOffset(len(projects))
		return nil
	case "r":
		m.reload()
		return nil
	case "tab", "shift+tab":
		projects := m.sortedProjects()
		if len(projects) > 1 {
			idx := 0
			for i := range projects {
				if projects[i].Name == m.projectName {
					idx = i
					break
				}
			}
			if key == "shift+tab" {
				idx = (idx - 1 + len(projects)) % len(projects)
			} else {
				idx = (idx + 1) % len(projects)
			}
			m.openBoard(projects[idx].Name)
		}
		return nil
	case "h", "left":
		if m.col > 0 {
			m.col--
		}
		m.adjustOffsets()
	case "l", "right":
		if m.col < len(tasks.Statuses)-1 {
			m.col++
		}
		m.adjustOffsets()
	case "j", "down":
		if len(cols[m.col]) > 0 {
			if m.cursors[m.col] < len(cols[m.col])-1 {
				m.cursors[m.col]++
			}
			m.adjustOffset(m.col, len(cols[m.col]))
		}
	case "k", "up":
		if m.cursors[m.col] > 0 {
			m.cursors[m.col]--
		}
		m.adjustOffset(m.col, len(cols[m.col]))
	case "g", "home":
		m.cursors[m.col] = 0
		m.adjustOffset(m.col, len(cols[m.col]))
	case "G", "end":
		if len(cols[m.col]) > 0 {
			m.cursors[m.col] = len(cols[m.col]) - 1
		}
		m.adjustOffset(m.col, len(cols[m.col]))
	case "a":
		m.mode = modeAdd
		m.input.set("")
		m.editID = 0
	case "e":
		if t := m.selectedTask(cols); t != nil {
			m.mode = modeEdit
			m.editID = t.ID
			m.input = newTextInput(t.Title)
		}
	case "p":
		m.cyclePriority(cols)
	case "s":
		m.cycleState(m.projectName)
	case "d":
		if t := m.selectedTask(cols); t != nil {
			m.confirmDelete = true
			m.deleteID = t.ID
			m.deleteTitle = t.Title
		}
	case "H", "shift+h", "[":
		m.moveSelected(cols, -1)
	case "L", "shift+l", "]":
		m.moveSelected(cols, 1)
	}
	return nil
}

func (m *Model) moveSelected(cols [4][]tasks.Task, dir int) {
	t := m.selectedTask(cols)
	if t == nil {
		return
	}
	target := m.col + dir
	if target < 0 || target >= len(tasks.Statuses) {
		return
	}
	pos := m.taskPos(t.ID)
	if pos < 0 {
		return
	}
	oldStatus := m.tf.Tasks[pos].Status
	oldDone := m.tf.Tasks[pos].DoneAt
	oldUpdated := m.tf.Tasks[pos].UpdatedAt
	now := time.Now().Local()
	newStatus := tasks.Statuses[target]
	m.tf.Tasks[pos].Status = newStatus
	m.tf.Tasks[pos].UpdatedAt = now
	if newStatus == "done" {
		if m.tf.Tasks[pos].DoneAt == nil {
			d := now
			m.tf.Tasks[pos].DoneAt = &d
		}
	} else {
		m.tf.Tasks[pos].DoneAt = nil
	}
	if err := m.saveTasks(); err != nil {
		m.tf.Tasks[pos].Status = oldStatus
		m.tf.Tasks[pos].DoneAt = oldDone
		m.tf.Tasks[pos].UpdatedAt = oldUpdated
		m.setErr(err)
		return
	}
	m.col = target
	newCols := m.cols()
	idx := 0
	for i := range newCols[target] {
		if newCols[target][i].ID == t.ID {
			idx = i
			break
		}
	}
	m.cursors[target] = idx
	m.adjustOffset(target, len(newCols[target]))
	m.statusMsg = fmt.Sprintf("#%d moved to %s", t.ID, newStatus)
}

func (m *Model) cycleState(name string) {
	reg := cloneRegistry(m.reg)
	i := reg.Index(name)
	if i < 0 {
		return
	}
	p := &reg.Projects[i]
	next := store.States[0]
	for j, s := range store.States {
		if s == p.State {
			next = store.States[(j+1)%len(store.States)]
			break
		}
	}
	p.State = next
	p.UpdatedAt = time.Now().Local()
	if err := reg.Save(m.storePath); err != nil {
		m.setErr(err)
		return
	}
	m.reg = reg
	m.statusMsg = fmt.Sprintf("%s state: %s", name, next)
	m.statusErr = false
}

func (m *Model) cyclePriority(cols [4][]tasks.Task) {
	t := m.selectedTask(cols)
	if t == nil {
		return
	}
	next := "normal"
	switch t.Priority {
	case "normal":
		next = "high"
	case "high":
		next = "low"
	case "low":
		next = "normal"
	}
	pos := m.taskPos(t.ID)
	if pos < 0 {
		return
	}
	old := m.tf.Tasks[pos].Priority
	oldUpdated := m.tf.Tasks[pos].UpdatedAt
	m.tf.Tasks[pos].Priority = next
	m.tf.Tasks[pos].UpdatedAt = time.Now().Local()
	if err := m.saveTasks(); err != nil {
		m.tf.Tasks[pos].Priority = old
		m.tf.Tasks[pos].UpdatedAt = oldUpdated
		m.setErr(err)
		return
	}
	// Re-sorting within the column can move the card; keep it selected.
	newCols := m.cols()
	for i := range newCols[m.col] {
		if newCols[m.col][i].ID == t.ID {
			m.cursors[m.col] = i
			break
		}
	}
	m.adjustOffset(m.col, len(newCols[m.col]))
	m.statusMsg = fmt.Sprintf("#%d priority: %s", t.ID, next)
}

// --- inline input ----------------------------------------------------------

func (m *Model) handleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.mode = modeNormal
		m.input.set("")
		m.editID = 0
		m.statusMsg = "cancelled"
		m.statusErr = false
	case "enter":
		// Deliberately not a save key: Enter is too easy to hit by accident.
	case "ctrl+s":
		m.submitInput()
	case "backspace", "ctrl+h":
		m.input.backspace()
	case "delete":
		m.input.delete()
	case "left":
		m.input.left()
	case "right":
		m.input.right()
	case "home":
		m.input.home()
	case "end":
		m.input.end()
	case "ctrl+u":
		m.input.set("")
	default:
		if msg.Text != "" {
			m.input.insert(msg.Text)
		}
	}
	return nil
}

func (m *Model) submitInput() {
	title, err := tasks.CleanTitle(m.input.String())
	if err != nil {
		m.statusMsg = "title cannot be empty"
		m.statusErr = true
		return
	}
	now := time.Now().Local()
	switch m.mode {
	case modeAdd:
		status := tasks.Statuses[m.col]
		t := tasks.Task{
			ID:        m.tf.AllocateID(m.projectName),
			Project:   m.projectName,
			Title:     title,
			Status:    status,
			Priority:  "normal",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if status == "done" {
			d := now
			t.DoneAt = &d
		}
		prevLen := len(m.tf.Tasks)
		m.tf.Tasks = append(m.tf.Tasks, t)
		if err := m.saveTasks(); err != nil {
			m.tf.Tasks = m.tf.Tasks[:prevLen]
			m.setErr(err)
			return
		}
		m.mode = modeNormal
		m.input.set("")
		cols := m.cols()
		for i := range cols[m.col] {
			if cols[m.col][i].ID == t.ID {
				m.cursors[m.col] = i
				break
			}
		}
		m.adjustOffset(m.col, len(cols[m.col]))
		m.statusMsg = fmt.Sprintf("added #%d to %s", t.ID, status)
	case modeEdit:
		pos := m.taskPos(m.editID)
		if pos < 0 {
			m.mode = modeNormal
			m.input.set("")
			m.editID = 0
			m.statusMsg = "task no longer exists"
			m.statusErr = true
			return
		}
		oldTitle := m.tf.Tasks[pos].Title
		oldUpdated := m.tf.Tasks[pos].UpdatedAt
		m.tf.Tasks[pos].Title = title
		m.tf.Tasks[pos].UpdatedAt = now
		if err := m.saveTasks(); err != nil {
			m.tf.Tasks[pos].Title = oldTitle
			m.tf.Tasks[pos].UpdatedAt = oldUpdated
			m.setErr(err)
			return
		}
		id := m.editID
		m.mode = modeNormal
		m.input.set("")
		m.editID = 0
		m.statusMsg = fmt.Sprintf("edited #%d", id)
	}
}

func (m *Model) handleConfirm(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "y", "Y":
		pos := m.taskPos(m.deleteID)
		id := m.deleteID
		if pos >= 0 {
			removed := m.tf.Tasks[pos]
			m.tf.Tasks = append(m.tf.Tasks[:pos], m.tf.Tasks[pos+1:]...)
			if err := m.saveTasks(); err != nil {
				// put it back so memory matches disk
				m.tf.Tasks = append(m.tf.Tasks, tasks.Task{})
				copy(m.tf.Tasks[pos+1:], m.tf.Tasks[pos:])
				m.tf.Tasks[pos] = removed
				m.setErr(err)
				m.confirmDelete = false
				m.deleteID = 0
				m.deleteTitle = ""
				return nil
			}
			m.statusMsg = fmt.Sprintf("removed #%d", id)
			m.statusErr = false
		}
		m.confirmDelete = false
		m.deleteID = 0
		m.deleteTitle = ""
		m.adjustOffsets()
	case "n", "N", "esc":
		m.confirmDelete = false
		m.deleteID = 0
		m.deleteTitle = ""
		m.statusMsg = "cancelled"
		m.statusErr = false
	}
	return nil
}

// --- layout helpers --------------------------------------------------------

func (m *Model) dims() (int, int) {
	w, h := m.width, m.height
	if w <= 0 {
		w = 100
	}
	if h <= 0 {
		h = 30
	}
	return w, h
}

// contentHeight is the space between the two header lines and the two
// footer lines.
func (m *Model) contentHeight() int {
	_, h := m.dims()
	c := h - 4
	if c < 1 {
		c = 1
	}
	return c
}

// cardRows is how many lines a column has for cards: content height minus
// the column borders, header and blank separator line.
func (m *Model) cardRows() int {
	rows := m.contentHeight() - 2 - 2
	if rows < 0 {
		rows = 0
	}
	return rows
}

// cardWindow reports how many cards fit in rows, reserving one row for a
// scroll indicator when the list overflows.
func cardWindow(total, rows int) (vis int, indicator bool) {
	if rows <= 0 {
		return 0, false
	}
	if total > rows && rows > 1 {
		return rows - 1, true
	}
	return rows, false
}

func (m *Model) adjustOffset(col, total int) {
	rows := m.cardRows()
	vis, _ := cardWindow(total, rows)
	if vis < 1 {
		vis = 1
	}
	cur := m.cursors[col]
	if cur < 0 {
		cur = 0
	}
	off := m.offsets[col]
	if cur < off {
		off = cur
	}
	if cur >= off+vis {
		off = cur - vis + 1
	}
	maxOff := total - vis
	if maxOff < 0 {
		maxOff = 0
	}
	if off > maxOff {
		off = maxOff
	}
	if off < 0 {
		off = 0
	}
	m.offsets[col] = off
}

func (m *Model) adjustOffsets() {
	cols := m.cols()
	for c := range cols {
		n := len(cols[c])
		if n == 0 {
			m.cursors[c] = 0
			m.offsets[c] = 0
			continue
		}
		if m.cursors[c] >= n {
			m.cursors[c] = n - 1
		}
		if m.cursors[c] < 0 {
			m.cursors[c] = 0
		}
		m.adjustOffset(c, n)
	}
}

func (m *Model) adjustProjOffset(total int) {
	if total <= 0 {
		m.projCursor = 0
		m.projOffset = 0
		return
	}
	rows := m.contentHeight()
	if m.projCursor >= total {
		m.projCursor = total - 1
	}
	if m.projCursor < 0 {
		m.projCursor = 0
	}
	if m.projCursor < m.projOffset {
		m.projOffset = m.projCursor
	}
	if m.projCursor >= m.projOffset+rows {
		m.projOffset = m.projCursor - rows + 1
	}
	maxOff := total - rows
	if maxOff < 0 {
		maxOff = 0
	}
	if m.projOffset > maxOff {
		m.projOffset = maxOff
	}
	if m.projOffset < 0 {
		m.projOffset = 0
	}
}

func cloneRegistry(f *store.File) *store.File {
	return &store.File{
		Version:    f.Version,
		Projects:   append([]store.Project(nil), f.Projects...),
		TagCatalog: append([]string(nil), f.TagCatalog...),
	}
}

func tagsForProject(p store.Project) []string {
	return store.MergeTags(p.Tags, store.LangTags(p.Languages))
}

// ago is the compact relative time used in the projects list.
func ago(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := time.Since(t)
	switch {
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
