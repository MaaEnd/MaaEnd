# RecoGrid / GridTracker / EssenceGrid Architecture

Essence inventory scanning is composed of three C++ modules that can each be understood on their own, instead of one monolithic engine that owns recognition, tracking, and business flow:

```mermaid
flowchart LR
    P["Pipeline screenshot"] --> E["EssenceGrid business instance"]
    E --> L["InventoryLayout cell location"]
    L --> R["RecoGrid occupancy and color tiles"]
    R --> T["GridTracker cross-frame tracking"]
    T --> E
    E --> C["Pipeline cell click"]
    C --> G["Go OCR and match decision"]
    G --> A["Pipeline lock / discard / skip"]
```

## Module boundaries

| Module | Owns | Does not own |
| --- | --- | --- |
| `RecoGrid` | Project supplied cell rectangles, evaluate occupancy, and generate alignment tiles | Cell location, frame history, scroll order, business quality, clicks |
| `GridTracker` | Adjacent-frame alignment, global row/column indices, deduplication, order, and end confirmation | Image segmentation, template loading, Pipeline routing |
| `EssenceGrid` | Essence quality, lock/discard thumbnails, pending queue, and Maa callbacks | Skill OCR, match rules, actual UI actions |
| Go `essencefilter` | Scan-result routing, detail-read counts, OCR normalization, target combination matching, Lock/Discard/Skip decisions | Grid recognition and button clicks |
| Pipeline | Screenshot timing, clicks, swipes, waits, and post-action verification | Image algorithms and match data structures |

More precise module documentation lives next to the source code:

- [RecoGrid README](../../../../agent/cpp-algo/source/RecoGrid/README.md)
- [GridTracker README](../../../../agent/cpp-algo/source/GridTracker/README.md)
- [EssenceGrid README](../../../../agent/cpp-algo/source/EssenceGridScan/README.md)
- [EssenceFilter Go README](../../../../agent/go-service/essencefilter/README.md)

## RecoGrid: one frame only

Public entry point:

```cpp
recogrid::GridFrame RecognizeGrid(
    const cv::Mat& image,
    const recogrid::GridRecognitionOptions& options,
    const recogrid::GridLayout& detected);
```

Recognition performs these steps:

1. `InventoryLayout` locates cards in the normalized screenshot and supplies the ROI image, rows, columns, and cell rectangles in `GridLayout`;
2. RecoGrid projects the supplied cell rectangles back to screenshot coordinates;
3. evaluate cell occupancy from brightness;
4. generate color tiles including cell gaps for GridTracker alignment.

The old projection detector and per-cell pHash have been removed. EssenceGrid samples the right-hand detail core into an owned `cv::Mat` and compares it with OpenCV L1 distance.

### Main inputs

| Field | Meaning |
| --- | --- |
| `region_.normalized_size_` | Coordinate base; MaaEnd normally uses `1280x720` |
| `region_.roi_` | Grid region |
| `GridLayout` | ROI image, rows, columns, and cell rectangles relative to that ROI |
| occupancy brightness options | Decide whether a cell contains content |

### Main outputs

`GridFrame` contains the row and column counts, diagnostics, alignment tiles, and the `GridCell` list. Each `GridCell` contains its local row and column, current-frame index, screen rectangle, and `occupied`.

RecoGrid does not load item-classification templates or keep sessions. Empty images or invalid grid geometry return an empty `GridFrame`; the caller owns failure and recovery decisions.

## GridTracker: order and end across frames

Public entry point:

```cpp
gridtracker::Result observe(
    const recogrid::GridFrame& frame,
    const gridtracker::Options& options);
```

Each scrolling task holds one `GridTracker`. Call `reset()` when a new task starts.

### Status

| Status | Meaning | Go / Pipeline route |
| --- | --- | --- |
| `Initial` | Top confirmed and first frame placed | Process new cells |
| `Advanced` | Additional positions verified | Process new cells |
| `Stalled` | Frame aligned with no additional positions | Try one short swipe, then fail if still stalled |
| `Complete` | Unique positions match the inventory count | Drain the queue, swipe once more if the count fills the last row, then verify completion |
| `Rejected` | Origin, grid or overlap could not be verified | Scroll back to recover lost overlap |

### Alignment and deduplication

