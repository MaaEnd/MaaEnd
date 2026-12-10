# Developer Manual - CaptureUid Reference Documentation

`CaptureUid` is a generic UID acquisition and caching module. Win32 controllers read the player UID via `gamesetting.GetCachedUID` from Unity PlayerPrefs `PLDK_cachedRoleId` (game role UID); other controllers use the original OCR flow without reading the host registry. The module caches the raw UID digits, and converts them at output time according to `output_type` — masked (default) or raw. The masked value is the account identity that other subsystems reference.

> [!important]
> The original UID is kept only in the in-memory cache and is never persisted. Use the default `masked` account identity when persisting or uploading data.

## Implementation Files

The current implementation is located in `agent/go-service/captureuid/`:

| File | Responsibility |
| ------------- | ---------------------------------------------------------------------------------- |
| `action.go` | CustomAction entry point, deserializes parameters, calls `Capture` or `ClearCache` |
| `capture.go` | Core logic: controller routing, registry read, OCR, masking, caching |
| `hook.go` | `OnRawUIDResolved`: hooks called synchronously once a valid raw UID is read |
| `register.go` | Registers the `CaptureUid` custom action with MaaFramework |

Related tasks call `CaptureUid` when an account identity is needed and write the default masked identity to the shared state node `CurrentAccountIdentity.attach.account_id`. This node uses a Resource-level override so that Go Service and cpp-algo can share the current account identity. Only the mask crosses the process boundary; the raw UID remains in Go memory.

## Calling in Pipeline

### Get UID

Get UID with default parameters (cache priority, allow degradation to `"unknown"`):

```json
"SomeGetUidNode": {
    "action": {
        "type": "Custom",
        "param": {
            "custom_action": "CaptureUid",
            "custom_action_param": {}
        }
    }
}
```

### Clear Cache

After switching accounts, the cache must be cleared to prevent reuse of old UIDs:

```json
"__AccountSwitchClearUidCache": {
    "desc": "Clear UID cache",
    "recognition": "DirectHit",
    "action": "Custom",
    "custom_action": "CaptureUid",
    "custom_action_param": {
        "clear_cache": true
    }
}
```

## Parameter Description

| Field | Type | Default | Description |
| -------------- | -------- | --------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `use_cache` | `bool` | `true` | Return a cached UID without reading the registry or running OCR. |
| `stay_on_current_screen` | `bool` | `true` | Non-Win32 only: if `false`, call `SceneEnterMenuOperationalManual` before screenshot OCR. |
| `allow_unknown` | `bool` | `true` | If registry read, region resolution, or OCR fails, return `"unknown"` instead of throwing an error. If `false`, failure causes the action to fail. |
| `clear_cache` | `bool` | `false` | Clear the UID cache and empty `CurrentAccountIdentity`, then return immediately, without reading the registry or running OCR. |
| `output_type` | `string` | `"masked"` | Output format: `masked` (characters 4–6 replaced with `xxx`, the rest unchanged, e.g. `1234567890` → `123xxx7890`; this is the account identity) or `raw` (original UID digits). |

> [!note]
> When `clear_cache` is `true`, all other parameters are ignored (`output_type` is still validated, and an invalid value fails the action)—the action only clears the UID cache and empties `CurrentAccountIdentity`, and returns success once that succeeds.

Region is resolved by `gamesetting.ResolveRegion` / `SetRegion`; CaptureUid itself does not accept a region parameter.

## Calling Directly from Go Code

In addition to Pipeline, other Go modules can also call the exported functions from the `captureuid` package directly:

### Get UID (with cache)

```go
uid, err := captureuid.Capture(ctx, ctrl, true, true, true, captureuid.OutputTypeMasked)
// useCache=true, stayOnCurrentScreen=true, allowUnknown=true, outputType=masked
```

### Read Cached UID (converted to the requested output format)

```go
uid := captureuid.GetCachedUID(captureuid.OutputTypeMasked)
// Returns an empty string "" if no cache exists.
```

### Clear Cache

```go
captureuid.ClearCache()
```

## How It Works

The action executes in the following order:

1. **Cache Check** — If `use_cache` is `true` and the cache already contains a UID, skip steps 2–4 and format the cached UID directly.
2. **Get UID by Controller** — Win32 calls `gamesetting.GetCachedUID()`; other controllers optionally navigate according to `stay_on_current_screen`, then capture a screenshot and extract UID digits with OCR at the original ROI `[60, 690, 155, 25]`. Win32 read failures never fall back to OCR. An unknown controller type is handled according to `allow_unknown`.
3. **Digit Validation** — Verify the number has 8–12 digits. If the digit count is outside this range or the read fails, based on `allow_unknown`, either return `"unknown"` or throw an error.
4. **Caching** — Store the raw UID digits in an in-memory cache so subsequent calls can convert them to any `output_type`.
5. **Output Formatting** — Convert according to `output_type`: for `masked`, replace characters 4–6 with `xxx`; for `raw`, return the digits unchanged.
6. **Publish Account Identity** — The Custom Action writes the mask to the shared state node `CurrentAccountIdentity` so cross-Agent consumers such as zipline planning can identify the current account. An `"unknown"` capture publishes an empty value and planning falls back to walking.

## Privacy Design

- The original numeric UID is kept only in the in-memory cache and is **never persisted**. Even when a caller requests `raw` output, logs contain only a masked value.
- The account identity only replaces digits 4–6 of the UID with `xxx`, keeping the length and every other digit; it contains only digits and `x`, so it can be used as a file name directly.
- The same account gets the same identity on every device, so persisted records (such as `Ziplines.json`) can be copied between devices as is.
- Different accounts that differ only in digits 4–6 get the same identity, and every module treats them as one account.

## Existing Integration

| User | File | Method | Purpose |
| ---------------------- | ----------------------------------------------------------------------------------- | ------------------------ | ----------------------------------------------- |
| AutoStockpile selector | `agent/go-service/autostockpile/selector.go` | Go API (`Capture`) | Tag price records with the account identity |
| EssenceFilter | `agent/go-service/essencefilter/account_inventory.go` | Go API (`Capture`, `Observe`) | Store essence inventory snapshots per account |
| OutpostTrading | `assets/resource/pipeline/OutpostTrading.json` (`OutpostTradingCaptureUid` node), `agent/go-service/outposttrading/operator/cache.go` | Pipeline (`CaptureUid`) + Go API (`GetCachedUID`) | Partition the operator cache by account |
| AccountSwitch | `assets/resource/pipeline/AccountSwitch.json` (`__AccountSwitchClearUidCache` node) | Pipeline (`clear_cache`) | Clear cache after switching accounts |
| SceneImageCheck | `assets/resource/pipeline/SceneManager/SceneImageCheck.json` (`__SceneImageCaptureUid`) | Pipeline (empty-param `CaptureUid`) | Publish `CurrentAccountIdentity` during scene screen check |
| MapNavigator | `assets/resource/pipeline/Common/AccountIdentity.json`, `assets/resource/pipeline/MapNavigator/Zipline.json` (`MapNavigatorZiplineCaptureUid` node) | Resource shared state node + Pipeline (empty-param `CaptureUid`) | Automatically select zipline records for the current account, capturing once first when no account identity is available |
| ZiplineImport (Linux) | `agent/go-service/ziplineimport/parse.go` | Go API (`AccountIDFromRawUID`) | Derive the same account identity from the web `roleId` and store zipline records per account |

After `AccountSwitch` succeeds, it also resets the scene image check state to incomplete so the next scene task in the same queue re-runs the screen check, and clears the UID cache plus `CurrentAccountIdentity` so the previous account identity is not reused.
