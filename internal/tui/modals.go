package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/jeham/dirrename/internal/config"
	"github.com/jeham/dirrename/internal/media"
	"github.com/jeham/dirrename/internal/naming"
	"github.com/rivo/tview"
)

const maxLevels = 16

type settingsValues struct {
	Levels     []string
	Overnight  string
	Strip      string
	Extensions string
	SampleRate int
}

func (a *App) showModal(p tview.Primitive) {
	if a.modalOpen {
		a.pages.RemovePage("modal")
	}
	a.modalOpen = true
	a.pages.AddPage("modal", p, true, true)
}

func (a *App) showCentered(p tview.Primitive, width, height int) {
	sw, sh := a.screenW, a.screenH
	if sw <= 0 {
		sw = 80
	}
	if sh <= 0 {
		sh = 24
	}
	if width > sw-2 {
		width = sw - 2
	}
	if width < 10 {
		width = 10
	}
	if height > sh-2 {
		height = sh - 2
	}
	if height < 4 {
		height = 4
	}

	centered := tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(p, height, 0, true).
			AddItem(nil, 0, 1, false), width, 0, true).
		AddItem(nil, 0, 1, false)
	a.showModal(centered)
}

func (a *App) closeModal() {
	a.pages.RemovePage("modal")
	a.modalOpen = false
	if a.activePane == 0 {
		a.app.SetFocus(a.left)
	} else {
		a.app.SetFocus(a.right)
	}
}

func (a *App) showInfo(title, text string) {
	body := "[yellow]" + title + "[-]"
	if text != "" {
		body += "\n\n" + text
	}
	modal := tview.NewModal().
		SetText(body).
		AddButtons([]string{"OK"}).
		SetDoneFunc(func(index int, label string) {
			a.closeModal()
		})
	a.showModal(modal)
}

func (a *App) showError(title string, err error) {
	a.showInfo(title, "[red]"+tview.Escape(err.Error())+"[-]")
}

func (a *App) showSettings() {
	a.showSettingsValues(settingsValues{
		Levels:     append([]string(nil), a.opts.Levels...),
		Overnight:  config.FormatOvernight(a.opts.Overnight),
		Strip:      a.opts.StripPrefix,
		Extensions: strings.Join(a.opts.MediaExtensions, ", "),
		SampleRate: a.opts.SampleRate,
	})
}

func (a *App) showSettingsValues(v settingsValues) {
	if len(v.Levels) == 0 {
		v.Levels = []string{""}
	}
	if len(v.Levels) > maxLevels {
		v.Levels = v.Levels[:maxLevels]
	}

	form := tview.NewForm()
	form.SetLabelColor(tcell.ColorYellow)
	form.SetButtonsAlign(tview.AlignCenter)

	form.AddInputField("Base", v.Levels[0], 0, nil, nil)
	for i := 1; i < len(v.Levels); i++ {
		form.AddInputField(fmt.Sprintf("Parent %d", i), v.Levels[i], 0, nil, nil)
	}
	form.AddInputField("Overnight", v.Overnight, 0, nil, nil)
	form.AddInputField("Strip regex", v.Strip, 0, nil, nil)
	form.AddInputField("Media ext", v.Extensions, 0, nil, nil)
	form.AddInputField("Sample rate", strconv.Itoa(v.SampleRate), 0, nil, nil)
	form.AddTextView("Hint", "[gray]Apply re-plans from the scan cache. Rescan re-reads files.[-]", 0, 1, true, false)

	errView := tview.NewTextView().SetDynamicColors(true)
	n := len(v.Levels)

	form.AddButton("Apply", func() {
		a.commitSettingsForm(form, n, errView, false)
	})
	form.AddButton("Rescan", func() {
		a.commitSettingsForm(form, n, errView, true)
	})
	form.AddButton("Add", func() {
		vals, err := readSettingsForm(form, n)
		if err != nil {
			errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
			return
		}
		if len(vals.Levels) >= maxLevels {
			errView.SetText(fmt.Sprintf("[red]The TUI edits at most %d levels. Use the config file for deeper trees.[-]", maxLevels))
			return
		}
		vals.Levels = AddParentLevel(vals.Levels)
		a.showSettingsValues(vals)
	})
	form.AddButton("Del", func() {
		vals, err := readSettingsForm(form, n)
		if err != nil {
			errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
			return
		}
		newLevels, delErr := DeleteParentLevel(vals.Levels)
		if delErr != nil {
			errView.SetText("[red]" + tview.Escape(delErr.Error()) + "[-]")
			return
		}
		vals.Levels = newLevels
		a.showSettingsValues(vals)
	})
	form.AddButton("Cancel", func() {
		a.closeModal()
	})
	form.SetCancelFunc(func() {
		a.closeModal()
	})

	wrapper := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(form, 0, 1, true).
		AddItem(errView, 2, 0, false)
	wrapper.SetBorder(true).SetTitle(" Edit settings ")
	a.showCentered(wrapper, 82, len(v.Levels)+11)
}

