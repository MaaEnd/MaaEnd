# Development Manual - Custom Actions and Recognition Reference

`Custom` is used to invoke custom logic registered on the project side within a Pipeline. It is divided into two categories:

- `Custom Action`: Executes action logic, such as subtask scheduling, state cleanup, and complex interactions.
- `Custom Recognition`: Executes recognition logic, returns whether it matches, and optionally provides detailed recognition results.

Go implementations in the project are typically located under `agent/go-service/` and use:

- `maa.AgentServerRegisterCustomAction(...)`
- `maa.AgentServerRegisterCustomRecognition(...)`

to complete registration.

---

## Custom Action

Action nodes are used to execute custom actions. A common format is as follows:

```json
{
    "action": "Custom",
    "custom_action": "SomeAction",
    "custom_action_param": {
        "foo": "bar"
    }
}
```

- `custom_action`: The registration name.
- `custom_action_param`: An arbitrary JSON value, serialized by the framework and passed to the implementation side.

### SubTask

The `SubTask` implementation is located in `agent/go-service/common/subtask` and is used to execute a series of subtasks sequentially.

- Parameters:
    - `sub: string[]`: required list of subtask names.
    - `continue?: bool`: whether to continue after a subtask fails. Default is `false`.
    - `strict?: bool`: whether the current action should fail when a subtask fails. Default is `true`.
    - `random_choice?: int`: if set and greater than `0`, the `sub` list is shuffled and at most this many subtasks are picked to run; values exceeding the list length are clamped to it. Defaults to running every subtask in order.

    Before the random pick, subtask nodes in `sub` that cannot be resolved or whose `enabled` is `false` are filtered out (a node without an explicit `enabled` counts as enabled). If no runnable subtask remains after filtering, the action logs an error and returns failure.

Example file: [`SubTask.json`](../../../assets/resource/pipeline/Interface/Example/SubTask.json)

### FailureCollector

`FailureCollector` is implemented in `agent/go-service/common/failurecollector`. It collects failures across multiple subtasks and reports overall failure only after all subtasks finish. An individual subtask failure does not interrupt subsequent subtasks.

Three Custom Actions are provided, linked into one collection by a shared `key`:

- `FailureCollectorReset`: Resets the collection state for the given `key`. Must be called before all RunTask invocations.
- `FailureCollectorRunTask`: Runs the subtask specified by `task`. On success, proceeds normally; on failure, records `failure_task` in occurrence order and optionally runs `recovery_task`. A subtask failure still makes the Action return success so the Pipeline continues (it fails only on invalid parameters or when the `task` node cannot be found).
- `FailureCollectorFinish`: Runs every recorded `failure_task` node in failure order, then clears the state. Returns failure when any failures were recorded, success otherwise.

- Parameters:
    - `FailureCollectorReset`:
        - `key: string`: Collection identifier. Required. Must stay the same throughout one flow and be globally unique.
    - `FailureCollectorRunTask`:
        - `key: string`: Collection identifier. Required.
        - `task: string`: The subtask Pipeline node to run. Required. When the target node is disabled (`Enabled = false`), it is skipped and not treated as a failure.
        - `failure_task: string`: The Pipeline node recorded on failure. Required. This node typically uses `focus` to show a user-visible message in the client.
        - `recovery_task?: string`: A recovery task node to run after a failure. Optional.
    - `FailureCollectorFinish`:
        - `key: string`: Collection identifier. Required.

Example file: [`AutoCollect.json`](../../../assets/resource/pipeline/AutoCollect.json)

### ClearHitCount

The `ClearHitCount` implementation is located in `agent/go-service/common/clearhitcount` and is used to clear the hit count of specified nodes.

- Parameters:
    - `nodes: string[]`: A list of node names to clear. Required.
    - `strict?: bool`: Whether the current Action returns a failure if clearing any node fails. Default is `false`.

Example file: [`ClearHitCount.json`](../../../assets/resource/pipeline/Interface/Example/ClearHitCount.json)

### FalseAction

The `FalseAction` implementation is located in `agent/go-service/common/falseaction` and always returns a failure. It is commonly used as a placeholder in Pipelines where an Action needs to be forced to fail.

- Parameters: None.

### FocusOCRAction

The `FocusOCRAction` implementation is located in `agent/go-service/common/focusocr`. It takes a screenshot, runs a Pipeline recognition node, picks the first OCR text, and prints it via `maafocus`.

Parameters:

- `node: string`: Required. Pipeline recognition node name (OCR, or an `And` whose `box_index` points at OCR).
- `focus: string`: Optional. `maafocus` message. `%s` is the OCR text, e.g. `当前理智 %s` (Current sanity %s). If omitted, the raw text is printed.

Example file: [`FocusOCRAction.json`](../../../assets/resource/pipeline/Interface/Example/FocusOCRAction.json)

```json
{
    "action": {
        "type": "Custom",
        "param": {
            "custom_action": "FocusOCRAction",
            "custom_action_param": {
                "node": "CommonSanityText",
                "focus": "当前理智 %s"
            }
        }
    }
}
```

The node's own recognition still belongs in Pipeline for routing. This Action only screenshots, recognizes, and reports after the node hits.

