# 开发手册 - CaptureUid 参考文档

`CaptureUid` 是一个通用 UID 获取与缓存模块。Win32 控制器通过 `gamesetting.GetCachedUID` 读取 Unity PlayerPrefs 中的 `PLDK_cachedRoleId`（游戏角色 UID）；非 Win32 控制器使用原有 OCR 流程，不读取宿主机注册表。模块缓存原始 UID 数字，输出时按 `output_type` 转换为掩码（默认）或原始形式，掩码即其他子系统引用的账号标识。

> [!important]
> 原始 UID 仅保存在内存缓存中，不会落盘。需要持久化或上报时，应使用默认的 `masked` 账号标识。

## 实现文件

当前实现位于 `agent/go-service/captureuid/`：

| 文件 | 职责 |
| ------------- | --------------------------------------------------------------- |
| `action.go` | CustomAction 入口，反序列化参数，调用 `Capture` 或 `ClearCache` |
| `capture.go` | 核心逻辑：控制器分流、注册表读取、OCR、掩码、缓存 |
| `hook.go` | `OnRawUIDResolved`：读到合法原始 UID 后同步调用的钩子 |
| `register.go` | 向 MaaFramework 注册 `CaptureUid` 自定义动作 |

每次需要账号身份时由相关任务调用 `CaptureUid`，并把默认的掩码标识写入通用状态节点 `CurrentAccountIdentity.attach.account_id`。该节点使用 Resource 级覆盖，使 Go Service 与 cpp-algo 可以共享当前账号身份；跨进程传递的只有掩码，原始 UID 仍只存在 Go 进程内存中。

## 在 Pipeline 中调用

### 获取 UID

使用默认参数获取 UID（缓存优先、允许降级为 `"unknown"`）：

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

### 清空缓存

切换账号后需清空缓存，避免旧 UID 被复用：

```json
"__AccountSwitchClearUidCache": {
    "desc": "清空UID缓存",
    "recognition": "DirectHit",
    "action": "Custom",
    "custom_action": "CaptureUid",
    "custom_action_param": {
        "clear_cache": true
    }
}
```

## 参数说明

| 字段 | 类型 | 默认值 | 说明 |
| -------------- | -------- | --------- | ------------------------------------------------------------------------------------------------------------------------ |
| `use_cache` | `bool` | `true` | 缓存中有 UID 时直接返回，不再读取注册表或执行 OCR。 |
| `stay_on_current_screen` | `bool` | `true` | 仅影响非 Win32：为 `false` 时先调用 `SceneEnterMenuOperationalManual`，再截图 OCR。 |
| `allow_unknown` | `bool` | `true` | 注册表读取、区服判定或 OCR 失败时返回 `"unknown"` 而非报错。为 `false` 时失败将导致动作失败。 |
| `clear_cache` | `bool` | `false` | 清空 UID 缓存并把 `CurrentAccountIdentity` 置空后立即返回，不执行注册表读取或 OCR。 |
| `output_type` | `string` | `"masked"` | 输出格式：`masked`（第 4–6 位换成 `xxx`，其余位不变，如 `1234567890` → `123xxx7890`，即账号标识）、`raw`（原始 UID 数字）。 |

> [!note]
> `clear_cache` 为 `true` 时，其余参数均不生效（`output_type` 仍会校验，非法值会让动作失败）——动作只清空 UID 缓存、把 `CurrentAccountIdentity` 置空，置空成功即返回成功。

区服由 `gamesetting.ResolveRegion` / `SetRegion` 决定，CaptureUid 本身不接受 region 参数。

## 在 Go 代码中直接调用

除 Pipeline 外，其他 Go 模块也可直接调用 `captureuid` 包的导出函数：

### 获取 UID（带缓存）

```go
uid, err := captureuid.Capture(ctx, ctrl, true, true, true, captureuid.OutputTypeMasked)
// useCache=true, stayOnCurrentScreen=true, allowUnknown=true, outputType=masked
```

### 读取缓存 UID（按输出格式转换）

```go
uid := captureuid.GetCachedUID(captureuid.OutputTypeMasked)
// 无缓存时返回空字符串 ""
```

### 清空缓存

```go
captureuid.ClearCache()
```

## 工作原理

动作按以下顺序执行：

1. **缓存检查** — 若 `use_cache` 为 `true` 且缓存已有 UID，跳过第 2–4 步，直接格式化缓存中的 UID。
2. **按控制器获取 UID** — Win32 调用 `gamesetting.GetCachedUID()`；其他控制器按 `stay_on_current_screen` 决定是否导航，然后在原有 ROI `[60, 690, 155, 25]` 截图 OCR 并提取数字。Win32 读取失败不会回退 OCR；控制器类型无法确定时按 `allow_unknown` 处理。
3. **数字校验** — 验证位数为 8–12 位。不在此范围或读取失败时，按 `allow_unknown` 决定返回 `"unknown"` 或报错。
4. **缓存** — 将原始 UID 数字存入内存缓存，供后续调用按任意 `output_type` 转换使用。
5. **输出格式化** — 按 `output_type` 转换：`masked` 把第 4–6 位换成 `xxx`；`raw` 原样返回。
6. **发布账号身份** — Custom Action 将掩码写入通用状态节点 `CurrentAccountIdentity`，供滑索规划等跨 Agent 消费方识别当前账号；捕获结果为 `"unknown"` 时发布空值，规划器改为步行。

## 隐私设计