func readSettingsForm(form *tview.Form, levelCount int) (settingsValues, error) {
	if form.GetFormItemCount() < levelCount+4 {
		return settingsValues{}, fmt.Errorf("settings form is incomplete")
	}
	levels := make([]string, levelCount)
	for i := 0; i < levelCount; i++ {
		levels[i] = inputText(form, i)
	}
	sampleRate, err := strconv.Atoi(inputText(form, levelCount+3))
	if err != nil {
		return settingsValues{}, fmt.Errorf("sample rate must be a number between 1 and 100")
	}
	return settingsValues{
		Levels:     levels,
		Overnight:  inputText(form, levelCount),
		Strip:      inputText(form, levelCount+1),
		Extensions: inputText(form, levelCount+2),
		SampleRate: sampleRate,
	}, nil
}

func inputText(form *tview.Form, index int) string {
	if index < 0 || index >= form.GetFormItemCount() {
		return ""
	}
	if input, ok := form.GetFormItem(index).(*tview.InputField); ok {
		return input.GetText()
	}
	return ""
}

func (a *App) commitSettingsForm(form *tview.Form, levelCount int, errView *tview.TextView, forceRescan bool) {
	vals, err := readSettingsForm(form, levelCount)
	if err != nil {
		errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
		return
	}
	overnight, err := config.ParseOvernight(vals.Overnight)
	if err != nil {
		errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
		return
	}
	exts, err := media.NormalizeExtensions(splitList(vals.Extensions))
	if err != nil {
		errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
		return
	}
	opts := config.Options{
		Levels:          vals.Levels,
		Overnight:       overnight,
		StripPrefix:     vals.Strip,
		MediaExtensions: exts,
		SampleRate:      vals.SampleRate,
	}
	if err := config.Validate(opts); err != nil {
		errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
		return
	}
	extChanged := !equalStrings(a.opts.MediaExtensions, opts.MediaExtensions)
	sampleRateChanged := opts.SampleRate != a.opts.SampleRate
	a.opts = opts
	a.profileName = ""
	a.closeModal()
	a.updateSettings()
	if forceRescan || extChanged || sampleRateChanged {
		a.startScan()
	} else {
		a.replan("")
	}
	a.flash("Settings applied")
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *App) showSaveProfile() {
	form := tview.NewForm()
	form.AddInputField("Name", a.profileName, 0, nil, nil)
	errView := tview.NewTextView().SetDynamicColors(true)
	form.AddButton("Save", func() {
		name := strings.TrimSpace(inputText(form, 0))
		if name == "" {
			errView.SetText("[red]Profile name is empty.[-]")
			return
		}
		store, err := config.Load(a.configPath)
		if err != nil {
			errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
			return
		}
		if err := store.SetProfile(name, a.opts); err != nil {
			errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
			return
		}
		if err := store.Save(a.configPath); err != nil {
			errView.SetText("[red]" + tview.Escape(err.Error()) + "[-]")
			return
		}
		a.profileName = name
		a.closeModal()
		a.updateSettings()
		a.flash("Saved profile " + name + " to " + a.configPath)
	})
	form.AddButton("Cancel", func() {
		a.closeModal()
	})
	form.SetCancelFunc(func() {
		a.closeModal()
	})

	wrapper := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(form, 0, 1, true).
		AddItem(errView, 1, 0, false)
	wrapper.SetBorder(true).SetTitle(" Save profile ")
	a.showCentered(wrapper, 62, 9)
}

