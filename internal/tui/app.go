package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/jeham/dirrename/internal/config"
	"github.com/jeham/dirrename/internal/model"
	"github.com/jeham/dirrename/internal/plan"
	"github.com/jeham/dirrename/internal/rename"
	"github.com/jeham/dirrename/internal/scan"
	"github.com/rivo/tview"
)

// Options configures the terminal UI.
type Options struct {
	Root        string
	Settings    config.Options
	ConfigPath  string
	ProfileName string
	Workers     int
}

// App is the interactive terminal application.
type App struct {
	app   *tview.Application
	pages *tview.Pages

	rootFlex     *tview.Flex
	settingsView *tview.TextView
	statusView   *tview.TextView
	panesFlex    *tview.Flex
	left         *Pane
	right        *Pane
	shared       sharedView

	root        string
	opts        config.Options
	configPath  string
	profileName string
	workers     int

	scanResult *scan.Result
	plan       *plan.Plan
	rows       []Row
	excluded   map[string]bool

	activePane int
	scanning   bool
	applying   bool
	stale      bool
	cancel     context.CancelFunc
	scanGen    int
	modalOpen  bool
	progress   scan.Progress
	screenW    int
	screenH    int

	message string
	msgGen  int
}

// New builds the application. Scanning starts immediately.
func New(o Options) (*App, error) {
	if o.Root == "" {
		o.Root = "."
	}
	root, err := filepath.Abs(o.Root)
	if err != nil {
		return nil, fmt.Errorf("resolving root: %w", err)
	}
	if o.ConfigPath == "" {
		o.ConfigPath, err = config.DefaultPath()
		if err != nil {
			return nil, err
		}
	}

	a := &App{
		root:        filepath.Clean(root),
		opts:        o.Settings,
		configPath:  o.ConfigPath,
		profileName: o.ProfileName,
		workers:     o.Workers,
		excluded:    map[string]bool{},
		activePane:  0,
	}

	a.app = tview.NewApplication()
	a.pages = tview.NewPages()
	a.left = NewPane(" Current names ", sideLeft, &a.shared)
	a.right = NewPane(" Proposed names ", sideRight, &a.shared)
	a.panesFlex = tview.NewFlex().
		AddItem(a.left, 0, 1, true).
		AddItem(a.right, 0, 1, true)
	a.settingsView = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)
	a.settingsView.SetBorder(true).SetTitle(" Settings ")
	a.statusView = tview.NewTextView().
		SetDynamicColors(true).
		SetWrap(false)
	a.rootFlex = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.settingsView, 8, 0, false).
		AddItem(a.panesFlex, 0, 1, true).
		AddItem(a.statusView, 2, 0, false)

	a.pages.AddPage("main", a.rootFlex, true, true)
	a.app.SetRoot(a.pages, true).EnableMouse(true)
	a.app.SetInputCapture(a.inputCapture)
	a.app.SetMouseCapture(a.mouseCapture)
	a.app.SetBeforeDrawFunc(func(screen tcell.Screen) bool {
		a.screenW, a.screenH = screen.Size()
		return false
	})
	a.app.SetFocus(a.left)
	a.updateSettings()
	a.updateStatus()
	a.startScan()
	return a, nil
}

// Run starts the event loop.
func (a *App) Run() error {
	return a.app.Run()
}

func (a *App) startScan() {
	if a.applying {
		return
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.scanGen++
	gen := a.scanGen
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.scanning = true
	a.progress = scan.Progress{}
	a.updateStatus()

	opts := scan.Options{
		Root:         a.root,
		Extensions:   a.opts.MediaExtensions,
		Workers:      a.workers,
		SampleRate:   a.opts.SampleRate,
		MaxScanDepth: a.opts.RenameDepth(),
	}
	go func() {
		var lastUpdate time.Time
		res, err := scan.Scan(ctx, opts, func(p scan.Progress) {
			if time.Since(lastUpdate) < 80*time.Millisecond {
				return
			}
			lastUpdate = time.Now()
			a.app.QueueUpdateDraw(func() {
				if a.scanGen != gen {
					return
				}
				a.progress = p
				a.updateStatus()
			})
		})
		a.app.QueueUpdateDraw(func() {
			if a.scanGen != gen {
				return
			}
			a.finishScan(res, err)
		})
	}()
}

func (a *App) finishScan(res *scan.Result, err error) {
	a.scanning = false
	a.cancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			a.flash("Scan cancelled")
			a.updateStatus()
			return
		}
		a.updateStatus()
		a.showError("Scan failed", err)
		return
	}
	a.scanResult = res
	a.stale = false
	a.replan("")
	if res.MediaFiles == 0 {
		a.flash("No media files found")
	} else if len(res.Errors) > 0 {
		a.flash(fmt.Sprintf("Scan completed with %d unreadable entries", len(res.Errors)))
	} else {
		a.flash(fmt.Sprintf("Scanned %d folders and %d media files", len(res.Tree.Nodes), res.MediaFiles))
	}
}