The controller's first cell and card pitch identify the layout. Complete card contours locate rows, and each column is tested for occupancy. A card that reaches the ROI's bottom edge is cut off there and locates no row, so its row is read after it scrolls in; each controller's ROI ends where the list's bottom fade begins. The list only scrolls down: candidate row offsets run from zero to one less than the previous page's rows, capped by the last row the inventory count allows. When the counter admits exactly one row offset, a complete row of matching cores confirms the overlap. With multiple possible offsets, at least two rows and a unique visual match are required. Ambiguous offsets preserve the last accepted state. Only positions consistent with a densely packed inventory of the displayed size enter the coordinate map.

### Completion conditions

Coverage starts at the verified top and continues across overlapping pages. The first frame must show the top of the list: entering the Essence tab switches tabs, which opens the list at its top, so a first frame elsewhere fails without scrolling back. The adapter records each position when a configured filter excludes it or when its selection is confirmed and detail processing returns successfully. Once the positions match the count, it checks the count, current page and resolved count again. Empty slots in the last row prove the end. When the count fills the last row, `EssenceGridSwipeBottomCheck` swipes once more; the first row may move at most a quarter row with every icon and slot unchanged, otherwise the scan fails with `bottom_moved`. An inventory that fits on one screen can finish without scrolling.

The vault report and Target mode use the same read-only scan. After entering the Essence tab, the scanner reads locked Flawless Essences from the start and records exact matches for five- and six-star weapons. Unlocked Essences are passed without being opened. Sorted by quality in descending order, the vault lists three groups: Essences with the wishlist badge, equipped Essences, then the rest. Inside each group the locked ones come first, while discarded and unmarked ones are not ordered. So once the last three full rows seen carry no lock, no equipped mark and no wishlist badge, no locked Essence follows and the scan ends there; otherwise it runs to the end of the list. Selecting another cell on the same page uses the existing grid coordinates. Swipes wait for the grid to settle and cell clicks wait for the detail icon to settle.

Custom filtering dispatches cells according to the user’s settings. After custom filtering, “Rescan essence inventory before farming” refreshes the current account’s stock from the marks observed in the vault.

## EssenceGrid: the essence business instance

`main.cpp` creates one `EssenceGrid` and registers all of these through `trans_arg`:

- `EssenceGridAdvanceRecognition`;
- `EssenceGridPendingRecognition`;
- `EssenceGridDetailRecognition`;
- `EssenceGridResetAction`.

The instance holds the tracker, task id, merged configuration, thumbnail templates, current page queue, and pending cell. A change of task id resets the tracker and the queue; running `EssenceGridResetAction` from Pipeline clears the same tracking state immediately so the next `EssenceGridAdvanceRecognition` scans from scratch, while loaded templates and configuration stay cached.

### `EssenceGridAdvance.attach`

| Field | Purpose |
| --- | --- |
| `roi`, `normalized_size`, `first_cell`, `row_pitch` | Locate cards |
| `preview_core`, `preview_quality` | Large core icon and rarity stripe in the detail panel |
| `thumb_lock_template_paths` | Recognize locked thumbnails |
| `thumb_discard_template_path` | Recognize discarded thumbnails |
| `flawless_essence` / `pure_essence` | Quality filter |
| `skip_thumb_lock` / `skip_thumb_discard` | Thumbnail state filter |

MaaFramework first dictionary-merges base resources, task options, and controller resources; C++ then reads the final `attach` through `MaaContextGetNodeData`. Do not mirror these fields in Go.

### Queue construction

EssenceGrid processes only tracker `new_cells`:

1. sample the color at the bottom of the cell to judge Flawless/Pure quality;
2. match lock/discard thumbnails in the lower-left cell region;
3. apply the quality and skip options;
4. enqueue accepted cells;
5. Pipeline clicks the target center. The scanner compares the large detail icon before and after the click. Go compares two complete reads by ordered affixes, levels and the panel tier when available. Only equal reads trigger one more click at the same coordinate. Equal items count separately. Marking uses the final read.

### Shared cell recognition

`EssenceGridScan/InventoryCell.cpp` reads the quality stripe, lock and discard marks, and corner badges. Warehouse reports use the original badge regions to decide when to stop. Duplicate cleanup uses a separate queue, a smaller equipment template and a wider search around selection borders. Each task tracks its own scroll position and pending coordinates.

Configure CMake with `-DMAAEND_BUILD_RECOGRID_TESTS=ON`, build `recogrid-regression-tests` and run `ctest -C RelWithDebInfo -R recogrid-regression --output-on-failure` in the build directory. From the repository root, run `git submodule update --init -- tests/MaaEndTestset` to fetch the Win32 Official CN essence screenshots pinned by this commit.

## Go and Pipeline

