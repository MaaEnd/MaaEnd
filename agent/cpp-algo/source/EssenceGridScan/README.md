# EssenceGrid

`EssenceGridScan/EssenceGrid` is the Essence inventory adapter built on
RecoGrid and GridTracker. It converts Maa screenshots and merged Pipeline
`attach` data into one stateful inventory-scanning instance.

## Ownership

One `EssenceGrid` is created in `main.cpp`. The same instance is passed through
`trans_arg` to the registered custom recognitions and action:

- `EssenceGridAdvanceRecognition` scans or consumes the current queue and returns the selected cell, tracking status, and coverage result;
- `EssenceGridPendingRecognition` supplies the pending cell's center and samples the detail core before the first click;
- `EssenceGridDetailRecognition` reads the detail tier and compares the core after the click;
- `EssenceGridResetAction` clears the tracking state, so the next advance starts
  a fresh scan. Loaded templates and configuration stay cached.

The instance owns:

- one `gridtracker::GridTracker`;
- the current task id and merged configuration;
- loaded lock/discard thumbnail templates;
- the latest scan result;
- the current page's Essence cells, dispatch queue, queue cursor, and pending
  cell.

The instance also records the starting inventory count and the global coordinates resolved by filtering or by successful item processing.

## Pipeline attach

`EssenceGridAdvance.attach` is parsed from `MaaContextGetNodeData`, after
MaaFramework has merged task and controller overrides.

| Field | Owner |
| --- | --- |
| `roi`, `normalized_size`, `first_cell`, `row_pitch` | Controller-specific layout |
| `preview_core`, `preview_quality` | Large core icon and rarity stripe in the right-hand detail panel |
| `thumb_lock_template_paths`, `thumb_discard_template_path` | Essence thumbnail state |
| `flawless_essence`, `pure_essence` | Essence quality filter |
| `skip_thumb_lock`, `skip_thumb_discard` | Essence dispatch filter |

Controller resources should override only geometry, templates, and swipe
coordinates that genuinely differ from the base resource.

`roi` ends where the bottom fade of the list begins, so every complete card inside it is fully lit.

`ThumbEquipped.png` and `ThumbWishlist.png` are loaded from the folder of `thumb_discard_template_path`.

## Frame processing

1. Read the displayed inventory count. Locate complete cards at the configured pitch and pass their grid to RecoGrid for occupancy and features. A card that reaches the bottom edge of `roi` is cut off there, so its row is left for the next frame.
2. GridTracker aligns it and returns `new_cells`.
3. EssenceGrid samples the bottom strip for gold/purple quality and the
   lower-left cell area for lock/discard thumbnails.
4. Direct callers receive cells passing the configured quality and thumbnail
   filters. A warehouse report reads the locked cells and passes the unlocked ones without opening them. `selected_for_filter` preserves the user's marking policy.
5. Pipeline clicks the pending cell. The scanner compares the large core icon before and after the click. A readable detail stripe also supplies the panel's tier for comparison.
6. Go compares the three skill IDs and levels in display order. If successive complete reads agree and the icon stayed the same, Pipeline clicks the same coordinate once more. The final read belongs to that position even when two items have identical details.

## Warehouse order

After the entry tab switch the list is sorted by quality, descending, in three groups:

1. Essences with the wishlist badge (top-left thumb);
2. equipped Essences (top-right sword);
3. the rest.

Inside each group the locked Essences come first. Discarded and unmarked ones are not ordered. A cell with no lock, no sword and no badge therefore has no locked Essence after it. A warehouse report ends once the last three full rows it has seen consist of such cells; a shorter tail runs to the end of the list. Three rows keep a single misread cell from ending the scan.

## Routing

The existing Go `EssenceFilterReadLockStateAction` maps the scan result to the following Pipeline nodes. C++ does not override `next`.

| Condition | Next node |
| --- | --- |
| Queue has a cell | `EssenceGridClickPending` |
| Accepted frame needs more scrolling | `EssenceGridSwipeNext` |
| Accepted page with no additional positions | `EssenceGridSwipeShort` once at the current coverage |
| Lost overlap | `EssenceGridSwipeBack` once at the current coverage |
| All positions resolved, empty slots left in the last row | `EssenceGridVerifyComplete` checks a fresh screenshot before `EssenceFilterFinish` |
| All positions resolved, the count fills the last row | `EssenceGridSwipeBottomCheck` swipes once more; `EssenceGridVerifyComplete` then requires the grid to stay in place |
| Report with three full rows of unlocked cells without sword or badge (`locked_end`) | `EssenceGridVerifyLockedPrefix` checks the count and the tracked rows before `EssenceFilterFinish` |
| Unresolved coverage | Fail the scan |

Pipeline owns clicks, swipes, waits, and post-action verification. Its `EssenceGridClickPending.max_hit` preserves the two-click limit per cell; Go clears that count when dispatching a new cell and tracks completed detail reads for the existing identical-detail rule. Go also owns OCR normalization and match decisions. EssenceGrid owns the inventory-specific adaptation around RecoGrid and GridTracker.

## Error boundary

Configuration, template-loading, and normal recognition failures return
`MaaBool` failure with diagnostic detail. OpenCV exceptions are caught at the
Maa callback boundary so no exception crosses the C ABI.

## Build target

EssenceGrid is compiled into the production `cpp-algo` executable. It is not a
standalone executable or Pipeline component by itself.
