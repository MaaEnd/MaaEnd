# Development Manual - Essence Duplicate Cleanup

This guide follows one group through filtering, inventory, marking and replay under `EssenceReserve` rule version 8.  
Updated December 28, 2026.

The task groups essences by ability, attribute and series skill. It locks up to N unequipped gold essences per group and marks the remaining eligible copies for discard. Equipped and non-gold items count toward inventory coverage only. Weapon compatibility has no effect on selection.

**Locked or upgraded essences can also receive a discard mark.** The task only changes marks and never dismantles items. To investigate a discard, find `decision.reason` in the log. For `early_surplus_111`, inspect the remaining candidates during inventory. For `surplus_gold`, inspect `winners` at the end of inventory and the subsequent visits.

## How one group is processed

```mermaid
flowchart TD
    A["Verify descending quality and initialize"] --> B["Select the next combination"]
    B --> C{"Filter count"}
    C -->|Zero| D["Confirm empty group"]
    C -->|Positive| E["Save filter and read the first cell"]
    E --> F{"Does the group fit on one page and qualify for an early mark?"}
    F -->|Yes| G["Mark and verify detail and thumbnail"]
    G --> H{"Inventory complete?"}
    F -->|No or already marked| H
    H -->|More cells| E2["Read next cell or swipe"] --> F
    H -->|Counts match| I["Select builds the group plan"]
    I --> J{"Any pending marks?"}
    J -->|Yes| K["Verify the cell or relocate after scrolling or reordering"]
    K --> L["Lock before discarding and verify each change"] --> J
    J -->|No| M{"More groups?"}
    D --> M
    M -->|Yes| B
    M -->|No| N["Report and finish"]
```

The diagram shows the normal path. Each nonempty group gets one plan. A layout change invalidates saved coordinates, so the task locates pending items again within the same filtered list. It stops if it cannot verify counts, group membership or marks.

## Where to find the code

| Entry or module | Responsibility |
| --- | --- |
| [interface.json](../../../../assets/interface.json) · [Task options](../../../../assets/tasks/EssenceReserve.json) | Registers the task under `valuables_vault` for `Win32-Front` and passes both inputs to `EssenceReserveInit.attach`. |
| [EssenceReserve.json](../../../../assets/resource/pipeline/EssenceReserve.json) | Defines screen recognition, clicks, swipes, waits and error exits. |
| [C++ registration](../../../../agent/cpp-algo/source/main.cpp) · [Recognition.cpp](../../../../agent/cpp-algo/source/EssenceReserve/Recognition.cpp) · [Scanner.cpp](../../../../agent/cpp-algo/source/EssenceReserve/Scanner.cpp) | Maintains a queue per task and scan epoch, returns cell observations to Go and checks the same cell before and after a click. |
| [Go registration](../../../../agent/go-service/essencefilter/register.go) · [reserve_actions.go](../../../../agent/go-service/essencefilter/reserve_actions.go) | Converts filter, grid, detail and confirmation results into `reserve.Event` values. |
| [events.go](../../../../agent/go-service/essencefilter/reserve/events.go) · [state.go](../../../../agent/go-service/essencefilter/reserve/state.go) · [items.go](../../../../agent/go-service/essencefilter/reserve/items.go) | `State.Apply` validates event order, tracks the group, scan epoch and confirmed marks, and returns a `Decision`. |
| [select.go](../../../../agent/go-service/essencefilter/reserve/select.go) · [revisit.go](../../../../agent/go-service/essencefilter/reserve/revisit.go) | The first selects winners. The second queues only changes that still need confirmation. |
| [reserve.go](../../../../agent/go-service/essencefilter/reserve.go) · [reserve_routes.go](../../../../agent/go-service/essencefilter/reserve_routes.go) | Records inputs and decisions, maps intents to Pipeline nodes and updates routes and revisit parameters. |

A typical callback follows this path. When debugging a transition, check both the JSON and `routeReserve`, which can replace a static exit through `OverrideNext`.

```text
Pipeline → CustomAction.Run → applyReserve
    → RunState.evaluateReserve → reserve.State.Apply(Event) → Decision
    → routeReserve → OverridePipeline / OverrideNext → Pipeline
```

### Nodes, callbacks and events

The first two columns omit the shared `EssenceReserve` prefix. For example, `GridAdvance` stands for `EssenceReserveGridAdvance`. The `EssenceReserveAdvanceAction` callback passes the recognition result to the state machine.

