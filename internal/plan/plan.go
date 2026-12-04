// Package plan turns a scanned tree and a set of naming patterns into a
// rename plan, including warnings, conflicts and exclusions.
package plan

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jeham/dirrename/internal/model"
	"github.com/jeham/dirrename/internal/naming"
)

// Options controls planning.
type Options struct {
	Levels      []string
	Overnight   time.Duration
	StripPrefix string
}

// Stats summarises a plan.
type Stats struct {
	Dirs       int
	Media      int
	Dated      int
	Undated    int
	Candidates int
	Renames    int
	Excluded   int
	Warnings   int
	Errors     int
}

// Plan is a complete, re-computable rename proposal.
type Plan struct {
	Tree     *model.Tree
	Options  Options
	MaxDepth int
	Stats    Stats
}

type levelPattern struct {
	pattern *naming.Pattern
	shape   *regexpLike
}

// regexpLike is a tiny indirection so the plan does not expose regexp details.
type regexpLike struct {
	match func(string) bool
}

// Build computes a plan. It performs no disk I/O except for checking whether
// proposed names already exist. Calling Build again with different options or
// exclusions is cheap and is how the TUI re-plans after edits.
func Build(tree *model.Tree, opts Options, excluded map[string]bool) (*Plan, error) {
	if tree == nil || tree.Root == nil {
		return nil, fmt.Errorf("empty directory tree")
	}
	if len(opts.Levels) == 0 || strings.TrimSpace(opts.Levels[0]) == "" {
		return nil, fmt.Errorf("a base pattern is required")
	}
	if opts.Overnight < 0 || opts.Overnight >= 24*time.Hour {
		return nil, fmt.Errorf("overnight offset must be between 0 and 24 hours")
	}
	if err := naming.ValidateStripPrefix(opts.StripPrefix); err != nil {
		return nil, err
	}

	levels := make([]levelPattern, len(opts.Levels))
	for i, raw := range opts.Levels {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		p, err := naming.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("level %d pattern: %w", i, err)
		}
		lp := levelPattern{pattern: p}
		if re, err := p.ShapeRegexp(); err == nil {
			lp.shape = &regexpLike{match: re.MatchString}
		}
		levels[i] = lp
	}

	for _, n := range tree.Nodes {
		resetNode(n)
	}

	aggregate(tree.Root, opts.Overnight)
	markMediaLeaves(tree.Root)

	maxDepth := -1
	for _, n := range tree.Nodes {
		if n.MediaLeaf {
			if n.Depth > maxDepth {
				maxDepth = n.Depth
			}
		}
	}

	p := &Plan{Tree: tree, Options: opts, MaxDepth: maxDepth}
	if maxDepth < 0 {
		p.computeStats()
		return p, nil
	}

	for _, n := range tree.Nodes {
		// [MD] is relevant to leaves that hold media, even if they are not
		// rename candidates (for example a shallow leaf).
		if n.MediaLeaf {
			dates := distinctDates(n.AllCaptures)
			if len(dates) > 1 {
				n.AddMarker(model.MarkerMultiDate, model.SeverityWarning,
					fmt.Sprintf("%d distinct dates (%s to %s)", len(dates), dates[0], dates[len(dates)-1]))
			}
		}

		if n.Parent == nil {
			n.Status = "scope root (never renamed)"
			continue
		}
		if !n.HasMedia {
			n.Status = "no media"
			continue
		}
		if n.Depth > maxDepth {
			n.Status = "below base level (no media)"
			continue
		}
		n.Level = maxDepth - n.Depth

		if excluded[n.Path] {
			n.Excluded = true
			n.WillRename = false
			n.Status = "excluded from renaming"
			n.ClearMarkers()
			continue
		}

		isBase := n.Level == 0 && n.MediaLeaf
		isParent := n.Level > 0 && !n.MediaLeaf
		if !isBase && !isParent {
			if n.MediaLeaf && n.Level > 0 {
				n.Status = fmt.Sprintf("leaf above base level (level %d)", n.Level)
			} else {
				n.Status = "not a rename candidate"
			}
			continue
		}

		patternIndex := 0
		if isParent {
			patternIndex = n.Level
		}
		if patternIndex >= len(levels) || levels[patternIndex].pattern == nil {
			n.Status = fmt.Sprintf("no pattern configured for level %d", n.Level)
			continue
		}
		lp := levels[patternIndex]
		n.PatternIndex = patternIndex
		n.Pattern = opts.Levels[patternIndex]

		stripped, stripMatched, err := naming.StripPrefix(n.Name, opts.StripPrefix)
		if err != nil {
			return nil, err
		}
		data := naming.Data{
			OriginalName: stripped,
			Count:        n.AllMediaCount,
			Times:        n.AllCaptures,
		}
		mode := naming.ModeRange
		if n.MediaLeaf {
			mode = naming.ModeEarliest
		}
		res := lp.pattern.Render(data, mode)

		if res.MissingDate {
			n.NewName = n.Name
			n.Status = "no usable capture dates; left unchanged"
			n.AddMarker(model.MarkerNoDate, model.SeverityWarning,
				"media found but none has a usable capture date")
			continue
		}

		n.NewName = res.Name
		if res.Spans {
			n.AddMarker(model.MarkerSpan, model.SeverityWarning,
				fmt.Sprintf("date range %s to %s", earliestDate(n.AllCaptures), latestDate(n.AllCaptures)))
		}
		if stripMatched || (lp.shape != nil && lp.pattern.HasStructuredTokens() && lp.shape.match(n.Name)) {
			n.AddMarker(model.MarkerAlready, model.SeverityWarning,
				"name already looks like the active pattern")
		}

		if opts.Overnight > 0 {
			rawData := data
			rawData.Times = n.AllRawCaptures
			rawRes := lp.pattern.Render(rawData, mode)
			if !rawRes.MissingDate && rawRes.Name != res.Name {
				n.AddMarker(model.MarkerOvernight, model.SeverityWarning,
					"overnight offset changed the effective date")
			}
		}

		if err := naming.ValidateName(n.NewName); err != nil {
			n.WillRename = n.NewName != "" && n.NewName != n.Name
			n.Status = "invalid name: " + err.Error()
			n.AddMarker(model.MarkerInvalid, model.SeverityError, err.Error())
			continue
		}
		if err := naming.ValidatePath(n.Parent.Path, n.NewName); err != nil {
			n.WillRename = n.NewName != "" && n.NewName != n.Name
			n.Status = "invalid path: " + err.Error()
			n.AddMarker(model.MarkerInvalid, model.SeverityError, err.Error())
			continue
		}

		if n.NewName == n.Name {
			n.WillRename = false
			n.Status = "already has the proposed name"
			continue
		}
		n.WillRename = true
		n.Status = "rename"
	}

	p.computeConflicts()
	p.computeStats()
	return p, nil
}