func (a *App) showLoadProfile() {
	store, err := config.Load(a.configPath)
	if err != nil {
		a.showError("Cannot load config", err)
		return
	}
	names := store.ProfileNames()
	if len(names) == 0 {
		a.showInfo("Profiles", "No profiles are saved yet.\n\nPress S to save the current settings.")
		return
	}

	list := tview.NewList().ShowSecondaryText(true)
	for _, name := range names {
		nameCopy := name
		list.AddItem(tview.Escape(nameCopy), tview.Escape(profileSummary(store.Profiles[nameCopy])), 0, func() {
			a.loadProfile(store, nameCopy)
		})
	}
	list.SetDoneFunc(func() {
		a.closeModal()
	})

	wrapper := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(list, 0, 1, true)
	wrapper.SetBorder(true).SetTitle(" Load profile (Esc to cancel) ")
	height := len(names) + 2
	if height > 16 {
		height = 16
	}
	if height < 6 {
		height = 6
	}
	a.showCentered(wrapper, 74, height)
}

func (a *App) loadProfile(store *config.File, name string) {
	opts, err := store.Resolve(name)
	if err != nil {
		a.closeModal()
		a.showError("Cannot load profile", err)
		return
	}
	a.opts = opts
	a.profileName = name
	a.closeModal()
	a.updateSettings()
	a.replan("")
	a.flash("Loaded profile " + name)
}

func profileSummary(p config.Profile) string {
	base := ""
	if len(p.Levels) > 0 {
		base = p.Levels[0]
	}
	parts := []string{base}
	if len(p.Levels) > 1 {
		parts = append(parts, fmt.Sprintf("%d parent levels", len(p.Levels)-1))
	}
	if p.OvernightOffset != "" && p.OvernightOffset != "0" {
		parts = append(parts, "overnight "+p.OvernightOffset)
	}
	if len(p.MediaExtensions) > 0 {
		parts = append(parts, fmt.Sprintf("%d extensions", len(p.MediaExtensions)))
	}
	return strings.Join(parts, " · ")
}

func (a *App) showHelp() {
	lines := []string{
		"[yellow]Keys[-]",
		"  E             edit patterns and settings",
		"  R             rescan the file system",
		"  S             save the current settings as a profile",
		"  L             load a saved profile",
		"  X             exclude or include the selected folder",
		"  F9            apply the rename plan",
		"  Tab           switch pane (left/right scroll target)",
		"  ← →           scroll the active pane horizontally (Shift = 1 cell)",
		"  ↑ ↓ PgUp PgDn  move the selection; both panes stay aligned",
		"  Q             quit",
		"",
		"[yellow]Tokens[-]",
	}
	for _, td := range naming.TokenDocs() {
		lines = append(lines, fmt.Sprintf("  [cyan]%%%s%%[-]  %s  [gray](e.g. %s)[-]", td.Token, td.Description, td.Example))
	}
	lines = append(lines,
		"",
		"[yellow]Markers[-]",
		"  [orange]ON[-]   overnight offset changed this level's name",
		"  [orange]MD[-]   leaf contains media from more than one date",
		"  [orange]SP[-]   a date token spans values; earliest-latest used",
		"  [orange]ND[-]   media found but no usable capture dates",
		"  [orange]ALR[-]  name already looks like the active pattern",
		"  [red]CON[-]  conflict: duplicate or existing target (blocks F9)",
		"  [red]INV[-]  invalid resulting name (blocks F9)",
		"",
		"[yellow]Levels[-]",
		"  Base is the deepest media folder. Parent 1 is one level up,",
		"  Parent 2 two levels up, and so on. Shallower leaves are shown",
		"  but are not renamed.",
	)
	view := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText(strings.Join(lines, "\n"))
	view.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() == tcell.KeyEscape {
			a.closeModal()
			return nil
		}
		return ev
	})
	wrapper := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(view, 0, 1, true)
	wrapper.SetBorder(true).SetTitle(" Help (Esc to close) ")
	a.showCentered(wrapper, 92, 22)
}