// replan rebuilds the plan from the cached scan. selectedPath preserves the
// cursor across pattern edits and rescan results.
func (a *App) replan(selectedPath string) {
	if a.scanResult == nil {
		return
	}
	p, err := plan.Build(a.scanResult.Tree, plan.Options{
		Levels:      a.opts.Levels,
		Overnight:   a.opts.Overnight,
		StripPrefix: a.opts.StripPrefix,
	}, a.excluded)
	if err != nil {
		a.showError("Planning failed", err)
		return
	}
	a.plan = p
	a.rebuildRows(selectedPath)
	a.updateSettings()
	a.updateStatus()
}

func (a *App) rebuildRows(selectedPath string) {
	if a.plan == nil {
		a.rows = nil
		a.left.SetRows(nil)
		a.right.SetRows(nil)
		a.left.SetEmptyMessage("No scan results")
		a.right.SetEmptyMessage("No scan results")
		return
	}
	rows := make([]Row, 0, len(a.plan.Tree.Nodes))
	var walk func(n *model.DirNode, ancestors []bool, isLast bool)
	walk = func(n *model.DirNode, ancestors []bool, isLast bool) {
		prefix := ""
		if n.Parent != nil {
			for _, last := range ancestors {
				if last {
					prefix += "   "
				} else {
					prefix += "│  "
				}
			}
			if isLast {
				prefix += "└─ "
			} else {
				prefix += "├─ "
			}
		}

		rightName := n.Name
		if n.WillRename && !n.Excluded {
			if n.NewName == "" {
				rightName = "(empty)"
			} else {
				rightName = n.NewName
			}
		}
		marker := ""
		if codes := n.MarkerCodes(); len(codes) > 0 {
			marker = " [" + strings.Join(codes, "][") + "]"
		}

		rows = append(rows, Row{
			Node:       n,
			Prefix:     prefix,
			Left:       prefix + n.Name,
			Right:      prefix + rightName + marker,
			LeftStyle:  leftStyle(n),
			RightStyle: rightStyle(n),
		})

		for i, child := range n.Children {
			last := i == len(n.Children)-1
			var next []bool
			if n.Parent != nil {
				next = append(append([]bool(nil), ancestors...), isLast)
			}
			walk(child, next, last)
		}
	}
	walk(a.plan.Tree.Root, nil, true)
	a.rows = rows
	a.left.SetRows(rows)
	a.right.SetRows(rows)
	if a.scanning {
		a.left.SetEmptyMessage("Scanning…")
		a.right.SetEmptyMessage("Scanning…")
	} else {
		a.left.SetEmptyMessage("No directories")
		a.right.SetEmptyMessage("No directories")
	}

	selectIndex := -1
	if selectedPath != "" {
		for i, r := range rows {
			if r.Node.Path == selectedPath {
				selectIndex = i
				break
			}
		}
	}
	if selectIndex < 0 {
		for i, r := range rows {
			if r.Node.WillRename {
				selectIndex = i
				break
			}
		}
	}
	if selectIndex < 0 && len(rows) > 0 {
		selectIndex = 0
	}
	if selectIndex >= 0 {
		a.shared.Selected = selectIndex
	}
	a.ensureVisible()
}

func leftStyle(n *model.DirNode) RowStyle {
	if n.Parent == nil || !n.HasMedia {
		return StyleDim
	}
	return StyleNormal
}

func rightStyle(n *model.DirNode) RowStyle {
	switch {
	case n.Excluded:
		return StyleDim
	case n.HasError():
		return StyleError
	case n.HasWarning():
		return StyleWarn
	case n.WillRename:
		return StyleSuccess
	default:
		return StyleDim
	}
}

