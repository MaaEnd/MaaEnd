# Development Manual - Gift to Operator Maintenance Documentation

This document explains the file distribution and two execution routes of `GiftOperator`.  
This documentation was last updated on December 21, 2026.

## File Paths

| Path | Purpose |
| ------------------------------------------------------------------- | --------------------------------------------- |
| `assets/interface.json` | Task mounting (`dijiang_ship` group) |
| `assets/tasks/GiftOperator.json` | Task entry and interface options |
| `assets/resource/pipeline/GiftOperator/GiftOperatorMain.json` | Entry, Dijiang ship location |
| `assets/resource/pipeline/GiftOperator/GiftOperatorNavigation.json` | Pathfinding and Operator Contact Panel interaction |
| `assets/resource/pipeline/GiftOperator/GiftOperatorContact.json` | Contact interface operator selection |
| `assets/resource/pipeline/GiftOperator/GiftOperatorGiftFlow.json` | Gift giving / receiving during dialogue |
| `assets/resource/pipeline/GiftOperator/GiftOperatorBagFull.json` | Bag full handling |
| `assets/resource/pipeline/GiftOperator/Operator/Operator.json` | Operator identification for "Only Receive Gifts" mode |
| `assets/resource/pipeline/GiftOperator/GiftOperatorSendALLMain.json` | Batch gift roster, progression to the next operator, and completion |
| `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSend.json` | Individual gift entry points |
| `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSendEnableOverride.json` | Batch pre-scan: enables the operator nodes currently visible in the list by avatar |
| `assets/resource/image/GiftOperator/` | Win32 recognition images |
| `assets/resource_adb/image/GiftOperator/` | ADB recognition images |
| `assets/resource_adb/pipeline/GiftOperator/` | ADB Pipeline mirror |
| `tools/pipeline-generate/GiftOperator/generate.mjs` | Add missing operator configuration from zmdmap data |
| `assets/locales/interface/*.json` | Task, option, and operator name text |

## Incremental Generation for New Operators

Before generating gift configuration, confirm that `assets/data/IconRecognition/recognition_characters.json` contains the new operator IDs. If any are missing, sync the character recognition resources as described in `tools/icon_recognition/README.md` and merge the resource changes first. The resource and Pipeline sync jobs submit separate PRs, so verify that the branch checked out by the generation job includes the resource changes.

Run `pnpm generate:GiftOperator` to read operators from `tools/zmdmap/data/sell_product.json`, excluding the male and female Endministrators. The generator checks each new ID against the shared character catalog before writing and stops with a resource sync message if it is missing. It adds missing configuration and preserves existing options, nodes, and translations. Restore any missing baseline file from Git first.

`CharacterRecognition` identifies avatars by `char_ids`. The gift flow uses the `dijiang_selection` grid. The generator writes the operator ID to `custom_recognition_param`, so gifting needs no separate PC or ADB avatar templates.

`<Name>` follows the existing option name. New names are derived from the upstream English name.

| # | Path | Description |
| --- | --- | --- |
| 1 | `assets/tasks/GiftOperator.json` → `SelectOperator` | Add the option, operator ID for `GiftOperatorSelectSpecifiedOp`, and name whitelist |
| 2 | `assets/resource/pipeline/GiftOperator/Operator/Operator.json` | Identify the gift recipient by ID, override the name whitelist, then enter `GiftOperatorSelectGiftOpClick` to click |
| 3 | `assets/resource/pipeline/GiftOperator/GiftOperatorContact.json` → `GiftOperatorSelectGiftOp.next` | Insert the `GiftOperatorSelect_<Name>` reference |
| 4 | `assets/locales/interface/*.json` | Add the `iconRecognition.character.name.<id>` text |
| 5 | `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSend.json` | Add individual gifting nodes |
| 6 | `assets/resource/pipeline/GiftOperator/GiftOperatorSendALLMain.json` | Add roster, activation, and count-reset references |
| 7 | `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSendEnableOverride.json` | Add activation nodes and ID-based search nodes |

### Incrementally Update the Gift Roster for All Operators

`pnpm generate:GiftOperator` reuses the character recognition parameters and name whitelist from the matched task option to add missing `GiftOperatorSendSelect_<Name>` nodes to `GiftOperatorSend.json`. It prepends each missing node reference to `GiftOperatorSendAllMain.next` in `GiftOperatorSendALLMain.json`. It also adds the matching `GiftOperatorSendEnable_<Name>` / `GiftOperatorSendSearch_<Name>` nodes to `GiftOperatorSendEnableOverride.json`, and inserts the enable reference into `GiftOperatorSendALLEnableOperatorNodesMain.next` and the `GiftOperatorSendALLClearEnableHitCount` node list.

