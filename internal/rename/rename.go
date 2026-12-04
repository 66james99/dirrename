// Package rename applies a plan to the file system and provides an undo
// journal.
package rename

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/jeham/dirrename/internal/model"
)

const journalVersion = 1

// ApplyResult summarises phase 2.
type ApplyResult struct {
	Planned     int
	Applied     int
	Failed      int
	Errors      []string
	JournalPath string
}

// UndoResult summarises an undo run.
type UndoResult struct {
	Total         int
	Restored      int
	Skipped       int
	Errors        []string
	AlreadyUndone bool
	JournalPath   string
}

// Journal records a single apply run.
type Journal struct {
	Version   int            `json:"version"`
	Tool      string         `json:"tool"`
	Created   time.Time      `json:"created"`
	Completed time.Time      `json:"completed,omitempty"`
	Root      string         `json:"root"`
	Entries   []JournalEntry `json:"entries"`
	Undone    bool           `json:"undone,omitempty"`
}

// JournalEntry is one directory rename. To deliberately uses the original
// parent path so that undo can run top-down after ancestors are restored.
type JournalEntry struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Depth   int    `json:"depth"`
	Applied bool   `json:"applied"`
	Error   string `json:"error,omitempty"`
}

type entry struct {
	from    string
	to      string
	depth   int
	node    *model.DirNode
	applied bool
	err     error
}

// Apply renames the eligible nodes deepest-first. A journal is written before
// anything is changed.
func Apply(root string, nodes []*model.DirNode) (*ApplyResult, error) {
	entries := make([]*entry, 0, len(nodes))
	for _, n := range nodes {
		if n.Parent == nil || n.NewName == "" {
			continue
		}
		from := n.Path
		to := filepath.Join(n.Parent.Path, n.NewName)
		if from == to {
			continue
		}
		entries = append(entries, &entry{from: from, to: to, depth: n.Depth, node: n})
	}

	res := &ApplyResult{Planned: len(entries)}
	if len(entries) == 0 {
		return res, nil
	}

	journal := &Journal{
		Version: journalVersion,
		Tool:    "dirrename",
		Created: time.Now(),
		Root:    filepath.Clean(root),
		Entries: make([]JournalEntry, 0, len(entries)),
	}
	for _, e := range entries {
		journal.Entries = append(journal.Entries, JournalEntry{
			From:  e.from,
			To:    e.to,
			Depth: e.depth,
		})
	}
	path, err := writeJournal(journal)
	if err != nil {
		return nil, fmt.Errorf("writing undo journal: %w", err)
	}
	res.JournalPath = path

	groups := groupByParent(entries)
	sort.Slice(groups, func(i, j int) bool {
		return groupDepth(groups[i]) > groupDepth(groups[j])
	})

	for _, group := range groups {
		applyGroup(group, res)
	}

	// Best effort: record the outcome in the journal for later inspection.
	for i, je := range journal.Entries {
		for _, e := range entries {
			if e.from == je.From && e.to == je.To {
				journal.Entries[i].Applied = e.applied
				if e.err != nil {
					journal.Entries[i].Error = e.err.Error()
				}
				break
			}
		}
	}
	journal.Completed = time.Now()
	_ = writeJournalAt(path, journal)

	if res.Failed == 0 {
		return res, nil
	}
	return res, nil
}

func groupByParent(entries []*entry) [][]*entry {
	groups := make(map[string][]*entry)
	for _, e := range entries {
		dir := filepath.Dir(e.from)
		groups[dir] = append(groups[dir], e)
	}
	out := make([][]*entry, 0, len(groups))
	for _, group := range groups {
		out = append(out, group)
	}
	return out
}

func groupDepth(group []*entry) int {
	depth := 0
	for _, e := range group {
		if e.depth > depth {
			depth = e.depth
		}
	}
	return depth
}

