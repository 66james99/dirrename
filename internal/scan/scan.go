// Package scan walks a directory tree and gathers capture dates for media
// files.
package scan

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeham/dirrename/internal/media"
	"github.com/jeham/dirrename/internal/model"
)

// Options controls a scan.
type Options struct {
	Root       string
	Extensions []string
	Workers    int
	// SampleRate is the sampling percentage (1-100) used when reading media
	// dates. 100 reads every file in a directory group; lower values sample.
	// The default is 10.
	SampleRate int
	// MaxScanDepth is the maximum directory depth to scan. Zero means unlimited.
	// Directory depth starts at the root (0) and increases per nesting level.
	MaxScanDepth int
	// DateReader is injectable for tests. It defaults to media.CaptureTime.
	DateReader func(path string) (time.Time, bool, error)
}

// DefaultSampleRate is the default sampling percentage used when reading media
// capture dates.
const DefaultSampleRate = 10

// MinSampledImages is the minimum number of images that must be sampled in a
// directory, including the newest and oldest, before the sample rate is raised.
const MinSampledImages = 10

// Progress is delivered periodically during a scan.
type Progress struct {
	Dirs       int
	Files      int
	TotalFiles int
	Dated      int
	Undated    int
	Errors     int
	Current    string
}

// Result is the output of a scan.
type Result struct {
	Root       string
	Tree       *model.Tree
	Errors     []string
	MediaFiles int
	DatedFiles int
}

type job struct {
	path string
	node *model.DirNode
}

type fileResult struct {
	path string
	time time.Time
	ok   bool
	err  error
}

// sampledJobs applies the configured sample rate to media jobs, grouping them
// by owning directory. Directories with a single media file are never sampled.
func sampledJobs(jobs []job, rate int) []job {
	if rate <= 0 {
		rate = DefaultSampleRate
	}
	if rate >= 100 || len(jobs) == 0 {
		return jobs
	}

	groups := make(map[string][]job)
	for _, j := range jobs {
		groups[j.node.Path] = append(groups[j.node.Path], j)
	}
	ownerPaths := make([]string, 0, len(groups))
	for path := range groups {
		ownerPaths = append(ownerPaths, path)
	}
	sort.Strings(ownerPaths)

	out := make([]job, 0, len(jobs))
	for _, owner := range ownerPaths {
		group := groups[owner]
		if len(group) > 0 {
			group[0].node.MediaCount = len(group)
		}
		for _, j := range sampleGroup(group, rate) {
			out = append(out, j)
		}
	}
	return out
}

// sampleGroup selects a subset of jobs from one directory group. The sample
// includes the newest and oldest entries and enough additional entries to reach
// MinSampledImages, or the full group when the group is small.
func sampleGroup(group []job, rate int) []job {
	n := len(group)
	if n <= 1 {
		return group
	}
	r := rate
	if r < 1 {
		r = DefaultSampleRate
	}
	if r > 100 {
		r = 100
	}
	count := int(math.Ceil(float64(n) * float64(r) / 100.0))
	if count < MinSampledImages {
		count = MinSampledImages
	}
	if count > n {
		count = n
	}
	if count >= n {
		return group
	}
	if count < 2 {
		return group[:1]
	}
	idxs := []int{0, n - 1}
	for k := 2; k < count; k++ {
		idxs = append(idxs, int(math.Round(float64(k)*float64(n-1)/float64(count-1))))
	}
	sort.Ints(idxs)
	seen := make(map[int]bool, len(idxs))
	out := make([]job, 0, len(idxs))
	for _, i := range idxs {
		if i < 0 || i >= n || seen[i] {
			continue
		}
		seen[i] = true
		out = append(out, group[i])
	}
	return out
}

// dirDepth returns the nesting depth of path relative to root. The root itself
// is depth 0; each subdirectory level increases the depth by one.
func dirDepth(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(filepath.Separator)) + 1
}