func (a *App) updateSettings() {
	lines := make([]string, 0, len(a.opts.Levels)+2)
	base := ""
	if len(a.opts.Levels) > 0 {
		base = a.opts.Levels[0]
	}
	lines = append(lines, fmt.Sprintf("[yellow]Base:[-] %s", levelText(base)))
	for i := 1; i < len(a.opts.Levels); i++ {
		lines = append(lines, fmt.Sprintf("[yellow]Parent %d:[-] %s", i, levelText(a.opts.Levels[i])))
	}
	strip := a.opts.StripPrefix
	if strings.TrimSpace(strip) == "" {
		strip = "(none)"
	}
	lines = append(lines, fmt.Sprintf("[yellow]Overnight:[-] %s   [yellow]Strip:[-] %s",
		config.FormatOvernight(a.opts.Overnight), tview.Escape(strip)))
	lines = append(lines, fmt.Sprintf("[gray]Scan depth: %d[-]", a.opts.RenameDepth()))
	lines = append(lines, fmt.Sprintf("[yellow]Sample rate: [-] %d", a.opts.SampleRate))
	lines = append(lines, "[gray]E edit settings  R rescan  S save profile  L load profile  F9 rename  ? help[-]")

	a.settingsView.SetText(strings.Join(lines, "\n"))
	a.rootFlex.ResizeItem(a.settingsView, len(lines)+2, 0)
}

func levelText(pattern string) string {
	if strings.TrimSpace(pattern) == "" {
		return "[gray](not set)[-]"
	}
	return tview.Escape(pattern)
}

func (a *App) updateStatus() {
	var line1, line2 string

	root := tailRunes(a.root, 48)
	prefix := "[gray]" + tview.Escape(root) + "[-]  "
	switch {
	case a.scanning:
		line1 = prefix + fmt.Sprintf("[yellow]Scanning…[-] %d folders, %d/%d files (%d dated, %d undated)",
			a.progress.Dirs, a.progress.Files, a.progress.TotalFiles, a.progress.Dated, a.progress.Undated)
	case a.applying:
		line1 = prefix + "[yellow]Applying renames…[-]"
	case a.stale:
		line1 = prefix + "[yellow]Renames applied — press R to rescan[-]"
	case a.plan != nil:
		s := a.plan.Stats
		line1 = prefix + fmt.Sprintf("[green]%d renames[-]  [yellow]%d warnings[-]  [red]%d errors[-]  %d folders  %d media",
			s.Renames, s.Warnings, s.Errors, s.Dirs, s.Media)
		if a.profileName != "" {
			line1 += "  [cyan]profile: " + tview.Escape(a.profileName) + "[-]"
		}
	default:
		line1 = prefix + "Ready"
	}
	if a.message != "" {
		line1 += "  [gray]" + tview.Escape(a.message) + "[-]"
	}

	if a.scanning || a.applying || a.plan == nil {
		if a.scanning {
			line2 = "[gray]Esc cancels the scan.[-]"
		}
	} else if row := a.selectedRow(); row != nil {
		n := row.Node
		rel := a.displayPath(n)
		detail := fmt.Sprintf("[white]%s[-]  %d media (%d dated, %d undated)",
			tview.Escape(rel), n.AllMediaCount, len(n.AllCaptures), n.AllUndated)
		if len(n.AllCaptures) > 0 {
			detail += fmt.Sprintf("  %s – %s",
				n.AllCaptures[0].Format("2006-01-02"),
				n.AllCaptures[len(n.AllCaptures)-1].Format("2006-01-02"))
		}
		if n.WillRename && !n.Excluded {
			detail += "  [green]→ " + tview.Escape(n.NewName) + "[-]"
		}
		if n.Excluded {
			detail += "  [gray](excluded)[-]"
		}
		if n.Status != "" {
			detail += "  [gray]" + tview.Escape(n.Status) + "[-]"
		}
		if details := n.MarkerDetails(); len(details) > 0 {
			detail += "  [gray]" + tview.Escape(strings.Join(details, "; ")) + "[-]"
		}
		line2 = detail
	} else {
		line2 = "[gray]No selection.[-]"
	}
	a.statusView.SetText(line1 + "\n" + line2)
}

func (a *App) displayPath(n *model.DirNode) string {
	if n.Path == a.root {
		return "."
	}
	rel, err := filepath.Rel(a.root, n.Path)
	if err != nil {
		return n.Path
	}
	return rel
}

