# IconRecognition

`IconRecognition` is a C++ Custom Recognition for locating and classifying item icons inside a known game screen and ROI. It does not navigate screens, click items, or control task flow.

Provide a Maa ROI in 1280x720 coordinates as `[x,y,width,height]`. Before capturing or recognizing a frame, move the cursor somewhere that does not cover the item grid, such as the top-left corner, and wait for the target region to settle.

## Character portraits

Use `CharacterRecognition` with a character `grid_type` from the table below. The controller selects the Win32 or ADB layout at 1280×720. The screenshot and ROI determine the starting position and column count of portrait cards.

For example, to search the left panel of the training overview on Win32 (use `[36, 85, 339, 533]` on ADB):

```json
{
    "type": "Custom",
    "param": {
        "custom_recognition": "CharacterRecognition",
        "roi": [29, 68, 355, 570],
        "custom_recognition_param": {
            "grid_type": "character_sidebar"
        }
    }
}
```

`grid_type` is required. The optional `char_ids` array limits template candidates after grid detection. Omit it or pass an empty array to search all available portraits.

Character recognition supports collecting CheckBox selections into `char_ids` through the target node's `attach`, for example:

```json
"attach": {
    "CharacterRecognition.char_ids.chr_0004_pelica": true,
    "CharacterRecognition.char_ids.chr_0005_chen": true
}
```

If at least one entry is selected, all IDs with a `true` value replace the original `char_ids` array. With no selected entries, the original node configuration is retained. Attach values must be booleans, and other character recognition parameters cannot be overridden through attach. When using attach in And/Or, define character recognition as a standalone node and reference it by node name.

As in item recognition, `threshold` is the minimum score for a match (default `0.85`), and `subpixel_threshold` is the minimum base score for subpixel refinement (default `0.60`). Both are optional and must satisfy `0 <= subpixel_threshold < threshold <= 1`.

| Screen | `grid_type` | Portrait directory |
| --- | --- | --- |
| Character sidebar (formation, left grid in character details, training overview) | `character_sidebar` | `charicon` |
| Dijiang selection (character contact, mood recovery) | `dijiang_selection` | `charicon` |
| Character stationing | `character_stationing` | `charicon` |
| Overworld | `world` | `charbattleicon` |
| Character details: switcher (Overview screen) | `character_switcher` | `charroundicon` |

`roi` is optional and defaults to the full screen. To limit the search for portrait cards, set `roi` to the grid, row or cell to search, excluding adjacent panels where possible. The ROI limits grid detection. Portrait matching uses the original screenshot. A full-screen ROI searches the entire screenshot without narrowing the search to the list. The party bar and character switcher intersect the ROI with their respective areas. The switcher scrolls horizontally across the top on Win32 and vertically down the left on ADB. Partial cells are screened for visibility at the left and right edges on Win32 and at the top and bottom on ADB. The party bar is at the bottom left on Win32 and the top right on ADB.

The character sidebar supports an ROI spanning both the Recent and All sections. When the screen is identified as the growth overview, cards occluded at the bottom scroll boundary are excluded from recognition. Dijiang selection determines row spacing from brightness changes within the cards. Use `character_stationing` for cards with an information panel to the right of each portrait. A match identifies the character but does not indicate whether the character can be selected. The party bar checks four slots independently. It retains recognizable dimmed portraits and does not infer characters for empty slots or replacement symbols. An empty party yields an empty array and no match.

Include the entire visible portion of each target in the ROI. Fit it closely to the card grid, especially for contact, mood recovery, and stationing. Internal scroll boundaries mask in-game occlusion. They do not correct the supplied ROI or guarantee that returned boxes lie fully inside it.

`order_by` defaults to `score` (descending). Use `natural` for row and column order, and `reverse: true` to reverse the final results. Each `detail` contains `char_id`, `score`, zero-based `row` and `column`, the visible `cell_box` in screenshot coordinates, and the catalog fields `rarity`, `profession`, `char_type`, and `weapon_type` (possibly `null` for preview characters). `name` is the locale key `iconRecognition.character.name.<char_id>`, not the Chinese name in the catalog. A character appearing in both Recent and All retains both positions. The switcher uses the intersection of the full cell and the fixed bar rectangle for `cell_box`. Portrait cards are clipped along the scrolling axis when the game scroll-content boundaries are known. A single card or row retains its full cell when those boundaries cannot be identified. The world view uses fixed party slots. All boxes are clipped to the screenshot, and the framework hit `box` equals `cell_box`.