func applyGroup(group []*entry, res *ApplyResult) {
	// Validate every source first so the "freed by a sibling" set only
	// contains entries that will actually move.
	valid := make([]*entry, 0, len(group))
	sources := make(map[string]bool, len(group))
	for _, e := range group {
		if _, err := os.Lstat(e.from); err != nil {
			e.err = fmt.Errorf("source missing: %w", err)
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", e.from, e.err))
			continue
		}
		valid = append(valid, e)
		sources[pathKey(e.from)] = true
	}

	needsTemp := false
	checked := make([]*entry, 0, len(valid))
	for _, e := range valid {
		if sameFile(e.from, e.to) {
			needsTemp = true
			checked = append(checked, e)
			continue
		}
		_, statErr := os.Lstat(e.to)
		switch {
		case statErr == nil && sources[pathKey(e.to)]:
			needsTemp = true
			checked = append(checked, e)
		case statErr == nil:
			e.err = fmt.Errorf("target already exists")
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", e.from, e.to, e.err))
		case os.IsNotExist(statErr):
			checked = append(checked, e)
		default:
			e.err = fmt.Errorf("checking target: %w", statErr)
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", e.from, e.to, e.err))
		}
	}

	if !needsTemp {
		for _, e := range checked {
			if err := os.Rename(e.from, e.to); err != nil {
				e.err = err
				res.Failed++
				res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", e.from, e.to, err))
				continue
			}
			e.applied = true
			res.Applied++
		}
		return
	}

	type pending struct {
		e    *entry
		temp string
	}
	temps := make([]pending, 0, len(checked))
	for i, e := range checked {
		temp := filepath.Join(filepath.Dir(e.from),
			fmt.Sprintf(".dirrename-tmp-%d-%d-%s", time.Now().UnixNano(), i, randomSuffix()))
		if _, err := os.Lstat(temp); err == nil {
			temp += "-x"
		}
		if err := os.Rename(e.from, temp); err != nil {
			e.err = fmt.Errorf("moving to temporary name: %w", err)
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", e.from, e.err))
			continue
		}
		temps = append(temps, pending{e: e, temp: temp})
	}

	for _, p := range temps {
		if err := os.Rename(p.temp, p.e.to); err != nil {
			// Try to put the directory back where it was.
			if rollbackErr := os.Rename(p.temp, p.e.from); rollbackErr != nil {
				p.e.err = fmt.Errorf("final rename failed (%v); rollback also failed (%v), left at %s", err, rollbackErr, p.temp)
			} else {
				p.e.err = err
			}
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", p.e.from, p.e.to, p.e.err))
			continue
		}
		p.e.applied = true
		res.Applied++
	}
}

func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

func pathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

func randomSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano()%100000)
	}
	return hex.EncodeToString(b[:])
}

// JournalDir returns the journal directory.
func JournalDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("finding user cache directory: %w", err)
	}
	return filepath.Join(dir, "dirrename", "journal"), nil
}

func writeJournal(j *Journal) (string, error) {
	dir, err := JournalDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s.json", j.Created.Format("20060102-150405"), randomSuffix())
	path := filepath.Join(dir, name)
	if err := writeJournalAt(path, j); err != nil {
		return "", err
	}
	return path, nil
}

func writeJournalAt(path string, j *Journal) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// LoadJournal reads a journal file.
func LoadJournal(path string) (*Journal, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var j Journal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("parsing journal: %w", err)
	}
	return &j, nil
}

// LatestJournalFor returns the most recent journal for root. If root is empty
// the most recent journal overall is returned.
func LatestJournalFor(root string) (string, error) {
	dir, err := JournalDir()
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("no undo journal found")
		}
		return "", err
	}
	root = filepath.Clean(root)
	var best *Journal
	var bestPath string
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, de.Name())
		j, err := LoadJournal(path)
		if err != nil {
			continue
		}
		if root != "" && !sameRoot(j.Root, root) {
			continue
		}
		if best == nil || j.Created.After(best.Created) {
			best = j
			bestPath = path
		}
	}
	if best == nil {
		if root != "" {
			return "", fmt.Errorf("no undo journal found for %s", root)
		}
		return "", fmt.Errorf("no undo journal found")
	}
	return bestPath, nil
}

