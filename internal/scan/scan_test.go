package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jeham/dirrename/internal/model"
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

func TestSampledJobsReturnsAllAtFullRate(t *testing.T) {
	node := &model.DirNode{Path: "/tmp/x"}
	jobs := make([]job, 3)
	for i := range jobs {
		jobs[i] = job{path: fmt.Sprintf("/tmp/x/f%d.jpg", i), node: node}
	}
	if got := len(sampledJobs(jobs, 100)); got != 3 {
		t.Fatalf("full rate sampled %d jobs, want 3", got)
	}
}

func TestSampledJobsSamplesLargeGroup(t *testing.T) {
	node := &model.DirNode{Path: "/tmp/x"}
	jobs := make([]job, 25)
	for i := range jobs {
		jobs[i] = job{path: fmt.Sprintf("/tmp/x/f%d.jpg", i), node: node}
	}
	got := sampledJobs(jobs, 10)
	if len(got) > 10 {
		t.Fatalf("sampled %d jobs, want at most 10", len(got))
	}
	if len(got) < 2 {
		t.Fatalf("sampled %d jobs, want at least newest and oldest", len(got))
	}
	first := filepath.Base(got[0].path)
	last := filepath.Base(got[len(got)-1].path)
	if first != "f0.jpg" || last != "f24.jpg" {
		t.Fatalf("sample endpoints = %s, %s", first, last)
	}
}

func TestSampledJobsSmallGroupNotSampled(t *testing.T) {
	node := &model.DirNode{Path: "/tmp/x"}
	jobs := make([]job, 3)
	for i := range jobs {
		jobs[i] = job{path: fmt.Sprintf("/tmp/x/f%d.jpg", i), node: node}
	}
	if got := len(sampledJobs(jobs, 10)); got != 3 {
		t.Fatalf("small group sampled %d jobs, want all 3", got)
	}
}

func TestScanSamplingReadsSubset(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "day1"))
	var reads int
	var mu sync.Mutex
	dateReader := func(path string) (time.Time, bool, error) {
		mu.Lock()
		reads++
		mu.Unlock()
		return time.Date(2023, time.March, 7, 12, 0, 0, 0, time.UTC), true, nil
	}
	for i := 0; i < 12; i++ {
		writeFile(t, filepath.Join(root, "day1", fmt.Sprintf("f%d.jpg", i)))
	}

	res, err := Scan(context.Background(), Options{
		Root:       root,
		Extensions: []string{"jpg"},
		Workers:    2,
		SampleRate: 10,
		DateReader: dateReader,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.MediaFiles != 12 {
		t.Fatalf("media files = %d, want 12 (sampling is read-only)", res.MediaFiles)
	}
	mu.Lock()
	readCount := reads
	mu.Unlock()
	if readCount > 10 {
		t.Fatalf("sampled reads = %d, want at most 10", readCount)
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