No formal cells yields `grid_detection_failed`; detected cells without matches yield `no_match`. Both cases use the item recognizer's automatic diagnostic capture and page deduplication at runtime. Item-specific texture and rarity strip rules do not trigger character captures. Set `debug: true` to log stage timings without changing public results.

Use top-level keys from [recognition_characters.json](../../../../assets/data/IconRecognition/recognition_characters.json) in `char_ids`. Unknown IDs return `invalid_argument`. The loader reads only listed characters' sprites from the corresponding subdirectory of `assets/resource/image/IconRecognition/char/`: `icon_round_<char_id>.png` for the switcher and `icon_<char_id>.png` for other views. It skips characters missing that portrait type. An invalid catalog or an entirely unavailable portrait type returns `recognition_failed`.

In PowerShell 7 (`pwsh`), navigate to `agent/cpp-algo/source/IconRecognition/test` and run `./run-tests.ps1 -Task character` with optional `-Dataset win32` or `-Dataset adb`. The runner uses repository assets by default. `-PortraitRoot` overrides only the portrait directory. Put screenshots in `input/角色/<platform>/<screen>/`, for example `input/角色/adb/角色详情-网格/001.png`. Each `output/<timestamp>-character/` contains annotated screenshots in `annotated/`, per-image results in `detail/`, and a `report.json` grouped by platform and view. Blue outlines the search area. Green marks scores at or above 0.95, yellow marks scores from 0.90 up to but excluding 0.95, and orange marks lower hits. These statistics cover hits only and do not measure recall.

## Pipeline

Use the `Custom` recognition type with the fixed registration name `IconRecognition`. Put the native `roi` in `recognition.param.roi` and component fields in `recognition.param.custom_recognition_param`; do not put `roi` inside the component object.

### Find an item by ID

`item_ids` takes top-level keys from [`assets/data/IconRecognition/recognition_items.json`](/assets/data/IconRecognition/recognition_items.json):

```json
{
    "IconRecognitionFindItem": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition",
                "custom_recognition_param": {
                    "grid_type": "transfer",
                    "item_ids": ["item_copper_ore"],
                    "item_filters": ["Normal:Ore"],
                    "item_recheck_filters": ["Normal:Ore"],
                    "deduplicate": true
                },
                "roi": [
                    154,
                    202,
                    983,
                    291
                ]
            }
        },
        "action": "DoNothing"
    }
}
```

All accepted cell positions are returned by default. With `deduplicate: true`, only the highest-scoring cell is kept for each `item_id`. Items that share the same `(iconId, fluidIconId)` cannot be distinguished visually, so the component scores that identity once and preserves the other possible identities in the representative match's `aliases`.

### Recognize every item in a grid

Omit `item_ids`. The component locates the selected screen's item grid inside the ROI and recognizes each cell. Recognition time grows with the number of candidate templates, so prefer `item_filters` to keep the candidate set small.

```json
{
    "ScanTransferItems": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition",
                "custom_recognition_param": {
                    "grid_type": "transfer",
                    "item_filters": ["Normal:*"]
                },
                "roi": [
                    154,
                    202,
                    983,
                    291
                ]
            }
        },
        "action": "DoNothing"
    }
}
```

`transfer` (backpack and depot) and `port_storager` (Easy Stash) accept either a full two-sided ROI or a one-sided ROI. A full ROI recognizes both sides, while a one-sided ROI recognizes only that side. Workflows commonly pass the two sides separately according to the current operation.

### Recognize one square ROI

`single_roi` skips real grid detection and constructs one temporary cell from the ROI. Width and height must be equal; any positive side length is accepted:

```json
{
    "RecognizeCurrentTradeItem": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition",
                "custom_recognition_param": {
                    "grid_type": "single_roi",
                    "item_filters": [
                        "Normal:Product",
                        "Normal:Usable"
                    ]
                },
                "roi": [
                    1177,
                    450,
                    54,
                    54
                ]
            }
        },
        "action": "DoNothing"
    }
}
```

54x54 is only an example for this screen. The component resizes its built-in icons to the requested ROI size; callers do not provide icon assets.

## Parameter reference

Pipeline, Go Service, and the C++ API use the same recognition semantics. Only the field locations differ:

| Content | Pipeline | Go Service | C++ API |
| ---------------- | -------------------------- | ----------------------------------------------- | --------------------------------------------------------------------- |
| Native ROI | `recognition.param.roi` | `CustomRecognitionParam.ROI` | `RecognitionRequest.roi` |
| Component fields | `custom_recognition_param` | `CustomRecognitionParam.CustomRecognitionParam` | `RecognitionRequest`; candidate fields are under `request.candidates` |
| Registration | `IconRecognition` | `IconRecognition` | Construct `IconRecognizer` directly; no registration name is used |