| Pipeline node | Go callback | Event | Normal outcome |
| --- | --- | --- | --- |
| `NextCombination`, `NextEmptyCombination` | `StepAction` | `next_group` | Prepare the filter or finish after the last group. |
| `FilterConfirm` | `StepAction` | `filter_confirmed` | Verify the current slot, then configure the next slot or read the count. |
| `CheckFilterCount` | `CountAction` | `count` | Save nonempty results or skip inventory for an empty group. |
| `ReadCount`, `AtTop` | `StepAction` | `begin_scan` | Pass the scan epoch and group size to the scanner and read the grid. |
| `BelowTop` | `StepAction` | `below_top` | Swipe back within the remaining budget. |
| `GridAdvance` | `AdvanceAction` | `grid_observed` | Open details, skip a cell, swipe or end the scan. |
| `DecisionLocked`, `DecisionDiscarded`, `Decision` | `DecisionAction` | `detail_observed` | Advance, request a mark or relocate the target. |
| `StageEnd` | `StepAction` | `scan_end` | Call `Select` after inventory and schedule a change or complete the group. |
| `ConfirmLocked`, `ConfirmDiscarded` | `StepAction` | `mark_confirmed` | Update the counters and defer routing until the thumbnail check ends. |

`EssenceReserveStepAction` forwards fixed events from eight nodes using [reserveSteps](../../../../agent/go-service/essencefilter/reserve_actions.go). All three slots share `EssenceReserveFilterConfirm`. The callback reads `slot` and `selection` from the C++ `Custom` result. It accepts confirmation only when `slot` identifies the first unconfirmed slot and `selection` is `target`.

## Group selection and count checks

1. `EssenceReserveMain` closes a leftover dialog and selects the essence tab. It uses `[JumpBack]SceneEnterMenuValuables` to enter the vault when needed. `EssenceReserveValidateSort` requires descending quality and routes failures to `EssenceReserveWrongSort`.
2. `EssenceReserveInitAction` loads the skill pools and reads Essences to keep per stat combination (`keep_count`) and Starting combination number (`start_group`). Both default to 1 when blank. The quota accepts positive integers with up to nine significant digits. The starting group is one-based and inclusive.
3. [reserve_order.go](../../../../agent/go-service/essencefilter/reserve_order.go) puts skill IDs in display order. `NewWithCount` generates 5 × 12 × 14 = 840 combinations. Ability changes every group, attribute every 5 and series skill every 60. [Progress reporting](../../../../agent/go-service/essencefilter/reserve_progress.go) starts at 0/26 for a run starting at 815. Logs retain the absolute group number 815.
4. When a group starts in inventory, `EssenceReserveNextCombination` checks the essence page. Go handles `PrepareGroup`, configures the first pending slot and routes directly to `EssenceReserveOpenFilter`. This node rechecks the page, locates and clicks the filter button, then waits for the dialog to settle.
5. The first group resets the filter even when starting partway through. Slot 1 first tries `EssenceReserveFilterSelect`. Later groups process only changed slots and try `EssenceReserveFilterClear` first for slot 1. In both cases, the dialog scrolls to the top and rechecks slot 1 only if the initial check misses. Slots 2 and 3 always scroll first when they need a change.
6. Go handles `Continue` after each confirmation. [reserve_filter.go](../../../../agent/go-service/essencefilter/reserve_filter.go) uses `FilterConfirmed` to find the first unconfirmed slot and sets the previous option, target option, enabled flags and next nodes afresh. The swipe endpoints for `EssenceReserveFilterScroll` are `(1097, 200)`, `(1097, 338)` and `(1097, 510)` in slot order.
7. Once all three slots are confirmed, `EssenceReserveCheckFilterCount` reads the result count. For an empty group, `EssenceReserveNextEmptyCombination` keeps the dialog open unless this is the final group, when the task closes it. For a nonempty group, Save leads to `EssenceReserveReadCount`. This node sends `begin_scan` and reuses the confirmed count.

### Checking the filter dialog on one frame

Go reads 31 full names from the [Simplified Chinese interface catalog](../../../../assets/locales/interface/zh_cn.json) using `option.AutoEssenceSkill.s{slot}_{ID}`. The skill pool entry “力量” appears as “力量提升” in the filter. The names match the Simplified Chinese category headings. Changing the client language leaves the OCR targets unchanged. Missing names or duplicates within a category fail initialization.

The `expected` array in `__EssenceReserveFilterHeadingOCR` lists ability, attribute and series skill in slot order. Two headings can be visible together. C++ overrides `expected` for one recognition call with the requested slot’s pattern and requires exactly one full match.