### RepeatUntilFoundAction / RepeatUntilNotFoundAction

Both are implemented in `agent/go-service/common/repeataction`. They repeatedly run a built-in or custom action, then poll recognition inside a wait window. They succeed when the wait condition is met, and fail after `repeat_count` attempts without success.

- `RepeatUntilFoundAction`: succeeds when **any** `wait_nodes` entry hits.
- `RepeatUntilNotFoundAction`: succeeds when `wait_node` **misses**.

- Shared parameters:
    - `action: string`: Built-in action type (e.g. `Click`). Mutually exclusive with `custom_action`.
    - `custom_action?: string`: Registered custom action name (e.g. `AutoAltClickAction`). Mutually exclusive with `action`.
    - `custom_action_param?: object`: Forwarded to the nested custom action.
    - `repeat_count?: int`: Maximum attempts. Defaults to `3` when omitted or `<= 0`.
    - `interval_ms?: int`: Wait window after each action, in milliseconds. Within the window, screencap/recognize every `500ms` and succeed early once the condition is met. Defaults to `3000` when omitted or `0`. Negative values are invalid.
- `RepeatUntilFoundAction` extra:
    - `wait_nodes: string[]`: Pipeline node names to wait for. Required.
- `RepeatUntilNotFoundAction` extra:
    - `wait_node: string`: Single Pipeline node name to wait until it disappears. Required.

The target position always uses the recognition `box` that triggered this Action (optionally adjusted by outer `target` / `target_offset`). The loop aborts immediately and returns failure when the tasker reports stopping (`Stopping`).

Example file: [`RepeatUntilFoundAction.json`](../../../assets/resource/pipeline/Interface/Example/RepeatUntilFoundAction.json)

### CharacterSearchAction