The native ROI uses 1280x720 `[x,y,width,height]` coordinates. Width and height must be positive, and the rectangle must be fully inside the image. `single_roi` additionally requires equal width and height.

### Supported controllers

`IconRecognition` currently reuses these two 1280x720 controller profiles:

| Runtime `type` | Capture requirement | Grid profile |
| --- | --- | --- |
| Win32, Linux, MacOS | 1280x720 | Standard 720p UI |
| Adb, PlayCover, native_android | 1280x720 at 240 dpi | Enlarged ADB UI |

The Custom entry point reads the runtime `type` from `MaaContext` and selects a profile. CloudADB reports `Adb` as its runtime type. The compatibility mappings outside Win32/Adb do not yet have dedicated screenshot data validation and may be adjusted as real samples become available. Other controllers, direct C++ calls, or unavailable context fall back to image evidence inside the request ROI. Insufficient evidence returns `grid_detection_failed`; callers cannot specify a scale. The detector temporarily normalizes the image in memory for grid localization and maps cell coordinates back before returning. Item templates are still generated at the final source-cell size and matched on the original image, so `cell_box` and `item_box` always use source-image coordinates. `single_roi` does not run grid detection and never resizes the input image.

The component does not infer, move, or expand the request ROI from the selected controller profile. The caller remains responsible for a native ROI that is fully inside the image and completely covers every target cell. Image-based fallback reads only pixels inside that ROI. Rewards callers should keep passing one large ROI that covers the whole reward group; neither controller type nor item count should be used by callers to rewrite that ROI.

### custom_recognition_param

| Field | Type | Required | Default | Description |
| -------------------- | ------------------- | ---------------------------------------- | ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `grid_type` | string / `GridType` | Yes for Custom; set it explicitly in C++ | None for Custom | Selects the grid locator for the current screen. See the table below. The C++ member initializer is only a construction placeholder |
| `item_ids` | string[] | No | `[]` | Keeps only the listed items. Multiple IDs form a union; duplicate values are treated as one |
| `item_filters` | string[] | No | Depends on `grid_type` | Selects candidates by `storageKind:categoryType`. Multiple filters form a union; `*` selects every category under that `storageKind` |
| `additional_item_filters` | string[] | No | `[]` | Appends these categories after intersecting the base filters with `item_ids` |
| `excluded_item_ids` | string[] | No | `[]` | Removes the specified item IDs from the candidate set |
| `item_recheck_filters` | string[] | No | `[]` | Active when both this field and `item_ids` are non-empty; uses the same format as `item_filters`; performs a single-cell recheck on matched candidate cells |
| `recognize_region_unavailable` | boolean | No | `false` | Applies only to backpack/depot (`transfer`) and Easy Stash (`port_storager`) scenes. When enabled, if normal recognition does not match a cell, the component also tries items unavailable due to current-region restrictions. Items on the Dijiang do not appear in this state, so the option is not needed there |
| `threshold` | number | No | `0.85` | Minimum final match score, enforced uniformly for every grid type |
| `subpixel_threshold` | number | No | `0.60` | Tries finer position offsets when the base score reaches this value but remains below `threshold` |
| `deduplicate` | boolean | No | `false` | Keeps only the highest-scoring cell for each `item_id` |
| `order_by` | string | No | `"score"` | `score` sorts by descending score; `natural` sorts rows top to bottom and each row left to right |
| `reverse` | boolean | No | `false` | Reverses the final result order without changing recognition, rechecks, or deduplication |
| `debug` | boolean | No | `false` | Grid and cell diagnostics are collected when recognition reaches the result-assembly stage; early `invalid_image`, `invalid_argument`, `grid_detection_failed`, or `exception` returns may lack them. `debug` controls performance timing and Custom debug-file writing |