func sameRoot(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Undo reverses a journal, restoring parents before their children.
func Undo(path string) (*UndoResult, error) {
	j, err := LoadJournal(path)
	if err != nil {
		return nil, err
	}
	res := &UndoResult{Total: len(j.Entries), JournalPath: path}
	if j.Undone {
		res.AlreadyUndone = true
		return res, nil
	}

	entries := append([]JournalEntry(nil), j.Entries...)
	sort.SliceStable(entries, func(i, k int) bool {
		if entries[i].Depth != entries[k].Depth {
			return entries[i].Depth < entries[k].Depth
		}
		return entries[i].From < entries[k].From
	})

	// Groups are keyed by original parent and depth. Restoring shallower
	// groups first means a child's original parent path already exists again
	// by the time the child is moved back.
	type groupKey struct {
		parent string
		depth  int
	}
	var order []groupKey
	groups := make(map[groupKey][]JournalEntry)
	for _, e := range entries {
		key := groupKey{parent: filepath.Dir(e.To), depth: e.Depth}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], e)
	}

	for _, key := range order {
		undoGroup(groups[key], res)
	}

	j.Undone = len(res.Errors) == 0
	if err := writeJournalAt(path, j); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("updating journal: %v", err))
	}
	return res, nil
}

func undoGroup(entries []JournalEntry, res *UndoResult) {
	pending := make([]JournalEntry, 0, len(entries))
	toSet := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.From == e.To {
			res.Skipped++
			continue
		}
		if !pathExists(e.To) {
			if pathExists(e.From) {
				res.Skipped++ // already restored
			} else {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: neither current nor original path exists", e.To))
			}
			continue
		}
		if !e.Applied && pathExists(e.From) {
			// The apply step failed before touching this entry, so the
			// target path belongs to something else. Leave it alone.
			res.Skipped++
			continue
		}
		pending = append(pending, e)
		toSet[pathKey(e.To)] = true
	}
	if len(pending) == 0 {
		return
	}

	needsTemp := false
	checked := make([]JournalEntry, 0, len(pending))
	for _, e := range pending {
		if pathExists(e.From) {
			if toSet[pathKey(e.From)] {
				// Another entry in this group currently occupies our
				// original path: a rename cycle such as a name swap.
				needsTemp = true
			} else {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: both current and original paths exist; not touching", e.To))
				continue
			}
		}
		checked = append(checked, e)
	}
	if len(checked) == 0 {
		return
	}

	if !needsTemp {
		for _, e := range checked {
			if err := os.Rename(e.To, e.From); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", e.To, e.From, err))
				continue
			}
			res.Restored++
		}
		return
	}

	type pendingRename struct {
		entry JournalEntry
		temp  string
	}
	temps := make([]pendingRename, 0, len(checked))
	for i, e := range checked {
		temp := filepath.Join(filepath.Dir(e.To),
			fmt.Sprintf(".dirrename-undo-%d-%d-%s", time.Now().UnixNano(), i, randomSuffix()))
		if err := os.Rename(e.To, temp); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: moving to temporary name: %v", e.To, err))
			continue
		}
		temps = append(temps, pendingRename{entry: e, temp: temp})
	}
	for _, p := range temps {
		if err := os.Rename(p.temp, p.entry.From); err != nil {
			if rollbackErr := os.Rename(p.temp, p.entry.To); rollbackErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v (rollback failed, left at %s)", p.entry.To, p.entry.From, err, p.temp))
			} else {
				res.Errors = append(res.Errors, fmt.Sprintf("%s -> %s: %v", p.entry.To, p.entry.From, err))
			}
			continue
		}
		res.Restored++
	}
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
