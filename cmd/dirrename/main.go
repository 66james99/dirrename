// Command dirrename renames directories from their media capture dates.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jeham/dirrename/internal/config"
	"github.com/jeham/dirrename/internal/media"
	"github.com/jeham/dirrename/internal/plan"
	"github.com/jeham/dirrename/internal/rename"
	"github.com/jeham/dirrename/internal/scan"
	"github.com/jeham/dirrename/internal/tui"
)

const version = "0.1.0"

const maxParentFlags = 8

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dirrename:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("dirrename", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var parentFlags [maxParentFlags]string
	basePattern := fs.String("basepattern", "", "pattern for the deepest media folders")
	fs.StringVar(&parentFlags[0], "parent1", "", "pattern for the first parent level")
	fs.StringVar(&parentFlags[1], "parent2", "", "pattern for the second parent level")
	fs.StringVar(&parentFlags[2], "parent3", "", "pattern for the third parent level")
	fs.StringVar(&parentFlags[3], "parent4", "", "pattern for the fourth parent level")
	fs.StringVar(&parentFlags[4], "parent5", "", "pattern for the fifth parent level")
	fs.StringVar(&parentFlags[5], "parent6", "", "pattern for the sixth parent level")
	fs.StringVar(&parentFlags[6], "parent7", "", "pattern for the seventh parent level")
	fs.StringVar(&parentFlags[7], "parent8", "", "pattern for the eighth parent level")
	overnight := fs.String("overnight", "", "treat captures before this time (e.g. 4h) as the previous day")
	stripPrefix := fs.String("strip-prefix", "", "regular expression removed from names before %originalname%")
	extensions := fs.String("extensions", "", "comma-separated media extensions (empty = defaults)")
	sampleRate := fs.Int("sample-rate", 0, "media sampling rate percent (1-100; 100 reads every file)")
	profile := fs.String("profile", "", "load a saved profile")
	saveProfile := fs.String("save-profile", "", "save the resolved settings as a profile and exit")
	listProfiles := fs.Bool("list-profiles", false, "list saved profiles and exit")
	configPathFlag := fs.String("config", "", "configuration file (default: user config directory)")
	undo := fs.Bool("undo", false, "undo the most recent apply run for the root")
	journalFlag := fs.String("journal", "", "journal file to undo (implies --undo)")
	dryRun := fs.Bool("dry-run", false, "scan and print the plan without starting the TUI")
	workers := fs.Int("workers", 0, "number of metadata reader workers (0 = automatic)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	verbose := fs.Bool("verbose", false, "print progress during a non-interactive scan")

	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), `dirrename %s - rename folders from photo and video capture dates

Usage:
  dirrename [flags] [root]

The tool scans root (default "."), shows the current and proposed names, and
renames only after you confirm. Run with --dry-run to print the plan instead.

Flags:
`, version)
		fs.PrintDefaults()
		fmt.Fprintf(fs.Output(), "%s", `
Patterns:
  %year% %month% %monthshort% %monthofyear% %dayofmonth% %dayofweek%
  %dayofyear% %date% %originalname% %count%

Examples:
  dirrename --basepattern "%date% - %originalname%" ~/Pictures
  dirrename --basepattern "%dayofmonth%%monthofyear%" \
            --parent1 "%monthofyear% - %month%" --parent2 "%year%" ~/Pictures
  dirrename --profile family --overnight 4h ~/Pictures
`)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Printf("dirrename %s\n", version)
		return nil
	}

	root := "."
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("expected at most one root directory, got %d arguments", fs.NArg())
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolving root: %w", err)
	}
	absRoot = filepath.Clean(absRoot)

	configPath := *configPathFlag
	if configPath == "" {
		configPath, err = config.DefaultPath()
		if err != nil {
			return err
		}
	}

	if *undo || *journalFlag != "" {
		path := *journalFlag
		if path == "" {
			path, err = rename.LatestJournalFor(absRoot)
			if err != nil {
				return err
			}
		}
		res, err := rename.Undo(path)
		if err != nil {
			return err
		}
		printUndo(res)
		if len(res.Errors) > 0 {
			return fmt.Errorf("%d undo steps failed", len(res.Errors))
		}
		return nil
	}

	store, err := config.Load(configPath)
	if err != nil {
		return err
	}

	if *listProfiles {
		names := store.ProfileNames()
		if len(names) == 0 {
			fmt.Fprintln(os.Stderr, "no profiles saved")
			return nil
		}
		for _, name := range names {
			if name == store.DefaultProfile {
				fmt.Printf("%s (default)\n", name)
				continue
			}
			fmt.Println(name)
		}
		return nil
	}

	opts, err := store.Resolve(*profile)
	if err != nil {
		return err
	}

	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	if set["basepattern"] {
		opts = *applyBasePattern(&opts, set, *basePattern)
	}
	for i := 0; i < maxParentFlags; i++ {
		name := fmt.Sprintf("parent%d", i+1)
		if set[name] {
			opts.Levels = replaceLevel(opts.Levels, i+1, parentFlags[i])
		}
	}
	if set["overnight"] {
		d, err := config.ParseOvernight(*overnight)
		if err != nil {
			return err
		}
		opts.Overnight = d
	}
	if set["strip-prefix"] {
		opts.StripPrefix = *stripPrefix
	}
	if set["extensions"] {
		exts, err := media.NormalizeExtensions(splitList(*extensions))
		if err != nil {
			return err
		}
		opts.MediaExtensions = exts
	}
	if set["sample-rate"] {
		if *sampleRate < 1 || *sampleRate > 100 {
			return fmt.Errorf("sample rate must be between 1 and 100 percent")
		}
		opts.SampleRate = *sampleRate
	}
	if err := config.Validate(opts); err != nil {
		return err
	}

	if *saveProfile != "" {
		if err := store.SetProfile(*saveProfile, opts); err != nil {
			return err
		}
		if err := store.Save(configPath); err != nil {
			return err
		}
		fmt.Printf("saved profile %q to %s\n", *saveProfile, configPath)
		return nil
	}

	if *undo || *journalFlag != "" {
		path := *journalFlag
		if path == "" {
			path, err = rename.LatestJournalFor(absRoot)
			if err != nil {
				return err
			}
		}
		res, err := rename.Undo(path)
		if err != nil {
			return err
		}
		printUndo(res)
		if len(res.Errors) > 0 {
			return fmt.Errorf("%d undo steps failed", len(res.Errors))
		}
		return nil
	}

	if *dryRun {
		return runDry(absRoot, opts, *workers, *verbose)
	}

	app, err := tui.New(tui.Options{
		Root:        absRoot,
		Settings:    opts,
		ConfigPath:  configPath,
		ProfileName: activeProfileName(store, *profile),
		Workers:     *workers,
	})
	if err != nil {
		return err
	}
	return app.Run()
}