- 原始 UID 数字仅保存在内存缓存中，**不落盘**；即使调用方请求 `raw` 输出，日志也只写打码形式。
- 账号标识只把 UID 的第 4–6 位换成 `xxx`，长度和其余各位不变；只含数字和 `x`，可以直接用作文件名。
- 同一账号在任何设备上得到的标识都相同，落盘记录（如 `Ziplines.json`）可以在设备之间直接拷贝。
- 不同账号只有第 4–6 位不同时会得到同一标识，各模块会把它们当成同一账号。

## 旧版标识迁移

旧版本用 `SHA-256(UID数字 + 随机盐)[:16]`（16 位小写十六进制）作为账号标识，盐保存在 `debug/record/random_salt.txt`。改用掩码后，各模块落盘的旧标识数据由临时包 `agent/go-service/legacyaccount` 按账号迁移：

1. **触发** — `legacyaccount` 通过 `captureuid.OnRawUIDResolved` 挂钩子，`Capture`、`Observe` 读到合法原始 UID 后、返回结果前同步调用。各模块都要先经 `captureuid` 拿到账号标识才读写数据，所以不论从哪个任务、哪条流程进来，用到掩码时当前账号的数据都已迁移完。每个 UID 在一次进程内只尝试一次；盐文件不存在时什么都不做。
2. **迁移当前账号** — 用原始 UID 和盐算出旧标识，逐个模块直接改文件原文，把旧标识的数据改到掩码名下；两边都有数据时保留掩码那份，其余内容原样保留。
3. **结束迁移** — 各模块都不再有任何旧标识数据（新旧标识格式不同，按格式即可判断）时删除盐文件；多账号用户要等每个账号都迁移过才会删除。
4. **失败处理** — 任何一步失败都只记日志、不删盐文件，不影响取 UID，下次启动再试。
5. **上报** — 盐文件存在时，用 `ctx.RunTask` 跑一个临时节点，`Node.Recognition.Succeeded` 设置了 `trace`，后台按节点名区分结果：`LegacyAccountMigrated`（当前账号已迁移，还有其他账号的旧数据）、`LegacyAccountSaltRemoved`（全部迁移完，已删盐文件）、`LegacyAccountMigrateFailed`（迁移失败）。

| 模块 | 文件 | 迁移方式 |
| --- | --- | --- |
| 滑索 | `debug/record/Ziplines.json` | `maps[].account_id` 改为掩码，同一 `map_id` 已有掩码记录时丢弃旧记录 |
| 基质库存 | `debug/record/EssenceInventory/<标识>.json` | 文件改名并同步 `account_id`，掩码文件已存在时删除旧文件 |
| 据点交易 | `debug/record/OutpostTradingCache.json` | `accounts` 的键改为掩码，掩码分区已存在时丢弃旧分区 |
| 囤货物价 | `debug/record/ElasticGoodsPrices.json` | 记录的 `uid` 改为掩码，同一服务器日期与地区已有掩码记录时丢弃旧记录 |

迁移代码不进入各模块。以后删除迁移时，删掉 `agent/go-service/legacyaccount/`、`registerAll()` 里的 `legacyaccount.Register()`，以及 `outposttrading/operator/cache.go` 中为保留未迁移分区而接受旧标识的 `isLegacyOutpostTradingCacheUID`。

## 现有集成

| 使用方 | 文件 | 方式 | 用途 |
| ---------------------- | ------------------------------------------------------------------------------------ | ------------------------- | ------------------------ |
| AutoStockpile selector | `agent/go-service/autostockpile/selector.go` | Go API（`Capture`） | 物价记录关联账号标识 |
| EssenceFilter | `agent/go-service/essencefilter/account_inventory.go` | Go API（`Capture`、`Observe`） | 按账号保存基质库存快照 |
| OutpostTrading | `assets/resource/pipeline/OutpostTrading.json`（`OutpostTradingCaptureUid` 节点）、`agent/go-service/outposttrading/operator/cache.go` | Pipeline（`CaptureUid`）+ Go API（`GetCachedUID`） | 按账号隔离干员缓存 |
| AccountSwitch | `assets/resource/pipeline/AccountSwitch.json`（`__AccountSwitchClearUidCache` 节点） | Pipeline（`clear_cache`） | 切换账号后清空缓存 |
| SceneImageCheck | `assets/resource/pipeline/SceneManager/SceneImageCheck.json`（`__SceneImageCaptureUid`） | Pipeline（空参 `CaptureUid`） | 场景画面检查时发布 `CurrentAccountIdentity` |
| legacyaccount | `agent/go-service/legacyaccount/` | Go API（`OnRawUIDResolved`） | 读到原始 UID 时迁移旧版标识数据 |
| MapNavigator | `assets/resource/pipeline/Common/AccountIdentity.json`、`assets/resource/pipeline/MapNavigator/Zipline.json`（`MapNavigatorZiplineCaptureUid` 节点） | Resource 通用状态节点 + Pipeline（空参 `CaptureUid`） | 运行时自动选择当前账号的滑索记录，读不到账号标识时先捕获一次 |
| ZiplineImport（Linux） | `agent/go-service/ziplineimport/parse.go` | Go API（`AccountIDFromRawUID`） | 从网页 `roleId` 生成同一账号标识，按账号落盘滑索记录 |

`AccountSwitch` 成功后还会把场景图像检查状态重置为未完成，使同一次任务队列中的下一个场景任务重新做画面检查；同时清空 UID 缓存与 `CurrentAccountIdentity`，避免沿用切号前的账号身份。