// Scan walks opts.Root and returns the directory tree with capture metadata.
func Scan(ctx context.Context, opts Options, progress func(Progress)) (*Result, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, fmt.Errorf("resolving root: %w", err)
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("opening root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}

	exts, err := media.NormalizeExtensions(opts.Extensions)
	if err != nil {
		return nil, err
	}
	extSet := media.ExtensionSet(exts)

	nodes := make(map[string]*model.DirNode)
	var all []*model.DirNode
	var jobs []job
	var scanErrors []string

	rootNode := &model.DirNode{Path: root, Name: filepath.Base(root), Depth: 0}
	nodes[root] = rootNode
	all = append(all, rootNode)

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if walkErr != nil {
			scanErrors = append(scanErrors, fmt.Sprintf("%s: %v", path, walkErr))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() && opts.MaxScanDepth > 0 {
			if depth := dirDepth(root, path); depth > opts.MaxScanDepth {
				return fs.SkipDir
			}
		}
		if d.IsDir() {
			parent := nodes[filepath.Dir(path)]
			if parent == nil {
				return fs.SkipDir
			}
			node := &model.DirNode{
				Path:   filepath.Clean(path),
				Name:   d.Name(),
				Depth:  parent.Depth + 1,
				Parent: parent,
			}
			parent.Children = append(parent.Children, node)
			nodes[path] = node
			all = append(all, node)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if !media.IsMedia(path, extSet) {
			return nil
		}
		parent := nodes[filepath.Dir(path)]
		if parent == nil {
			return nil
		}
		jobs = append(jobs, job{path: path, node: parent})
		return nil
	})
	if walkErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("walking %s: %w", root, walkErr)
	}

	sortNodes(all)

	dateReader := opts.DateReader
	if dateReader == nil {
		dateReader = media.CaptureTime
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers > 32 {
			workers = 32
		}
	}
	if workers < 1 {
		workers = 1
	}

	report := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	prog := Progress{Dirs: len(all), TotalFiles: len(jobs)}
	report(prog)

	if len(jobs) > 0 {
		jobCh := make(chan job)
		resultCh := make(chan fileResult, workers*2)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					if ctx.Err() != nil {
						return
					}
					t, ok, err := dateReader(j.path)
					select {
					case resultCh <- fileResult{path: j.path, time: t, ok: ok, err: err}:
					case <-ctx.Done():
						return
					}
				}
			}()
		}
		go func() {
			wg.Wait()
			close(resultCh)
		}()
		go func() {
			defer close(jobCh)
			for _, j := range sampledJobs(jobs, opts.SampleRate) {
				select {
				case jobCh <- j:
				case <-ctx.Done():
					return
				}
			}
		}()

		for r := range resultCh {
			node := nodes[filepath.Dir(r.path)]
			if node == nil {
				continue
			}
			prog.Files++
			prog.Current = r.path
			if r.err != nil {
				scanErrors = append(scanErrors, fmt.Sprintf("%s: %v", r.path, r.err))
				node.UndatedCount++
				prog.Undated++
				prog.Errors++
			} else if r.ok {
				node.Captures = append(node.Captures, r.time)
				prog.Dated++
			} else {
				node.UndatedCount++
				prog.Undated++
			}
			report(prog)
		}
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	for _, n := range all {
		sort.Slice(n.Captures, func(i, j int) bool { return n.Captures[i].Before(n.Captures[j]) })
		n.IsLeaf = len(n.Children) == 0
	}

	maxDepth := 0
	for _, n := range all {
		if n.Depth > maxDepth {
			maxDepth = n.Depth
		}
	}
	tree := &model.Tree{Root: rootNode, Nodes: all, MaxDepth: maxDepth}

	return &Result{
		Root:       root,
		Tree:       tree,
		Errors:     scanErrors,
		MediaFiles: len(jobs),
		DatedFiles: prog.Dated,
	}, nil
}

func sortNodes(nodes []*model.DirNode) {
	sort.Slice(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.Depth != b.Depth {
			return a.Depth < b.Depth
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	// The slice is pre-order for the UI; recursively order children too.
	for _, n := range nodes {
		sort.Slice(n.Children, func(i, j int) bool {
			return strings.ToLower(n.Children[i].Name) < strings.ToLower(n.Children[j].Name)
		})
	}
	// Rebuild pre-order because the depth sort above is not sufficient.
	if len(nodes) == 0 {
		return
	}
	root := nodes[0]
	for _, n := range nodes {
		if n.Parent == nil {
			root = n
			break
		}
	}
	var ordered []*model.DirNode
	var walk func(n *model.DirNode)
	walk = func(n *model.DirNode) {
		ordered = append(ordered, n)
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(root)
	copy(nodes, ordered)
}
