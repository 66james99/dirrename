package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jeham/dirrename/internal/config"
	"github.com/rivo/tview"
)

func TestReadSettingsFormReadsSampleRate(t *testing.T) {
	form := tview.NewForm()
	form.AddInputField("Base", "%date% - %originalname%", 0, nil, nil)
	form.AddInputField("Overnight", "0", 0, nil, nil)
	form.AddInputField("Strip regex", "", 0, nil, nil)
	form.AddInputField("Media ext", "", 0, nil, nil)
	form.AddInputField("Sample rate", "25", 0, nil, nil)

	vals, err := readSettingsForm(form, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(vals.Levels) != 1 || vals.Levels[0] != "%date% - %originalname%" {
		t.Fatalf("levels = %v", vals.Levels)
	}
	if vals.Overnight != "0" {
		t.Fatalf("overnight = %q", vals.Overnight)
	}
	if vals.Extensions != "" {
		t.Fatalf("extensions = %q", vals.Extensions)
	}
	if vals.SampleRate != 25 {
		t.Fatalf("sample rate = %d, want 25", vals.SampleRate)
	}
}

func TestReadSettingsFormIncomplete(t *testing.T) {
	form := tview.NewForm()
	form.AddInputField("Base", "%date%", 0, nil, nil)
	if _, err := readSettingsForm(form, 2); err == nil {
		t.Fatal("expected incomplete form error")
	}
}

func TestUpdateSettingsShowsSampleRate(t *testing.T) {
	app, err := New(Options{
		Root:       t.TempDir(),
		Settings:   config.Options{Levels: []string{"%date% - %originalname%"}, SampleRate: 25},
		ConfigPath: filepath.Join(t.TempDir(), "config.json"),
		Workers:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	app.updateSettings()
	text := app.settingsView.GetText(false)
	if !strings.Contains(text, "Sample rate") {
		t.Fatalf("settings text missing sample rate: %q", text)
	}
	if !strings.Contains(text, "25") {
		t.Fatalf("settings text missing sample rate value: %q", text)
	}
}