Existing operator nodes, the relative order of roster references, and `focus` are preserved; new gift nodes use the task option's `label` as the `Node.Action.Starting` hint to display the operator name. When adding a missing reference, the generator reads the existing `next`, prepends the new reference, and writes back the entire array, so comments inside that array are not preserved. `GiftOperatorSendAllMain` and `GiftOperatorSendFinished` remain manually maintained baseline nodes and must be restored from Git if missing. New individual nodes enter `GiftOperatorSendALLSelectNext`, which routes them to reopen the contact screen or enter the individual flow. The generator excludes `Any` and `ALL` by option name, then compares whitelist entries with operator names from the data using exact string equality. `TrustNotFull` and `AllTrustNotFull` use `GiftOperatorName.expected: [".*"]` as a placeholder. The generator compares this value as a literal string, so it does not match actual operator names. During batch gifting, roster nodes override the target name.

### Continuing Batch Gifting

"All Operators" and "All Operators Below Max Trust" enable `GiftOperatorSendAllMain` and `GiftOperatorSendALLEnableOperatorNodesMain` at task entry. After opening the contact screen, the flow runs a pre-scan: each `GiftOperatorSendEnable_<Name>` checks the current screen for that operator's avatar, and a hit makes `GiftOperatorSendSearch_<Name>` enable the matching `GiftOperatorSendSelect_<Name>` node; a miss skips the operator. Both enable and search nodes use `max_hit: 1`, so a miss is not retested within the same pass.

Each pass first checks the bottom in `GiftOperatorSendALLEnableOperatorEndReached` (`ListCompleteRecognition`). If the bottom is reached, the flow enters the roster; otherwise `GiftOperatorSendALLEnableOperatorScrollEnd` swipes down one screen, waits for the list to settle, and `GiftOperatorSendALLClearEnableHitCount` clears the enable-node counts so scanning resumes, for up to 10 swipes. After the pre-scan, the roster invokes the enabled `GiftOperatorSendSelect_<Name>` nodes in order; all other operators stay disabled, and other modes skip these two batch nodes, which are disabled by default. The latter applies the trust filter whenever the contact screen opens.

The roster node sets the target avatar and name before entering the individual flow. Each individual node uses `max_hit: 1` to track roster progress. The individual entry preserves these counts, and the flow reaches `GiftOperatorSendFinished` after exhausting the roster.

When the target is unavailable, `GiftOperatorSendALLSearchFail` uses `allow_next: true` to set the next individual node's successor to `GiftOperatorClickContact`. The flow then closes the contact screen, verifies the world screen, resets the contact-entry and downward-swipe counts, and selects the next operator in the roster before reopening the screen.

After leaving a conversation normally, the flow verifies the world screen before `GiftOperatorSendALLSuccess` restores the successor to `GiftOperatorEntry` and selects the next operator. The same fallback runs when 10 swipes still fail to detect the bottom, so the pre-scan cannot stall.

## Route 1: Default (Give + Receive)

Corresponds to the "Only Receive Gifts" option being disabled. Configurable gift recipient and quantity.

