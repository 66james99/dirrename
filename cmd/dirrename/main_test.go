package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jeham/dirrename/internal/config"
)

func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	return filepath.Join(dir, "config.json")
}

func TestSaveAndListProfileThroughCLI(t *testing.T) {
	cfg := isolate(t)
	if err := run([]string{
		"--config", cfg,
		"--save-profile", "trips",
		"--basepattern", "%date%",
		"--overnight", "4h",
	}); err != nil {
		t.Fatal(err)
	}

	store, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := store.Resolve("trips")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Levels) == 0 || opts.Levels[0] != "%date%" {
		t.Fatalf("levels = %v", opts.Levels)
	}
	if opts.Overnight != 4*time.Hour {
		t.Fatalf("overnight = %v", opts.Overnight)
	}

	if err := run([]string{"--config", cfg, "--list-profiles"}); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunThroughCLI(t *testing.T) {
	cfg := isolate(t)
	root := t.TempDir()
	media := filepath.Join(root, "trip", "day1")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(media, "a.jpg"), []byte("no exif"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{
		"--config", cfg,
		"--basepattern", "%date% - %originalname%",
		"--dry-run", root,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUndoWithoutJournalFails(t *testing.T) {
	cfg := isolate(t)
	if err := run([]string{"--config", cfg, "--undo", t.TempDir()}); err == nil {
		t.Fatal("expected missing journal error")
	}
}

func TestReplaceLevelGrowsSlice(t *testing.T) {
	levels := replaceLevel([]string{"base"}, 3, "third")
	if len(levels) != 4 || levels[3] != "third" || levels[1] != "" {
		t.Fatalf("levels = %v", levels)
	}
}

func TestActiveProfileName(t *testing.T) {
	store := &config.File{DefaultProfile: "family"}
	if got := activeProfileName(store, "explicit"); got != "explicit" {
		t.Fatalf("got %q", got)
	}
	if got := activeProfileName(store, ""); got != "family" {
		t.Fatalf("got %q", got)
	}
}
