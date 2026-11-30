# Developer Guide - MapLocator Minimap Localization System

MapLocator is a native C++ minimap localization system that combines AI inference with traditional computer vision algorithms. It outputs the map area the character is currently in (ZoneID), the global pixel coordinates `(x, y)`, and the orientation angle.

It is also the position source for [MapNavigator](./map-navigator.md) — every position judgment made during navigation comes from MapLocator's per-frame recognition.

- [MapLocateRecognition](#maplocaterecognition)
- [MapLocateAssertLocation](#maplocateassertlocation)
- [How Localization Works](#how-localization-works)

MapLocator belongs to the Recognition layer and is only responsible for coordinate and orientation recognition; it does not take over game control. To make the character move to a specified coordinate, use [MapNavigator](./map-navigator.md), which already implements pathfinding and movement control on top of MapLocator; alternatively, you can write your own control logic based on the `out_detail` output.

---

## MapLocateRecognition

Retrieves the zone name (ZoneID) where the character is currently located, along with global pixel coordinates and rotation.

Each call processes a single frame. The locator keeps its tracking state across calls: a regular call only searches locally near the previous position, and tracking is declared lost once more than `max_lost_frames` consecutive frames have no valid result, falling back to a global search. For continuous tracking, invoke this node repeatedly at a high frequency through the Pipeline's loop mechanism (e.g., linking `next` back to itself).

### Node Parameters

No required parameters. Optional parameters (`custom_recognition_param`):

| Parameter | Default | Description |
| --------------------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `loc_threshold` | `0.55` | Validation score for global-search results (local tracking does not use it), on the same scale as `locConf`. If nothing clears it, the best raw peak is still delivered (its score must be above 0, otherwise the status is `TrackingLost`; it is still subject to the far-jump and cold-start consensus checks), so it is not a hard floor on the hit score |
| `yolo_threshold` | `0.70` | YOLO confidence threshold. The current implementation stores it but never compares against it: YOLO always takes the top-scoring class, so changing it has no effect |
| `force_global_search` | `false` | Set to `true` after cross-region teleports, respawns, or long screen switches to abandon tracking and re-lock via a full-map search |
| `max_lost_frames` | `3` | Number of consecutive frames without a valid result that tracking tolerates; beyond it tracking is declared lost (fixed at 10 for `OMVBase` zones). Raising it tolerates brief occlusion but also lengthens how long an incorrect state persists |
| `expected_zone_id` | Empty | When non-empty, only localization results in this zone are accepted. Useful when the character's area is already known |

### Return Value (out_detail)

| Field | Description |
| ----------- | ------------------------------------------------------------------ |
| `status` | Status code, see the table below |
| `message` | Failure reason or debug information |
| `mapName` | (On success) The localized zone name, e.g., `Wuling_Base` or `ValleyIV_L6_109` |
| `x` / `y` | (On success) Global pixel coordinates |
| `rot` | Character orientation recognized in the current frame, in `[0°, 360°)`, north as zero; omitted when unavailable and may be present even when localization fails |
| `camRot` | Camera orientation, 0°–360°, north as zero; carried only by frames with a successful localization (see [How Localization Works](#how-localization-works)). Unrelated to `rot` (the character orientation) |
| `camRotConf` | Confidence of the camera orientation; present or omitted together with `camRot` |
| `locConf` | Confidence score of this hit, for reference when tuning parameters. Road-heatmap zones (`OMVBase`) report the peak correlation; all other zones report the exclusivity score `1 - second peak / main peak` |
| `latencyMs` | Time consumed by this calculation (milliseconds) |

Successful localization does not guarantee an available orientation. Callers must check that the orientation fields they need are present.

`status` values:

| Value | Enum | Meaning |
| ----- | --------------- | ---------------------------------------------------------------------------------------------------- |
| `0` | `Success` | Localization succeeded |
| `1` | `TrackingLost` | Tracking lost, and the global search produced no acceptable result (including cold-start frames still collecting consensus, rejected far jumps, and YOLO classifying the frame as `None`) |
| `2` | `ScreenBlocked` | The character arrow at the minimap centre is not visible (e.g., covered by a quest marker), so the frame is rejected; after 5 s of continuous occlusion frames are no longer rejected |
| `3` | `Teleported` | Reserved; the current implementation never returns it: an over-speed jump only invalidates the tracking result and falls back to a global search |
| `4` | `YoloFailed` | YOLO produced no zone, or its zone failed validation against `expected_zone_id` / the tile ROI |

### Examples

Minimal invocation (in most cases no parameters are needed; the node determines the zone through YOLO and enters tracking automatically):

```json
{
    "MyLocateTask": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateRecognition",
        "action": "DoNothing"
    }
}
```

Overriding parameters (e.g., forcing a global search after a long-distance teleport):

```json
{
    "MyLocateTask": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateRecognition",
        "custom_recognition_param": {
            "loc_threshold": 0.55,
            "yolo_threshold": 0.7,
            "force_global_search": true
        },
        "action": "DoNothing"
    }
}
```

---

## MapLocateAssertLocation

Checks whether the character is currently inside a specified rectangle within a given `zone_id`.

This node performs a **waiting determination**: it resets the tracking state, forces a global search, then polls at 250ms intervals (up to 60 frames, about 15 seconds) until a frame localizes successfully with coordinates falling inside the rectangle. When the minimap center is covered, e.g. by a quest marker, localization rejects frames for up to 5 seconds, so this budget has to outlast that. A call may therefore block for several seconds — it is not instantaneous.

### Node Parameters

Required parameters (`custom_recognition_param`):

| Parameter | Description |
| --------- | --------------------------------------------------------------------- |
| `zone_id` | Target zone name; `target` is given in this zone's coordinates |
| `target` | Array of 4 numbers `[x, y, w, h]`: rectangle top-left corner and size |

There are no optional parameters. The assertion always forces a global search and accepts localization results on the same map as `zone_id`: when the result lands on another tier of that map, both the position and `target` are converted to the basemap before comparison. The match score and YOLO confidence use the locator defaults, matching how `MapNavigator` captures positions.

### Return Value (out_detail)

| Field | Description |
| ----------- | ---------------------------------------------------------------- |
| `status` | Localization status code, same meaning as `MapLocateRecognition` |
| `matched` | `true` only when both the zone and the rectangle match |
| `inTarget` | Equivalent to `matched` |
| `message` | Localization log or failure reason |
| `zoneId` | The target zone name required by this assertion |
| `x` / `y` | (On success) Global pixel coordinates returned by the locator |
| `rot` | Character orientation, with the same semantics as `MapLocateRecognition` |
| `camRot` | Camera orientation, same value and source as `camRot` in `MapLocateRecognition` |
| `camRotConf` | Confidence of the camera orientation; present or omitted together with `camRot` |
| `locConf` | Confidence score of this hit, on the same scale as `MapLocateRecognition` |
| `latencyMs` | Time consumed by this calculation (milliseconds) |
| `target` | Echoes the `[x, y, w, h]` rectangle used for this assertion |

### Example

```json
{
    "WulingBaseAssert": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateAssertLocation",
        "custom_recognition_param": {
            "zone_id": "Wuling_Base",
            "target": [
                605,
                878,
                60,
                20
            ]
        },
        "action": "DoNothing"
    }
}
```

> [!TIP]
>
> This node works well as an entry guard before `MapNavigateAction`: confirm the character is in the expected area first, then start the navigation. The companion tool's `断言` (Assert) mode can export this node by dragging a rectangle directly; see [MapNavigator](./map-navigator.md).

---

## How Localization Works

This section is for readers who want to understand the internals; it is not required for everyday use.

1. **Native C++ image pipeline**: integrated into the Pipeline as an independent `cpp-algo` process. Image processing is built on C++ / OpenCV and optimized for memory copying, keeping latency at millisecond level even with YOLO inference included.
2. **Dimming restoration**: overlays such as the region-name banner shown when crossing into another area and new-mission notifications darken the whole minimap, center arrow included, by a constant factor. When the center shows no arrow at normal brightness but does show a darkened blob whose size and color match the arrow, the whole minimap is brightened in proportion to that blob's brightness before localization; normal frames pass through unchanged.
3. **YOLO pre-filtering**: judges from the classification result whether a valid minimap area exists in the current frame (localization is skipped when it classifies the frame as `None`), filtering out abnormal frames such as full-screen menus and effect occlusion.
4. **Local-contrast-normalized matching**: both the minimap and the map are converted to grayscale, each pixel is replaced by its deviation from the neighborhood mean divided by the neighborhood's own variation, and ZNCC (Zero-mean Normalized Cross-Correlation) template matching then runs under a mask that keeps only the area inside the circle, excluding the center arrow. After normalization, large uniform bright or dark areas such as fog and black voids lose their weight, and occlusions such as icons count only as ordinary noise. The delivered score is the exclusivity score `1 - second peak / main peak`, i.e. how far the main peak stands above every other position in the window. Road-heatmap zones (`OMVBase`) still match on the road-color heatmap and deliver the peak correlation.
5. **MotionTracker motion prediction**: infers the search range for the current frame from historical movement speed instead of searching globally every frame, which improves speed and avoids matching distant areas that look similar but are not actually reachable.
6. **Camera-orientation artifact**: `camRot` / `camRotConf` are produced by C++ preprocessing and `assets/resource/model/map/cameraorientation/polar_with_ref.onnx`. Preprocessing is performed by `CameraOrientationPreprocess.cpp`: it takes the 118×120 observation ROI (BGR), the zone map asset (BGRA, dynamic size) and the localized `(x, y, scale)`, and outputs the observation strip and the reference strip; the reference BGR is composited over a white backdrop at transparent asset pixels and out-of-bounds reads return 0, while the reference alpha keeps the raw asset values. `polar_with_ref.onnx` consumes the 7-channel `[obs.BGR, ref.BGR, ref.A]` reference pair and outputs a 360-bin azimuth probability distribution. A missing reference (cropped out of bounds or transparent, `ref.A` == 0) is expressed explicitly inside the pair and handled by the model, so MapLocator neither routes nor falls back: when the zone asset is missing or not BGRA it feeds a fully transparent placeholder asset, making the reference strip entirely missing, and the gap fraction only goes to the diagnostic log. The reference pair needs the localization result `(x, y, zone)`, so only frames with a successful localization and a zone other than `None` carry `camRot`; a model that is not loaded or fails inference yields none.

Camera-orientation decoding takes the highest peak by default and computes a probability-weighted circular mean within 5 bins of the peak centre. The locator may also be handed a camera-heading prior (`camera_heading_prior`, north at `0°`): disambiguation is enabled only when an independent secondary peak exists (peak-top height at least `max(0.005, primary peak height × 0.05)`), and if no qualifying peak lies within 5 bins of the prior direction the prior is ignored rather than falling back to the nearest distant peak. Both height gates exist only to keep noise out of the candidates; they do not demand a tall secondary peak — in a correct recognition every non-primary bin reads below `0.001`, while a genuine double peak can have an extreme height gap. With typical primary peak heights of `[0.1, 0.2)` the 5% relative gate lands at `0.005`–`0.01`: a second mode below 5% of the primary (e.g. `0.006` under a `0.15` primary) does not qualify, and the prior stays unused on such frames. The gates test peak tops, so the signal at the prior angle itself may sit below `0.005`. A candidate peak must be a local maximum separated from the primary's refinement window, so a shoulder of the same peak is not counted as a second one; the spacing between peaks is not guaranteed, so no antipodal precondition is imposed. Once disambiguation fires, decoding takes the qualifying peak nearest to the prior direction inside that window, and confidence becomes the normalized resultant magnitude inside the selected peak's window, so the other peak cannot cancel it and make the execution side reject the direction.

The camera-heading prior is a navigator-internal input and is not exposed to the Pipeline: passing it to `MapLocateRecognition` has no effect. It must be an **observation** rather than a command; when it may be passed is documented in [MapNavigator](map-navigator.md).

> [!IMPORTANT]
>
> The per-frame recognition result is the only source of position truth. When localization is briefly lost, you **should not** derive a "virtual position" from motion prediction to fill the gap — this lets the upper layer keep acting without any actual observation, and the error accumulates with no way to self-correct. The correct approach is to rely on the `max_lost_frames` transition and the global search recovery mechanism.
