# Architecture

`dirrename` is a two-phase rename planner. Phase 1 scans a directory tree and
caches capture metadata. Phase 2 applies a plan built from that cache. The same
packages are used by the terminal UI and by `--dry-run`, so previews and real
runs cannot disagree.

## Package layout

```text
cmd/dirrename
  Flag parsing, profile resolution, dry-run output, undo entry point.

internal/model
  DirNode, Tree, Marker, severity and marker helpers. No I/O.

internal/media
  Media extension normalization and EXIF capture-date extraction.

internal/scan
  WalkDir-based traversal, symlink skipping, worker pool, Progress reporting.

internal/naming
  Pattern parser and renderer, date-aware ranges, shape regexp, strip-prefix,
  cross-platform name/path validation.

internal/plan
  Aggregation, absolute level assignment, token rendering, markers, conflict
  detection, statistics, exclusion handling.

internal/rename
  Deepest-first apply with temporary-name cycles, journal persistence, undo.

internal/config
  JSON profiles, defaults, overnight parsing, atomic save, validation.

internal/tui
  tview application, synchronized panes, settings/profile/help modals,
  scan progress, apply confirmation and result summary.
```

Dependencies point downward. `model` has no dependencies, `naming` depends only
on the standard library, `plan` depends on `model` and `naming`, and the TUI
depends on the orchestration packages. `cmd` is the only package that knows
about all of them.

## Data model

A scan produces one `model.DirNode` per directory:

- `Path`, `Name`, `Depth`, `Parent`, `Children` describe the tree.
- `Captures` holds the raw dates of media directly in that directory.
- `MediaCount` and `UndatedCount` count direct media.
- `AllCaptures`, `AllRawCaptures`, `AllMediaCount`, and `AllUndated` are
  aggregated over the subtree by the planner.
- `Level`, `Pattern`, `NewName`, `WillRename`, `Excluded`, `Markers`, and
  `Status` are plan output.

`Tree.Nodes` is a pre-order slice so the TUI can render rows without recursive
state. `Plan.Build` is a pure recomputation over the cached tree; it is called
again after pattern edits, exclusion toggles, and profile loads.

## Scan phase

1. Resolve and validate the root.
2. Walk the tree with `filepath.WalkDir`, skipping symbolic links and any
   directory whose parent was skipped.
3. Collect media paths whose extension is in the configured set.
4. Read dates with a worker pool. `Options.DateReader` is injectable so tests
   do not need real EXIF files.
5. Sort captures per directory and compute `IsLeaf` and `MaxDepth`.
6. Report throttled progress to the TUI.

Media date extraction calls `imagemeta.Decode` and `Exif.SelectedDate()`, which
tries `DateTimeOriginal`, then `CreateDate`, then `ModifyDate`. The result is
normalized to UTC wall-clock time. UTC is used only as a container for zone-less
EXIF values: it avoids daylight-saving jumps during date arithmetic and keeps
rendering deterministic.

Decode failures, missing dates, and years outside 1826–2200 are treated as
"undated". They are not fatal. Undated files still increment media counts, so a
directory with undated media is still a media leaf, but it cannot supply a date
token. If a pattern needs a date and none exists, the directory is left
unchanged and marked `ND`.

## Level model

The planner assigns each media-bearing directory an absolute level:

```text
level = maxDepth - depth
```

`maxDepth` is the depth of the deepest media leaf in the scan. Therefore:

- level 0 is always the deepest media layer;
- level 1 is its parent;
- and so on, independent of which branch a folder is in.

Only media leaves at level 0 use `--basepattern`. Levels above 0 use
`--parentN` and are only eligible when the node is **not** a media leaf. A node
is a media leaf when it contains media and no descendant contains media. This
prevents a parent that also has loose photos from being renamed as a leaf.

The root of the scan is never renamed. Leaves above level 0 are reported but not
renamed, because the deepest branch defines the naming scheme. This rule keeps
one pattern per level meaningful across uneven trees.

## Aggregation and rendering

`aggregate` walks the tree bottom-up and combines direct captures with child
aggregates. Effective times are computed by applying the overnight offset:

```text
if secondsSinceMidnight < offset { date -= 1 day }
```

Raw and effective times are both retained. Raw times are only used to decide
whether the offset changed a level's rendered name, which controls the `ON`
marker.

Leaf patterns render in `ModeEarliest`; parent patterns render in `ModeRange`.
In range mode each date token checks whether all values share its key. If they
do, the single value is emitted. If not, a date-aware range is emitted:

- year: `2022-2023`
- month number in one year: `03-07`
- month number across years: `2022-12 - 2023-02`
- month name in one year: `March-July`
- full date: `2023-03-07 - 2023-07-02`

`%originalname%` and `%count%` never require dates. A pattern that only uses
`%originalname%` is not treated as a structured pattern, so it does not trigger
the `ALR` shape warning for every folder.

## Markers

Markers are attached to the node whose rendered output caused them. They are
not propagated to parents or children.