`CharacterSearchAction` lives in `agent/go-service/common/charactercontroller`. When an interact point cannot be found, it walks a fixed WASD circle to fine-tune position and recognize target nodes. See [CharacterController reference](./components/character-controller.md#action-charactersearchaction) for parameters and path details.

Example file: [`CharacterController.json`](../../../assets/resource/pipeline/Interface/Example/CharacterController.json)

### CameraScanAction

`CameraScanAction` lives in `agent/go-service/common/camerascan`. It moves the camera in discrete steps while recognizing targets in photo mode. The action scans the forward area in a center-out 5 × 5 spiral, where adjacent positions differ by one direction-node step (half a cell, about 22.5°); if nothing hits, it swings back to the center and performs yaw rings at middle, upper, and lower pitch levels (8 turns per ring, 2 steps each, about one full turn). It recognizes once after moving to each position (a step may move the camera several times, with no recognition in between), and not at all on the reset step; it succeeds when any target hits, and fails after the complete scan misses.

- `wait_nodes: string[]`: Pipeline recognition nodes checked after moving to each camera position. Required; any hit succeeds. The reset step is not checked.
- `aim_target?: bool`: Whether to swipe from the screen center to the hit recognition result's `Box` center before returning. Defaults to `false`.
- `move_up?: string`: Node for one upward camera step. Defaults to `__CameraScanMoveUp`.
- `move_down?: string`: Node for one downward camera step. Defaults to `__CameraScanMoveDown`.
- `move_left?: string`: Node for one leftward camera step. Defaults to `__CameraScanMoveLeft`.
- `move_right?: string`: Node for one rightward camera step. Defaults to `__CameraScanMoveRight`.
- `fallback_yaw_steps?: int`: Discrete yaw movements in each fallback ring. Defaults to `8` (2 direction-node steps each, so 8 makes about one full turn); range `[4, 72]`.

Camera movement runs through `ctx.RunTask` on the corresponding direction nodes (defaults in `Common/Private/CameraScan/Action.json`). Those defaults carry `post_wait_freezes` (`time` 40ms, `timeout` 200ms, threshold 0.95, `rate_limit` 40ms): each swipe returns only after the screen settles, so recognition never runs on a frame captured while the camera is still turning. The compared area is the union of the photo stop node's search ranges, `__TakePhotoShutter` → `[0, 100, 1174, 580]`, not the full screen: a full-screen comparison also counts UI animations and makes every cell wait for the whole `timeout`. When using different `wait_nodes`, set these direction nodes' `target` to the matching node's `roi`, or supply custom direction nodes. It waits once per cell, so lower `timeout` if that is too slow. Aiming still uses the private node `__CameraScanAimSwipe`.

### PipelineOverride

The `PipelineOverride` implementation is located in `agent/go-service/common/pipelineoverride` and is used at runtime to merge **node-organized partial JSON** into the Pipeline. By default it uses `ctx.OverridePipeline` (current task only); resource-level override is optional. It is suitable for dynamically toggling node switches or adjusting recognition/action parameters **without changing the static flow topology**.

- Parameters:
    - `patch: object`: Required. Keys are **node names**, and values are the **partial override objects** for those nodes. Semantics are consistent with MaaFramework's `OverridePipeline`: same-named nodes are merged, same-named fields are overwritten.
    - `allow_next?: bool`: Whether to allow partial node objects to contain top-level `next`. Default is `false`; when `false`, `next` will be removed from each patch item before application to avoid runtime modification of the preset topology.
    - `strict?: bool`: When `allow_next` is `false`, if a patch still contains `next`, whether to immediately report an error and fail. Default is `false` (will remove `next` and log it); if `true`, the current Action fails immediately and no overrides are applied. If `allow_next` is `true`, `strict` is ignored and treated as `false`.
    - `resource_override?: bool`: Whether to apply a resource-level override (`Resource.OverridePipeline`). Default is `false` (Context / current-task scope); when `true`, node definitions on the bound Resource are rewritten and later tasks sharing that Resource are affected—evaluate side effects carefully.

Usage Recommendations:

- Prioritize deciding the strategy at the **process entry point**; if adjustments are necessary midway, try to only modify fields like `enabled`, recognizer parameters, and action parameters. Avoid arbitrarily changing the `next` graph structure.
- If runtime modification of `next` is genuinely required, explicitly set `allow_next: true` and self-assess the debugging and regression costs; it should be kept off by default.
- Keep `resource_override: false` by default; enable it only when a cross-task / global node rewrite is truly required.
- For troubleshooting, use in conjunction with additional log or screenshot nodes.
- Runtime logs only record non-sensitive metadata such as node count, node names, and parameter length; they do not output the complete `custom_action_param` or patch content, which may contain sensitive information like credentials and tokens.

Example file: [`PipelineOverride.json`](../../../assets/resource/pipeline/Interface/Example/PipelineOverride.json)

### AttachToExpectedRegexAction

The `AttachToExpectedRegexAction` implementation is located in `agent/go-service/common/attachregex`. It is used to generically read keywords from the target node's own `attach` and write the merged allowlist regex back to the target OCR node's `expected`.

- Parameters:
    - `target: string` / `targets: string[]`: Target node name(s) whose `expected` is overwritten; at least one is required, and `targets` handles several nodes at once.
    - `substring?: bool`: Optional, default `false` (exact match `^(…)$`); `true` generates a substring match `.*(…).*`.
    - `keywords?: string`: Optional. Builds the regex from this string instead of `attach` (split on `,` `，` `;` `；` `、` and whitespace, deduplicated).
    - `confusables?: bool`: Optional, default `false`. When `true`, visually confusable ASCII characters in keywords (`l/I/1/L`, `O/0/o`, `S/5/s`, `B/8`, `Z/2/z`, `G/6`) expand into character classes (e.g. `l` → `[1IlL]`); other characters are still escaped verbatim. Use this where OCR tends to read lowercase `l` as uppercase `I` (e.g. friend-name matching). Only effective in `keywords` mode.

Processing Rules:

- `attach` supports both `string` and `string[]` value types; it automatically trims whitespace, deduplicates, and applies regex escaping.
- When the keyword list is empty, `a^` (equivalent to "never match") is generated.
- The final merged regex overrides the target node's `expected` via `OverridePipeline`.

Example:

```json
{
    "action": "Custom",
    "custom_action": "AttachToExpectedRegexAction",
    "custom_action_param": {
        "target": "Priority2OCR"
    }
}
```

Compatibility Notes:

- The Credit Shop has been switched to directly use `AttachToExpectedRegexAction`.
- To override several target nodes, list them in `targets`.
- If multiple nodes require the same allowlist, the same `attach` should be written into their respective nodes in the task configuration.
- Other tasks are also recommended to use the generic name to avoid coupling with specific business logic.

### PostStop

The `PostStop` implementation is located in `agent/go-service/common/poststop`. It calls `Tasker.PostStop()` to asynchronously stop the current task. It is suitable for scenarios where a condition in the Pipeline requires actively terminating the entire task.

- Parameters: None.

### AutoAltClickAction

The `AutoAltClickAction` implementation is located in `agent/go-service/common/autoalt`. It performs an Alt + Click operation at a specified position. It first presses the Alt key, clicks the target position, and then releases the Alt key.

- Parameters:
    - `target_offset?: [int, int, int, int]`: Optional. Format like `[dx, dy, dw, dh]`, overlaid onto `box` before clicking the center; semantics are consistent with the `target_offset` of the built-in `Click` action. If omitted, it directly clicks the center of `box`.

The default target position is determined by the `box` of the Pipeline node.

### AutoCtrlClickAction

`AutoCtrlClickAction` is implemented alongside `AutoAltClickAction` in `agent/go-service/common/autoalt`. It performs Ctrl + Click at a specified position. Pressing Ctrl, clicking, and releasing Ctrl all run through Pipeline child nodes, allowing platform resources to override the corresponding key codes. It still attempts to release Ctrl when pressing or clicking fails.

- Parameters: None.

The target position is determined by the Pipeline node's `box` and can be adjusted with the outer `target` / `target_offset` fields.

### AutoAltSwipeAction

The `AutoAltSwipeAction` implementation is located in `agent/go-service/common/autoalt`. It performs an Alt + Swipe operation. It first presses the Alt key, executes the swipe, and then releases the Alt key.

- Parameters (all optional, passed through to the Swipe action of the child node `__AutoAltSwipeMouseSwipeAction`):
    - `begin?: [int, int] | [int, int, int, int]`: Swipe start point; defaults to `arg.Box` if omitted.
    - `end?: [int, int] | [int, int, int, int]`: Swipe end point; defaults to `arg.Box` if omitted.
    - `begin_offset?: [int, int, int, int]`: Overlays `[dx, dy, dw, dh]` onto the default start point (`arg.Box`).
    - `end_offset?: [int, int, int, int]`: Overlays `[dx, dy, dw, dh]` onto the default end point (`arg.Box`).
    - `duration?: int`: Swipe duration in milliseconds.
    - `end_hold?: int`: Hold duration after the swipe ends in milliseconds.
    - `only_hover?: bool`: Whether to only hover swipe.

### AutoSwipeClickAction

The `AutoSwipeClickAction` implementation is located in `agent/go-service/common/autoalt`. It runs `__AutoSwipeClickHoverAction`, then `__AutoSwipeClickClickAction`.

On PC, the hover swipe moves from the screen center to the current recognition box, waits 200 milliseconds, then clicks. The ADB resource overrides the hover node with `DoNothing`, so only the click runs.

- Parameters: None.

The target position is determined by the Pipeline node's `box`.

### EveryNthHitReset

The `EveryNthHitReset` implementation is located in `agent/go-service/common/everynthhit`. It clears the `EveryNthHit` counter of the given `key` so the next run starts counting again from 1.

- Parameters:
    - `key: string`: Counter identifier. Required. It must match the `key` used by `EveryNthHit`.

It still returns success when that `key` has no counter yet; an empty `key` or a `custom_action_param` that is not valid JSON logs an error and returns failure.

Example file: [`EveryNthHit.json`](../../../assets/resource/pipeline/Interface/Example/EveryNthHit.json)

### RunOnceReset

The `RunOnceReset` implementation is located in `agent/go-service/common/runonce`. It resets a `RunOnce` node so that it hits once more the next time it is evaluated.

- Parameters:
    - `node: string`: Name of the `RunOnce` node to reset. Required.

It also returns success when the node has not hit yet; an empty `node` or a `custom_action_param` that is not valid JSON logs an error and returns failure.

---

## Custom Recognition

Recognition nodes are used to execute custom recognition. A common format is as follows:

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "SomeRecognition",
            "custom_recognition_param": {
                "foo": "bar"
            }
        }
    }
}
```

- `custom_recognition`: The registration name.
- `custom_recognition_param`: An arbitrary JSON value, serialized by the framework and passed to the implementation side.
- Returns `true` to indicate a match; returns `false` to indicate no match.

### ExpressionRecognition

The `ExpressionRecognition` implementation is located in `agent/go-service/common/expressionrecognition`. It is used to evaluate boolean expressions composed of numerical recognition nodes. Under the hood it reuses `pkg/recogtarget` (And unwrapping), `pkg/ocrnum` (OCR → integer), and `pkg/boolexpr` (placeholders and evaluation); see [Go Service `pkg/` Shared Packages](./go-service-pkg.md) for details.

Parameters:

- `expression: string`: Required. The expression must ultimately evaluate to a boolean value.
- `box_node?: string`: Optional. Which recognition node's result box to return upon a match; if the node is `And`, it will first execute that node, then read the corresponding sub-recognition result's box from the current recognition results based on its native `box_index` (if that child is again an `And` node referenced by name, it follows that node's `box_index` further down).
- `focus_matched_resolved_expression?: bool` / `focus_unmatched_resolved_expression?: bool`: Optional, default `false`. When `true`, prints the value-substituted expression via `maafocus` after a match / miss (e.g. `120<300 matched`).

Placeholder Rules:

- Use `{NodeName}` to reference other recognition nodes.
- Referenced nodes are executed once with the current image `arg.Img`.
- If a referenced node is `And`, the current implementation first executes the `And` node itself, then reads the corresponding sub-recognition result from the current recognition results based on that node's native `box_index` (if that child is again an `And` node referenced by name, it follows that node's `box_index` further down), and treats it as the final source for that node's value.
- The current implementation extracts numerical values from the referenced node's OCR results to participate in the calculation and supports common abbreviation formats, such as `1.38万`, `13.8K`, `22.01M`; these values are converted to integers before participating in the expression calculation.

Supported Operations:

- Arithmetic: `+` `-` `*` `/` `%`
- Comparison: `<` `<=` `>` `>=` `==` `!=`
- Logical: `&&` `||` `!`
- Grouping: `(...)`

Example:

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "ExpressionRecognition",
            "custom_recognition_param": {
                "expression": "{CreditShoppingReserveCreditOCRInternal}<300",
                "box_node": "CreditShoppingReserveCreditOCRInternal"
            }
        }
    }
}
```

