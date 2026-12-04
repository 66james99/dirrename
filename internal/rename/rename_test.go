package rename

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jeham/dirrename/internal/model"
	"github.com/jeham/dirrename/internal/plan"
)

func isolateCache(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestApplyAndUndo(t *testing.T) {
	isolateCache(t)
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "A", "B"))
	write(t, filepath.Join(root, "A", "B", "marker"), "b")

	rootNode := &model.DirNode{Path: root, Name: filepath.Base(root)}
	a := &model.DirNode{Path: filepath.Join(root, "A"), Name: "A", Depth: 1, Parent: rootNode, NewName: "Ay"}
	b := &model.DirNode{Path: filepath.Join(root, "A", "B"), Name: "B", Depth: 2, Parent: a, NewName: "Bee"}
	rootNode.Children = []*model.DirNode{a}
	a.Children = []*model.DirNode{b}

	res, err := Apply(root, []*model.DirNode{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 || res.Failed != 0 {
		t.Fatalf("apply result = %+v", res)
	}
	if got := read(t, filepath.Join(root, "Ay", "Bee", "marker")); got != "b" {
		t.Fatalf("marker = %q", got)
	}

	j, err := LoadJournal(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	var childEntry *JournalEntry
	for i := range j.Entries {
		if j.Entries[i].From == b.Path {
			childEntry = &j.Entries[i]
		}
	}
	if childEntry == nil {
		t.Fatal("child entry missing from journal")
	}
	// The journal stores the original parent so top-down undo works.
	if childEntry.To != filepath.Join(root, "A", "Bee") {
		t.Fatalf("child To = %q", childEntry.To)
	}

	undone, err := Undo(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Restored != 2 || len(undone.Errors) != 0 {
		t.Fatalf("undo result = %+v", undone)
	}
	if got := read(t, filepath.Join(root, "A", "B", "marker")); got != "b" {
		t.Fatalf("restored marker = %q", got)
	}

	again, err := Undo(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !again.AlreadyUndone {
		t.Fatal("second undo should report already undone")
	}
}

func TestApplyAndUndoNameSwap(t *testing.T) {
	isolateCache(t)
	root := t.TempDir()
	parent := filepath.Join(root, "A")
	mkdir(t, filepath.Join(parent, "x"))
	mkdir(t, filepath.Join(parent, "y"))
	write(t, filepath.Join(parent, "x", "marker"), "x")
	write(t, filepath.Join(parent, "y", "marker"), "y")

	parentNode := &model.DirNode{Path: parent, Name: "A", Depth: 1, Parent: &model.DirNode{Path: root}}
	x := &model.DirNode{Path: filepath.Join(parent, "x"), Name: "x", Depth: 2, Parent: parentNode, NewName: "y"}
	y := &model.DirNode{Path: filepath.Join(parent, "y"), Name: "y", Depth: 2, Parent: parentNode, NewName: "x"}
	parentNode.Children = []*model.DirNode{x, y}

	res, err := Apply(root, []*model.DirNode{x, y})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 || res.Failed != 0 {
		t.Fatalf("apply result = %+v", res)
	}
	if got := read(t, filepath.Join(parent, "y", "marker")); got != "x" {
		t.Fatalf("swapped x marker = %q", got)
	}
	if got := read(t, filepath.Join(parent, "x", "marker")); got != "y" {
		t.Fatalf("swapped y marker = %q", got)
	}

	undone, err := Undo(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Restored != 2 || len(undone.Errors) != 0 {
		t.Fatalf("undo result = %+v", undone)
	}
	if got := read(t, filepath.Join(parent, "x", "marker")); got != "x" {
		t.Fatalf("restored x marker = %q", got)
	}
	if got := read(t, filepath.Join(parent, "y", "marker")); got != "y" {
		t.Fatalf("restored y marker = %q", got)
	}
}

func TestApplyTargetExists(t *testing.T) {
	isolateCache(t)
	root := t.TempDir()
	parent := filepath.Join(root, "A")
	mkdir(t, filepath.Join(parent, "current"))
	mkdir(t, filepath.Join(parent, "taken"))

	parentNode := &model.DirNode{Path: parent, Name: "A", Depth: 1, Parent: &model.DirNode{Path: root}}
	n := &model.DirNode{Path: filepath.Join(parent, "current"), Name: "current", Depth: 2, Parent: parentNode, NewName: "taken"}

	res, err := Apply(root, []*model.DirNode{n})
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 1 || res.Applied != 0 {
		t.Fatalf("apply result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(parent, "current")); err != nil {
		t.Fatal("source should remain in place")
	}

	undone, err := Undo(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Restored != 0 || len(undone.Errors) != 0 {
		t.Fatalf("undo after failed apply = %+v", undone)
	}
}

func TestLatestJournalFor(t *testing.T) {
	isolateCache(t)
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "A"))

	res, err := Apply(root, []*model.DirNode{{
		Path:    filepath.Join(root, "A"),
		Name:    "A",
		Depth:   1,
		Parent:  &model.DirNode{Path: root},
		NewName: "Ay",
	}})
	if err != nil {
		t.Fatal(err)
	}

	path, err := LatestJournalFor(root)
	if err != nil {
		t.Fatal(err)
	}
	if path != res.JournalPath {
		t.Fatalf("latest = %q, want %q", path, res.JournalPath)
	}
	if _, err := LatestJournalFor(filepath.Join(root, "other")); err == nil {
		t.Fatal("expected no-journal error for unknown root")
	}
}

func TestPlanApplyUndoIntegration(t *testing.T) {
	isolateCache(t)
	root := t.TempDir()
	day := filepath.Join(root, "trip", "day1")
	mkdir(t, day)
	write(t, filepath.Join(day, "marker"), "day1")

	rootNode := &model.DirNode{Path: root, Name: filepath.Base(root), IsLeaf: false}
	trip := &model.DirNode{Path: filepath.Join(root, "trip"), Name: "trip", Depth: 1, Parent: rootNode}
	day1 := &model.DirNode{
		Path:       day,
		Name:       "day1",
		Depth:      2,
		Parent:     trip,
		Captures:   []time.Time{time.Date(2023, time.March, 7, 12, 0, 0, 0, time.UTC)},
		MediaCount: 1,
		IsLeaf:     true,
	}
	rootNode.Children = []*model.DirNode{trip}
	trip.Children = []*model.DirNode{day1}
	tree := &model.Tree{Root: rootNode, Nodes: []*model.DirNode{rootNode, trip, day1}, MaxDepth: 2}

	p, err := plan.Build(tree, plan.Options{
		Levels: []string{"%date% - %originalname%", "%year%"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Stats.Errors != 0 || len(p.RenameNodes()) != 2 {
		t.Fatalf("plan stats = %+v", p.Stats)
	}

	res, err := Apply(root, p.RenameNodes())
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 {
		t.Fatalf("apply = %+v", res)
	}
	final := filepath.Join(root, "2023", "2023-03-07 - day1", "marker")
	if got := read(t, final); got != "day1" {
		t.Fatalf("marker = %q", got)
	}

	undone, err := Undo(res.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	if undone.Restored != 2 || len(undone.Errors) != 0 {
		t.Fatalf("undo = %+v", undone)
	}
	if got := read(t, filepath.Join(day, "marker")); got != "day1" {
		t.Fatalf("restored marker = %q", got)
	}
}
