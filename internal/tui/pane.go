package tui

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/jeham/dirrename/internal/model"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"
)

// RowStyle selects the colour of a directory row.
type RowStyle int

const (
	StyleDim RowStyle = iota
	StyleNormal
	StyleSuccess
	StyleWarn
	StyleError
)

// Row is one directory in the synchronised tree panes.
type Row struct {
	Node       *model.DirNode
	Prefix     string
	Left       string
	Right      string
	LeftStyle  RowStyle
	RightStyle RowStyle
}

type sharedView struct {
	Selected   int
	VOffset    int
	PageHeight int
}

// Pane is a custom primitive that draws a scrollable, tree-indented list. It
// shares selection and vertical offset with its sibling pane, while keeping an
// independent horizontal offset.
type Pane struct {
	*tview.Box
	side      int
	rows      []Row
	maxWidth  int
	hOffset   int
	autoH     bool
	lastWidth int
	shared    *sharedView
	empty     string
}

const (
	sideLeft = iota
	sideRight
)

// NewPane creates a pane. side is sideLeft or sideRight.
func NewPane(title string, side int, shared *sharedView) *Pane {
	p := &Pane{
		Box:    tview.NewBox().SetBorder(true).SetTitle(title),
		side:   side,
		shared: shared,
		autoH:  true,
	}
	p.SetTitleColor(tcell.ColorWhite)
	return p
}

// SetRows replaces the pane contents.
func (p *Pane) SetRows(rows []Row) {
	p.rows = rows
	p.maxWidth = 0
	for _, row := range rows {
		text := row.Left
		if p.side == sideRight {
			text = row.Right
		}
		if w := runewidth.StringWidth(text); w > p.maxWidth {
			p.maxWidth = w
		}
	}
	p.autoH = true
	p.hOffset = 0
}

// SetEmptyMessage sets the text shown when there are no rows.
func (p *Pane) SetEmptyMessage(msg string) {
	p.empty = msg
}

// ScrollHorizontal moves the viewport; positive values scroll right.
func (p *Pane) ScrollHorizontal(delta int) {
	maxH := p.maxWidth - p.lastWidth
	if maxH < 0 {
		maxH = 0
	}
	p.hOffset += delta
	if p.hOffset < 0 {
		p.hOffset = 0
	}
	if p.hOffset > maxH {
		p.hOffset = maxH
	}
	p.autoH = false
}

// Draw implements tview.Primitive.
func (p *Pane) Draw(screen tcell.Screen) {
	p.Box.DrawForSubclass(screen, p)
	x, y, width, height := p.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}
	p.lastWidth = width
	p.shared.PageHeight = height

	if len(p.rows) == 0 {
		msg := p.empty
		if msg == "" {
			msg = "Nothing to show"
		}
		drawCentered(screen, x, y, width, height, msg, styleDim())
		return
	}

	if p.shared.Selected < 0 {
		p.shared.Selected = 0
	}
	if p.shared.Selected >= len(p.rows) {
		p.shared.Selected = len(p.rows) - 1
	}
	maxV := len(p.rows) - height
	if maxV < 0 {
		maxV = 0
	}
	if p.shared.VOffset < 0 {
		p.shared.VOffset = 0
	}
	if p.shared.VOffset > maxV {
		p.shared.VOffset = maxV
	}
	if p.shared.Selected < p.shared.VOffset {
		p.shared.VOffset = p.shared.Selected
	}
	if p.shared.Selected >= p.shared.VOffset+height {
		p.shared.VOffset = p.shared.Selected - height + 1
	}

	maxH := p.maxWidth - width
	if maxH < 0 {
		maxH = 0
	}
	if p.autoH {
		p.hOffset = maxH
	}
	if p.hOffset < 0 {
		p.hOffset = 0
	}
	if p.hOffset > maxH {
		p.hOffset = maxH
	}

	for i := 0; i < height && p.shared.VOffset+i < len(p.rows); i++ {
		row := p.rows[p.shared.VOffset+i]
		text := row.Left
		rowStyle := row.LeftStyle
		if p.side == sideRight {
			text = row.Right
			rowStyle = row.RightStyle
		}
		style := styleFor(rowStyle)
		if p.shared.VOffset+i == p.shared.Selected {
			style = selectedStyle()
		}
		drawText(screen, x, y+i, width, text, p.hOffset, style)
	}

	if maxH > 0 {
		p.drawScrollIndicator(screen, maxH)
	}
}

func (p *Pane) drawScrollIndicator(screen tcell.Screen, maxH int) {
	rectX, rectY, rectW, rectH := p.GetRect()
	if rectH < 3 || rectW < 12 {
		return
	}
	pct := 0
	if maxH > 0 {
		pct = p.hOffset * 100 / maxH
	}
	label := fmt.Sprintf(" %d%% ", pct)
	bx := rectX + rectW - runewidth.StringWidth(label) - 1
	by := rectY + rectH - 1
	if bx <= rectX+2 {
		return
	}
	drawText(screen, bx, by, rectW-(bx-rectX), label, 0,
		tcell.StyleDefault.Foreground(tview.Styles.BorderColor))
}

func styleFor(s RowStyle) tcell.Style {
	switch s {
	case StyleSuccess:
		return tcell.StyleDefault.Foreground(tcell.ColorGreen)
	case StyleWarn:
		return tcell.StyleDefault.Foreground(tcell.ColorOrange)
	case StyleError:
		return tcell.StyleDefault.Foreground(tcell.ColorRed)
	case StyleDim:
		return styleDim()
	default:
		return tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor)
	}
}

func styleDim() tcell.Style {
	return tcell.StyleDefault.Foreground(tcell.ColorGray)
}

func selectedStyle() tcell.Style {
	return tcell.StyleDefault.
		Foreground(tview.Styles.PrimaryTextColor).
		Background(tview.Styles.ContrastBackgroundColor).
		Bold(true)
}

func drawCentered(screen tcell.Screen, x, y, width, height int, text string, style tcell.Style) {
	if height <= 0 {
		return
	}
	w := runewidth.StringWidth(text)
	start := x + (width-w)/2
	if start < x {
		start = x
	}
	drawText(screen, start, y+height/2, width-(start-x), text, 0, style)
}

// drawText draws text with a horizontal display-cell offset. skipWidth cells
// are clipped from the left; the caller's background remains visible.
func drawText(screen tcell.Screen, x, y, width int, text string, skipWidth int, style tcell.Style) {
	if width <= 0 || text == "" {
		return
	}
	col := 0
	pos := 0
	for _, r := range text {
		if r < 32 || r == 127 {
			r = ' '
		}
		rw := runewidth.RuneWidth(r)
		if rw <= 0 {
			continue
		}
		if col+rw <= skipWidth {
			col += rw
			continue
		}
		if col < skipWidth {
			col += rw
			continue
		}
		if pos+rw > width {
			break
		}
		screen.SetContent(x+pos, y, r, nil, style)
		for k := 1; k < rw; k++ {
			screen.SetContent(x+pos+k, y, ' ', nil, style)
		}
		pos += rw
		col += rw
	}
}