C++ returns the cell, tracking status, and coverage result; the existing `EssenceFilterReadLockStateAction` selects the next Pipeline node. `EssenceGridPendingRecognition` only supplies the click center and samples the core before clicking, while `EssenceGridDetailRecognition` only reads the resulting tier and core change. Neither switches responsibilities by node name. Pipeline's `EssenceGridClickPending.max_hit` preserves the two-click limit per cell. Go clears it when dispatching a new cell and counts completed detail reads for the identical-detail reclick rule.

After Pipeline clicks a cell, OCR nodes read the three skills and their levels. The Go function `decideSkillMark` chooses the mark to apply.

- target matched: go to `EssenceFilterLockItem`;
- no match and discarding enabled: go to `EssenceFilterDiscardItem`;
- otherwise: return to `EssenceGridAdvance`.

Pipeline owns the actual button recognition, clicking, and `EssenceFilterCheckLocked` / `EssenceFilterCheckDiscarded` verification. Go must not route directly to a post-action check node, because doing so skips the operation.

### Essence Duplicate Cleanup

Essence Duplicate Cleanup shares tab and mark recognition with the original filter. It handles clicks, confirmation and errors independently.

To follow a cell observation through the Go decision and mark confirmation, see the [Essence Duplicate Cleanup workflow and module guide](../tasks/essence-reserve-maintain.md).

Essences are grouped by their three stats. Selection is weapon-independent. A combination remains eligible even when no current weapon matches it.

“Essences to keep per stat combination” (N) sets how many unequipped gold essences to keep. Enter a positive integer. The default is 1, including when the field is blank. Groups with fewer than N candidates keep all of them. Equipped and non-gold essences stay unchanged and do not use any slots.

Enter a global group number (1–840) in the starting group field. Leave it blank to start at group 1. Entering `815` includes group 815 and counts progress from 0/26 to 26/26. The log field `group` and replay flag `--group` retain global numbers.

The filter dialog uses a separate [FilterSelection.cpp](../../../../agent/cpp-algo/source/EssenceReserve/FilterSelection.cpp). Go supplies the slot, check type and full option name. On one frame, C++ verifies the dialog and category heading, computes the visible area and checks the unique target and checkmark position. It returns the target box and verification result. Pipeline handles scrolling, clicks, waits and count OCR. Go parses the count and decides whether to skip an empty group or begin inventory. Dialog recognition leaves the grid queue untouched.

In inventory, `EssenceReserveNextCombination` configures the first pending slot and routes directly to `EssenceReserveOpenFilter`. Intermediate empty groups stay in the dialog. All three slots share `EssenceReserveFilterScroll`, `EssenceReserveFilterClear`, `EssenceReserveFilterSelect` and `EssenceReserveFilterConfirm`. Go uses `FilterConfirmed` to find the first unconfirmed slot and updates the options, swipe endpoint and next node. C++ matches only that slot’s heading in `__EssenceReserveFilterHeadingOCR`.

All three names and the first two levels use the recognition definitions in [CheckItem.json](../../../../assets/resource/pipeline/EssenceFilter/CheckItem.json). Cleanup sets their threshold to 0.5 in its own task context and keeps a separate third-level crop at `y=330`. The original filter keeps its threshold of 0.3 and its third-level crop at `y=329`.

`EssenceReserveStepAction` forwards fixed events from eight nodes using [reserveSteps](../../../../agent/go-service/essencefilter/reserve_actions.go). For `EssenceReserveFilterConfirm`, it checks the `slot` and `selection` returned by C++. Once all three slots are confirmed, `EssenceReserveCheckFilterCount` reads the count and passes it to `EssenceReserveCountAction` for parsing.