1. Store bag before starting the task, then enter the Dijiang ship bridge world.
2. Navigate to the Operator Contact Panel and open the contact interface.
3. Select operators (must pass [Selection State Verification](#selection-state-verification) after clicking; implementation in `GiftOperatorContact.json`):
    - **Any**: Switch to trust ascending order, select three consecutive operators (including those at max trust); verify sequence number 1 → 2 → 3 for each click, confirm the call only after all three are selected.
    - **Specific Operator**: Match the target operator in the list using `CharacterRecognition`, then verify the selection state before calling.
4. Confirm the call; if the operator is not in position, fall back to [stepping in preset directions](#after-calling-operator-what-to-do-if-dialogue-button-not-found) (implementation in `GiftOperatorNavigation.json`).
5. Wait for the operator to appear, enter dialogue.
6. Handle dialogue based on priority:
    - Can give gift → Select gift (the highlight color is verified after selection, see [Selection State Verification](#selection-state-verification); implementation in `GiftOperatorGiftFlow.json`), confirm giving, skip dialogue, leave. Operators at max trust can still receive gifts.
    - Can receive gift → Collect gift, skip dialogue, leave.
7. The number of gifts is controlled by the "Gift Count" option: `GiftOperatorClickGift` clicks the gift cell that many times before a single confirmation; the default is 1.

## Route 2: Only Receive Gifts

Corresponds to the "Only Receive Gifts" option being enabled. No longer actively gives gifts, only receives gifts from operators.

1. Similarly, store the bag first, then navigate to the Operator Contact Panel.
2. In the contact list, [identify operators with gift icons](#receive-mode-how-to-correctly-select-the-target-operator) (implementation in `GiftOperatorContact.json` and `Operator/Operator.json`), rather than selecting by trust order or specific operator.
3. Confirm the call, enter dialogue, prioritize clicking "Accept Gift".
4. After receiving:
    - **Accept all gifts** disabled → Skip dialogue, then leave, task ends.
    - **Accept all gifts** enabled → Return to the start of the task, continue finding the next operator with a gift; only leave when no selectable operators remain in the contact interface.
5. If the bag is full, prompt and end the task.

## Special Handling

### Selection State Verification

In this task, "clicking once" does not equal "selected". Operator selection at the Operator Contact Panel uses a **three-layer serial judgment** to avoid empty or off-target clicks; gift selection in the gift interface currently keeps only the first layer (see below):

```text
Selection highlight color → Text background color within the highlighted area → OCR read key text
```

#### Operator Selection at the Operator Contact Panel

Implementation is in `GiftOperatorContact.json`. After clicking a list row, use `And` to simultaneously satisfy:

1. **Tag Highlight Color**: Identify the HSV color block of the selected state in that row (yellow label background).
2. **Sequence Number Text Background**: Use the hit area from the previous step as an anchor, then identify the text background color of the sequence number.
3. **Sequence Number OCR**: Read `1` / `2` / `3` in the text area, corresponding to the current operator to be selected.

The "Any" route gradually confirms that the first, second, and third operators are all queued; the "Specific Operator" and receive gift routes verify sequence number `1` is correct after clicking the target, then click confirm call.

#### Gift Interface Gift Selection

Implementation is in `GiftOperatorGiftFlow.json`; unlike operator selection, the quantity OCR happens before the click:

1. First, color matching plus a quantity OCR (`[1-9]\d*`) locates a clickable item in the bottom gift bar, and the quantity position is clicked.
2. After the click, only the gift cell's selection highlight color (`GiftOperatorGiftSelectedLabelColor`) is verified.
3. The text-color and OCR (`\d+`) layers are commented out in `GiftOperatorGiftSelected`; once the highlight matches, the flow clicks "Confirm".

When maintaining, if selection state recognition drifts, prioritize checking the color thresholds and OCR area offsets for these three layers; both operator and gift locations should be checked in parallel.

### Receive Mode: How to Correctly Select the Target Operator

Receive mode cannot rely on OCR of operator names to directly click the list. Instead, it **first finds the gift, then recognizes the avatar and overrides the name before clicking, finally clicks and verifies the selection state**. Logic is distributed in `GiftOperatorContact.json` and `Operator/Operator.json`.

1. **Step 1: Locate the "Row with a Gift"**  
   In the contact list area, use `Gift.png` template matching to find the gift icon (`green_mask`). `GiftOperatorSelectGiftOp` only recognizes and does not click (`DoNothing`); its `next` contains all `GiftOperatorSelect_<Name>` nodes.

2. **Step 2: Identify the Operator and Override the Name Before Clicking**
   Use the gift icon hit box as an anchor (`roi: "GiftOperatorSelectGiftOp"`, `roi_offset: [-48, -36, 165, 128]`), and in the adjacent area, match the operator using `CharacterRecognition` and `char_ids`; the list has not been clicked yet, so the avatar is recognized in its unselected state.
   After a successful match, `PipelineOverride` first temporarily changes the operator name OCR whitelist used in subsequent dialogue stages to this operator's multilingual name.
   This step is written in `Operator/Operator.json`, one entry per operator; after a hit it enters `GiftOperatorSelectGiftOpClick`, and must be maintained synchronously when adding new operators.

    > **Example**: If Gilberta's operator ID is secondarily matched next to a gift row in the contact list, the whitelist is narrowed to "洁尔佩塔 / Gilberta / …" for only that operator. After the call, when waiting for dialogue in the world, it must simultaneously see the dialogue icon and the name OCR hit that whitelist before clicking; if other operators like Perlica or Yvonne appear on the field, the names don't match, **no mis-clicks**.

3. **Step 3: Click the Identified Row and Confirm Selection State**
   All `GiftOperatorSelect_<Name>` nodes continue to `GiftOperatorSelectGiftOpClick` (`DirectHit`) on a hit. Its `Click` action references the gift icon recognition box via `action.target: "GiftOperatorSelectGiftOp"` and keeps `target_offset: [40, 0, 0, 0]` to click 40 px to the right on that row. It then enters `GiftOperatorSelectSpecifiedOpSuccess` and reuses the [Selection State Verification](#selection-state-verification) logic above to confirm the list row is highlighted and the sequence number is `1`, then clicks the yellow confirm button to call.

4. **Step 4: Secondary Verification During Dialogue Stage**  
   After the operator arrives, simultaneously recognize the "dialogue icon" and "operator name OCR"; interaction is initiated only if both hit.  
   This way, even if a gift row is clicked in the list, another check prevents "calling the wrong person" before dialogue.

On ADB, both the specific-operator node `GiftOperatorSelectSpecifiedOp` and the gift-receiving node `GiftOperatorSelectGiftOp` search the list within `[520, 130, 690, 390]`, covering the first row and both edges. In receive mode, avatars are identified by `CharacterRecognition`, and `GiftOperatorSelectGiftOpClick` reuses the gift icon box to click, so no separate ADB override is needed.

If the target operator is not found on the current screen, the list scrolls up to 4 times, returning to contact-screen recognition and another search after each swipe. If still not found, it falls into "no selectable operator", which can serve as a round-end condition when "Accept all gifts" is enabled.

### After Calling Operator: What to Do If Dialogue Button Not Found

After call confirmation, the task first waits for the operator to appear and attempts to click the dialogue entry. If the interactive dialogue button is still not visible on screen, it won't wait indefinitely but enters **Position Correction Fallback**, logic in `GiftOperatorNavigation.json`.

The fallback is driven by `GiftOperatorMoveAhead`: it first uses `MapLocateAssertLocation` to confirm the character is still near the Operator Contact Panel, then turns in a fixed order; the number of turns per heading is the `max_hit` of the corresponding node (the counts are reset at the start of the task to avoid residuals from the previous round):

| Order | Node | Orientation | Count |
| ----- | ----------------------------- | ------------------------ | ----- |
| 1 | `GiftOperatorTurnEast` | East (90°) | 2 |
| 2 | `GiftOperatorTurnNorthwest` | Northwest (315°) | 1 |
| 3 | `GiftOperatorTurnNorthByWest` | 15° west of north (345°) | 1 |
| 4 | `GiftOperatorTurnWest` | West (270°) | 2 |
| 5 | `GiftOperatorTurnSoutheast` | Southeast (135°) | 2 |

Each turn is a single `HEADING` waypoint: the camera turns to the given heading and `W` is pressed once, so the character also takes a small step that way; the 8 steps together make a small loop starting from the Operator Contact Panel. After each step the flow jumps back (`[JumpBack]`) to the post-call check and looks for the dialogue button again; once it is found, the dialogue starts and no more turns are made.

`GiftOperatorMoveAhead` also has `max_hit` 8, equal to the sum of the counts above: once the turns are used up it stops matching as well, so the flow can fall through to the failure branch. The file still contains the fixed-position move nodes `GiftOperatorMoveLocation{1,2,3}Move`, but they are not in any `next` list and do not run.

If all 8 steps are used and the button is still not found, or the character is no longer near the Operator Contact Panel, the flow falls into `GiftOperatorMoveFail`: the task ends with an error and prompts "Failed to navigate or locate operator", while retaining a screenshot for troubleshooting. Common causes are the operator spawning outside the area these steps cover, or the position after the call deviating too much from the template ROI.

Two other similar retries handle click offsets caused by the operator walking over:

- Dialogue button found but no dialogue entered after clicking → Step back one step first (this happens only once), then find and click the dialogue button again.
- Dialogue entered but right-side action buttons not yet appeared → The skip button's `next` includes itself, so it keeps clicking until the give/receive buttons appear; with "Only Receive Gifts" enabled, `next` does not include itself, so it clicks only once.

### Differences in Default Mode Operator Selection (Compared to Receive)

The "Any" route doesn't rely on avatars, but instead: switches to trust ascending order → from top to bottom, finds **unselected** rows, and clicks three consecutively.  
The "Specific Operator" route is similar to receive mode's second step, directly matching in the list using `CharacterRecognition`, but without needing to first find the gift icon.