- **`threshold` and `subpixel_threshold`**: Thresholds must satisfy `0 <= subpixel_threshold < threshold <= 1`. When a base score is below `subpixel_threshold`, the component considers that candidate clearly unreliable, skips the finer position search, and does not add it to `matches`. Scores between the two thresholds are refined. A result is returned only when its final score reaches `threshold` and it passes the low-texture check. Shipment quantity bars and Valuables Vault portrait regions are excluded from the template-matching mask, but they do not bypass the uniform threshold. Check the ROI, frame stability, and candidate filters before adjusting thresholds.
- **Candidate-set order**: The final set is `(((item_filters or grid defaults) ∩ item_ids) ∪ additional_item_filters) - excluded_item_ids`; omit the intersection when `item_ids` is absent. `excluded_item_ids` is applied as the final candidate-set operation, so listed items are never returned as candidates; the `item_recheck_filters` recheck template set does not apply this exclusion. Duplicate values in candidate arrays are treated as one. Unknown IDs in `item_ids` or `excluded_item_ids`, malformed or catalog-unmatched filters, and an empty final set return `invalid_argument`.
- **Shared icons and representatives**: After filtering, candidates are deduplicated by `(iconId, fluidIconId)`, so each visual identity is scored once. The alias scope is only `(item_filters or grid defaults) ∪ additional_item_filters`, followed by `excluded_item_ids`; aliases are never pulled from the complete catalog. Without an exact request, the representative follows descending catalog order by `sortId1`, `sortId2`, and `item_id`, with records lacking both sort fields placed last. When one ID in a shared-icon group is requested exactly, that ID takes priority as the representative: requesting `a` returns `a` with `b` in `aliases`, while requesting `b` returns `b` with `a` in `aliases`, provided both remain in the alias scope and are not excluded. If one request contains multiple IDs from the same group, catalog order chooses the representative.
- **`item_recheck_filters`**: When `item_ids` is used to find specific items, visually similar items outside that set may be mistaken for a target item. `item_recheck_filters` rechecks only matches from the original `item_ids`; it does not recheck items appended by `additional_item_filters`. Compared with omitting `item_ids` and using only `item_filters` to recognize the entire grid, this approach rechecks only matched cells and is usually faster. Set `deduplicate: true` as well to avoid repeated rechecks of the same item.

