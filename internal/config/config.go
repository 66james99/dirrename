// Package config loads and saves named setting profiles.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jeham/dirrename/internal/media"
	"github.com/jeham/dirrename/internal/naming"
)

const schemaVersion = 1

// Profile is a reusable combination of naming settings.
type Profile struct {
	Levels          []string `json:"levels,omitempty"`
	OvernightOffset string   `json:"overnightOffset,omitempty"`
	StripPrefix     string   `json:"stripPrefix,omitempty"`
	MediaExtensions []string `json:"mediaExtensions,omitempty"`
	SampleRate      int      `json:"sampleRate,omitempty"`
}

// File is the on-disk configuration document.
type File struct {
	Version        int                `json:"version"`
	DefaultProfile string             `json:"defaultProfile,omitempty"`
	Profiles       map[string]Profile `json:"profiles,omitempty"`
}

// Options is a fully resolved configuration.
type Options struct {
	Levels          []string
	Overnight       time.Duration
	StripPrefix     string
	MediaExtensions []string
	SampleRate      int // 1-100 percent; 100 reads every file
}

// Defaults returns the built-in settings.
func Defaults() Options {
	return Options{
		Levels: []string{
			"%dayofmonth% - %originalname%",
			"%monthofyear% - %month% - %year%",
			"%year%",
		},
		Overnight:       0,
		StripPrefix:     "",
		MediaExtensions: media.DefaultExtensions(),
		SampleRate:      10,
	}
}

// RenameDepth returns the number of configured rename levels (the base level
// plus any parent levels). It is also the directory scan depth the tool
// recurses into.
func (o Options) RenameDepth() int {
	depth := 0
	for _, level := range o.Levels {
		if strings.TrimSpace(level) == "" {
			continue
		}
		depth++
	}
	return depth
}

// DefaultPath returns the per-user configuration path.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return "", fmt.Errorf("finding user config directory: %w", err)
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "dirrename", "config.json"), nil
}

// Load reads the configuration at path. A missing file yields an empty
// configuration rather than an error.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &File{Version: schemaVersion, Profiles: map[string]Profile{}}, nil
		}
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if f.Version == 0 {
		f.Version = schemaVersion
	}
	if f.Profiles == nil {
		f.Profiles = map[string]Profile{}
	}
	return &f, nil
}

// Save writes the configuration atomically.
func (f *File) Save(path string) error {
	if f.Version == 0 {
		f.Version = schemaVersion
	}
	if f.Profiles == nil {
		f.Profiles = map[string]Profile{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".dirrename-config-*")
	if err != nil {
		return fmt.Errorf("creating temporary config: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing temporary config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("syncing temporary config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replacing config: %w", err)
	}
	return nil
}

// Resolve builds Options from defaults, the named profile and built-in
// validation. An empty profile name uses DefaultProfile when one is set.
func (f *File) Resolve(profileName string) (Options, error) {
	opts := Defaults()
	if profileName == "" {
		profileName = f.DefaultProfile
	}
	if profileName == "" {
		return opts, nil
	}
	profile, ok := f.Profiles[profileName]
	if !ok {
		return opts, fmt.Errorf("profile %q not found (available: %s)", profileName, strings.Join(f.ProfileNames(), ", "))
	}
	if profile.Levels != nil {
		opts.Levels = append([]string(nil), profile.Levels...)
	}
	if profile.MediaExtensions != nil {
		opts.MediaExtensions = append([]string(nil), profile.MediaExtensions...)
	}
	if profile.StripPrefix != "" {
		opts.StripPrefix = profile.StripPrefix
	}
	if profile.OvernightOffset != "" {
		d, err := ParseOvernight(profile.OvernightOffset)
		if err != nil {
			return opts, fmt.Errorf("profile %q: %w", profileName, err)
		}
		opts.Overnight = d
	}
	if profile.SampleRate != 0 {
		opts.SampleRate = profile.SampleRate
	}
	return opts, Validate(opts)
}

// Validate checks resolved settings.
func Validate(opts Options) error {
	if len(opts.Levels) == 0 || strings.TrimSpace(opts.Levels[0]) == "" {
		return fmt.Errorf("a base pattern is required")
	}
	for i, level := range opts.Levels {
		if strings.TrimSpace(level) == "" {
			continue
		}
		if _, err := naming.Parse(level); err != nil {
			return fmt.Errorf("level %d pattern: %w", i, err)
		}
	}
	if err := naming.ValidateStripPrefix(opts.StripPrefix); err != nil {
		return err
	}
	if opts.Overnight < 0 || opts.Overnight >= 24*time.Hour {
		return fmt.Errorf("overnight offset must be between 0 and 24 hours")
	}
	if _, err := media.NormalizeExtensions(opts.MediaExtensions); err != nil {
		return err
	}
	if opts.SampleRate < 1 || opts.SampleRate > 100 {
		return fmt.Errorf("sample rate must be between 1 and 100 percent")
	}
	return nil
}

// ParseOvernight parses a duration such as 4h, 4h30m, or a bare number of
// hours such as 4.
func ParseOvernight(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	var d time.Duration
	var err error
	if f, floatErr := strconv.ParseFloat(value, 64); floatErr == nil {
		d = time.Duration(f * float64(time.Hour))
	} else {
		d, err = time.ParseDuration(value)
		if err != nil {
			return 0, fmt.Errorf("invalid overnight offset %q (use e.g. 4h)", value)
		}
	}
	if d < 0 || d >= 24*time.Hour {
		return 0, fmt.Errorf("overnight offset must be between 0 and 24 hours")
	}
	return d, nil
}

// FormatOvernight renders a duration for the settings box.
func FormatOvernight(d time.Duration) string {
	if d <= 0 {
		return "0"
	}
	return d.String()
}

// ProfileFromOptions converts resolved settings into a stored profile.
func ProfileFromOptions(opts Options) Profile {
	return Profile{
		Levels:          append([]string(nil), opts.Levels...),
		OvernightOffset: FormatOvernight(opts.Overnight),
		StripPrefix:     opts.StripPrefix,
		MediaExtensions: append([]string(nil), opts.MediaExtensions...),
		SampleRate:      opts.SampleRate,
	}
}

// SetProfile stores a profile and returns the config for chaining.
func (f *File) SetProfile(name string, opts Options) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("profile name is empty")
	}
	if f.Profiles == nil {
		f.Profiles = map[string]Profile{}
	}
	f.Profiles[name] = ProfileFromOptions(opts)
	return nil
}

// DeleteProfile removes a profile.
func (f *File) DeleteProfile(name string) bool {
	if _, ok := f.Profiles[name]; !ok {
		return false
	}
	delete(f.Profiles, name)
	return true
}

// ProfileNames returns sorted profile names.
func (f *File) ProfileNames() []string {
	names := make([]string, 0, len(f.Profiles))
	for name := range f.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
