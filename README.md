# dirrename

`dirrename` is a cross-platform Go terminal application that renames folders
from the EXIF capture dates of the photos and videos they contain. It works in
two phases: first it scans and previews every proposed name, then it applies
the renames only after confirmation. Every apply run writes an undo journal.

```text
 Current names                    Proposed names
 └─ Trip to Rome                  └─ 2023-03 - 2023-04   [SP]
    ├─ day 1                      ├─ 2023-03-07 - day 1  [MD]
    └─ day 2                      └─ 2023-04-02 - day 2
```

## Why

Photo libraries often end up with folders such as `IMG_4821`, `Untitled`, or
`Copy of 2019`. Their contents already carry the useful information: capture
dates. `dirrename` turns that metadata into predictable, sortable directory
names at several tree levels, without touching files.

## Install

Requires Go 1.27.4 or newer.

```sh
go install github.com/jeham/dirrename/cmd/dirrename@latest
```

Or build from a checkout:

```sh
go build -o dirrename ./cmd/dirrename
```

## Quick start

Preview a plan without changing anything:

```sh
dirrename --dry-run ~/Pictures
```

Open the interactive preview:

```sh
dirrename --basepattern "%date% - %originalname%" ~/Pictures
```

Rename the deepest media folders by date and their parents by month and year:

```sh
dirrename \
  --basepattern "%date% - %originalname%" \
  --parent1 "%monthofyear% - %month%" \
  --parent2 "%year%" \
  ~/Pictures
```

Undo the most recent apply run for that root:

```sh
dirrename --undo ~/Pictures
```

## How levels work

Levels are counted from the deepest folder that contains media, not from the
root of the scanned tree:

| Flag         | Applies to                                                        |
| ------------ | ----------------------------------------------------------------- |
| `--basepattern` | folders at the deepest media depth (level 0)                   |
| `--parent1`  | their parents (level 1)                                           |
| `--parent2`  | grandparents (level 2)                                            |
| …            | up to `--parent8` on the command line, or any number in config    |

Only leaves that actually contain media are renamed at level 0. A folder that
has media but also contains deeper media-bearing folders is treated as a
parent. Folders with no media anywhere below them, and the scan root itself,
are shown for context but never renamed.

Because levels are absolute within a scan, one pattern per level is enough even
when branches have different depths. A shallow media leaf that sits above the
deepest level is marked `leaf above base level` and is not renamed.

## Tokens

Patterns are plain text plus tokens written as `%name%`. Use `%%` for a literal
percent sign.

| Token            | Example                | Meaning                              |
| ---------------- | ---------------------- | ------------------------------------ |
| `%year%`         | `2023`                 | Four-digit year                      |
| `%month%`        | `March`                | Full month name                      |
| `%monthshort%`   | `Mar`                  | Short month name                     |
| `%monthofyear%`  | `03`                   | Zero-padded month number             |
| `%dayofmonth%`   | `07`                   | Zero-padded day of month             |
| `%dayofweek%`    | `Tuesday`              | Weekday name                         |
| `%dayofyear%`    | `066`                  | Zero-padded day of the year          |
| `%date%`         | `2023-03-07`           | ISO date                             |
| `%originalname%` | `Trip to Rome`         | Current folder name (after stripping)|
| `%count%`        | `42`                   | Number of media files in the subtree |

Base folders use the **earliest** capture date. Parent folders use the
**earliest–latest** range when a token would otherwise be ambiguous, for
example `03-07`, `Mar-Apr`, or `2022-12 - 2023-02`.

### Stripping old prefixes

`--strip-prefix` takes a Go regular expression that is removed from the start
of a folder name before `%originalname%` is substituted. This is useful for
iterating on already renamed folders:

```sh
dirrename --strip-prefix '^\d{4}-\d{2}-\d{2}\s+-\s+' \
  --basepattern "%date% - %originalname%" ~/Pictures
```

### Overnight offset

Photos taken after midnight often belong to the previous day's event. Set
`--overnight 4h` to count captures before 04:00 as the previous calendar day.
The offset is applied to every date token. A level gets the orange `[ON]`
marker only when the offset actually changes that level's rendered name.

## Markers

Markers appear at the end of the proposed name in the right pane.

| Marker | Colour | Meaning                                                        |
| ------ | ------ | -------------------------------------------------------------- |
| `ON`   | orange | The overnight offset changed this level's name                 |
| `MD`   | orange | This media leaf contains more than one distinct capture date   |
| `SP`   | orange | A token spans values and was rendered as an earliest–latest range |
| `ND`   | orange | Media exists but no usable capture dates; left unchanged       |
| `ALR`  | orange | The current name already looks like the active pattern         |
| `CON`  | red    | Duplicate proposed sibling name or an existing target          |
| `INV`  | red    | The generated name is invalid on this platform                 |

Red markers block phase 2. Select a problematic row and press `X` to exclude
it from the plan; excluded rows are dimmed and never renamed. Warnings do not
block.

Conflicts are checked case-insensitively. A target that currently belongs to a
sibling that is also being renamed is allowed; rename cycles are handled with
temporary names.