func tailRunes(s string, n int) string {
	if n <= 1 {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n+1:])
}

func (a *App) selectedRow() *Row {
	if a.shared.Selected < 0 || a.shared.Selected >= len(a.rows) {
		return nil
	}
	return &a.rows[a.shared.Selected]
}

func (a *App) pageSize() int {
	h := a.shared.PageHeight
	if h < 2 {
		h = 10
	}
	return h - 1
}

func (a *App) moveSelection(delta int) {
	if len(a.rows) == 0 {
		return
	}
	next := a.shared.Selected + delta
	if next < 0 {
		next = 0
	}
	if next >= len(a.rows) {
		next = len(a.rows) - 1
	}
	a.shared.Selected = next
	a.ensureVisible()
	a.updateStatus()
}

func (a *App) ensureVisible() {
	if len(a.rows) == 0 {
		a.shared.Selected = 0
		a.shared.VOffset = 0
		return
	}
	if a.shared.Selected < 0 {
		a.shared.Selected = 0
	}
	if a.shared.Selected >= len(a.rows) {
		a.shared.Selected = len(a.rows) - 1
	}
	h := a.shared.PageHeight
	if h < 1 {
		h = 1
	}
	if a.shared.Selected < a.shared.VOffset {
		a.shared.VOffset = a.shared.Selected
	}
	if a.shared.Selected >= a.shared.VOffset+h {
		a.shared.VOffset = a.shared.Selected - h + 1
	}
	maxV := len(a.rows) - h
	if maxV < 0 {
		maxV = 0
	}
	if a.shared.VOffset > maxV {
		a.shared.VOffset = maxV
	}
}

func (a *App) togglePane() {
	a.activePane = 1 - a.activePane
	if a.activePane == 0 {
		a.app.SetFocus(a.left)
	} else {
		a.app.SetFocus(a.right)
	}
}

func (a *App) scrollHorizontal(delta int) {
	if a.activePane == 0 {
		a.left.ScrollHorizontal(delta)
	} else {
		a.right.ScrollHorizontal(delta)
	}
}

func (a *App) toggleExclude() {
	row := a.selectedRow()
	if row == nil {
		return
	}
	n := row.Node
	if n.Pattern == "" {
		a.flash("Not a rename candidate")
		return
	}
	path := n.Path
	if a.excluded[path] {
		delete(a.excluded, path)
		a.flash("Included " + n.Name)
	} else {
		a.excluded[path] = true
		a.flash("Excluded " + n.Name)
	}
	a.replan(path)
}

func (a *App) inputCapture(ev *tcell.EventKey) *tcell.EventKey {
	if ev.Key() == tcell.KeyCtrlC {
		a.app.Stop()
		return nil
	}
	if a.modalOpen {
		if ev.Key() == tcell.KeyEscape {
			a.closeModal()
		}
		return ev
	}
	if a.applying {
		return ev
	}
	if a.scanning {
		if ev.Key() == tcell.KeyEscape {
			if a.cancel != nil {
				a.cancel()
			}
			a.flash("Cancelling scan…")
		}
		return ev
	}

	switch ev.Key() {
	case tcell.KeyUp:
		a.moveSelection(-1)
		return nil
	case tcell.KeyDown:
		a.moveSelection(1)
		return nil
	case tcell.KeyPgUp:
		a.moveSelection(-a.pageSize())
		return nil
	case tcell.KeyPgDn:
		a.moveSelection(a.pageSize())
		return nil
	case tcell.KeyHome:
		a.moveSelection(-len(a.rows))
		return nil
	case tcell.KeyEnd:
		a.moveSelection(len(a.rows))
		return nil
	case tcell.KeyTab, tcell.KeyBacktab:
		a.togglePane()
		return nil
	case tcell.KeyLeft:
		delta := -6
		if ev.Modifiers()&tcell.ModShift != 0 {
			delta = -1
		}
		a.scrollHorizontal(delta)
		return nil
	case tcell.KeyRight:
		delta := 6
		if ev.Modifiers()&tcell.ModShift != 0 {
			delta = 1
		}
		a.scrollHorizontal(delta)
		return nil
	case tcell.KeyF9:
		a.promptApply()
		return nil
	case tcell.KeyCtrlR:
		a.startScan()
		return nil
	}

	switch unicode.ToLower(ev.Rune()) {
	case 'q':
		a.app.Stop()
		return nil
	case 'e':
		a.showSettings()
		return nil
	case 'r':
		a.startScan()
		return nil
	case 's':
		a.showSaveProfile()
		return nil
	case 'l':
		a.showLoadProfile()
		return nil
	case 'x':
		a.toggleExclude()
		return nil
	case '?':
		a.showHelp()
		return nil
	case 'g':
		a.moveSelection(-len(a.rows))
		return nil
	}
	return ev
}

