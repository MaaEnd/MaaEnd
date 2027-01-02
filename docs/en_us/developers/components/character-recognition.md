# IconRecognition:Character

`IconRecognition:Character` is a C++ Custom Recognition for locating and classifying character portraits on known game screens. It does not navigate screens, click characters, or control task flow. For item icons, see [IconRecognition:Item](./item-recognition.md); both share the same controller profiles, threshold semantics, multi-result protocol, and diagnostic capture mechanism.

`roi` is optional and defaults to the full screen; callers normally do not pass a specific ROI. Grid detection uses the intersection of the ROI and the search region defined for the selected grid type and controller, and portrait matching uses the original screenshot. When supplying a local ROI, include the card edges and rarity strips needed for grid detection. Returned cell boxes are bounded by the game content region and screenshot and may extend outside the supplied ROI. Before capturing or recognizing a frame, move the cursor somewhere that does not cover the portrait grid, such as the top-left corner, and wait for the target region to settle.

When migrating from an older version, replace the `CharacterRecognition` registration and its `attach` prefix with `IconRecognition:Character`. There is no legacy alias; character IDs, localization keys, and resource paths are unchanged.

## Pipeline

Use the `Custom` recognition type with the fixed registration name `IconRecognition:Character`. Put the native `roi` in `recognition.param.roi`; it may be omitted. Put component fields in `recognition.param.custom_recognition_param`; do not put `roi` inside the component object.

### Find a character by ID

`char_ids` takes top-level keys from [recognition_characters.json](../../../../assets/data/IconRecognition/recognition_characters.json). For example, to find Perlica on the training overview screen, omit `roi` for full-screen recognition:

```json
{
    "FindPelicaInGrowthOverview": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "character_sidebar",
                    "char_ids": [
                        "chr_0004_pelica"
                    ]
                }
            }
        },
        "action": "DoNothing"
    }
}
```

### Recognize every character on screen

Omit `char_ids`. The component locates the selected screen's portrait grid inside the search region and recognizes every available portrait cell by cell. For example, to scan the Dijiang selection screen:

```json
{
    "ScanDijiangCharacters": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "dijiang_selection"
                }
            }
        },
        "action": "DoNothing"
    }
}
```

The character sidebar supports an ROI spanning both the Recent and All sections; a character appearing in both sections retains both positions. All three character sidebar screens recognize only cards whose bottom edge is fully visible; cards occluded by the bottom scroll boundary are excluded from recognition, which keeps later character-level OCR reliable. Dijiang selection determines row spacing from brightness changes within the cards: short spacing corresponds to character contact and long spacing to mood recovery. Use `character_stationing` for cards with an information panel to the right of each portrait. The switcher scrolls horizontally across the top on Win32 and vertically down the left on ADB; partial cells are screened for visibility at the left and right edges on Win32 and at the top and bottom on ADB. The party bar is at the bottom left on Win32 and the top right on ADB.

A match identifies the character but does not indicate whether the character can be selected. The overworld checks four slots independently, retains recognizable dimmed portraits, and does not infer characters for empty slots or replacement symbols. An empty party yields an empty array and no match.

## Parameter reference

Pipeline, Go Service, and the C++ API use the same recognition semantics. Only the field locations differ:

| Content | Pipeline | Go Service | C++ API |
| --- | --- | --- | --- |
| Native ROI | `recognition.param.roi` | `CustomRecognitionParam.ROI` | `Request.roi` |
| Component fields | `custom_recognition_param` | `CustomRecognitionParam.CustomRecognitionParam` | `Request` |
| Registration | `IconRecognition:Character` | `IconRecognition:Character` | Construct `CharacterRecognizer` directly; no registration name is used |

The native ROI uses 1280x720 `[x,y,width,height]` coordinates. All three entry points may omit it; an omitted or empty ROI uses the full screen. For direct C++ calls, both a default-constructed `cv::Rect{}` and an explicit `cv::Rect(0, 0, 0, 0)` select the full screen. Other rectangles must have positive width and height and lie fully inside the image, otherwise the result is `invalid_argument`. The component does not infer, move, or expand the request ROI.

