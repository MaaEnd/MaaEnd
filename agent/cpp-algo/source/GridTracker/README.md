# GridTracker

GridTracker is the stateful companion to RecoGrid. It consumes consecutive
`recogrid::GridFrame` values, aligns overlapping rows, assigns stable global
row/column coordinates, and publishes cells that have not appeared at an
earlier global coordinate.

It does not inspect Essence quality, load UI templates, click cells, or control
Pipeline flow.

## Public API

```cpp
gridtracker::Result observe(
    const recogrid::GridFrame& frame,
    const gridtracker::Options& options);

void reset();
```

The caller must keep one `GridTracker` instance for one scrolling session and
call `reset()` when a new task starts.

## Status model

| Status | Meaning |
| --- | --- |
| `Initial` | First frame anchored at the verified top. |
| `Advanced` | Additional global positions found. |
| `Stalled` | Accepted overlap yielded no new positions. |
| `Complete` | The number of distinct positions matches the displayed count. |
| `Rejected` | Grid, position, occupancy or alignment could not be verified. The previous accepted frame remains available for recovery. |

## Alignment and placement

The list only scrolls down. Candidate offsets run from zero to one row less than the previous frame, capped by the last row the displayed count allows. The tracker registers each overlapping row and compares every occupied icon core with the same column in the other frame. When the count leaves a single offset, one full matching row can confirm it. Otherwise it needs at least two matching rows and a unique visual offset; competing offsets and a one-column shift provide the comparison scores. A rejected frame leaves the last confirmed position intact.

The tracker validates each visible slot against its expected global index before publishing `new_cells`. A single screen can reach `Complete` immediately. The caller tracks per-item acknowledgements and verifies the final screen before reporting task success: `matches_current_viewport` compares a later frame's shape and occupancy with the last accepted frame, and `matches_current_frame` also compares every icon core.

## Result fields

`Result` exposes frame shape, cumulative rows/cells, previous and current
viewport starts, alignment evidence, currently visible occupied cells, and new
cells. `screen_rect` remains the rectangle from the current screenshot, so a
business adapter can click a newly published cell immediately.

## Build target

GridTracker is built as the static CMake target `grid-tracker` and links
`recogrid`.
