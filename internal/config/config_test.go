package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseOvernight(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"", 0, true},
		{"0", 0, true},
		{"4", 4 * time.Hour, true},
		{"4h", 4 * time.Hour, true},
		{"4h30m", 4*time.Hour + 30*time.Minute, true},
		{"24h", 0, false},
		{"-1h", 0, false},
		{"nope", 0, false},
	}
	for _, c := range cases {
		got, err := ParseOvernight(c.in)
		if c.ok && err != nil {
			t.Errorf("ParseOvernight(%q): %v", c.in, err)
			continue
		}
		if !c.ok && err == nil {
			t.Errorf("ParseOvernight(%q): expected error", c.in)
			continue
		}
		if c.ok && got != c.want {
			t.Errorf("ParseOvernight(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSaveLoadProfiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Profiles) != 0 {
		t.Fatal("new config should have no profiles")
	}

	opts := Defaults()
	opts.Levels = []string{"%date%"}
	opts.Overnight = 4 * time.Hour
	opts.StripPrefix = `^\d+\s*`
	if err := f.SetProfile("trips", opts); err != nil {
		t.Fatal(err)
	}
	f.DefaultProfile = "trips"
	if err := f.Save(path); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loaded.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Levels) != 1 || got.Levels[0] != "%date%" {
		t.Fatalf("levels = %v", got.Levels)
	}
	if got.Overnight != 4*time.Hour {
		t.Fatalf("overnight = %v", got.Overnight)
	}
	if got.StripPrefix != `^\d+\s*` {
		t.Fatalf("strip = %q", got.StripPrefix)
	}

	if _, err := loaded.Resolve("missing"); err == nil {
		t.Fatal("expected missing profile error")
	}
}

func TestResolveOffsetsDefaults(t *testing.T) {
	f := &File{Version: 1, Profiles: map[string]Profile{
		"minimal": {},
	}}
	opts, err := f.Resolve("minimal")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Levels) == 0 || opts.Levels[0] == "" {
		t.Fatal("defaults were not applied")
	}
}

func TestValidateRejectsBadSettings(t *testing.T) {
	opts := Defaults()
	opts.Levels = []string{"%date"}
	if err := Validate(opts); err == nil {
		t.Fatal("expected pattern error")
	}
	opts = Defaults()
	opts.Overnight = 25 * time.Hour
	if err := Validate(opts); err == nil {
		t.Fatal("expected overnight error")
	}
	opts = Defaults()
	opts.StripPrefix = "("
	if err := Validate(opts); err == nil {
		t.Fatal("expected strip error")
	}
	if err := Validate(Defaults()); err != nil {
		t.Fatalf("default settings should validate: %v", err)
	}
	badRate := Defaults()
	badRate.SampleRate = 0
	if err := Validate(badRate); err == nil {
		t.Fatal("expected sample rate error")
	}
	badRate = Defaults()
	badRate.SampleRate = 101
	if err := Validate(badRate); err == nil {
		t.Fatal("expected sample rate error")
	}
}

func TestDeleteProfile(t *testing.T) {
	f := &File{Profiles: map[string]Profile{"a": {}, "b": {}}}
	if !f.DeleteProfile("a") {
		t.Fatal("expected deletion")
	}
	if f.DeleteProfile("a") {
		t.Fatal("second deletion should report false")
	}
	if names := f.ProfileNames(); len(names) != 1 || names[0] != "b" {
		t.Fatalf("names = %v", names)
	}
}

func TestConfigPathIsUnderUserConfigDir(t *testing.T) {
	path, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "config.json" || filepath.Base(filepath.Dir(path)) != "dirrename" {
		t.Fatalf("unexpected path %q", path)
	}
	_ = os.Getenv("HOME")
}