## Interactive controls

| Key                | Action                                              |
| ------------------ | --------------------------------------------------- |
| `↑` `↓` / `PgUp` `PgDn` / `Home` `End` | Move the selection; both panes stay aligned |
| `Tab`              | Switch which pane the horizontal keys scroll       |
| `←` `→`            | Scroll the active pane (hold `Shift` for one cell) |
| `E`                | Edit patterns, overnight offset, strip regex, extensions |
| `R`                | Rescan the file system                              |
| `X`                | Exclude or include the selected folder              |
| `S` / `L`          | Save or load a settings profile                     |
| `F9`               | Apply the plan (with confirmation)                  |
| `?`                | Help                                                |
| `Q` / `Ctrl+C`     | Quit                                                |

Both panes start scrolled to the end of the longest name, so the part that
differs is visible first. Scrolling is independent per pane.

## Profiles and configuration

Profiles are stored as JSON in the per-user configuration directory
(`os.UserConfigDir()/dirrename/config.json`; for example
`~/.config/dirrename/config.json` on Linux,
`%AppData%\dirrename\config.json` on Windows, and
`~/Library/Application Support/dirrename/config.json` on macOS).

```sh
dirrename --save-profile family --basepattern "%date% - %originalname%" ~/Pictures
dirrename --profile family ~/Pictures
dirrename --list-profiles
dirrename --config ./dirrename.json --profile family ~/Pictures
```

A profile stores the level patterns, overnight offset, strip-prefix expression,
and media extension list. Command-line flags override the profile. If no
`--profile` is given, `defaultProfile` from the config file is used when set.

Example config:

```json
{
  "version": 1,
  "defaultProfile": "family",
  "profiles": {
    "family": {
      "levels": [
        "%date% - %originalname%",
        "%monthofyear% - %month%",
        "%year%"
      ],
      "overnightOffset": "4h",
      "stripPrefix": "^\\d{4}-\\d{2}-\\d{2}\\s+-\\s+",
      "mediaExtensions": ["jpg", "jpeg", "heic", "mov", "mp4"]
    }
  }
}
```

## CLI reference

```text
dirrename [flags] [root]
```

| Flag              | Description                                                        |
| ----------------- | ------------------------------------------------------------------ |
| `--basepattern`   | Pattern for the deepest media folders                              |
| `--parent1`…`--parent8` | Patterns for higher levels                                   |
| `--overnight`     | Duration such as `4h` or `4h30m`; captures before it count as the previous day |
| `--strip-prefix`  | Regular expression removed before `%originalname%`                 |
| `--extensions`    | Comma-separated media extensions (defaults cover common image and video formats) |
| `--profile`       | Load a saved profile                                               |
| `--save-profile`  | Save the resolved settings under a name and exit                   |
| `--list-profiles` | List saved profiles and exit                                       |
| `--config`        | Use a specific configuration file                                  |
| `--undo`          | Undo the latest apply run for the root                             |
| `--journal`       | Undo a specific journal file (implies `--undo`)                    |
| `--dry-run`       | Scan, print the plan, and exit without the TUI                     |
| `--workers`       | Number of metadata reader goroutines (default: CPU count, capped)  |
| `--verbose`       | Print scan progress in `--dry-run` mode                            |
| `--version`       | Print the version and exit                                         |

Exit status is non-zero when a dry run finds blocking conflicts or when an
operation fails.

## Safety and undo

- Phase 2 uses the metadata cached by phase 1. It never re-reads files.
- A journal is written before the first rename to
  `os.UserCacheDir()/dirrename/journal/`.
- Parent groups are renamed deepest-first; a group switches to temporary names
  when a target is occupied by another member of the same group, which also
  handles case-only renames and name swaps.
- `--undo` restores the latest journal for the root, parents first, and also
  handles swaps. A journal is marked as undone after a successful undo so it
  cannot be replayed; an undo that reported errors can be retried.
- Files are never renamed or modified. Symbolic links are not traversed.
- If a folder has media but no usable EXIF date, it is left unchanged rather
  than guessing from the file name or modification time.

## Metadata support

Capture dates come from
[`imagemeta`](https://github.com/evanoberholster/imagemeta), using
`DateTimeOriginal`, then `CreateDate`, then `ModifyDate`. Formats that the
library cannot decode, files without a date, and dates outside a sane range
(1826–2200) are treated as undated. Undated media still counts toward
`%count%` and toward the media/leaf detection, but it never provides a date.

Only EXIF-style metadata is used. Files are never inspected for filenames or
file-system timestamps.

## Development

```sh
go build ./...
go vet ./...
go test ./...
```

The packages are deliberately layered:

```text
cmd/dirrename   command-line parsing and process wiring
internal/tui    tview/tcell interface
internal/scan   file-system walk and concurrent date reading
internal/media  extension handling and EXIF date extraction
internal/plan   level assignment, rendering, markers, conflicts
internal/rename apply, journal, undo
internal/naming pattern parsing, formatting, validation
internal/config profiles and configuration
internal/model  shared tree and marker types
```

See [docs/architecture.md](docs/architecture.md) for the design and invariants.
