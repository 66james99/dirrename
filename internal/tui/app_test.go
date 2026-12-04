package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/jeham/dirrename/internal/config"
)

func TestAppRunsAndQuits(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "trip", "day1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.jpg"), []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}

	app, err := New(Options{
		Root:       root,
		Settings:   config.Defaults(),
		ConfigPath: filepath.Join(t.TempDir(), "config.json"),
		Workers:    1,
	})
	if err != nil {
		t.Fatal(err)
	}

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	screen.SetSize(100, 30)
	app.app.SetScreen(screen)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	// Give the scan and initial draw time to run before asking the app to
	// quit through its normal input path.
	time.Sleep(200 * time.Millisecond)
	app.app.QueueEvent(tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModNone))

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("application did not stop")
	}
}