1. **Recognition**. A single screen fits up to 9 columns and 5 rows. The tracker only initializes when the occupied cell count matches the filter count for these groups. Empty and incomplete frames cannot fix the grid dimensions or trigger scrolling. `EssenceReserveGridAdvanceRecognition` reports coordinates, quality, equipment and thumbnail marks, cumulative count and end of list. `remaining_eligible` counts unequipped gold essences queued after the current cell on this page. Detail OCR reads skills and levels. Both buttons on the right establish the actual mark.
2. **Decisions**. `reserve_order.go` orders each category from left to right, then top to bottom. Abilities vary first. Attributes change every 5 groups and series skills every 60 groups. `reserve.State.Apply` compares the filter count, tracked count and number of inventoried cells. Equipped and non-gold essences only contribute to counts. If at least N eligible items follow on this page, the task immediately marks the current unequipped gold 1/1/1 for discard. On a single page, previously confirmed upgraded candidates also count toward this threshold. A single page of 1/1/1 candidates retains the last N. The task ranks remaining candidates by cumulative upgrade cost, highest first. Ties favor locked items, then row and column order. If an item would still qualify even if every subsequent candidate ranked higher, the task locks it while its detail is open. At the end of inventory, `Select` in `reserve/select.go` builds the keep and discard plan. Rescans locate pending items by skills, levels, marks and copy counts without ranking again.
3. **Actions**. The task checks sorting on the essence tab. It resets the filter for the first group of this run and then updates only changed options, verifying the old selection, cleared category and new selection. Empty groups keep the dialog open unless the group is the last one. Nonempty groups save the selection and stay in the results list. Lock and discard are mutually exclusive. Pipeline clicks the desired button once and verifies both states. During inventory it must also confirm the updated thumbnail at the same position before continuing. A timeout stops the run. After a single-page inventory, the task revisits cells that need locking in their original list order, then visits remaining surplus items. `EssenceReserveGridAdvanceRecognition` checks the row, column and scan epoch in `revisit` against the current frame. Detail recognition verifies the skills, levels and mark before any action. A position or state change triggers a fresh search within the same list. For multiple pages the scrollbar confirms the return to the top. The task marks all surplus unequipped gold essences for discard, even if upgraded. It never dismantles items. The next group starts only after all marks are confirmed.

### Offline replay for developers

At the start of each group, the client and service log show the completed and total group counts and all three current options. Confirmed empty groups count toward progress. The task writes structured events to `debug/go-service.log` in the MaaEnd user data directory. Normal log cleanup removes them. Export the log before cleanup to keep a recording. From `agent/go-service`, run the following commands with your own paths and `RUN_ID`. For a split MXU export, pass all ZIP files from the same export together.

```shell
go run -mod=readonly ./cmd/essence-reserve-replay --latest success go-service.log
go run -mod=readonly ./cmd/essence-reserve-replay --latest failed --group 7 export.zip
go run -mod=readonly ./cmd/essence-reserve-replay --run RUN_ID export-part001.zip export-part002.zip
```

`--latest failed` includes failed and interrupted runs. Use `--latest interrupted` for interruptions only. With no selector, the tool reads the last run in log order. The one-based `--group` flag expands the observations, decisions and action feedback for that group while validating the entire run.

Replay supports only the current rule version, 8. If `rule_version` is missing or differs in the selected run’s `ready` event, the command reports the recorded and expected versions and stops. Replay restores `start_group` and `keep_count`, verifies each entry in `winners` by level, score and inventory position, and checks single-page revisit coordinates. Each mark records its score and quota in `decision.basis`, along with the remaining candidate count for early actions or the lowest winning score for planned actions. Replay runs without launching the game or rerunning image recognition.

Locate events by `run_id`, `group`, `epoch` and `seq`. For recognition issues, compare `raw_skills` and `raw_levels` with the normalized values. For decision differences, compare the original and recomputed actions and reasons. For action issues, check whether `action_sent` was followed by `mark_confirmed` and then `thumbnail_updated` or `thumbnail_wait_expired`. Diverging actions, sequence gaps and missing terminal events report the last verified position. Older logs without structured events cannot be replayed.

## Controller differences

The base resource defines Win32 geometry. `resource_adb` and other controller resources should override only the ROIs, templates, and swipe parameters that actually differ.

Lock and discard buttons need separate ROIs. A Pipeline `Click` uses the box returned by template matching; one broad ROI can let a similar template select the neighboring button.

## Troubleshooting

| Symptom | First owner to inspect |
| --- | --- |
| Wrong rows, columns, or cell rectangles | InventoryLayout ROI, first cell, pitch, and contour location |
| Accumulated row misalignment, duplicates, or early finish | GridTracker offset, support, match ratio, and status |
| Wrong quality or lock/discard thumbnail state | EssenceGrid HSV and thumbnail templates |
| Unexpected skill match | Go OCR normalization, data, and match options |
| Wrong or unconfirmed lock/discard click | Pipeline template, ROI, waits, and next order |

## Build

The three modules are ultimately composed by the production `cpp-algo`:

```powershell
cmake --build agent\cpp-algo\build --config RelWithDebInfo --target cpp-algo
```

In CMake, `recogrid` and `grid-tracker` are independent static libraries; `EssenceGrid` is compiled into `cpp-algo`.