func resetNode(n *model.DirNode) {
	n.AllCaptures = nil
	n.AllRawCaptures = nil
	n.AllMediaCount = 0
	n.AllUndated = 0
	n.HasMedia = false
	n.MediaLeaf = false
	n.Level = -1
	n.PatternIndex = -1
	n.Pattern = ""
	n.NewName = ""
	n.WillRename = false
	n.Excluded = false
	n.Markers = nil
	n.Status = ""
	n.RenameError = ""
}

func aggregate(n *model.DirNode, offset time.Duration) {
	times := make([]time.Time, 0, len(n.Captures))
	raw := make([]time.Time, 0, len(n.Captures))
	for _, c := range n.Captures {
		raw = append(raw, c)
		times = append(times, effectiveTime(c, offset))
	}
	mediaCount := n.MediaCount
	undated := n.UndatedCount
	for _, child := range n.Children {
		aggregate(child, offset)
		times = append(times, child.AllCaptures...)
		raw = append(raw, child.AllRawCaptures...)
		mediaCount += child.AllMediaCount
		undated += child.AllUndated
	}
	sortTimes(times)
	sortTimes(raw)
	n.AllCaptures = times
	n.AllRawCaptures = raw
	n.AllMediaCount = mediaCount
	n.AllUndated = undated
	n.HasMedia = mediaCount > 0
}

