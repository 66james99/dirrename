package plan

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jeham/dirrename/internal/model"
)

func d(y int, m time.Month, day, hour int) time.Time {
	return time.Date(y, m, day, hour, 0, 0, 0, time.UTC)
}

// makeTree builds a tree from root-relative paths and per-directory captures.
// Every path is a directory; the caller supplies its children explicitly.
func makeTree(t *testing.T, root string, parents map[string]string, captures map[string][]time.Time) *model.Tree {
	t.Helper()
	nodes := map[string]*model.DirNode{
		root: {Path: root, Name: filepath.Base(root)},
	}
	var add func(rel string) *model.DirNode
	add = func(rel string) *model.DirNode {
		path := filepath.Join(root, rel)
		if n, ok := nodes[path]; ok {
			return n
		}
		parentRel := parents[rel]
		parent := add(parentRel)
		n := &model.DirNode{
			Path:   path,
			Name:   filepath.Base(path),
			Depth:  parent.Depth + 1,
			Parent: parent,
		}
		if times, ok := captures[rel]; ok {
			n.Captures = append([]time.Time(nil), times...)
			n.MediaCount = len(times)
		}
		parent.Children = append(parent.Children, n)
		nodes[path] = n
		return n
	}
	for rel := range parents {
		add(rel)
	}
	var all []*model.DirNode
	var walk func(n *model.DirNode)
	walk = func(n *model.DirNode) {
		all = append(all, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(nodes[root])
	for _, n := range all {
		n.IsLeaf = len(n.Children) == 0
	}
	maxDepth := 0
	for _, n := range all {
		if n.Depth > maxDepth {
			maxDepth = n.Depth
		}
	}
	return &model.Tree{Root: nodes[root], Nodes: all, MaxDepth: maxDepth}
}

func TestBuildBaseAndParentLevels(t *testing.T) {
	root := t.TempDir()
	tree := makeTree(t, root, map[string]string{
		"trip":        "",
		"trip/day1":   "trip",
		"trip/day2":   "trip",
		"trip/deep":   "trip",
		"trip/deep/x": "trip/deep",
	}, map[string][]time.Time{
		"trip/day1": {d(2023, time.March, 7, 12), d(2023, time.March, 9, 12)},
		"trip/day2": {d(2023, time.April, 2, 12)},
	})

	// The deepest media leaf (deep/x) is not created with media, so max
	// depth remains 2 from day1/day2.
	p, err := Build(tree, Options{
		Levels: []string{"%date% - %originalname%", "%monthofyear% - %year%"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.MaxDepth != 2 {
		t.Fatalf("max depth = %d", p.MaxDepth)
	}

	day1 := p.NodeByPath(filepath.Join(root, "trip", "day1"))
	if day1 == nil || day1.NewName != "2023-03-07 - day1" {
		t.Fatalf("day1 = %+v", day1)
	}
	if !hasMarker(day1, model.MarkerMultiDate) {
		t.Fatalf("day1 should carry [MD]: %+v", day1.Markers)
	}

	trip := p.NodeByPath(filepath.Join(root, "trip"))
	if trip == nil {
		t.Fatal("trip missing")
	}
	if trip.Level != 1 || trip.NewName != "03-04 - 2023" {
		t.Fatalf("trip level=%d name=%q", trip.Level, trip.NewName)
	}
	if !hasMarker(trip, model.MarkerSpan) {
		t.Fatalf("trip should carry [SP]: %+v", trip.Markers)
	}

	rootNode := p.Tree.Root
	if rootNode.Parent != nil || rootNode.WillRename {
		t.Fatal("root must never be renamed")
	}
	if p.Stats.Errors != 0 {
		t.Fatalf("unexpected errors: %d", p.Stats.Errors)
	}
	if len(p.RenameNodes()) != 3 {
		t.Fatalf("renames = %d, want 3", len(p.RenameNodes()))
	}
}

func TestConflictAndExclusion(t *testing.T) {
	root := t.TempDir()
	tree := makeTree(t, root, map[string]string{
		"group":     "",
		"group/one": "group",
		"group/two": "group",
	}, map[string][]time.Time{
		"group/one": {d(2023, time.March, 7, 12)},
		"group/two": {d(2023, time.March, 7, 13)},
	})

	opts := Options{Levels: []string{"%date%"}}
	p, err := Build(tree, opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Stats.Errors != 2 || p.CanApply() {
		t.Fatalf("expected two blocking conflicts, got %d", p.Stats.Errors)
	}
	for _, n := range p.RenameNodes() {
		if !hasMarker(n, model.MarkerConflict) {
			t.Fatalf("%s missing [CON]", n.Name)
		}
	}

	one := p.NodeByPath(filepath.Join(root, "group", "one"))
	p2, err := Build(tree, opts, map[string]bool{one.Path: true})
	if err != nil {
		t.Fatal(err)
	}
	if p2.Stats.Errors != 0 {
		t.Fatalf("conflict should clear after exclusion, got %d", p2.Stats.Errors)
	}
	if len(p2.RenameNodes()) != 1 {
		t.Fatalf("renames = %d, want 1", len(p2.RenameNodes()))
	}
	if !one.Excluded || len(one.Markers) != 0 {
		t.Fatalf("excluded node should be marker-free: %+v", one)
	}
}

func TestExistingTargetConflict(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "p")
	if err := os.MkdirAll(filepath.Join(parent, "2023-03-07"), 0o755); err != nil {
		t.Fatal(err)
	}
	tree := makeTree(t, root, map[string]string{
		"p":         "",
		"p/current": "p",
	}, map[string][]time.Time{
		"p/current": {d(2023, time.March, 7, 12)},
	})

	p, err := Build(tree, Options{Levels: []string{"%date%"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.NodeByPath(filepath.Join(parent, "current"))
	if !hasMarker(n, model.MarkerConflict) {
		t.Fatalf("expected target-exists conflict: %+v", n)
	}
}

func TestOvernightChangesOnlyAffectedLevel(t *testing.T) {
	root := t.TempDir()
	tree := makeTree(t, root, map[string]string{
		"trip":      "",
		"trip/day1": "trip",
	}, map[string][]time.Time{
		"trip/day1": {d(2023, time.March, 7, 2)},
	})

	p, err := Build(tree, Options{
		Levels:    []string{"%date%", "%year%"},
		Overnight: 4 * time.Hour,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	day := p.NodeByPath(filepath.Join(root, "trip", "day1"))
	if day.NewName != "2023-03-06" {
		t.Fatalf("day name = %q", day.NewName)
	}
	if !hasMarker(day, model.MarkerOvernight) {
		t.Fatal("leaf should carry [ON]")
	}
	trip := p.NodeByPath(filepath.Join(root, "trip"))
	if hasMarker(trip, model.MarkerOvernight) {
		t.Fatal("parent year did not change, so it must not carry [ON]")
	}
}

func TestMissingDates(t *testing.T) {
	root := t.TempDir()
	tree := makeTree(t, root, map[string]string{
		"trip":      "",
		"trip/day1": "trip",
	}, map[string][]time.Time{
		"trip/day1": {},
	})
	sourceDay := tree.Nodes[2]
	sourceDay.MediaCount = 3 // media exists but no dates

	p, err := Build(tree, Options{Levels: []string{"%date% - %originalname%"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	day := p.NodeByPath(filepath.Join(root, "trip", "day1"))
	if day.WillRename {
		t.Fatal("undated leaf must not be renamed")
	}
	if !hasMarker(day, model.MarkerNoDate) {
		t.Fatalf("expected [ND]: %+v", day)
	}
}

func TestAlreadyMatchingName(t *testing.T) {
	root := t.TempDir()
	tree := makeTree(t, root, map[string]string{
		"2023-03-07": "",
	}, map[string][]time.Time{
		"2023-03-07": {d(2023, time.March, 7, 12)},
	})
	p, err := Build(tree, Options{Levels: []string{"%date%"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := p.NodeByPath(filepath.Join(root, "2023-03-07"))
	if n.WillRename {
		t.Fatal("already-matching name should not rename")
	}
	if !hasMarker(n, model.MarkerAlready) {
		t.Fatalf("expected [ALR]: %+v", n)
	}
}

func TestEmptyTreeAndInvalidOptions(t *testing.T) {
	if _, err := Build(nil, Options{Levels: []string{"%date%"}}, nil); err == nil {
		t.Fatal("expected nil-tree error")
	}
	tree := makeTree(t, t.TempDir(), map[string]string{"a": ""}, nil)
	if _, err := Build(tree, Options{}, nil); err == nil {
		t.Fatal("expected missing pattern error")
	}
	if _, err := Build(tree, Options{Levels: []string{"%date%"}, Overnight: 24 * time.Hour}, nil); err == nil {
		t.Fatal("expected overnight error")
	}
}

func hasMarker(n *model.DirNode, code string) bool {
	for _, m := range n.Markers {
		if m.Code == code {
			return true
		}
	}
	return false
}