Another example:

- `{CurrentCredit}<300`
- `{CurrentCredit}-{RefreshCost}<400`
- `({NodeA}+{NodeB})>=100 && {NodeC}==1`

Important Notes:

- The expression result must be a boolean value; otherwise, recognition fails.
- Referenced nodes should currently return a parseable OCR numerical result; otherwise, expression evaluation fails.
- For `And` nodes, the sub-recognition result finally selected via `box_index` currently needs to contain a parseable OCR numerical result.
- Integer literals in expressions, and values converted from OCR, if they exceed the range representable by the platform's `int`, are automatically clamped to the `int` maximum or minimum (positive overflow takes the maximum, negative overflow takes the minimum), and a warning log is output; expression evaluation continues rather than failing immediately.
- This recognizer is only responsible for expression evaluation, not for the business semantics itself; the business side should organize nodes and thresholds within the Pipeline.
- For the same kind of boolean expression over **IMS cached item quantities**, use IMS R1 `ItemQuantitySatisfied` (`{ITEM_ID}` placeholders; see [IMS docs](./components/ims.md#r1-itemquantitysatisfied)). Do not pass item IDs to this recognizer.

### ListCompleteRecognition

The `ListCompleteRecognition` implementation is located in `agent/go-service/common/listcomplete`. It detects whether a list has **already reached the end** by comparing template similarity in a given region.

**Hit semantics: `true` = list complete; `false` = not complete yet (keep scrolling).**

Parameters:

- Native `roi: [x, y, w, h]`: Optional. Recognition region at 720p; defaults to fullscreen. In V2, put it inside `recognition.param` alongside `custom_recognition` (not inside `custom_recognition_param`).
- `custom_recognition_param.threshold: number`: Optional, default `0.9`. TemplateMatch threshold; score `>= threshold` means the region is unchanged (list complete) and the recognition hits.

Behavior:

1. Read `attach.ready` from the current custom recognition node.
2. If `ready` is false (first run): crop the native `roi`, write it via `OverrideImage` as `ListCompleteRecognition/<current-node>.png`, set `attach.ready` to `true`, and return **no match** (cannot decide complete yet).
3. If already ready: run `TemplateMatch` against that template inside the same `roi`.
4. Score `>= threshold`: treat the list as complete and return a **match**.
5. Score below threshold: recapture and `OverrideImage`, then return **no match** (keep scrolling).

Pipeline layout: place this recognition **before** the swipe node; on hit take the "complete" branch, on miss fall through to swipe. The swipe node must set `post_wait_freezes`.

Example file: [`ListCompleteRecognition.json`](../../../assets/resource/pipeline/Interface/Example/ListCompleteRecognition.json)

```json
{
    "ExampleScan": {
        "next": [
            "ExampleComplete",
            "[JumpBack]ExampleScroll"
        ]
    },
    "ExampleComplete": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ListCompleteRecognition",
                "custom_recognition_param": {
                    "threshold": 0.9
                },
                "roi": [480, 160, 320, 400]
            }
        },
        "action": "DoNothing",
        "attach": {
            "ready": false
        },
        "next": ["ExampleDone"]
    },
    "ExampleScroll": {
        "recognition": "DirectHit",
        "action": "Swipe",
        "begin": [650, 470],
        "end": [650, 150],
        "post_wait_freezes": 200
    }
}
```

Notes:

- **The screen must already be still when recognition runs.** This recognizer compares the current frame with the template captured on the previous round. If inertia, bounce, or transition animation is still running when the next recognition starts, the region keeps changing, so completion cannot be decided and scrolling continues. Put `post_wait_freezes` on the **swipe node** (optionally with a `target` ROI over the list area) so the frame freezes before returning to scan/recognition.
- State is stored in `attach.ready` on the **current Custom recognition node**; the runtime template is kept by `OverrideImage` and is not written to disk.
- To restart a list scan, set that Custom node's `attach.ready` to `false` (for example via `PipelineOverride`).
- This recognizer only answers "is the list complete"; scrolling/clicking still belong in Pipeline.

### ScrollbarRecognition

`ScrollbarRecognition` lives in `agent/go-service/common/listcomplete`. It detects the scrollbar's white thumb and returns its position and length. This recognizer is stateless and does not read or write `attach`; use it when a Pipeline or Custom component needs the thumb region, current position, or length.

**Hit semantics: `true` = a valid thumb was found; `false` = no valid thumb was found.**

Parameters:

- Native `roi: [x, y, w, h]`: Required. A narrow 720p region covering only the scrollbar track. In V2, put it inside `recognition.param` alongside `custom_recognition`.
- No `custom_recognition_param` parameters.

Output:

- `Box`: The absolute 720p thumb region `[roi.x, roi.y + top, roi.width, length]`, suitable as a target for subsequent actions or recognitions.
- `Detail`: A JSON object where `top` and `bottom` are relative to the ROI top and `length = bottom - top + 1`.

```json
{
    "top": 9,
    "bottom": 31,
    "length": 23
}
```

Both scrollbar recognizers share the same detector: for each ROI row it averages `min(R, G, B)` of the 3 brightest pixels and compares it with the median of the 3px background strips left and right of the ROI; rows whose normalized brightening is `>= 0.45` count as thumb rows. After filling internal gaps of up to 2 rows, it picks, among continuous segments at least 5px long, the one with the highest cumulative contrast.

```json
{
    "ExampleScrollbar": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ScrollbarRecognition",
                "roi": [
                    1119,
                    220,
                    5,
                    255
                ]
            }
        }
    }
}
```

### ScrollbarCompleteRecognition

`ScrollbarCompleteRecognition` lives in the same package as `ScrollbarRecognition` and reuses the same internal thumb detector. It stores and compares consecutive positions on top of that basic result, making it suitable for top/bottom detection when list content or backgrounds change and a full-region template comparison is not stable.

**Hit semantics: `true` = the scrollbar did not move, or no scrollbar was detected twice consecutively, so the list is at the top, bottom, or is not scrollable; `false` = completion cannot be determined yet (keep scrolling).**

Parameters:

- Native `roi: [x, y, w, h]`: Required. A narrow 720p region covering only the scrollbar track. In V2, put it inside `recognition.param` alongside `custom_recognition`, not inside `custom_recognition_param`.
- `custom_recognition_param.position_tolerance: integer`: Optional, default `2`, minimum `0`. The recognition hits when both the top and bottom thumb boundaries differ from the previous recorded position by no more than this many 720p pixels. `0` requires exact agreement for both boundaries.

Behavior:

1. Use the same internal detector as `ScrollbarRecognition` to obtain `[top, bottom]`.
2. On the first recognition or after the thumb moves, write the boundaries to `attach.scrollbar_top` / `attach.scrollbar_bottom` on the current node, set `attach.ready` to `true`, and return **no match**.
3. On later recognitions, return a **match** only when both boundaries are within `position_tolerance`; otherwise update the stored position and return **no match**.
4. The first missing valid white segment records `attach.scrollbar_missing = true` and returns **no match**, allowing the Pipeline to perform one confirmation scroll. If the next observation is also missing, return a **match** and treat the list as not scrollable. Detecting a valid thumb later clears the missing state.

The Pipeline layout is the same as for `ListCompleteRecognition`: put this recognition before the scroll node; a hit takes the "boundary reached" branch, while a miss falls through to scrolling. The scroll node must set `post_wait_freezes` so the next recognition runs only after the frame is still.

```json
{
    "ExampleScrollbarComplete": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ScrollbarCompleteRecognition",
                "custom_recognition_param": {
                    "position_tolerance": 2
                },
                "roi": [
                    1119,
                    220,
                    5,
                    255
                ]
            }
        },
        "attach": {
            "ready": false
        }
    }
}
```

Notes:

- The ROI should cover only the scrollbar track. White text or icons in the list may otherwise form a longer continuous segment.
- The first call only records a thumb position or missing observation and cannot determine completion. Before a fresh list scan, reset `attach.ready` on the current node to `false` through `PipelineOverride`; this also starts a new missing-confirmation cycle.
- The component does not distinguish "top" from "bottom"; that meaning comes from the Pipeline's current scroll direction.
- The component only detects the list boundary. Scrolling and subsequent business flow still belong in Pipeline.

### ExpendableRecognition

The `ExpendableRecognition` implementation is located in `agent/go-service/common/expendable`. It implements one-shot consumption of list items (visit once, then exclude via `attach.visited`), such as unread event-center entries or friends in a visit list.

Parameters:

- `candidate: string`: Required. An `OCR` node, or an `And` whose `box_index` points at the text OCR. Only that named OCR is patched; the candidate hit box is returned for `Click`.
- `visited_node: string`: Optional. Read/write `attach.visited` on this node instead of the current Custom node. Multiple consumable nodes can share one blacklist (e.g. remark-first + any-friend).
- `key_regex: string`: Optional. Extract the visited key from OCR text (capture group 1 if present, otherwise the full match; fall back to the raw text on no match). Without it, behavior matches the original exact full-string store/exclude. With it, the blacklist also tolerates non-digit OCR tail noise after the key. Game-specific rules (e.g. cut remark names at the first `)`, cut normal names at `#UID`) stay in Pipeline.

Behavior:

1. Load `attach.visited` from `visited_node` (or the current Custom node).
2. Resolve the key OCR from `candidate` (`And.box_index`), read its `expected`, rebuild a negative blacklist from `visited`, and override only `expected` (`order_by` and other fields stay as-is).
3. Run `candidate`; miss means no match.
4. Extract OCR text from the hit; if `key_regex` is set, derive the key first, then append to that node's `attach.visited`, and return the hit box.

Candidate layout, click target, remark priority (multi `expected` + `order_by: Expected`, or two consumable nodes + shared `visited_node`), and how OCR text becomes a key stay in Pipeline.

Example file: [`ExpendableRecognition.json`](../../../assets/resource/pipeline/Interface/Example/ExpendableRecognition.json)

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "ExpendableRecognition",
            "custom_recognition_param": {
                "candidate": "SomeCandidateAnd",
                "key_regex": ".*?[)）]"
            }
        }
    },
    "attach": {
        "visited": []
    }
}
```

Notes:

- State lives in `attach.visited` on `visited_node` (default: the current Custom recognition node).
- Clear that node's `attach.visited` before a fresh scan (task re-entry or `PipelineOverride`).
- `expected` on key OCR nodes is fully replaced with "base patterns + visited blacklist"; bases come from the node before override (previous exclusion prefixes are stripped).
- Key OCR leaves must be **named node refs** (`And.box_index` must not point at an inline OCR object).
- `key_regex` only runs caller-declared truncation; the shared component never embeds game-specific copy rules.

### ScheduleRecognition

The `ScheduleRecognition` implementation is located in `agent/go-service/common/schedule`. It is used to determine whether the current task should continue executing based on the day of the week (game days start at 04:00 local time). It only returns whether recognition matches; it does not directly run subtasks in Go; subsequent flows should be organized via the Pipeline's `next`.

- Parameters: None.
- `attach` field (written in the current recognition node, can be merged in the task configuration):
    - `monday: bool` — Whether to execute on Monday.
    - `tuesday: bool` — Whether to execute on Tuesday.
    - `wednesday: bool` — Whether to execute on Wednesday.
    - `thursday: bool` — Whether to execute on Thursday.
    - `friday: bool` — Whether to execute on Friday.
    - `saturday: bool` — Whether to execute on Saturday.
    - `sunday: bool` — Whether to execute on Sunday.

When a weekday flag is omitted, it defaults to `false` (do not execute that day). If the current day is not within the scheduling range, this Recognition emits the localized `schedule.skip_today` message via `maafocus` and returns no match.

### CountDownAction

`CountDownAction` is implemented in `agent/go-service/common/countdown`. It pauses execution for a specified duration and displays a countdown timer in the execution log.

The remaining time is logged at an interval based on the total duration: only the start and end are logged for durations up to 10 seconds; every 30 seconds for durations up to 5 minutes; every 60 seconds for longer durations.

Parameters:

- `useOCRResult: bool`: Optional, default `false`. Specifies whether to use the OCR recognition result of the current node as the wait duration. When enabled, `duration` is ignored, but the OCR text is still parsed according to `duration_type`.
- `duration: int | string`: Required when `useOCRResult` is `false`. The wait duration for this instance. The specific format and unit are determined by `duration_type`. The parsed duration must be greater than zero and cannot exceed 24 hours.
- `duration_type: int`: Optional, default `0`. The format and unit of the wait duration:
    - `0`: Milliseconds, specified as an integer. For example, `3000` represents 3 seconds.
    - `1`: Seconds, specified as an integer. For example, `60` represents 1 minute.
    - `2`: Minutes, specified as an integer. For example, `20` represents 20 minutes.
    - `10`: Go duration string. For example, `"1h20m30s"`. Here, `h`, `m`, and `s` represent hours, minutes, and seconds respectively; each component can be omitted, such as `"20m"` or `"1h30s"`.
    - `11`: `hh:mm:ss` or `mm:ss` string. For example, `"01:20:30"` or `"20:30"`. Both standard and Chinese full-width colons (`：`) are supported.
- `duration_format_hms: string`: Optional, default `countdown.format.hms`. The i18n key used when the remaining time is equal to or greater than 1 hour.
- `duration_format_ms: string`: Optional, default `countdown.format.ms`. The i18n key used when the remaining time is equal to or greater than 1 minute but less than 1 hour.
- `duration_format_s: string`: Optional, default `countdown.format.s`. The i18n key used when the remaining time is less than 1 minute.
    - In `duration_format_s`, `{ss}` can be used to represent seconds with a leading zero (e.g., `3` is formatted as `03`), while `{s}` represents seconds without a leading zero (e.g., `3` is output as-is).
    - In `duration_format_ms`, in addition to `{ss}` and `{s}`, you can use `{mm}` to represent minutes with a leading zero and `{m}` to represent minutes without a leading zero.
    - In `duration_format_hms`, in addition to `{mm}`, `{m}`, `{ss}`, and `{s}`, you can use `{hh}` to represent hours with a leading zero and `{h}` to represent hours without a leading zero.
- `step_message: string`: Optional, default `countdown.message.step`. The i18n key for the log message output when the countdown updates. The corresponding text must contain exactly one `%s` to receive the formatted remaining time.
- `done_message: string`: Optional, default `countdown.message.done`. The i18n key for the log message output when the countdown finishes normally. The corresponding text can contain one `%s` to receive the formatted total wait duration of this instance.
- `stop_message: string`: Optional, default `countdown.message.stop`. The i18n key for the log message output when the countdown is terminated prematurely due to a task stop event.
- `complex_conf: object`: Optional. Complex mode configuration, used to set the cumulative wait duration ceiling and the maximum single wait duration:
    - `complex_mode: int`: Optional, default `0`. `0` means complex mode is disabled; `1` means the step is directly skipped if the wait duration exceeds the cumulative wait duration ceiling; `2` means if the wait duration exceeds the cumulative ceiling, the wait will proceed but will be capped at that ceiling.
    - `long_duration_max: int | string`: Optional. The cumulative wait duration ceiling, parsed according to `long_duration_type`. Required when complex mode is enabled. Must be greater than zero and cannot exceed 24 hours.
    - `long_duration_type: int`: Optional, default `0`. The format and unit of the cumulative wait duration ceiling. Takes the same values as `duration_type`: `0` for millisecond integers, `1` for second integers, `2` for minute integers, `10` for Go duration strings, and `11` for `hh:mm:ss` or `mm:ss` strings.
    - `long_duration_step_max: int`: Optional, default `1200`. The maximum duration for a single wait step, in seconds (defaults to 20 minutes per step).
    - `reset_start_time: bool`: Optional, default `false`. In complex mode, whether to restart the cumulative duration tracking. It is recommended to set this to `true` during the first call of an expected batch of countdowns, and it must be set to `false` for subsequent calls.

Example:

```json
{
    "action": {
        "type": "Custom",
        "param": {
            "custom_action": "CountDownAction",
            "custom_action_param": {
                "duration": 3000
            }
        }
    }
}
```

### EveryNthHit

The `EveryNthHit` implementation is located in `agent/go-service/common/everynthhit`. It provides count-based throttling: every time the node is evaluated, the counter for its `key` increases by one; the Nth evaluation hits and resets the counter.

**Hit semantics: `true` = this evaluation is exactly the Nth one (the counter has been reset); `false` = everything else.**

Parameters:

- `key: string`: Counter identifier. Required. Counters are isolated per `key`, so different keys never affect each other.
- `every: int`: How many evaluations produce one hit. Required. Must be a positive integer (`>= 1`).

Behavior:

1. Counters live inside the go-service process, are isolated per `key`, and are not written to Pipeline `attach`; stopping or re-entering a task does not clear them automatically.
2. When `every <= 0`, nothing is counted and recognition always returns `false`, with a warn log entry; non-integer values already fail during JSON parsing.
3. After the Nth hit the counter resets to zero, and the next evaluation starts again at `1`.
4. On a hit, the native `roi` is returned as the `Box`.
5. Use `EveryNthHitReset` on the same `key` when every run must start from a clean count.

Note: the counter only grows by evaluation, so a node that the main loop keeps polling also consumes counts; put it on an explicit flow branch if it should count only when the flow really reaches it. An empty `key` or a `custom_recognition_param` that is not valid JSON logs an error and returns no match; it never panics.

Example file: [`EveryNthHit.json`](../../../assets/resource/pipeline/Interface/Example/EveryNthHit.json)

### RunOnce

The `RunOnce` implementation is located in `agent/go-service/common/runonce`. It gates something to happen only once per run: keyed by the node it belongs to, it hits the first time that node is evaluated in the current run and never hits again.

**Hit semantics: `true` = this is the first evaluation of the node in the current run; `false` = everything else.**

Parameters: none.

Behavior:

1. The record lives inside the go-service process. MXU restarts the agent every time it starts running tasks, so the scope is exactly one run.
2. Records are keyed by node name, so different nodes never affect each other. Define it as a standalone node and reference it by name inside `And` / `Or`; an inline sub-recognition has no node name, so it logs an error and returns no match.
3. On a hit, the native `roi` is returned as the `Box`.
4. Use `RunOnceReset` on the same node name when it needs to hit again.

Note: a single evaluation uses up the hit, whether or not the conditions after it in the same `And` match. Inside an `And`, it is not evaluated when an earlier condition fails, which lets you limit when the single hit is used.

### ProcessRunningRecognition

The `ProcessRunningRecognition` implementation is located in `agent/go-service/common/processrunning`. It checks whether a process with the given name is running (case-insensitive) and reuses `pkg/processutil` under the hood.

**Hit semantics: `true` = the process is running; `false` = the process is not running, or the parameter / process enumeration failed.**

Parameters:

- `process_name: string`: Required. The process name to check.

On a hit, the native `roi` is returned as the `Box`. Missing parameters, invalid JSON, or failed process enumeration log an error and return no match.

## Summary

When writing a Pipeline, the built-in `TemplateMatch` / `OCR` / `Click` / `Swipe` can handle most needs. When they fall short—for example, comparing two OCR values, dynamically adjusting parameters at runtime, or batch running subtasks—then refer to this document to see if there's an existing Custom action or recognition to use.

| Scenario | Use |
| ---------------------------------------- | ----------------------------- |
| Run a series of subtasks in order | `SubTask` |
| Clear hit count of a node | `ClearHitCount` |
| Force an Action to fail | `FalseAction` |
| Screenshot then report Pipeline OCR | `FocusOCRAction` |
| Repeat an action until a node appears | `RepeatUntilFoundAction` |
| Repeat an action until a node disappears | `RepeatUntilNotFoundAction` |
| Actively stop the current task | `PostStop` |
| Change node parameters at runtime | `PipelineOverride` |
| Write keywords as regex back to OCR node | `AttachToExpectedRegexAction` |
| Evaluate OCR numerical expressions | `ExpressionRecognition` |
| Detect list completion by region template | `ListCompleteRecognition` |
| Detect whether a process is running | `ProcessRunningRecognition` |
| Get the scrollbar thumb position and length | `ScrollbarRecognition` |
| Detect a list top or bottom by scrollbar position | `ScrollbarCompleteRecognition` |
| Consumable pick (visited exclusion) | `ExpendableRecognition` |
| Gate subsequent nodes by day of week | `ScheduleRecognition` |
| Alt + Click at specified position | `AutoAltClickAction` |
| Ctrl + Click at specified position | `AutoCtrlClickAction` |
| Alt + Swipe | `AutoAltSwipeAction` |
| Hover from the screen center to the recognition box, then click | `AutoSwipeClickAction` |
| Blocking Countdown Delay | `CountDownAction` |
| Hit once every N evaluations | `EveryNthHit` |
| Clear an EveryNthHit counter | `EveryNthHitReset` |
| Hit only once per run | `RunOnce` |
| Reset RunOnce so it hits again | `RunOnceReset` |

All Custom Go code implementations are located under `agent/go-service/`. Pipeline authors do not need to concern themselves with this; just write the JSON according to the documentation parameters.