func activeProfileName(store *config.File, explicit string) string {
	if explicit != "" {
		return explicit
	}
	return store.DefaultProfile
}

// applyBasePattern replaces the base pattern level and clears higher parent
// levels that were not explicitly provided, so unconfigured levels resolve to
// empty patterns instead of falling back to defaults. An empty pattern means
// "not configured" and is skipped by the planner.
func applyBasePattern(opts *config.Options, set map[string]bool, basePattern string) *config.Options {
	if !set["basepattern"] {
		return opts
	}
	opts.Levels = replaceLevel(opts.Levels, 0, basePattern)
	for i := 1; i < len(opts.Levels); i++ {
		if !set[fmt.Sprintf("parent%d", i)] {
			opts.Levels[i] = ""
		}
	}
	return opts
}

func replaceLevel(levels []string, index int, value string) []string {
	for len(levels) <= index {
		levels = append(levels, "")
	}
	levels[index] = value
	return levels
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
}

func runDry(root string, opts config.Options, workers int, verbose bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var last time.Time
	res, err := scan.Scan(ctx, scan.Options{
		Root:         root,
		Extensions:   opts.MediaExtensions,
		Workers:      workers,
		SampleRate:   opts.SampleRate,
		MaxScanDepth: opts.RenameDepth(),
	}, func(p scan.Progress) {
		if !verbose || time.Since(last) < 100*time.Millisecond {
			return
		}
		last = time.Now()
		fmt.Fprintf(os.Stderr, "\rscanning: %d/%d files (%d dated)", p.Files, p.TotalFiles, p.Dated)
	})
	if err != nil {
		return err
	}
	if verbose {
		fmt.Fprintln(os.Stderr)
	}

	pl, err := plan.Build(res.Tree, plan.Options{
		Levels:      opts.Levels,
		Overnight:   opts.Overnight,
		StripPrefix: opts.StripPrefix,
	}, nil)
	if err != nil {
		return err
	}

	printPlan(pl)
	if pl.Stats.Errors > 0 {
		return fmt.Errorf("plan has %d blocking errors; nothing was renamed", pl.Stats.Errors)
	}
	return nil
}

func printPlan(pl *plan.Plan) {
	fmt.Printf("%d folders, %d media files, %d dated\n\n", pl.Stats.Dirs, pl.Stats.Media, pl.Stats.Dated)
	for _, n := range pl.Tree.Nodes {
		if n.Parent == nil {
			continue
		}
		indent := strings.Repeat("  ", n.Depth-1)
		name := n.Name
		if n.WillRename && !n.Excluded && n.NewName != "" {
			name += "  ->  " + n.NewName
		}
		codes := n.MarkerCodes()
		suffix := ""
		if len(codes) > 0 {
			suffix = " [" + strings.Join(codes, "][") + "]"
		}
		if n.Status != "" && !n.WillRename {
			suffix += "  (" + n.Status + ")"
		}
		if n.Excluded {
			suffix += "  (excluded)"
		}
		fmt.Printf("%s%s%s\n", indent, name, suffix)
	}
	fmt.Printf("\n%d renames, %d warnings, %d errors\n",
		pl.Stats.Renames, pl.Stats.Warnings, pl.Stats.Errors)
}

func printUndo(res *rename.UndoResult) {
	if res.AlreadyUndone {
		fmt.Println("journal was already undone; nothing to do")
		return
	}
	fmt.Printf("restored %d of %d folders (%d skipped)\n", res.Restored, res.Total, res.Skipped)
	for _, msg := range res.Errors {
		fmt.Fprintln(os.Stderr, "  "+msg)
	}
	if res.JournalPath != "" {
		fmt.Println("journal:", res.JournalPath)
	}
}
