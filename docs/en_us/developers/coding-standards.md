# Coding Standards

## AI Programming Standards

### Prohibit Brainless Use of AI for Development

- Issuing vague commands to AI directly, such as "help me develop xxx feature and submit a PR" or "help me fix this bug and submit a PR."
- In critical modules, using AI to generate large amounts of hard-to-maintain, hard-to-understand "black box" code—for example, meaningless over-encapsulation or piling thousands of lines of Go/C++ for simple features.
- Submitting code that you cannot understand or control in critical modules.

> [!CAUTION]
> It is prohibited to have AI directly write Pipelines without providing context such as game interface screenshots and interface navigation logic.
> MaaFramework's Pipeline is heavily dependent on the game interface and business logic. AI lacking interface information can only rely on hallucinations and existing project code to piece things together, resulting in very low-quality code.
> Adequate information must include: each recognition node needs to provide `roi` and template images, and explain the navigation relationship between interfaces (from which interface, click what, to where).
>
> PRs that do not meet the above conditions will be closed directly.

_Custom code is usually only maintainable by the original author. If even the author cannot understand it, don't even think about extending new features—no one will dare to fix bugs either. Moreover, you cannot thoughtlessly let AI take full responsibility for fixes—neither reviewing nor understanding the changes yourself; furthermore, the success rate of fully handing things over to AI is still relatively low in this project._

### Recommended AI Development Approach

- First learn the coding standards of this project; design the architecture yourself, or use AI suggestions as a reference.
- Use AI for targeted incremental development, and review the generated code yourself to ensure it meets expectations.
- Submit a PR only after confirming everything is correct.

## Pipeline Low-Code Standards

### Naming: PascalCase

Node names use PascalCase, prefixed with the task name or module name within the same task. For example, `AutoSellPressStockRedistribution`, `DailyProtocolPassInMenu`, `RealTimeAutoSkipEntry`.

### Recognize → Operate → Recognize Again

Each step of operation is based on recognition.

**Recommended:** Recognize A → Click A → Recognize B → Click B

**Prohibited:** Recognize everything once → Click A → Click B → Click C

For example:

1. In interface navigation, you need to recognize the navigation button → click the navigation button → recognize that the interface has finished navigating.
   _You cannot guarantee that the screen will still be the same after clicking the close button. In extreme cases, a game might pop up a new pool announcement, and directly clicking the next node might lead you into the gacha system._
   _You cannot guarantee whether background loading is needed during interface navigation, causing the screen to freeze. Directly clicking the next node might have no effect._

2. When clicking a button that changes account data, you need to recognize the submit button → click the submit button → recognize that the button click was successful.
   _You cannot guarantee that every user's network is smooth. If the button click event does not successfully interact with the server, the entire interactive interface may freeze and become unresponsive, no matter how many times you click._

### Do Not Blindly Retry or Add Limits

**The project rejects the following two kinds of retries:**

1. **Retries that easily cause infinite loops** — after a failure, the operation retries itself, fails again, and loops endlessly until it times out.
2. **Retries that mask failures** — using retries to paper over a failure instead of fixing the real problem.

For example:

