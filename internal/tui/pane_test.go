package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/jeham/dirrename/internal/model"
)

func simScreen(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(w, h)
	t.Cleanup(screen.Fini)
	return screen
}

func lineAt(screen tcell.SimulationScreen, row int) string {
	cells, w, _ := screen.GetContents()
	var b strings.Builder
	for i := 0; i < w; i++ {
		r := cells[row*w+i].Runes
		if len(r) == 0 {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r[0])
	}
	return b.String()
}

func TestPaneAutoScrollsToNameEnd(t *testing.T) {
	screen := simScreen(t, 40, 8)
	shared := &sharedView{}
	p := NewPane(" test ", sideLeft, shared)
	p.SetRect(0, 0, 40, 8)
	p.SetRows([]Row{{
		Node:  &model.DirNode{Name: "x"},
		Left:  "START-" + strings.Repeat("m", 50) + "-END",
		Right: "x",
	}})

	p.Draw(screen)
	screen.Show()
	line := lineAt(screen, 1)
	if !strings.Contains(line, "-END") {
		t.Fatalf("expected the end of the long name to be visible, got %q", line)
	}
	if strings.Contains(line, "START-") {
		t.Fatalf("expected the start to be clipped, got %q", line)
	}

	p.ScrollHorizontal(-100)
	p.Draw(screen)
	screen.Show()
	line = lineAt(screen, 1)
	if !strings.Contains(line, "START-") {
		t.Fatalf("expected the start after scrolling left, got %q", line)
	}
}

func TestPaneSelectionTracksSharedView(t *testing.T) {
	screen := simScreen(t, 30, 8)
	shared := &sharedView{Selected: 3, VOffset: 0, PageHeight: 6}
	p := NewPane(" test ", sideLeft, shared)
	p.SetRect(0, 0, 30, 8)

	rows := make([]Row, 6)
	for i := range rows {
		rows[i] = Row{Node: &model.DirNode{Name: "row"}, Left: strings.Repeat("r", i+1)}
	}
	p.SetRows(rows)
	p.Draw(screen)
	screen.Show()

	if shared.VOffset != 0 {
		t.Fatalf("selection offset = %d", shared.VOffset)
	}
	// Selected row 3 is the fourth content line (row 1 is the first inside
	// the border).
	if got := lineAt(screen, 4); !strings.Contains(got, "rrrr") {
		t.Fatalf("unexpected selected line %q", got)
	}
}
