package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScanBuildsTreeAndReadsDates(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "trip", "day1"))
	mustMkdir(t, filepath.Join(root, "trip", "day2"))
	mustMkdir(t, filepath.Join(root, "empty"))
	writeFile(t, filepath.Join(root, "trip", "day1", "a.JPG"))
	writeFile(t, filepath.Join(root, "trip", "day1", "notes.txt"))
	writeFile(t, filepath.Join(root, "trip", "day2", "b.jpg"))
	writeFile(t, filepath.Join(root, "trip", "day2", "c.mp4"))

	jan := time.Date(2023, time.January, 2, 10, 0, 0, 0, time.UTC)
	feb := time.Date(2023, time.February, 3, 11, 0, 0, 0, time.UTC)

	res, err := Scan(context.Background(), Options{
		Root:       root,
		Extensions: []string{"jpg", "mp4"},
		Workers:    2,
		DateReader: func(path string) (time.Time, bool, error) {
			switch filepath.Base(path) {
			case "a.JPG":
				return jan, true, nil
			case "b.jpg":
				return feb, true, nil
			default:
				return time.Time{}, false, nil
			}
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if res.MediaFiles != 3 {
		t.Fatalf("media files = %d, want 3", res.MediaFiles)
	}
	if res.DatedFiles != 2 {
		t.Fatalf("dated files = %d, want 2", res.DatedFiles)
	}
	if res.Tree.MaxDepth != 2 {
		t.Fatalf("max depth = %d", res.Tree.MaxDepth)
	}

	var day1, day2, empty *nodeRef
	for _, n := range res.Tree.Nodes {
		switch n.Name {
		case "day1":
			day1 = &nodeRef{n.Path, n.MediaCount, n.UndatedCount, len(n.Captures), n.IsLeaf}
		case "day2":
			day2 = &nodeRef{n.Path, n.MediaCount, n.UndatedCount, len(n.Captures), n.IsLeaf}
		case "empty":
			empty = &nodeRef{n.Path, n.MediaCount, n.UndatedCount, len(n.Captures), n.IsLeaf}
		}
	}
	if day1 == nil || day2 == nil || empty == nil {
		t.Fatal("missing expected directories")
	}
	if day1.Media != 1 || day1.Dated != 1 || !day1.Leaf {
		t.Fatalf("day1 = %+v", day1)
	}
	if day2.Media != 2 || day2.Undated != 1 || !day2.Leaf {
		t.Fatalf("day2 = %+v", day2)
	}
	if !empty.Leaf || empty.Media != 0 {
		t.Fatalf("empty = %+v", empty)
	}
}

type nodeRef struct {
	Path    string
	Media   int
	Undated int
	Dated   int
	Leaf    bool
}

func TestScanRejectsFileRoot(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	writeFile(t, file)
	if _, err := Scan(context.Background(), Options{Root: file}, nil); err == nil {
		t.Fatal("expected error for file root")
	}
}

func TestScanCancel(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "d"))
	for i := 0; i < 20; i++ {
		writeFile(t, filepath.Join(root, "d", "x"+string(rune('a'+i))+".jpg"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, Options{Root: root, Extensions: []string{"jpg"}}, nil); err == nil {
		t.Fatal("expected context cancellation")
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