For each check, `EssenceReserveFilterSelectionRecognition` in [FilterSelection.cpp](../../../../agent/cpp-algo/source/EssenceReserve/FilterSelection.cpp) verifies the dialog and a single category heading on one screenshot. The heading position and row count determine the ROI. Inside that region, `__EssenceReserveFilterOptionOCR` matches the full name against the `expected` pattern from Go. The shared OCR node corrects “进发” to “迸发”. The target must be unique and the entire category visible.

| Node suffix | `selection` | Required evidence | Pipeline action |
| --- | --- | --- | --- |
| `FilterClear` | `previous` | The only checkmark matches the row and column of the previous option | Click the old option and wait for the screen to settle. Skip for the first group. |
| `FilterSelect` | `empty` | A successful checkmark search returns zero matches and the new option is visible | Click the new option and wait for the screen to settle. |
| `FilterConfirm` | `target` | The only checkmark matches the row and column of the new option | Report the slot through `EssenceReserveStepAction`. |

C++ retains no combination state and issues no clicks. A failed recognition cannot establish an empty category. If `FilterSelect` stalls, check for clipping, ambiguous text or a remaining checkmark. For `EssenceReserveCheckFilterCount`, inspect the separate Pipeline node `__EssenceReserveCheckFilterCountOCR` and the Go parser `parseReserveCount`, including a count of 0 for empty groups.

## From a cell to a decision

### Scanning and detail reads

`EssenceReserveGridAdvance` calls `EssenceReserveGridAdvanceRecognition`. C++ `Scanner::advance` takes the next cell from its queue. On a new page, [InventoryLayout](../../../../agent/cpp-algo/source/EssenceGridScan/InventoryLayout.cpp) locates cells and [GridTracker](../../../../agent/cpp-algo/source/GridTracker/GridTracker.cpp) detects overlap to avoid double counting. For a group that fits on one page of 9 columns by 5 rows, the first frame must show exactly the filtered count.

Both tasks share quality, mark and badge recognition in [InventoryCell.cpp](../../../../agent/cpp-algo/source/EssenceGridScan/InventoryCell.cpp). The original filter retains its skip conditions and early termination rules for warehouse reports. Cleanup tracks its own position and reports equipment status for every cell. Test both paths when changing equipment templates, search areas or thresholds, which differ between tasks. See the [grid component guide](../components/recogrid-engine.md).

| Observation | Go check and next step |
| --- | --- |
| `scan_epoch`, `cols`, `cumulative_grid` | Reject stale epochs, changing column counts, decreasing coverage and counts above the total. |
| Both `selected_row` and `selected_col` equal -1 | Route to `EssenceReserveGridSwipeNext` if `reached_end` is false, or `EssenceReserveStageEnd` if true. |
| `selected_quality`, `selected_equipped` | Count and skip purple or equipped items. `EssenceReserveGridClickPending` uses `EssenceReserveGridPendingRecognition` to recheck unequipped gold items before opening their details. |
| `remaining_eligible` | Counts only later unequipped gold items in the current page queue. Missing evidence differs from zero and disables early marks. |

From `EssenceReserveCheckItemSlot1` through `EssenceReserveCheckItemSlot3Level`, the task alternates name and level reads using `EssenceFilterCheckItemAction` and `EssenceFilterCheckItemLevelAction` in [actions.go](../../../../agent/go-service/essencefilter/actions.go). `itemOCRDetail` extracts the OCR result from the composite recognition. [ResolveOCR](../../../../agent/go-service/essencefilter/matchapi/resolve.go) orders skill IDs and levels by pool. A missing slot or repeated pool invalidates the detail.

Each `And` first checks the page. The first slot also checks that the essence is unequipped. A `box_index` of 1 selects the OCR result from the second child. All three names and the first two levels use recognition definitions from [CheckItem.json](../../../../assets/resource/pipeline/EssenceFilter/CheckItem.json). During cleanup initialization, `reserveDetailOverride` raises the threshold for those five reads from 0.3 to 0.5 within this task. The third level keeps its own crop at `y=330` and threshold of 0.5. The original filter retains `y=329` and 0.3. Each task keeps its own actions, transitions and error exits.

`EssenceReserveDecisionLocked`, `EssenceReserveDecisionDiscarded` and `EssenceReserveDecision` report `lock`, `discard` and `none` respectively. The selection border can obscure a thumbnail, so the two detail buttons establish the current mark. `State.visit` checks all three skill IDs against the active group before processing levels.

### Scoring and early marks