func (a *App) mouseCapture(ev *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	if a.modalOpen || a.applying || a.scanning {
		return ev, action
	}
	switch action {
	case tview.MouseScrollUp:
		if ev.Modifiers()&tcell.ModShift != 0 {
			a.scrollHorizontal(-6)
		} else {
			a.moveSelection(-3)
		}
		return nil, action
	case tview.MouseScrollDown:
		if ev.Modifiers()&tcell.ModShift != 0 {
			a.scrollHorizontal(6)
		} else {
			a.moveSelection(3)
		}
		return nil, action
	}
	return ev, action
}

func (a *App) flash(msg string) {
	a.message = msg
	a.msgGen++
	gen := a.msgGen
	a.updateStatus()
	time.AfterFunc(4*time.Second, func() {
		a.app.QueueUpdateDraw(func() {
			if a.msgGen != gen {
				return
			}
			a.message = ""
			a.updateStatus()
		})
	})
}

func (a *App) promptApply() {
	if a.scanning || a.applying || a.plan == nil {
		return
	}
	if a.stale {
		a.flash("Press R to rescan after the last rename")
		return
	}
	if a.plan.Stats.Errors > 0 {
		a.showInfo("Cannot rename",
			fmt.Sprintf("[red]%d folders have red errors.[-]\n\nSelect each one and press X to exclude it, or edit the patterns.", a.plan.Stats.Errors))
		return
	}
	if a.plan.Stats.Renames == 0 {
		a.showInfo("Nothing to rename", "No folder is eligible for renaming.")
		return
	}
	journalDir, _ := rename.JournalDir()
	text := fmt.Sprintf("Rename %d folders?\n\n%d warnings will not stop the rename.\n\nA journal will be written to:\n%s",
		a.plan.Stats.Renames, a.plan.Stats.Warnings, tview.Escape(journalDir))
	modal := tview.NewModal().
		SetText(text).
		AddButtons([]string{"Rename", "Cancel"}).
		SetDoneFunc(func(index int, label string) {
			shouldApply := index == 0
			a.closeModal()
			if shouldApply {
				a.startApply()
			}
		})
	a.showModal(modal)
}

func (a *App) startApply() {
	if a.plan == nil {
		return
	}
	nodes := a.plan.RenameNodes()
	if len(nodes) == 0 {
		return
	}
	a.applying = true
	a.updateStatus()
	go func() {
		res, err := rename.Apply(a.root, nodes)
		a.app.QueueUpdateDraw(func() {
			a.finishApply(res, err)
		})
	}()
}

func (a *App) finishApply(res *rename.ApplyResult, err error) {
	a.applying = false
	if err != nil {
		a.updateStatus()
		a.showError("Rename failed", err)
		return
	}
	a.stale = true
	a.updateStatus()

	var b strings.Builder
	fmt.Fprintf(&b, "[green]Renamed %d of %d folders.[-]", res.Applied, res.Planned)
	if res.Failed > 0 {
		fmt.Fprintf(&b, "\n\n[red]%d failed:[-]", res.Failed)
		max := len(res.Errors)
		if max > 5 {
			max = 5
		}
		for _, msg := range res.Errors[:max] {
			fmt.Fprintf(&b, "\n  %s", tview.Escape(msg))
		}
		if len(res.Errors) > max {
			fmt.Fprintf(&b, "\n  …and %d more.", len(res.Errors)-max)
		}
	}
	if res.JournalPath != "" {
		fmt.Fprintf(&b, "\n\nJournal: %s", tview.Escape(res.JournalPath))
	}
	b.WriteString("\n\nUndo with: dirrename --undo")

	modal := tview.NewModal().
		SetText(b.String()).
		AddButtons([]string{"Rescan", "Close"}).
		SetDoneFunc(func(index int, label string) {
			a.closeModal()
			if index == 0 {
				a.startScan()
			}
		})
	a.showModal(modal)
}