func markMediaLeaves(n *model.DirNode) bool {
	childHasMedia := false
	for _, child := range n.Children {
		if markMediaLeaves(child) {
			childHasMedia = true
		}
	}
	n.MediaLeaf = n.HasMedia && !childHasMedia
	return n.HasMedia
}

// effectiveTime moves a capture taken before the configured overnight cutoff
// onto the previous calendar day.
func effectiveTime(t time.Time, offset time.Duration) time.Time {
	if offset <= 0 {
		return t
	}
	seconds := t.Hour()*3600 + t.Minute()*60 + t.Second()
	if seconds < int(offset/time.Second) {
		return t.AddDate(0, 0, -1)
	}
	return t
}

func sortTimes(times []time.Time) {
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
}

func distinctDates(times []time.Time) []string {
	var out []string
	seen := make(map[string]struct{}, len(times))
	for _, t := range times {
		key := t.Format("2006-01-02")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func earliestDate(times []time.Time) string {
	if len(times) == 0 {
		return "?"
	}
	return times[0].Format("2006-01-02")
}

func latestDate(times []time.Time) string {
	if len(times) == 0 {
		return "?"
	}
	return times[len(times)-1].Format("2006-01-02")
}

func (p *Plan) computeConflicts() {
	for _, parent := range p.Tree.Nodes {
		if len(parent.Children) == 0 {
			continue
		}

		final := make(map[string][]*model.DirNode)
		for _, child := range parent.Children {
			name := child.Name
			if child.WillRename && !child.Excluded {
				name = child.NewName
			}
			if name == "" {
				name = child.Name
			}
			key := strings.ToLower(name)
			final[key] = append(final[key], child)
		}
		for _, group := range final {
			if len(group) < 2 {
				continue
			}
			for _, n := range group {
				if n.WillRename && !n.Excluded {
					n.AddMarker(model.MarkerConflict, model.SeverityError,
						"proposed name collides with another folder")
				}
			}
		}

		for _, child := range parent.Children {
			if !child.WillRename || child.Excluded {
				continue
			}
			target := filepath.Join(parent.Path, child.NewName)
			if samePath(target, child.Path) {
				continue
			}
			if _, err := os.Lstat(target); err != nil {
				continue
			}

			freed := false
			for _, sibling := range parent.Children {
				if sibling == child || !sibling.WillRename || sibling.Excluded || sibling.HasError() {
					continue
				}
				if samePath(sibling.Path, target) {
					freed = true
					break
				}
			}
			if !freed {
				child.AddMarker(model.MarkerConflict, model.SeverityError,
					"target already exists")
			}
		}
	}
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (p *Plan) computeStats() {
	stats := Stats{Dirs: len(p.Tree.Nodes)}
	if p.Tree.Root != nil {
		stats.Media = p.Tree.Root.AllMediaCount
		stats.Dated = len(p.Tree.Root.AllCaptures)
		stats.Undated = p.Tree.Root.AllUndated
	}
	for _, n := range p.Tree.Nodes {
		if n.Pattern != "" {
			stats.Candidates++
		}
		if n.Excluded {
			stats.Excluded++
			continue
		}
		if n.HasWarning() {
			stats.Warnings++
		}
		if n.HasError() {
			stats.Errors++
		}
		if n.WillRename && !n.HasError() {
			stats.Renames++
		}
	}
	p.Stats = stats
}

// CanApply reports whether phase 2 may run.
func (p *Plan) CanApply() bool {
	return p.Stats.Errors == 0 && p.Stats.Renames > 0
}

// RenameNodes returns eligible nodes in pre-order.
func (p *Plan) RenameNodes() []*model.DirNode {
	out := make([]*model.DirNode, 0, p.Stats.Renames)
	for _, n := range p.Tree.Nodes {
		if n.WillRename && !n.Excluded && !n.HasError() {
			out = append(out, n)
		}
	}
	return out
}

// NodeByPath finds a node by original path.
func (p *Plan) NodeByPath(path string) *model.DirNode {
	for _, n := range p.Tree.Nodes {
		if n.Path == path {
			return n
		}
	}
	return nil
}