`score` sums the cumulative material cost of the three upgrades. For example, `121` means levels 1, 2 and 1, worth 30. The score for `221` is 60, below the 90 for `131`. An invalid level stops processing.

| Stat | Level 1 | Level 2 | Level 3 | Level 4 | Level 5 | Level 6 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Ability and attribute, each | 0 | 30 | 90 | 210 | 460 | 910 |
| Series skill | 0 | 120 | 420 | — | — | — |

- **Early discard.** This requires a single page and a known remaining candidate count. For a `111` without a discard mark, `canDiscardEarly` allows a discard when the remaining candidates and previously seen upgraded items together fill at least N places.
- **Early lock.** This requires a single page and a known remaining candidate count. `canLockEarly` reserves a place for every unread candidate and subtracts previously seen candidates that rank higher. It locks the current item only if a place remains. Previously discarded copies still participate in ranking.
- **Final selection.** The filter count, tracked cell count and number of distinct visited positions must agree. `Select` keeps up to N items by descending score. Ties favor locked items, then earlier rows and columns. On a single page, zero-cost ties favor later eligible copies even if an earlier `111` was locked.

Consider one page with N = 2. If the only eligible items are unmarked `121` and `131`, even second place guarantees the first a slot. Both can be locked in place with two detail visits in total. With four eligible `111` copies, the last two win. See `TestEarlyLockAvoidsRevisits` and `TestKeepCount111ReservesLastEligibleCopies` in [keep_count_test.go](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go).

### Why six essences take eight visits

Assume six unmarked, unequipped gold items on one page and N = 2. Positions below start at 1. A visit means opening a detail panel.

| Position | Levels | Score | Eligible items left | During inventory |
| --- | --- | ---: | ---: | --- |
| 1 | `121` | 30 | 5 | Two later items could score higher. Defer locking. |
| 2 | `111` | 0 | 4 | Four later candidates can fill both places. Mark for discard. |
| 3 | `131` | 90 | 3 | Two later items could score higher. Defer locking. |
| 4–6 | `111` | 0 | 2, 1, 0 | Two upgraded items are known. Mark each for discard and verify each change. |

`Plan.Keep` lists positions 3 and 1 by score. `Plan.changes` skips the four confirmed discards and revisits positions 1 and 3 in inventory order to lock them. This gives 6 + 2 = 8 visits. One outstanding lock takes 7 visits. A repeat run with all marks correct takes 6. See [TestKeepCountSixItemsEightVisits](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go).

## Plan execution and revisit checks

Only single-page groups allow early marks during `inventory`. For multiple pages, even the last cell must wait for `ScanEnd` to verify the whole group before any marks change. Once inventory is complete, `Plan.changes` queues outstanding winner locks before surplus discards. The first pending change determines the phase, `lock` or `cleanup`. The task calls `nextMark` after planning and after each confirmation. A nonempty group finishes only when the queue is empty.

| Situation | Execution path |
| --- | --- |
| Single-page revisit | `reserveScanOverride` supplies the row, column and `scan_epoch`. `Scanner::revisit` reads the cell again. `observeRevisit` checks count, columns, position, equipment, quality and thumbnail mark. Passing permits opening the detail only. |
| Layout or detail changed | `revisit_grid_changed` or `revisit_detail_changed` invalidates saved coordinates. Keep the plan and confirmed work, increment the epoch and relocate the target. A changed level or mark within the group can trigger a rescan. Skill IDs outside the group fail immediately. |
| Multiple pages or invalidated revisit | Rescan in place if the list has not moved. Otherwise `EssenceReserveReturnToTop` checks the top, allowing at most as many back-swipes as previous forward swipes. Match the pending item by a `fingerprint` of quality, equipment, mark, skill IDs and levels. Count identical copies independently of position. |
| Membership changed or target lost | Stop if the observed count for a fingerprint exceeds `ExpectedItems` or a full rescan cannot find the target. The task never reranks to replace a missing item. |

### Confirmation after a click

1. `EssenceReserveClickLock` or `EssenceReserveClickDiscard` checks the unequipped detail, pending cell and button together. Cleanup reuses button recognition from [LockDiscard.json](../../../../assets/resource/pipeline/EssenceFilter/LockDiscard.json) and owns its click and confirmation routes. Buttons can remain visible behind the filter dialog, so matching one template cannot authorize a click.
2. `EssenceReserveConfirmLocked` or `EssenceReserveConfirmDiscarded` verifies both mutually exclusive buttons and emits `mark_confirmed`. `State.confirm` accepts only the expected mark and updates copy counts and statistics. A click can also clear the opposite mark.
3. `EssenceReserveAwaitThumb` uses `EssenceGridPendingThumbRecognition` to wait for the original cell to update. `EssenceReserveThumbResultAction` records the outcome. A timeout stops the task if the current layout is still needed. If the next step already rescans or ends the group, the task logs the timeout and follows the planned route.
4. `EssenceReserveRescan` dispatches the next step. `reserveRoute` writes the destination here so the thumbnail check can still use the pending cell from the previous epoch. The route can continue inventory, revisit, rescan, return to the top or advance to the next group.