### Supported controllers

Character recognition shares the two 1280x720 controller profiles with item recognition; see the [item recognition guide](./item-recognition.md#supported-controllers) for the runtime `type` compatibility mapping. The difference is that character recognition has no image-evidence fallback: when the Custom entry's runtime `type` is outside the compatibility mapping, it returns `unsupported_controller` directly. Direct C++ calls have no context; set `Request.platform` explicitly to `Platform::Win32` or `Platform::Adb`. The default is Win32.

### custom_recognition_param

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `grid_type` | string / `GridType` | Yes | None | Selects the grid locator for the current screen. See the table below |
| `char_ids` | string[] | No | `[]` | Keeps only the listed characters. Multiple IDs form a union; duplicate values are treated as one. Omit it or pass an empty array to search all available portraits. If only one Endministrator ID is specified, both Endministrator portraits are matched and the result uses the specified ID and character data |
| `threshold` | number | No | `0.85` | Minimum final match score, enforced uniformly for every grid type |
| `subpixel_threshold` | number | No | `0.60` | Tries finer position offsets near the portrait when the base score reaches this value but remains below `threshold` |
| `order_by` | string | No | `"score"` | `score` sorts by descending score; `natural` sorts rows top to bottom and each row left to right |
| `reverse` | boolean | No | `false` | Reverses the final result order without changing recognition |
| `debug` | boolean | No | `false` | Collects stage timings and grid diagnostics; see [Debug output](#debug-output) |

Thresholds must satisfy `0 <= subpixel_threshold < threshold <= 1`. Refinement and gating semantics match item recognition; see the [item parameter reference](./item-recognition.md#custom_recognition_param). Character recognition has no item-only fields such as `item_filters` or `deduplicate`; candidates are restricted only by `char_ids`, which affects the templates scored after grid detection and never changes grid localization.

### grid_type and portrait directories

| Screen | `grid_type` | C++ `GridType` | Portrait directory |
| --- | --- | --- | --- |
| Character sidebar (formation, left grid in character details, training overview) | `character_sidebar` | `GridType::CharacterSidebar` | `charicon` |
| Dijiang selection (character contact, mood recovery) | `dijiang_selection` | `GridType::DijiangSelection` | `charicon` |
| Character stationing | `character_stationing` | `GridType::CharacterStationing` | `charicon` |
| Overworld party bar | `world` | `GridType::World` | `charbattleicon` |
| Character details: switcher (Overview screen) | `character_switcher` | `GridType::CharacterSwitcher` | `charroundicon` |

The controller selects the Win32 or ADB layout at 1280x720. The starting position and column count of portrait cards are determined by the screenshot and ROI; neither is preset.

### Character IDs

A character ID is a top-level key from [recognition_characters.json](../../../../assets/data/IconRecognition/recognition_characters.json), for example:

```json
{
    "chr_0004_pelica": {
        "name": "佩丽卡",
        "rarity": 5,
        "profession": "CASTER",
        "char_type": "Pulse",
        "weapon_type": "Wand"
    }
}
```

Pass `chr_0004_pelica`, not a locale key or a display name. The catalog `name` is the Chinese name for readability only; runtime `matches[].name` returns the locale key `iconRecognition.character.name.<char_id>`. Unknown IDs return `invalid_argument`.

The loader reads only listed characters' sprites from the corresponding subdirectory of `assets/resource/image/IconRecognition/char/`: `icon_round_<char_id>.png` for the switcher and `icon_<char_id>.png` for other views. It skips characters missing that portrait type. When none of the requested characters has an available portrait for the current grid type, the result is `no_match` (preview characters may not have published portraits yet). An invalid catalog or an entirely unavailable portrait type returns `exception`.

## Results and the Pipeline hit box

Direct C++ calls return `Result`: `matches` holds the accepted hits; on a miss or failure, `error_code` and `message` are non-empty. With `debug`, it also carries performance and grid diagnostics. The Custom entry serializes each hit into a detail with these fields:

| Field | Type | Description |
| --- | --- | --- |
| `char_id` | string | Top-level catalog character ID |
| `name` | string | Locale key, such as `iconRecognition.character.name.chr_0004_pelica` |
| `rarity` | integer | Catalog rarity |
| `profession` | string | Profession |
| `char_type` | string | Attribute type |
| `weapon_type` | string / null | Weapon type; `null` when the catalog has none |
| `cell_box` | integer[4] | Visible cell box in screenshot coordinates as `[x,y,width,height]` |
| `score` | number | Final match score |
| `row` / `column` | integer | Zero-based row and column indices |

`cell_box` intersects the full cell with the game content region: the switcher intersects the fixed bar rectangle; portrait cards are clipped along the scrolling axis when the game scroll-content boundaries are known, while a single card or row retains its full cell when those boundaries cannot be identified; the overworld uses fixed party slots. All boxes are clipped to the screenshot, and the framework hit `box` equals `cell_box`.

By default, results are sorted by descending `score`, then by `cell_box.y`, `cell_box.x`, and `char_id`. `natural` uses row and column order, and `reverse: true` reverses the final list. Character recognition does not deduplicate; every position of the same character is kept.

A Custom multi-result call returns the same standard payload as item recognition (see the [item guide](./item-recognition.md#results-and-the-pipeline-hit-box) for the protocol) and requires a MaaFramework build supporting MaaFramework PR #1535:

```jsonc
{
    "$filtered": [
        {
            "box": [96, 150, 88, 110],
            "detail": {
                "char_id": "chr_0004_pelica",
                "cell_box": [96, 150, 88, 110]
                // remaining character fields as in the table above
            }
        }
    ]
}
```

Each entry's `box` is that character's `cell_box`, and `detail` contains only that character. MaaFramework places the entries into `all` and `filtered`, then selects `best` by the node's native `index` (default `0`; negative values count from the end) for the Pipeline to consume; `out_box` is no longer filled on success. With no hits the callback returns `MAA_FALSE` and `best` is `null`.

### error.code

| `code` | Trigger | Caller handling |
| --- | --- | --- |
| `invalid_image` | The input image is empty | Check the capture or direct-call input; normal recognition did not run |
| `invalid_argument` | Parameter validation failed: malformed parameters or attach, invalid `grid_type` / ROI / thresholds, unknown character IDs, etc. | Fix the node parameters, attach, or direct-call input; do not handle it as “character not found” |
| `unsupported_controller` | The Custom entry's runtime controller is outside the Win32/Adb compatibility mapping | Check the controller type; character recognition has no image-evidence fallback |
| `grid_detection_failed` | No formal cells could be located inside the search region | Check that the current screen matches the `grid_type`; per-cell matching did not run |
| `exception` | Resource loading, grid detection, or matching failed | Log `message` for diagnosis, but do not branch on its text |
| `no_match` | Recognition completed normally, but no sufficiently reliable character was found, or the requested characters have no available portraits | Handle it as “character not found this time,” not as a component failure |

All six cases return `MAA_FALSE`, but they do not mean the same thing. The error codes match item recognition, plus the character-only `unsupported_controller`. Details for `no_match` and `grid_detection_failed` retain the parsed `grid_type` and `roi`; an `invalid_image`, `invalid_argument`, or `unsupported_controller` raised during parsing may contain only `error`. Direct C++ calls do not throw; errors are returned through `Result.error_code`.

## Reference screens

> [!NOTE]
> The screenshots below are annotated test images from the Win32 controller and do not apply to ADB. The component selects the ADB layout automatically by controller.

<details>
<summary>Character sidebar (character_sidebar)</summary>

All three screens below recognize only cards whose bottom edge is fully visible; cards occluded by the bottom scroll boundary are excluded, keeping the card information complete for later character-level OCR.

Formation:

![formation](https://github.com/user-attachments/assets/0e1b0054-6f24-4e01-aa42-5de4f9213eba)

Character details: list:

![character-details-list](https://github.com/user-attachments/assets/b64ea357-2222-418f-b991-f85b116f3be7)

Training overview:

![growth-overview](https://github.com/user-attachments/assets/0bffa162-06d3-4a24-bdce-2897a6974e07)

</details>

<details>
<summary>Dijiang selection (dijiang_selection)</summary>

Character contact:

![dijiang-contact](https://github.com/user-attachments/assets/279bbd50-1c9b-4271-9254-fd47b35d1c02)

Master control hub: mood recovery:

![mood-recovery](https://github.com/user-attachments/assets/b2e7340c-0791-40e8-a25f-721cce03f585)

</details>

<details>
<summary>Character stationing (character_stationing)</summary>

![character-stationing](https://github.com/user-attachments/assets/dce3a616-1920-4a2e-a7aa-567c0e68c71f)

</details>

<details>
<summary>Character details: switcher (character_switcher)</summary>

![character-switcher](https://github.com/user-attachments/assets/beac4db7-4f17-48a5-82aa-c8c7bb35dbea)

</details>

<details>
<summary>Overworld party bar (world)</summary>

![world-party](https://github.com/user-attachments/assets/86452a57-a78d-4510-a640-57883f9f297f)

</details>

## Collect array options through attach

Multiple CheckBoxes can use attach to configure `char_ids` together. Each case writes `IconRecognition:Character.char_ids.<character ID>: true` in the target node's attach. If at least one entry is selected, all IDs with a `true` value replace the original `char_ids` array. With no selected entries, the original node configuration is retained. Attach values must be booleans, and other character recognition parameters cannot be overridden through attach. The mechanism matches item recognition; see the [item attach guide](./item-recognition.md#collect-array-options-through-attach).

> When using attach in And/Or, define character recognition as a standalone node and reference it by node name.

<details>
<summary>Full example: select characters with two checkboxes</summary>

**Task configuration**

```json
{
    "task": [
        {
            "name": "FindSelectedOperators",
            "label": "Find selected characters",
            "entry": "FindSelectedOperators",
            "option": [
                "Operators"
            ]
        }
    ],
    "option": {
        "Operators": {
            "type": "checkbox",
            "label": "Select characters",
            "default_case": [],
            "cases": [
                {
                    "name": "Pelica",
                    "label": "Perlica",
                    "pipeline_override": {
                        "FindSelectedOperators": {
                            "attach": {
                                "IconRecognition:Character.char_ids.chr_0004_pelica": true
                            }
                        }
                    }
                },
                {
                    "name": "Chen",
                    "label": "Chen Qianyu",
                    "pipeline_override": {
                        "FindSelectedOperators": {
                            "attach": {
                                "IconRecognition:Character.char_ids.chr_0005_chen": true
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
    "FindSelectedOperators": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "character_sidebar"
                }
            }
        },
        "action": "DoNothing"
    }
}
```

Selecting either or both characters restricts recognition to the selected characters. With neither selected, the Pipeline's original configuration recognizes all available portraits.

</details>

## Go Service

MaaEnd Go Service callers should reuse `agent/go-service/pkg/iconrecognition` instead of declaring IconRecognition:Character parameter or detail structs in each business package. As with item recognition, construct `CharacterParams` with functional options and call the `IconRecognition:Character` registration through `ctx.RunRecognitionDirect`. Omitting the native ROI uses the full screen; set `CustomRecognitionParam.ROI` to restrict the region:

```go
import "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"

detail, err := ctx.RunRecognitionDirect(
    maa.RecognitionTypeCustom,
    &maa.CustomRecognitionParam{
        CustomRecognition: iconrecognition.CharacterRecognitionName,
        CustomRecognitionParam: iconrecognition.NewCharacterParams(
            iconrecognition.WithCharacterGridType(iconrecognition.CharacterGridTypeSidebar),
            iconrecognition.WithCharacterIDs("chr_0004_pelica"),
        ),
    },
    img,
)
if err != nil {
    return
}
parsed, err := iconrecognition.NewCharacterRecognitionDetail(detail)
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

`All()`, `Filter()`, `Best()`, and `Base()` have the same semantics as item recognition. Only `Matches()` decodes character details: character IDs, attributes, scores, row and column indices, and `cell_box`. A `nil` `WeaponType` indicates that the character catalog has no weapon type. Failed details return `*iconrecognition.CharacterDetailError`; read the stable error code with `errors.As`.

## C++ API

C++ callers can construct `CharacterRecognizer` directly without going through the Maa Custom Recognition registration. Point `data_root` at `assets/data/IconRecognition`; the portrait directory is derived from the install layout as the sibling `resource/image/IconRecognition/char`. Request fields live in `Request`. `initialize()` reads and validates the catalog in the data directory. If the catalog is missing or invalid, it throws an exception. C++ callers should catch the exception or propagate it to a higher-level handler.

```cpp
characterrecognition::CharacterRecognizer recognizer("assets/data/IconRecognition");
try {
    if (!recognizer.initialize()) {
        return;
    }
}
catch (const std::exception& error) {
    std::cerr << error.what() << '\n';
    return;
}

characterrecognition::Request request;
request.grid_type = characterrecognition::GridType::CharacterSidebar;
// An empty roi means the full screen; assign a cv::Rect explicitly for a local region.
request.char_ids = { "chr_0004_pelica" };

// Optional warm-up before concurrent recognition; without it, templates are prepared on demand during recognition.
if (!recognizer.preload({ request })) {
    return;
}

const characterrecognition::Result result = recognizer.recognize(image, request);
```

`Request.platform` defaults to `Platform::Win32`; set it to `Platform::Adb` explicitly for ADB frames. `request.char_ids` corresponds to the same-named Pipeline and Go parameter. C++ returns `Result` directly, without MaaFramework's outer JSON wrapper; recognition failures do not throw and are returned through `error_code` and `message`.

## Debug output

With `debug=true`, the component collects stage timings and grid diagnostics (candidate rows, anchors, the search region, cells, and the content region). Performance diagnostics are written to the log (`IconRecognition:Character performance`); grid diagnostics stay in the C++ `Result` for offline test output. Public details omit these internal fields. Unlike item recognition, character recognition does not write `debug/vision` files.

## Automatic diagnostic capture

On `grid_detection_failed` and `no_match`, the Custom entry reuses item recognition's automatic diagnostic capture and page deduplication without requiring `debug` or changing recognition results. Item-specific texture and rarity strip rules do not apply. Capture location, filenames, synchronous saving, and cleanup are described in the [item guide](./item-recognition.md#automatic-diagnostic-capture).

## Tests and internals

In PowerShell 7 (`pwsh`), run `./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task character`, optionally passing `-Dataset win32` or `-Dataset adb`, `-GridType`, and `-Image`. Tests read `CharacterRecognition/<grid_type>/*.png` from Testset, use full-screen ROIs, compare character IDs and counts per image against `expected.csv`, and use the repository's portrait assets. Each platform produces `annotated/` images, `content-annotated/` content-region images, per-image `detail/` results, and `report.json`. Green marks scores at or above 0.95, yellow marks scores from 0.90 up to but excluding 0.95, and orange marks lower hits.

- [Test screenshots, run commands, and manual review images](../../../../agent/cpp-algo/source/IconRecognition/docs/testing.md)
- [Internal architecture and maintenance boundaries](../../../../agent/cpp-algo/source/IconRecognition/docs/architecture.md)
- [Item icon recognition](./item-recognition.md)
- [Resource download and publishing](../../../../tools/icon_recognition/README.md)