For template composition, masking, and fallback matching of items unavailable in the current region, see [Recognition algorithm](/agent/cpp-algo/source/IconRecognition/docs/algorithm.md#候选选择与图标匹配).

### grid_type, default candidates, and reference ROIs

| `grid_type` | C++ `GridType` | Screen | Default `item_filters` | Win32 reference ROI | ADB reference ROI |
| --------------- | ------------------------ | ------------------------ | ---------------------------------------- | ----------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `trade` | `GridType::Trade` | Outpost Trading | `Normal:Product`, `Normal:Usable` | `[170,165,935,385]` | `[32,46,1216,549]` |
| `transfer` | `GridType::Transfer` | Backpack and depot | `Normal:*` | Full `[154,202,983,291]`; left `[154,202,585,291]`; right `[739,202,398,291]` | Full `[30,160,1220,370]`; left `[30,160,710,370]`; right `[780,160,470,370]` |
| `port_storager` | `GridType::PortStorager` | Easy Stash | `Normal:*` | Full `[190,250,880,350]`; left `[190,250,318,350]`; right `[570,250,500,350]` | Full `[78,228,1150,410]`; left `[78,228,368,410]`; right `[562,326,620,293]` |
| `valuables` | `GridType::Valuables` | Valuables Vault | `ValuableDepot:*` | `[24,76,950,570]` | `[100,85,790,540]` |
| `shipment` | `GridType::Shipment` | Shipment screen | `Normal:*` | `[34,132,386,474]` | `[43,169,480,408]` |
| `credit_trade` | `GridType::CreditTrade` | Credit Exchange | `ValuableDepot:SpecialItem`, `Isolate:*` | `[70,95,1140,415]` | `[10,120,1250,510]` |
| `rewards` | `GridType::Rewards` | Rewards screen | `Isolate:*`, `ValuableDepot:*` | `[39,82,1205,511]` | `[178,140,935,440]` |
| `single_roi` | `GridType::SingleRoi` | One caller-selected cell | `Normal:*` | Any square inside the image; example `[1177,450,54,54]` | Any square inside the image; example `[1151,393,66,66]` |

Reference ROIs are absolute 1280x720 screen coordinates, not coordinates relative to another ROI. Each value applies only to the listed screen, and the caller must keep every target cell fully covered. One-sided storage ROIs still use absolute screen coordinates.

`rewards` locates white reward cards and requires the whole group to be approximately centered. A single row computes its width from the actual item count. Wrapped layouts infer the column count from the first observed row, reuse its left boundary for later rows, and allow only the last row to be partial. Multiple game features reuse this screen type and may show different item categories. When `item_filters` is omitted or empty, the default candidate set is `Isolate:*`, `ValuableDepot:*`; a non-empty `item_filters` replaces that default set completely.

### Item IDs

An item ID is a top-level key from [`recognition_items.json`](/assets/data/IconRecognition/recognition_items.json), for example:

```json
{
    "item_copper_ore": {
        "name": "赤铜矿",
        "category": "矿物",
        "storageKind": "Normal",
        "categoryType": "Ore",
        "rarity": 1,
        "iconId": "item_copper_ore",
        "fluidIconId": "",
        "sortId1": -80,
        "sortId2": 4
    }
}
```

Pass `item_copper_ore`, not `iconId`, a locale key, or a display name. `iconId` is used only to locate the published icon asset and, together with `fluidIconId`, to identify shared icons. The catalog `name` is the downloaded Chinese name for readability only; runtime `matches[].name` still derives a locale key from `item_id`. Only region-restricted items additionally export `regionRestricted: true`; ordinary items omit the field.

### `item_filters` categories

Filters only reduce the built-in icon set used for matching; they do not change grid detection. The format is `storageKind:categoryType`. Both parts are case-sensitive and map directly to the same-named catalog fields.

Valid `storageKind` values:

| `storageKind` | Meaning |
| --------------- | -------------------- |
| `Normal` | Normal items |
| `ValuableDepot` | Valuables Vault items |
| `Isolate` | Standalone resources |

Valid `categoryType` values by storage kind:

| `storageKind` | `categoryType` | Meaning |
| --------------- | ---------------- | -------------------- |
| `Normal` | `Ore` | Ores |
| `Normal` | `Plant` | Plants |
| `Normal` | `Product` | Products |
| `Normal` | `Doodad` | Gathered materials |
| `Normal` | `Nurturance` | Upgrade materials |
| `Normal` | `Usable` | Usable items |
| `Normal` | `Producer` | Production tools |
| `Normal` | `PortableDevice` | Portable devices |
| `ValuableDepot` | `Weapon` | Weapons |
| `ValuableDepot` | `CommercialItem` | Commercial valuables |
| `ValuableDepot` | `SpecialItem` | Upgrade materials |
| `Isolate` | `Gold` | T-Creds |
| `Isolate` | `Diamond` | Oroberyl |
| `Isolate` | `WeaponGold` | Arsenal Ticket |
| `Isolate` | `DomainGold` | Stock Bills (Wuling / Valley) |
| `Isolate` | `Originium` | Origeometry |
| `Isolate` | `SpaceshipGold` | Credits |
| `Isolate` | `AdventureExp` | Operational EXP |
| `Isolate` | `BPExp` | Pass EXP |

Wildcard forms include `Normal:*`, `ValuableDepot:*`, and `Isolate:*`. The wildcard is supported only for `categoryType`; `*:Ore` is not valid.

## Results and the Pipeline hit box

Direct C++ calls and debug output use `RecognitionResult`:

| Field | Type | Description |
| ---------------- | ------- | --------------------------------------------------------------------------------- |
| `detail_version` | integer | Detail contract version; currently `3` |
| `matched` | boolean | Whether at least one item reached the threshold and passed the screen rule checks |
| `grid_type` | string | Requested grid type. It may be absent when parsing fails before the type is known |
| `roi` | integer[4] | Request ROI as `[x,y,width,height]` |
| `matches` | array | Accepted results ordered by `order_by` and `reverse` |
| `error` | object | Present on a miss (`no_match`) or a failure, with a stable `code` and a readable `message` |

Fields in `matches[]` (also the `detail` of each Custom result):

| Field | Type | Description |
| -------------------------------- | ------- | ----------------------------------------------------------- |
| `item_id` | string | Top-level catalog item ID |
| `name` | string | Locale key, such as `iconRecognition.name.item_copper_ore` |
| `category` | string | Chinese category label from the catalog |
| `storage_kind` / `category_type` | string | Classification fields for later filtering or business rules |
| `rarity` | integer | Catalog rarity |
| `aliases` | object[] | Optional; other filtered items sharing the representative's `(iconId, fluidIconId)`. Each entry contains `item_id` and the locale key `name`; omitted when empty |
| `cell_box` | integer[4] | Owning grid cell as `[x,y,width,height]`; equal to the request ROI for `single_roi` |
| `item_box` | integer[4] | Final template match location as `[x,y,width,height]` |
| `score` | number | Final match score |
| `region_unavailable` | boolean | Whether the item is unavailable in the current region; emitted only when `true` and omitted for normal matches |
| `row` / `column` | integer | Row and column for real grids; absent for `single_roi` |

By default, results are sorted by descending `score`, then by `cell_box.y`, `cell_box.x`, and `item_id`. `order_by: "natural"` uses row-by-row reading order; `reverse: true` reverses the final list. Output ordering runs after rechecking and deduplication, so `deduplicate=true` always keeps the highest-scoring match for each `item_id`.

A Custom multi-result call requires a MaaFramework build supporting this protocol (MaaFramework PR #1535). On success the callback returns a standard multi-result payload:

```jsonc
{
    "$filtered": [
        {
            "box": [154, 202, 88, 88],
            "detail": {
                "item_id": "item_copper_ore",
                "cell_box": [154, 202, 88, 88]
                // remaining item fields as in the table above
            }
        }
    ]
}
```

Each entry's `box` is that item's `cell_box`, and `detail` contains only that item. MaaFramework places the entries into `all` and `filtered`, then selects `best` by the node's native `index` (default `0`; negative values count from the end) for the Pipeline to consume; `out_box` is no longer filled on success. With no items the callback returns `MAA_FALSE`, diagnostics remain in `all[0].detail`, and `best` is `null`.

### `error.code`

| `code` | Trigger | Caller handling |
| --------------- | --------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `invalid_image` | The input image is empty | Check the capture or direct-call input; normal recognition did not run |
| `invalid_argument` | Parameter validation failed: malformed parameters or attach, invalid `grid_type` / ROI / thresholds, unknown IDs or filters, an empty final candidate set, etc. | Fix the node parameters, attach, or direct-call input; do not handle it as “item not found” |
| `grid_detection_failed` | Grid detection produced no formal cells, including when no controller profile can be selected from the ROI | Check that the current screen and ROI match the `grid_type`; per-cell matching did not run |
| `exception` | Resource loading, grid detection, or matching failed | Log `message` for diagnosis, but do not branch on its text |
| `no_match` | Recognition completed normally, but no sufficiently reliable item was found | Handle it as “item not found this time,” not as a component failure |

All five cases return `MAA_FALSE`, but they do not mean the same thing. `invalid_image`, `invalid_argument`, `grid_detection_failed`, and `exception` mean the request did not complete normally. `no_match` means image handling, parameter parsing, grid detection, and per-cell matching completed without an exception, but every candidate in the located cells scored too low, was rejected by the low-texture check, or failed the `item_recheck_filters` recheck. If grid detection cannot produce a formal cell, the result is `grid_detection_failed`, not `no_match`. For `no_match`, `matched=false` and `matches=[]`; callers should normally continue as if the target item is currently absent instead of reporting a component failure.

`no_match` preserves the parsed `grid_type` and `roi`. An `invalid_argument` or `exception` raised during parsing may not contain every request field.

## Reference screens

> [!NOTE]
> The screenshots and highlighted ROIs below come from the Win32 controller and do not apply to ADB. Use the ADB reference ROIs from the table above.

<details>
<summary>Outpost Trading</summary>

![settlement-trade](https://github.com/user-attachments/assets/7e8623ad-61be-4415-add8-c1c2abf95390)

</details>

<details>
<summary>Backpack and depot</summary>

![inventory-transfer](https://github.com/user-attachments/assets/bc1bbea5-5aa4-4421-9ccb-b3de8314688e)

</details>

<details>
<summary>Easy Stash</summary>

![port-storager](https://github.com/user-attachments/assets/f0fab5de-186d-40df-b212-7b8ae6714103)

</details>

<details>
<summary>Valuables Vault</summary>

![valuables](https://github.com/user-attachments/assets/4121c648-94b8-4032-8afd-3436cf31f99b)

</details>

<details>
<summary>Shipment</summary>

![shipment](https://github.com/user-attachments/assets/61eb016e-13f6-4e5d-80f1-c1d1eecb57d7)

</details>

<details>
<summary>Credit Exchange</summary>

![credit-trade](https://github.com/user-attachments/assets/c4415a7c-56d0-4aa2-bf2e-230bae21211d)

</details>

<details>
<summary>single_roi example</summary>

![specific-roi-example](https://github.com/user-attachments/assets/76e7f9d0-ed4e-4feb-b1b4-afbc40ac6003)

</details>

## Collect array options through attach

Multiple CheckBoxes can use attach to configure IconRecognition array parameters together. Each case writes `IconRecognition.<parameter>.<array entry>: true` in the target node's attach. Selected entries replace the corresponding array; selecting nothing keeps the node's original configuration.

Supported arrays are item_ids, item_filters, additional_item_filters, excluded_item_ids, and item_recheck_filters. Use ordinary pipeline_override for non-array parameters.

> When using attach in And/Or, define IconRecognition as a standalone node and reference it by node name.

<details>
<summary>Full example: select backpack ores with two checkboxes</summary>

**Task configuration**

```json
{
    "task": [
        {
            "name": "ScanBackpackOre",
            "label": "Recognize backpack ores",
            "entry": "ScanBackpackOre",
            "option": [
                "OreItems"
            ]
        }
    ],
    "option": {
        "OreItems": {
            "type": "checkbox",
            "label": "Select ores",
            "default_case": [],
            "cases": [
                {
                    "name": "CopperOre",
                    "label": "Cuprium Ore",
                    "pipeline_override": {
                        "ScanBackpackOre": {
                            "attach": {
                                "IconRecognition.item_ids.item_copper_ore": true
                            }
                        }
                    }
                },
                {
                    "name": "IronOre",
                    "label": "Ferrium Ore",
                    "pipeline_override": {
                        "ScanBackpackOre": {
                            "attach": {
                                "IconRecognition.item_ids.item_iron_ore": true
                            }
                        }
                    }
                }
            ]
        }
    }
}
```

**Matching Pipeline**

```json
{
    "ScanBackpackOre": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition",
                "custom_recognition_param": {
                    "grid_type": "transfer",
                    "item_filters": [
                        "Normal:Ore"
                    ]
                },
                "roi": [
                    739,
                    202,
                    398,
                    291
                ]
            }
        },
        "action": "DoNothing"
    }
}
```

Selecting either or both items restricts recognition to the selected ores. With neither selected, the Pipeline's original configuration recognizes ores on the backpack side.

</details>

## Go Service

Go services call the `IconRecognition` registration through `ctx.RunRecognitionDirect`. Set the native ROI through `CustomRecognitionParam.ROI` and keep component-specific fields in `CustomRecognitionParam.CustomRecognitionParam`:

MaaEnd Go Service callers should reuse `agent/go-service/pkg/iconrecognition` instead of declaring IconRecognition parameter or detail structs in each business package. `Params` represents `custom_recognition_param`; `Detail` and `Match` represent the component detail, and `Match.CellBox` is the cell rectangle for follow-up actions:

```go
import "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"

detail, err := ctx.RunRecognitionDirect(
    maa.RecognitionTypeCustom,
    &maa.CustomRecognitionParam{
        ROI:                maa.NewTargetRect(maa.Rect{154, 202, 983, 291}),
        CustomRecognition: iconrecognition.CustomRecognitionName,
        CustomRecognitionParam: iconrecognition.NewParams(
            iconrecognition.WithGridType(iconrecognition.GridTypeTransfer),
            iconrecognition.WithItemIDs("item_copper_ore"),
            iconrecognition.WithItemFilters(iconrecognition.StorageFilter().Normal.Ore),
            iconrecognition.WithAdditionalItemFilters(iconrecognition.StorageFilter().Normal.Product),
            iconrecognition.WithExcludedItemIDs("item_carbon_mtl"),
            iconrecognition.WithRecognizeRegionUnavailable(true),
            iconrecognition.WithDeduplicate(true),
        ),
    },
    img,
)

if err != nil {
    return
}
parsed, err := iconrecognition.NewRecognitionDetail(detail)
if err != nil {
    return
}
matches, err := parsed.All().Matches()
if err != nil {
    return
}
for _, match := range matches {
    _ = match.CellBox
    _ = match.RegionUnavailable
}
```

`NewRecognitionDetail` only wraps the framework result, without converting details. `All()`, `Filter()`, and `Best()` select the full, filtered, and selected result collections; `Best()` is empty on a miss. Call `Matches()` explicitly to decode items and handle errors. `Base()` returns the original framework result. The old aggregate `matches` payload is no longer supported.

### Character portraits

Go Service callers reuse `agent/go-service/pkg/characterrecognition`. As with item recognition, construct `Params` with functional options and call `ctx.RunRecognitionDirect`. Omitting the native ROI uses the full screen. Set `CustomRecognitionParam.ROI` to restrict the region.

```go
import "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/characterrecognition"

detail, err := ctx.RunRecognitionDirect(
    maa.RecognitionTypeCustom,
    &maa.CustomRecognitionParam{
        CustomRecognition: characterrecognition.CustomRecognitionName,
        CustomRecognitionParam: characterrecognition.NewParams(
            characterrecognition.WithGridType(characterrecognition.GridTypeCharacterSidebar),
            characterrecognition.WithCharIDs("chr_0004_pelica"),
        ),
    },
    img,
)
if err != nil {
    return
}
parsed, err := characterrecognition.NewRecognitionDetail(detail)
if err != nil {
    return
}
matches, err := parsed.All().Matches()
if err != nil {
    return
}
for _, match := range matches {
    _ = match.CharID
    _ = match.CellBox
}
```

`All()`, `Filter()`, `Best()`, and `Base()` have the same semantics as item recognition. `Matches()` decodes character IDs, attributes, scores, row and column indices, and `cell_box`. A `nil` `WeaponType` indicates that the character catalog has no weapon type. Failed details return `*characterrecognition.DetailError`.

## C++ API

C++ callers can construct `IconRecognizer` directly without going through the Maa Custom Recognition registration. Point `data_root` at `assets/data/IconRecognition` and place request fields in `RecognitionRequest`:

```cpp
iconrecognition::IconRecognizer recognizer("assets/data/IconRecognition");
if (!recognizer.initialize()) {
    return;
}

iconrecognition::RecognitionRequest request;
request.grid_type = iconrecognition::GridType::Transfer;
request.roi = cv::Rect(154, 202, 983, 291);
request.candidates.item_ids = { "item_copper_ore" };
request.candidates.additional_item_filters = { "Normal:Product" };
request.candidates.excluded_item_ids = { "item_carbon_mtl" };
request.recognize_region_unavailable = true;
request.deduplicate = true;

// Optional warm-up before concurrent recognition; without it, templates are prepared on demand during recognition.
if (!recognizer.preload({ request })) {
    return;
}

const iconrecognition::RecognitionResult result = recognizer.recognize(image, request);
```

The ID and filter fields in `request.candidates` correspond to the same-named Pipeline and Go parameters; `request.recognize_region_unavailable` controls the current-region-unavailable fallback. C++ returns `RecognitionResult` directly, without MaaFramework's outer JSON wrapper.

## Debug output

With `debug=true`, the Custom entry point writes the recognition under `debug/vision/IconRecognition` in the user data directory:

- `raw/<stem>.png`: input image;
- `annotated/<stem>.png`: ROI, cells, candidate boxes, and scores;
- `detail/<stem>.json`: public result plus internal diagnostics.

The three files with one stem form a group. Older groups are cleaned automatically. When recognition reaches the result-assembly stage, core C++ results retain grid and cell diagnostics; early `invalid_image`, `invalid_argument`, `grid_detection_failed`, or `exception` returns may lack them. With `debug=true`, performance diagnostics are recorded too. Public Custom detail omits these internal fields; debug files and manual test output include them, while automatic diagnostic capture records them in logs.

## Automatic diagnostic capture

The Custom entry point automatically saves lossless PNGs of suspected missing items without requiring `debug` or changing recognition results. Images are saved under `on_error/` in the framework log directory and included in client log exports. Filenames follow the framework error screenshot format: `timestamp_IconRecognitionDiagnosticScreencap.png`. Reasons, calling nodes, ROIs, candidate scope, and matching diagnostics are logged.

- Missing grid: a grid was required but detection failed; not applicable to `single_roi`.
- Zero matches: cells were found but no items remain in the final result; captured with one candidate, multiple candidates, or category filters.
- Suspicious rejection: candidates cover the requested category scope (or the default scene scope when unspecified), and a rejected cell has a chromatic rarity strip, or has texture and a normally matched cell in the same row.

Normal zero matches during single-item page searches are also captured for diagnosis, without changing task success or page navigation. Changed grid geometry with normal results does not independently trigger capture. Page features deduplicate samples; capture does not guarantee detection of every omission.

Images are saved synchronously through MaaFramework `Screencap`, without cropping, resizing, or annotations. It uses the controller cache and only requests a screenshot when the cache is empty. In a normal Pipeline with no intervening screenshot request, the saved image is the recognition frame; external inputs or concurrent cache refreshes do not guarantee the same frame. Saving adds no freeze wait, but PNG encoding and disk writes take callback time. Failures only log the problem while recognition continues. Direct C++ calls return diagnostics without saving images.

There is no limit on saved disk samples, and the capture module does not delete older samples. Client log cleanup can remove them.

## Tests and internals

- [Test screenshots, run commands, and manual review images](/agent/cpp-algo/source/IconRecognition/docs/testing.md)
- [Internal architecture and maintenance boundaries](/agent/cpp-algo/source/IconRecognition/docs/architecture.md)
- [Recognition algorithm](/agent/cpp-algo/source/IconRecognition/docs/algorithm.md)
- [Grid configuration maintenance](/agent/cpp-algo/source/IconRecognition/docs/grid-profiles.md)
- [Resource download and publishing](/tools/icon_recognition/README.md)