1. When a click has no response, clicking again.
   _Wait for the screen to stabilize using `pre_wait_freezes`, `post_wait_freezes`, or add an intermediate node to confirm the button is clickable before executing. The second click might have already acted on an element on the next screen. See [Issue #816](https://github.com/MaaEnd/MaaEnd/issues/816) for details._

2. Rerunning a sub-task after it fails.
   _Retrying only slightly increases the success rate and does not fundamentally solve the problem. It only makes the code harder to maintain, eventually leading to trying A, then B, then C if it fails, retrying A 3 times and B 2 times, making the problem difficult to locate._

3. Adding `max_hit` after a node enters an infinite loop.
   _An infinite loop is usually caused by recognition issues or logical flaws. Blindly adding `max_hit` will only interrupt the logic, similar to blindly throwing exceptions in code to break out of a task, leading to unpredictable consequences._

**Recommended:** When encountering a bug, find the root cause, specifying which node failed, which recognition did not meet expectations, and what the game triggered that caused the unintended interaction or lack of response. Then fix the recognition and operation issues of the corresponding node.

**Prohibited:** Trying the same operation again, blindly adding max_hit.

If you truly run into a problem that cannot be solved (such as the game's own animation freezing or network fluctuations), a limited number of retries may be introduced after discussion in the development group.

### Handling Pop-ups and Loading

A good process is not just "the main flow works," but: the normal main flow works, pop-ups can be handled, and loading can be waited through, while using linear flows as much as possible to improve speed and stability.

Common practice is to add to `next`:

```jsonc
"next": [
   "SceneEnterXXXSuccess", // Successfully entered the target scene
   "SceneEnterXXXConfirmPopUp", // Handle pop-up. This node does not use JumpBack; its next connects to SceneEnterXXXSuccess to ensure a linear flow
   "[JumpBack]SceneWaitLoadingExit"
]
```

### Prohibit Hard Delays

Use `pre_delay`, `post_delay`, `timeout`, `on_error` as little as possible. Avoid blind sleep by adding intermediate recognition nodes.

**Do not use delays for stability; instead, add intermediate node judgments, because delays are actually masking problems and will still be unstable when the user's device has high latency.**

> [!NOTE]
>
> For more on delays, you can read the [basic operating mode of the neighboring ALAS](https://github.com/LmeSzinc/AzurLaneAutoScript/wiki/1.-Start#%E5%9F%BA%E6%9C%AC%E8%BF%90%E4%BD%9C%E6%A8%A1%E5%BC%8F), whose recommended practices are essentially equivalent to our `next` field.

### The `next` List Already Loops for Matching

MaaFramework keeps looping when no `next` node hits, until any node hits or it times out. Most intermediate transition states are filtered out during this process, so there is no need to wait extra for the screen to stabilize.

The only cases that require waiting for the screen to stabilize are:

1. Subsequent recognition depends on a stable screen **to recognize accurately**. E.g., IMS A3 `AddItemData`, Aerial Salvage `AeroSalvageGridRecognition`
2. Recognition hits prematurely during an animated transition state, and it is necessary to wait for the animation to finish before clicking. E.g., Base Rewards task DijiangRewards
3. By design it must hand off after the screen is stable, while the recognition target and the main changing area of the screen are in different regions—so the main screen is not yet stable when the recognition target stabilizes. E.g., Universal Jump

### wait_freezes Standards

`pre_wait_freezes` / `post_wait_freezes` works by taking consecutive screenshots of a specified region and performing template matching between adjacent screenshots; reaching the threshold score indicates that the screen is roughly stable.

When the target matching region `target` is not specified, it falls back to the `target` of the node's `action`, which further falls back to the node's recognition result `reco.box`. Note that the default value of `target` is the recognition result `reco.box`, not the `roi` specified in the node.

In principle, you must explicitly specify the `target` region for `pre_wait_freezes` and must not use the default `reco.box`: `reco.box` itself has already passed recognition once, so performing template matching on this local region again is meaningless and degenerates into `pre_delay`.

> [!NOTE]
>
> When the node property is `"inverse": true`, or the recognition type is `DirectHit` (in certain cases), the recognition result `reco.box` is empty, and you must specify the `target` parameter of `wait_freezes`, otherwise it will be silently skipped.

The basic framework of MaaEnd is _Recognize -> Operate -> Recognize Again_. `pre_wait_freezes` applies when an operation cannot be performed immediately after recognition, while `post_wait_freezes` applies when recognition cannot be performed immediately after an operation.

For recognition-only nodes not associated with an operation—for example, recognizing that a click succeeded before jumping to another flow—where screen stability must be ensured, use `pre_wait_freezes` rather than `post_wait_freezes`.

In most cases, recognition can be performed immediately after an operation: the `next` list polls for recognition and does not require a hit on the first attempt. Therefore, we impose relatively strict restrictions on the use of `post_wait_freezes`:

- Do not add `post_wait_freezes` to nodes with `"action": "DoNothing"`. `post_wait_freezes` must immediately follow an actual action.
- Make full use of the polling nature of `next`, and do not mix `DirectHit` into the `next` list after an action is executed, which would break polling.
- Recognitions that are not `DirectHit` but may hit before the screen stabilizes and trust an incorrect recognition result should not be placed directly after an action; instead, first recognize that the action succeeded, then wait for the screen to stabilize, and finally perform the recognition.

Under these restrictions, `post_wait_freezes` should only be used when there is no way to recognize that an action succeeded after executing it, and subsequent recognition requires the screen to stabilize first. A typical example is `Swipe` / `Scroll` paired with `ListCompleteRecognition`.

### OCR Write Complete Text

`expected` must contain the complete text, not partial. Write the text of every language that can appear side by side in the same array, and write the English one as a loose case-insensitive regular expression. **Only when the OCR engine is unstable in recognizing complete text** is it allowed to use fragments or handwritten regular expressions. In this case, you must add a comment above the array to retain the complete original text. See below [OCR and i18n](#ocr-and-i18n) for details.

### Reuse First, Then Add New

Before writing new nodes, first check the [Component Guide](./components-guide.md) to confirm if there is existing capability.

## Go Service Standards

Go Service is only for handling complex image algorithms or special interaction logic that is difficult to implement with Pipeline. **The overall process is still connected by Pipeline. It is prohibited to write extensive process code in Go.**

For example, in a product purchase task, Go Service only does price comparison, product traversal, etc.; opening product details, clicking buy, returning to the list, etc., are handled by Pipeline.

In one sentence: **Pipeline manages the process, Go manages the difficulties.**
_Unnecessary Go logic greatly increases code complexity, making it extremely difficult for the next developer to develop and debug, and very challenging for cross-platform adaptation._

### Using Handles Inside Callbacks

Since maa-framework-go v4.0.0-beta.19, the `ctx`, `tasker`, `controller`, and `resource` you get inside a Custom `Run` or an EventSink method are only **borrowed**. Misusing them does not fail at compile time; it fails at runtime:

- **Use them only within the current callback.** They all become invalid once the callback returns (`ctx.GetTasker()` returns `nil`, other methods return `maa.ErrClosed`). Do not store them in package-level variables or hand them to a goroutine that keeps running after the callback returns.
- **Get the controller once per callback and pass it down.** Every call to `GetController()` destroys the object returned by the previous call; using the old one is a use-after-free and crashes go-service at random. The same applies to `GetResource()`. If a helper needs the controller, give it a `*maa.Controller` parameter instead of fetching it from `ctx` again.
- **Check for nil before use.** `GetTasker()` / `GetController()` return `nil` when the client has disconnected, and a nil-pointer panic inside a callback terminates the whole go-service process.
- **Use `pienv.ControllerType()` to tell controller types apart.** Do not fetch the controller and call `GetInfo()` just for that. The PI protocol allows the Client to omit `PI_CONTROLLER`. When you need a fallback, use `pienv.ResolveControllerKind(ctrl)`, where `ctrl` is the one already passed down as described [above](#using-handles-inside-callbacks); still do not call `GetController()` again.
- **Return `nil, false` when a recognition does not match.** If you return a non-nil result, its `Box` and `Detail` are written into the recognition detail even on a miss.

```go
// ❌ capture fetches the controller again, which invalidates the ctrl held by Run
ctrl := ctx.GetTasker().GetController()
img := capture(ctx)
ctrl.PostClick(x, y).Wait()

// ✅ fetch once at the entry point, check for nil, pass it down
tasker := ctx.GetTasker()
if tasker == nil {
    return false
}
ctrl := tasker.GetController()
if ctrl == nil {
    return false
}
img := capture(ctrl)
ctrl.PostClick(x, y).Wait()
```

See the "句柄生命周期" (handle lifecycle) section of the [Go Service guide](../../../.agents/skills/go-service-guide/SKILL.md) for the full rules, and the [maa-framework-go beta.19 migration guide](https://github.com/MaaXYZ/maa-framework-go/blob/v4.0.0-beta.19/docs/migration/v4.0.0-beta.19.md) for the binding-side changes.

## Cpp Algo Standards

Cpp Algo supports native OpenCV and ONNX Runtime, but it is only recommended for implementing individual recognition algorithms. Various business logic like operations is recommended to be written using Go Service.

Refer to the [MaaFramework Development Standards](https://github.com/MaaXYZ/MaaFramework/blob/main/AGENTS.md#%E5%BC%80%E5%8F%91%E8%A7%84%E8%8C%83) for other standards.

## Pre-submission Check

By default you only need to format; there is no need to run the full checks locally:

```bash
pnpm format        # JSON/YAML formatting
pnpm format:go     # Go formatting (when agent/go-service/ is changed)
pnpm format:md     # Markdown formatting (when Markdown docs are changed)
pnpm lint:py       # Python static checks (when .py files are changed)
```

Run `pnpm check` and `pnpm test` **as needed**:

```bash
pnpm check         # Resource check
pnpm test          # Node testing
```

- Changes that include `tests/**` content (new or modified test cases, test screenshots, `hits` / `box` expectations) → **run `pnpm test` locally first**; if you also changed `assets/**` or `tools/schema/**`, run `pnpm check` as well.
- Other changes (Pipeline, Go, Cpp, docs, etc.) → no need to run these two commands locally; follow the relevant CI after opening a PR (Go is checked by `go-check.yml`; docs-only changes trigger no PR CI).
- When you want to check something locally (for example, debugging the hit rate of a recognition node or confirming the scope of a change), you can run either command on its own at any time.

How CI maps to these commands: `pnpm check` + `uv run tools/validate_schema.py` ([`check.yml`](../../../.github/workflows/check.yml)), `pnpm test` ([`test.yml`](../../../.github/workflows/test.yml), triggered when a PR to or a push on `v2` changes `assets/**`, `tests/**` or `agent/cpp-algo/**`), `pnpm lint:py` ([`lint.yml`](../../../.github/workflows/lint.yml), triggered when `**/*.py`, `pyproject.toml` or `uv.lock` changes), `pnpm format:all` ([`format.yml`](../../../.github/workflows/format.yml), scheduled full formatting with automatic commits).

## Supporting Files

A functional change in MaaEnd often involves more than one place.

### Adding or Modifying Tasks

- `assets/tasks/*.json`
- `assets/resource/pipeline/**/*.json`
- `assets/locales/interface/*.json` (all languages)
- `assets/interface.json`
- `tests/**/*.json`

### Maintaining Go Custom Components

- Add, update, or remove registrations in the corresponding sub-package `register.go`
- When adding or removing a sub-package, integrate it into or remove it from `registerAll()` in `agent/go-service/register.go`
- After making changes, re-run `uv run build-and-install`

### Maintaining Cpp Algo Custom Components

- Add, update, or remove registrations in `agent/cpp-algo/source/main.cpp` with `MaaAgentServerRegisterCustomAction` or `MaaAgentServerRegisterCustomRecognition`
- After making changes, re-run `uv run build-and-install --cpp-algo`

### Maintaining Custom Schemas

When adding, modifying, renaming, or removing either type of Custom component described above:

- Actions use `tools/schema/custom.action.schema.json`; Recognitions use `tools/schema/custom.recognition.schema.json`
- When a registration name changes, update the `enum` in the corresponding Custom Schema. Update its Pipeline usages before renaming or removing it
- When parameters change, update the parameter Schema, including names, types, required fields, and allowed values
- When removing a component or parameter, also remove unused Schema rules and `$ref` entries
- Complex parameter definitions may be placed under `tools/schema/components/` and referenced from there
- Do not create an empty parameter Schema for a component with no parameters or one that intentionally accepts arbitrary values
- Do not modify `tools/schema/pipeline.schema.json`; it already references both Custom Schemas

> MXU is a GUI for end-users and is not recommended for daily development and debugging. The [development tools](./tools-and-debug.md#development-tools) can greatly improve development efficiency.

## Debug Workflow

### Editing Pipeline

After modifying `assets/resource/pipeline/**/*.json`, just reload the resource in the development tool; no recompilation is needed.

### Editing Go Service

After modifying `agent/go-service/`, you must recompile:

```bash
uv run build-and-install
```

You can use the `build` task in VS Code's terminal run tasks for quick execution, or set breakpoints or attach debugging to go-service.

### Editing `interface.json`

`assets/interface.json` is the main source file. After modification, run:

```bash
uv run build-and-install
```

If `install/interface.json` is modified through a tool, it needs to be manually synced back to `assets/interface.json`.

### Editing Cpp Algo

Requires a VC generator and cmake; generally, developers do not need to change it:

```bash
uv run build-and-install --cpp-algo
```

## Resource Standards

### Resolution: 720p Base

All images and coordinates (`roi`, `target`, `box`) are based on **1280x720**. MaaFramework automatically converts based on the user's device at runtime. It is recommended to use the [development tools](./tools-and-debug.md#development-tools) for screenshots and coordinate conversion.

#### Adapting to Non-16:9 Screens

Win32-Front sets `display_expand: [1280, 720]`: screenshots are scaled uniformly until both sides are at least 1280×720, without cropping. When `SceneAnyEnterWorld` finds that the screen is not 16:9, it opens the settings and switches to a 1280×720 window, so **only nodes that run before the resolution is changed need adapting**: returning to the overworld, login, the menu list, and settings. All other nodes are still written for 1280×720.

After scaling, UI elements keep their size and only shift. Decide which edge an element is attached to, horizontally and vertically separately:

| Element position | ROI | Example |
| --- | --- | --- |
| Attached to left / top | No change | Trial of Swordmancy title in the top-left corner |
| Attached to right / bottom | Negative `x` / `y` | Close button in the top-right corner `[-94, 1, 94, 78]` |
| Centered | `[x, y, w, h]` → `[x, y, w + 230, h + 210]` | Menu gear `[140, 28, 110, 90]` → `[140, 28, 340, 300]` |

The two directions can differ. "Click to continue" on the login screen is attached to the right horizontally and centered vertically, so `x` is negative and only the height is increased.

A centered element shifts by half of the extra size. 230 and 210 come from the widest and tallest supported screens; recalculate them as follows if the supported range changes:

- Horizontal: `(scaled width - 1280) / 2`. The widest, 3840×1600, scales to a width of 1728, a shift of 224, rounded up to 230.
- Vertical: `(scaled height - 720) / 2`. The tallest, 1440×1280, scales to a height of 1138, a shift of 209, rounded up to 210.

Points to note when making changes:

- If a centered element was written with negative coordinates, convert them to positive before adding. For example, convert `[420, -100, 450, 100]` to `[420, 620, 450, 100]` first. The framework clips anything outside the screen; if the ROI extends to the bottom, the height can be `0`.
- If the enlarged ROI would include similar-looking targets, do not simply enlarge it; add other recognition conditions or write a separate node.
- Enlarging the ROI only fixes recognition. A hard-coded `target` will still miss; click the recognition result instead, or use `Is16x9` so that the node only hits on 16:9.
- If you are not sure which edge an element is attached to, compare `y` between a 1440×1280 screenshot and a 720p one: unchanged means top, about 418 more means bottom, about 209 more means centered.
- Use the `Is16x9` / `IsNot16x9` nodes to check the ratio. `And` / `Or` ignore `inverse` on child nodes, so do not combine a node inverted with `inverse`.

### HDR / Color Management

**When prompted that features like "HDR" or "Automatically manage application colors" are enabled, do not perform screenshots, color picking, or other operations**, as this may cause the template effect to differ from the user's actual display.

### Resource Folder Link

The resource folder is in a linked state. Modifying `assets` is equivalent to modifying the content in `install`; no additional copying is needed. **However, `interface.json` is a file hard link**, which breaks when git checks out a new version of the file or a tool rewrites it; after changes, sync it manually or run `build-and-install`.

### Folder Naming

**Folder names under the resource directories must not start with an underscore `_`** (e.g. `__Private`). The Android packaging logic cannot handle directory names starting with an underscore, which would prevent the resources from being packaged correctly.

- Use plain names without underscores for folders, e.g. `Private`, `Button`;
- This restriction applies to **folder names only**. Task names (keys in the pipeline JSON) may still use a `__` prefix, e.g. `__AutoAltClickAltKeyDownAction`; the two do not affect each other.

### JSON Comments Are Allowed (JSONC)

Resource JSON is always treated as JSONC, so `//`, `/* */` comments and trailing commas are fine; a `.json` extension does not mean strict JSON.

Code that reads repository JSON must parse JSONC too: `pkg/jsonclean` (or `resource.ReadJsonResource`) in Go, `OpenJsoncFile` from `Common/JsoncFile.h` in C++, `tools/pipeline-generate/jsonc.mjs` in Node, and `json5` in Python.

The exception is `assets/locales/**`: `tools/essence_filter/build_autoessence_tasks.py` and `tools/AutoCollectRoute/registry.py` read those files with strict `json`, so a comment makes them fail to parse; the other scripts that rewrite locales also drop comments when they re-serialize. Files parsed strictly by external tools (`tools/schema/**`, `package.json`, and so on) likewise stay strict JSON.

`files.associations` in `.vscode/settings.json` already maps `assets/**`, `tests/**` and several `tools/` subdirectories to `jsonc`, so the editor does not complain. **When you add a new directory for JSON files outside `assets/` and `tests/`, add a line to `files.associations`**, otherwise the editor treats those files as strict JSON and flags them.

## OCR and i18n

OCR nodes run into interfaces in many languages, so `expected` is maintained by hand: write the text of every language that can appear into the same array. The project currently supports five languages: zh_cn, zh_tw, en_us, ja_jp and ko_kr.

### Writing Requirements

- `expected` should contain the complete text, not just a fragment. For example, write `这是一段示例内容` (a piece of sample text) instead of just `示例内容` (sample text).
- Write the text of every language that can appear side by side in the same `expected` array. Simplified Chinese is required: it is the text of the interface in front of you. Fill in the other languages as well wherever you can; if you cannot get the interface in that language, do not invent a translation — add it when you run into it.
- Only when the OCR engine is unstable in recognizing complete text (e.g., containing percent signs, special symbols, easily confused characters) and it is truly necessary to use fragments or handwritten regular expressions for stable matching is truncation allowed. **Truncation is not a default method but a fallback.**

When truncating, add a normal JSON comment above the array to retain the **complete original text** for review, multilingual reference, and future restoration of complete matching after OCR engine upgrades.

```jsonc
// OCR engine is unstable with the percent sign in "稳定生产 100%", using truncated match
"expected": [
    // "稳定生产 100%"
    "稳定生产"
]
```

Default writing (recommended). This interface shows up in all five languages, so list them all:

```jsonc
"expected": [
    "开始追踪",
    "開始追蹤",
    "(?i)Track",
    "追跡開始",
    "추적 시작"
]
```

For a node only seen in the Simplified Chinese interface so far, write just the Simplified Chinese entry; when you later reach that interface in another language, come back and add the matching text.

### Write English as a Loose Case-Insensitive Regex

OCR is very unreliable about whitespace between English words: it may read several spaces, one space, or none. So do not write the English entry as plain text; write it as a case-insensitive regular expression with `\\s*` between words:

1. Start the whole regex with `(?i)` to make it case-insensitive. In-game English titles are often all caps, and without `(?i)` matching fails.
2. Replace every space in the English text with `\\s*`: in the regex it is `\s*`, and because a JSON string escapes backslashes, the file shows two of them.
3. Copy every other character as is; in general no escaping is needed. If a regex metacharacter such as `(`, `)`, `+`, `[` or `]` needs to match literally, escape it with a backslash in the regex. Since this is also a JSON string, escape that backslash too: write two backslashes in the file so the regex receives one.

Example: `Send Local Clues` → `(?i)Send\\s*Local\\s*Clues`.

For example, to match the literal parentheses in `Mission (Hard)`, write `"(?i)Mission\\s*\\(Hard\\)"` in the JSONC file; the regex engine receives `(?i)Mission\s*\(Hard\)`.

Punctuation needs separate handling: OCR often misses quotes, apostrophes, dots and hyphens, so replace each of them with an optional `.`.

- Apostrophe: `Friend's Price` → `(?i)Friend.?s\\s*Price`.
- Dot: `N.A` → `(?i)N.?A`.
- Hyphen: `Kilo-Nova` → `(?i)Kilo.?Nova`.
- Colon: `Photo: Autumn Gold` → `(?i)Photo.?\\s*Autumn\\s*Gold`.

### `roi_offset`

The same text is displayed at different widths across languages, and English and Korean are usually longer than Chinese. A `roi` framed for Chinese gets its two ends cut off once the language changes. Use `roi_offset` to widen the recognition range instead of editing `roi`.

The four values are added straight onto the `roi`'s `[x, y, w, h]`, in the order [left, top, right, bottom]: `x` gets the first value, `y` gets the second, **`w` gets the third** and `h` gets the fourth. The third value is an increment on the width, not on the right edge: to widen `d` pixels on the left, write `-d` as the first value and add `d` to the third value; to widen `d` pixels on each side, the third value becomes `2d`.

For example, with `roi` set to `[1100, 300, 120, 40]`, to widen 60 pixels on each side: `-60` on the left, and `120` for the third value (60 left + 60 right):

```jsonc
"roi": [
    1100,
    300,
    120,
    40
],
"roi_offset": [
    -60,
    0,
    120,
    0
]
```

The final recognition range is `[1040, 300, 240, 40]`: `x` moves from 1100 to 1040, the width grows from 120 to 240, and the right edge extends from 1220 to 1280. Estimate how much to widen from the actual text; as long as it does not affect the task flow, prefer a little extra margin.

Nodes with `only_rec: true` need no attention: they skip text detection and recognize exactly what the `roi` frames, so widening the range does not help.

## Testing

MaaEnd uses maa-tools for node testing. See [Node Testing Documentation](./node-testing.md) for details. Please try to add test cases when writing recognition nodes.

## Common Pitfalls

| Pitfall | Handling |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| `pnpm check` / `pnpm test` fails to run | `pnpm install` |
| Model or C++ dependency directory missing | `git submodule update --init --recursive` or `uv run setup-workspace --update` |
| Go changes not taking effect | Forgot `uv run build-and-install` |
| Directly referenced `__ScenePrivate*` nodes | Should reference scene interface nodes exposed in the `Interface` directory |
| Only focusing on the main flow, not handling pop-ups/loading | Treat pop-ups, loading, and intermediate states as normal scenarios |
| Changed tasks but didn't add text | Text goes in `assets/locales/` |
| Runs locally but not for others | Filters enabled/different frame rates/slightly different colors due to different GPUs/RGB too rigid |