### Completion and interruption

`nextGroup` increments `CompletedGroups` when moving on. Only groups with winners count toward `CoveredGroups`. Empty groups and groups with no eligible items still count as completed. After checking `CompletedGroups == TotalGroups()`, `finishReserve` reports locks and discard marks added or removed.

If `State.Apply` returns an error, `applyReserve` calls `reserveFailure` and stops dispatching operations. `EssenceReserveFailAction` handles `EssenceReserveWrongSort` and `EssenceReserveFail`. If the task ends before normal completion, the task event handler records `interrupted` for a trace that is still open.

## Investigating an unexpected discard

The [task event handler](../../../../agent/go-service/essencefilter/state.go) calls `startReserve` before navigation. [reserve_log.go](../../../../agent/go-service/essencefilter/reserve_log.go) writes the trace. [record.go](../../../../agent/go-service/essencefilter/reservelog/record.go) defines the `reserve` field in `debug/go-service.log`. The record format `schema_version` and decision rules `rule_version` evolve separately. Preserve the full log including debug events before investigating.

1. Locate the run by `run_id` and absolute `group`. Read events in `seq` order. Look for rule inputs under `observation.kind` in `event=step` records and UI outcomes under `feedback` in `event=feedback` records. For filter issues, find the slot in `observation.slot` on the `filter_confirmed` event and check the preceding scroll, clear and select actions. For inventory issues, check `epoch` and `phase` before comparing coordinates across a reorder.
2. Find the `detail_observed` event that returned `ensure_discarded`. Compare `raw_skills`, `raw_levels` and the normalized `observation.item`. Check the cell and equipment status in the corresponding preceding `grid_observed` event.
3. Inspect `score` and `keep_count` in `decision.basis`. For early discard, check `remaining_eligible` and, on one page, `upgraded`. For a planned discard, compare `cutoff` with `winners` at inventory end. Check marks and positions for ties.
4. Follow `action_sent` for `EssenceReserveClickDiscard` to `mark_confirmed`, then look for `thumbnail_updated` or `thumbnail_wait_expired`. A recorded click alone does not establish that the mark changed.

### Offline replay and verification

Run these commands in `agent/go-service`. The first generates temporary logs with the current rules and tests plain files and ZIP archives. In the second, replace the group number and ZIP path with values from the incident.

```shell
go test -mod=readonly -count=1 -run TestReplayPlainAndZip ./cmd/essence-reserve-replay
go run -mod=readonly ./cmd/essence-reserve-replay --latest failed --group 7 export.zip
go test -mod=readonly ./essencefilter/... ./cmd/essence-reserve-replay/...
```

[replay.go](../../../../agent/go-service/cmd/essence-reserve-replay/replay.go) checks `rule_version` on the `ready` event. Only a match with `reserve.RuleVersion` allows `reserve.NewWithCount` to initialize the state. `State.Apply` recomputes each step from observations. Replay checks actions, revisit coordinates, decision evidence, winners and statistics. A change to the reason text alone is reported without stopping. Replay does not rerun image recognition, so it cannot rule out an OCR error.

| Change | First checks |
| --- | --- |
| Scoring and early marks | [select_test.go](../../../../agent/go-service/essencefilter/reserve/select_test.go) covers costs, ties, exclusions and agreement between early marks and the final plan. |
| Revisits and recovery | [keep_count_test.go](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go) covers visit counts, copies across pages and reordering after partial confirmation. |
| Grid and templates | [GridRegression.cpp](../../../../agent/cpp-algo/tests/RecoGrid/GridRegression.cpp) checks the original filter, 1–45 cells on one page and 63 across pages. See the [grid build instructions](../components/recogrid-engine.md). |
| Screens and navigation | [reserve_filter_test.go](../../../../agent/go-service/essencefilter/reserve_filter_test.go) checks parameters and routing when switching slots. [Node tests](../../../../tests/EssenceReserve/) cover sorting, filtering, inventory and marks. Check overlays, swiping and confirmation timing in the game separately. |
