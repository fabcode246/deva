// Package tasks stores per-project task lists in their own JSON file,
// separate from the project registry.
package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Version is the current schema version of the on-disk file.
const Version = 1

// Statuses are the task lifecycle columns, in display order.
var Statuses = []string{"idea", "todo", "doing", "done"}

// Priorities are the accepted priority values, highest first.
var Priorities = []string{"high", "normal", "low"}

// Task is one item on a project's list.
type Task struct {
	ID        int        `json:"id"`
	Project   string     `json:"project"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	Priority  string     `json:"priority"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DoneAt    *time.Time `json:"done_at,omitempty"`
}

// File is the whole task store as written to disk. NextIDs remembers
// the next ID per project so deleting the newest task does not hand its
// ID straight back out.
type File struct {
	Version int            `json:"version"`
	Tasks   []Task         `json:"tasks"`
	NextIDs map[string]int `json:"next_ids,omitempty"`
}

// DefaultPath returns the tasks file location. It defaults to a sibling
// of the project registry, so a custom --config keeps its tasks nearby,
// and honours $DEVA_TASKS when set.
func DefaultPath(registryPath string) string {
	if p := os.Getenv("DEVA_TASKS"); p != "" {
		return p
	}
	dir := filepath.Dir(registryPath)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "tasks.json")
}

// Load reads the task store. A missing file yields an empty store.
func Load(path string) (*File, error) {
	f := &File{Version: Version}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return f, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, fmt.Errorf("corrupt task store %s: %w", path, err)
	}
	if f.Version == 0 {
		f.Version = Version
	}
	return f, nil
}

// Save writes the task store atomically (temp file + rename).
func (f *File) Save(path string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f.Version = Version
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NormalizeStatus trims, lowercases and validates a status.
func NormalizeStatus(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, v := range Statuses {
		if s == v {
			return s, nil
		}
	}
	return "", fmt.Errorf("unknown status %q (valid: %s)", s, strings.Join(Statuses, ", "))
}

// NormalizePriority trims, lowercases and validates a priority. An empty
// value means the default, "normal".
func NormalizePriority(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "normal", nil
	}
	for _, v := range Priorities {
		if s == v {
			return s, nil
		}
	}
	return "", fmt.Errorf("unknown priority %q (valid: %s)", s, strings.Join(Priorities, ", "))
}

// CleanTitle trims a title and collapses internal whitespace; an empty
// title is rejected.
func CleanTitle(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", errors.New("task title cannot be empty")
	}
	return s, nil
}

func statusRank(s string) int {
	for i, v := range Statuses {
		if v == s {
			return i
		}
	}
	return len(Statuses)
}

func priorityRank(p string) int {
	for i, v := range Priorities {
		if v == p {
			return i
		}
	}
	return len(Priorities)
}

func lessTask(a, b Task) bool {
	if ra, rb := statusRank(a.Status), statusRank(b.Status); ra != rb {
		return ra < rb
	}
	if ra, rb := priorityRank(a.Priority), priorityRank(b.Priority); ra != rb {
		return ra < rb
	}
	if a.ID != b.ID {
		return a.ID < b.ID
	}
	return a.CreatedAt.Before(b.CreatedAt)
}

// Sort orders tasks for a single project's view: status order, then
// priority (high first), then ID.
func Sort(ts []Task) {
	sort.SliceStable(ts, func(i, j int) bool { return lessTask(ts[i], ts[j]) })
}

// SortAll orders tasks for the cross-project view: project name first
// (case-insensitive), then the same rules as Sort.
func SortAll(ts []Task) {
	sort.SliceStable(ts, func(i, j int) bool {
		pa, pb := strings.ToLower(ts[i].Project), strings.ToLower(ts[j].Project)
		if pa != pb {
			return pa < pb
		}
		return lessTask(ts[i], ts[j])
	})
}

// NextID returns the next task ID for a project: one past the largest
// existing ID, or the remembered counter if that is higher. IDs are
// per-project, start at 1, and are not reused after deletion.
func (f *File) NextID(project string) int {
	max := 0
	for _, t := range f.Tasks {
		if t.Project == project && t.ID > max {
			max = t.ID
		}
	}
	n := max + 1
	if v := f.NextIDs[project]; v > n {
		n = v
	}
	return n
}

// AllocateID hands out the next ID for a project and remembers that it
// was used, so the ID stays retired even if the task is later deleted.
func (f *File) AllocateID(project string) int {
	id := f.NextID(project)
	if f.NextIDs == nil {
		f.NextIDs = map[string]int{}
	}
	f.NextIDs[project] = id + 1
	return id
}

// Find returns the index of a task in the store, or -1.
func (f *File) Find(project string, id int) int {
	for i := range f.Tasks {
		if f.Tasks[i].Project == project && f.Tasks[i].ID == id {
			return i
		}
	}
	return -1
}

// CountForProject returns how many tasks belong to a project.
func (f *File) CountForProject(project string) int {
	n := 0
	for _, t := range f.Tasks {
		if t.Project == project {
			n++
		}
	}
	return n
}

// RenameProject moves every task of old to new. It returns how many
// tasks were changed.
func (f *File) RenameProject(old, new string) int {
	n := 0
	for i := range f.Tasks {
		if f.Tasks[i].Project == old {
			f.Tasks[i].Project = new
			n++
		}
	}
	if f.NextIDs != nil {
		if v, ok := f.NextIDs[old]; ok {
			delete(f.NextIDs, old)
			if v > f.NextIDs[new] {
				f.NextIDs[new] = v
			}
		}
	}
	return n
}

// RemoveProject deletes every task belonging to a project and returns
// how many were removed.
func (f *File) RemoveProject(project string) int {
	out := f.Tasks[:0]
	removed := 0
	for _, t := range f.Tasks {
		if t.Project == project {
			removed++
			continue
		}
		out = append(out, t)
	}
	f.Tasks = out
	if f.NextIDs != nil {
		delete(f.NextIDs, project)
	}
	return removed
}
