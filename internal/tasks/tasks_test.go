package tasks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadMissingAndCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope.json")
	f, err := Load(path)
	if err != nil {
		t.Fatalf("Load(missing): %v", err)
	}
	if len(f.Tasks) != 0 {
		t.Errorf("missing file gave %d tasks", len(f.Tasks))
	}

	bad := filepath.Join(t.TempDir(), "tasks.json")
	if err := os.WriteFile(bad, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(bad); err == nil {
		t.Error("Load(corrupt): expected an error")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "tasks.json")
	done := time.Now().Truncate(time.Second)
	in := &File{Tasks: []Task{{
		ID: 2, Project: "chronos", Title: "Naval combat", Status: "done",
		Priority: "high", DoneAt: &done,
	}}}
	if err := in.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	out, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(out.Tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(out.Tasks))
	}
	g := out.Tasks[0]
	if g.ID != 2 || g.Project != "chronos" || g.Title != "Naval combat" ||
		g.Status != "done" || g.Priority != "high" || g.DoneAt == nil {
		t.Errorf("round trip lost data: %+v", g)
	}
}

func TestNormalizeStatusAndPriority(t *testing.T) {
	for in, want := range map[string]string{
		"idea": "idea", " TODO ": "todo", "Doing": "doing", "done": "done",
	} {
		got, err := NormalizeStatus(in)
		if err != nil || got != want {
			t.Errorf("NormalizeStatus(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeStatus("blocked"); err == nil {
		t.Error("NormalizeStatus(blocked): expected error")
	}

	for in, want := range map[string]string{
		"high": "high", "NORMAL": "normal", "low": "low", "": "normal", "  ": "normal",
	} {
		got, err := NormalizePriority(in)
		if err != nil || got != want {
			t.Errorf("NormalizePriority(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizePriority("urgent"); err == nil {
		t.Error("NormalizePriority(urgent): expected error")
	}
}

func TestCleanTitle(t *testing.T) {
	got, err := CleanTitle("  Naval   combat\nprototype ")
	if err != nil || got != "Naval combat prototype" {
		t.Errorf("CleanTitle = %q, %v", got, err)
	}
	if _, err := CleanTitle("   "); err == nil {
		t.Error("CleanTitle(blank): expected error")
	}
}

func TestNextIDIsPerProjectAndNeverReused(t *testing.T) {
	f := &File{Tasks: []Task{
		{ID: 1, Project: "a"},
		{ID: 3, Project: "a"},
		{ID: 1, Project: "b"},
	}}
	if got := f.NextID("a"); got != 4 {
		t.Errorf("NextID(a) = %d, want 4", got)
	}
	if got := f.NextID("b"); got != 2 {
		t.Errorf("NextID(b) = %d, want 2", got)
	}
	if got := f.NextID("new"); got != 1 {
		t.Errorf("NextID(new) = %d, want 1", got)
	}
	f.RemoveProject("a")
	f.Tasks = append(f.Tasks, Task{ID: 4, Project: "a"})
	// after removing all of a, IDs restart: there are no old tasks left
	if got := f.NextID("a"); got != 5 {
		t.Errorf("NextID(a after remove+readd 4) = %d, want 5", got)
	}
}

func TestAllocateIDRetiresDeletedIDs(t *testing.T) {
	f := &File{}
	id1 := f.AllocateID("a") // 1
	id2 := f.AllocateID("a") // 2
	if id1 != 1 || id2 != 2 {
		t.Fatalf("AllocateID gave %d, %d; want 1, 2", id1, id2)
	}
	if got := f.AllocateID("b"); got != 1 {
		t.Errorf("AllocateID(b) = %d, want 1", got)
	}
	f.Tasks = append(f.Tasks, Task{ID: id1, Project: "a"}, Task{ID: id2, Project: "a"})
	f.Tasks = f.Tasks[:1] // delete the newest task of a
	if got := f.NextID("a"); got != 3 {
		t.Errorf("NextID after deleting newest = %d, want 3", got)
	}
	if got := f.AllocateID("a"); got != 3 {
		t.Errorf("AllocateID after deleting newest = %d, want 3", got)
	}
	f.RenameProject("a", "z")
	if got := f.NextID("z"); got != 4 {
		t.Errorf("NextID after rename = %d, want 4", got)
	}
}

func TestFindAndCount(t *testing.T) {
	f := &File{Tasks: []Task{
		{ID: 1, Project: "a"}, {ID: 2, Project: "b"}, {ID: 1, Project: "b"},
	}}
	if i := f.Find("b", 1); i != 2 {
		t.Errorf("Find(b,1) = %d, want 2", i)
	}
	if i := f.Find("a", 9); i != -1 {
		t.Errorf("Find(a,9) = %d, want -1", i)
	}
	if n := f.CountForProject("b"); n != 2 {
		t.Errorf("CountForProject(b) = %d, want 2", n)
	}
}

func TestSortOrdersStatusPriorityID(t *testing.T) {
	ts := []Task{
		{ID: 1, Status: "done", Priority: "high"},
		{ID: 5, Status: "todo", Priority: "low"},
		{ID: 4, Status: "todo", Priority: "high"},
		{ID: 3, Status: "todo", Priority: "high"},
		{ID: 2, Status: "idea", Priority: "normal"},
		{ID: 6, Status: "doing", Priority: "normal"},
	}
	Sort(ts)
	want := []int{2, 3, 4, 5, 6, 1}
	for i, id := range want {
		if ts[i].ID != id {
			t.Fatalf("Sort gave IDs %v, want %v", ids(ts), want)
		}
	}
}

func TestSortAllByProjectThenTaskOrder(t *testing.T) {
	ts := []Task{
		{ID: 1, Project: "zeta", Status: "todo", Priority: "high"},
		{ID: 2, Project: "Alpha", Status: "done", Priority: "normal"},
		{ID: 1, Project: "alpha", Status: "doing", Priority: "normal"},
	}
	SortAll(ts)
	if ts[0].Project != "alpha" || ts[0].Status != "doing" {
		t.Errorf("first = %+v, want alpha doing", ts[0])
	}
	if ts[1].Project != "Alpha" || ts[1].Status != "done" {
		t.Errorf("second = %+v, want Alpha done", ts[1])
	}
	if ts[2].Project != "zeta" {
		t.Errorf("third = %+v, want zeta", ts[2])
	}
}

func TestRenameAndRemoveProject(t *testing.T) {
	f := &File{Tasks: []Task{
		{ID: 1, Project: "old"}, {ID: 2, Project: "old"}, {ID: 1, Project: "keep"},
	}}
	if n := f.RenameProject("old", "new"); n != 2 {
		t.Errorf("RenameProject = %d, want 2", n)
	}
	if f.CountForProject("old") != 0 || f.CountForProject("new") != 2 {
		t.Errorf("after rename: %+v", f.Tasks)
	}
	if n := f.RemoveProject("new"); n != 2 {
		t.Errorf("RemoveProject = %d, want 2", n)
	}
	if len(f.Tasks) != 1 || f.Tasks[0].Project != "keep" {
		t.Errorf("after remove: %+v", f.Tasks)
	}
	if n := f.RemoveProject("absent"); n != 0 {
		t.Errorf("RemoveProject(absent) = %d, want 0", n)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("DEVA_TASKS", "")
	got := DefaultPath("/home/u/.config/deva/projects.json")
	if got != "/home/u/.config/deva/tasks.json" {
		t.Errorf("DefaultPath = %q", got)
	}
	t.Setenv("DEVA_TASKS", "/tmp/custom.json")
	if got := DefaultPath("/x/y.json"); got != "/tmp/custom.json" {
		t.Errorf("DefaultPath with env = %q", got)
	}
}

func ids(ts []Task) []int {
	out := make([]int, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}