| Code  | Severity | Rule |
| ----- | -------- | ---- |
| `ON`  | warning  | Effective render differs from raw render at this node |
| `MD`  | warning  | Media leaf with more than one distinct calendar date |
| `SP`  | warning  | At least one token was rendered as a range |
| `ND`  | warning  | A date token was needed but no usable dates exist |
| `ALR` | warning  | stripPrefix matched, or the current name matches the pattern shape |
| `CON` | error    | Sibling collision or target already exists |
| `INV` | error    | Name or full path fails validation |

Excluded nodes clear all markers and render dimmed. Warnings never block phase
2; errors do.

## Conflict detection

For every parent, the planner builds the final sibling name set using the
proposed name for renaming children and the current name for everything else.
Case-insensitive duplicates mark each renaming member `CON`.

The planner then checks the file system with `os.Lstat` for each target. A
target is allowed when it is:

- the node's own current path (a no-op or case-only rename), or
- the current path of a sibling that will also be renamed (the name is freed).

Everything else is `CON`. This is only a preview check; `rename.Apply` repeats
the checks immediately before touching the file system to close the race
window as far as practical.

## Apply and undo

The journal is written before the first rename. Each entry stores:

- `From`: the original absolute path;
- `To`: the **original parent path** plus the new name;
- `Depth`: the original depth.

Storing the original parent is deliberate. Apply runs deepest-first: a child is
renamed while its parent still has its original path, then the parent is
renamed. The child's final on-disk location therefore includes the renamed
ancestor, but undo can still find it after restoring the ancestor by walking
the journal top-down.

Groups are keyed by original parent. Groups are sorted by depth descending. If
any target in a group is occupied by another member of the group (a swap or a
case-only rename on a case-insensitive file system), the whole group is moved
to unique temporary names first and then to its final names. A failed final
rename is rolled back to the temporary name and reported; apply never silently
leaves a folder at an unexpected path without recording the error.

Undo groups entries by original parent and depth and restores shallower groups
first. Within a group:

1. If the current path is missing and the original exists, the entry was
   already restored: skip it.
2. If both paths exist and the original path is claimed by another entry's
   current path, it is a cycle: use temporary names.
3. If both exist without a cycle, refuse to touch the entry and report it.
4. Otherwise rename current back to original.

The journal is marked `undone` when undo completes without errors, so a
successful undo cannot be replayed; an undo that reported errors can be retried.

## TUI

The TUI is built on `tview` and `tcell`. The main layout is a vertical `Flex`:

1. a settings box showing patterns, offset, strip regex, and key hints;
2. a horizontal `Flex` with two custom `Pane` primitives;
3. a two-line status box with plan statistics and selected-node detail.

`Pane` embeds `tview.Box`, draws its own border through
`DrawForSubclass`, and renders text with `tcell.Screen.SetContent`. The two
panes share selection and vertical offset through a `sharedView`. Each pane
keeps its own horizontal offset. When rows are replaced, each pane enables
auto-scroll-to-end so the differentiating suffix is visible first; manual
scrolling disables auto-scroll until the next replan.

All scan and apply work runs in goroutines. Results return to the event loop
through `Application.QueueUpdateDraw`. A scan generation counter prevents late
results from a cancelled scan from replacing a newer one. Modals cover the main
layout through `tview.Pages`; `Esc` closes them.

## Configuration

`config.File` is the JSON document. `Resolve` starts from built-in defaults,
applies a named profile, then validates. The CLI applies only flags the user
actually set (`flag.Visit`), so an empty flag does not erase a profile value.
Saving writes a temporary file in the same directory, syncs it, and renames it
into place.

The config schema is versioned. Unknown fields are ignored by
`encoding/json`, which makes forward-compatible additions straightforward.

## Testing strategy

- `internal/naming`: parser errors, earliest and range rendering, cross-year
  ranges, missing dates, strip-prefix, shape matching, validation.
- `internal/config`: overnight parsing, profile round-trip, defaults,
  validation, atomic save path.
- `internal/scan`: tree construction, extension filtering, status counting,
  file-root rejection, cancellation.
- `internal/plan`: level assignment, markers, overnight scoping, missing dates,
  collisions, exclusions, existing targets.
- `internal/rename`: apply/undo across nested parents, name swaps, failed
  targets, journal lookup.
- `internal/tui`: pane clipping and end-of-name auto-scroll, shared selection,
  and an application start/quit smoke test on a simulation screen.

Tests that write journals redirect `XDG_CACHE_HOME`, `LOCALAPPDATA`, `HOME`, and
`USERPROFILE` to a temporary directory. Scan tests inject `DateReader`, so they
do not require real media files.

## Extension points

- Add a token by updating `knownTokens`, `tokenShape`, `resolveToken`,
  `rangeValue`, and `TokenDocs`.
- Add a date source by implementing another `scan.Options.DateReader` and
  wiring it through `media`.
- Add a marker by extending `model` constants and the planner; the TUI reads
  codes generically.
- Add a non-terminal front end by calling `scan.Scan`, `plan.Build`, and
  `rename.Apply` directly, as `--dry-run` does.
