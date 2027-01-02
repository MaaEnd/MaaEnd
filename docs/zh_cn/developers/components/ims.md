# IMS（物品管理系统）

IMS（Item Management System）在 go-service 进程内维护培养道具等物品的数量缓存，供任务做「够不够」「要不要刷」等判断。流程编排仍由 Pipeline 负责；IMS 只提供识别与动作。

整套能力一共 **2 个识别器 + 4 个动作**：

| 代号 | 注册名 | 角色 |
| --- | --- | --- |
| **A2** | `SyncItemData` | 核心：扫当前界面，写入整表缓存 |
| **A1** | `UpdateItemQuantity` | 对单个物品做加减 |
| **A3** | `AddItemData` | 扫当前界面，把识别到的数量**累加**进缓存 |
| **A4** | `SetItemQuantity` | 把一个绝对值写进缓存；`scratch_` 键只写内存，catalog 键落盘 |
| **R1** | `ItemQuantitySatisfied` | 用条件表达式判断缓存数量是否达标 |
| **R2** | `ItemDataReady` | 判断整份缓存是否可用（有没有、过没过期） |

代号 `A1` / `A2` / `A3`、`R1` / `R2` 只表示实现顺序，不表示优先级。其中 **A2 虽是第二个写的动作，却是整个 IMS 的核心**。

落盘路径：`debug/record/IMS.json`（位于 `PI_USER_DATA_DIR` 指定的用户数据目录，未注入时为安装根目录，由 `fsutil.UserDataPath` 解析）。

---

## A2：`SyncItemData`（核心）

A2 负责「看一眼当前界面，把物品数量记下来」。业务侧**不要自建扫库流程**，按所需地区调用预留入口：

| 入口 | 场景 |
| --- | --- |
| `SyncItemData` | 贵重品库 **培养素材页** |
| `SyncShopItemData` | **采购中心**（衍质源石 / 嵌晶玉顶部数量） |
| `SyncValuablesItemData` | 贵重品库 **珍贵物品页**（如特许寻访凭证） |
| `SyncDepotItemData` | 帝江号仓库背包界面的**四号谷地 + 武陵两座左侧仓库总量**（普通采集物，不含右侧背包） |

需要声明「我要最新缓存」的任务应显式调用对应入口（已扫过会走 Skipped）。

### 帝江号仓库入口

`SyncDepotItemData` 依次调用 SceneManager 的[帝江号仓库公共接口](../scene-manager.md#帝江号仓库接口) `SceneEnterMenuBackpackWithDepotValleyIVAll` 与 `SceneEnterMenuBackpackWithDepotWulingAll`，进入两座仓库的全部分类，并调用既有 A2 `SyncItemData` 扫描每次进入后的左侧仓库。进入仓库、地区切换与分类选择的正确性（含 ADB 素材覆盖）统一由 SceneManager 维护，IMS 侧不再自建切仓流程。该入口固定使用 `grid_type: transfer`，候选范围为 `Normal:Plant`、`Normal:Nurturance`、`Normal:Doodad`，覆盖普通植物、特殊路线采集物和虫类采集物。最终缓存口径是**四号谷地仓库 + 武陵仓库**；右侧背包数量不计入。

每座仓库都会先判断列表是否存在滚动条：单页列表只扫描一次；多页列表会先滚动到顶部，再逐页扫描到底部。每次实际扫描前都会将鼠标移出物品格区，避免稳定显示的悬浮提示遮挡图标或数量。四号谷地使用默认 `merge_mode: replace`：第一页以 `page_dedup: false` 重建候选区域，后续页以 `page_dedup: true` 覆写当页命中。武陵使用 `merge_mode: sum`：第一页保存不可变的四号谷地基准，后续每页都按「四号谷地基准 + 当前武陵绝对数量」覆写两仓总量；相邻页面即使重叠，也不会重复累加同一物品。

两仓分页使用 `transaction_mode` 暂存：所有页面只更新当前 Pipeline TaskID 的 staging，两仓全部完成后才一次性提交正式 IMS 并刷新 `updated_at`。扫描失败或中途停止不会把第一页、第一仓或第二仓中间页写成正式快照；下一次 `begin` 会丢弃未完成 staging。

首次完整提交后，入口会在当前 Resource 生命周期内关闭实际扫描通路，重复调用直接走 Skipped。AutoCollect 的目标库存模式会显式验证本轮完整提交标记；Action 失败或流程提前结束时会忽略旧缓存并按勾选路线继续。验证成功后、任何采集路线执行前，AutoCollect 会立即重新开启仓库入口，不进行第二次扫描，也不估算本轮采集增量；下一个仓库库存消费者将重新同步真实仓库数量。切换账号时会同时重新开启入口并清除完成标记，避免沿用前一账号的仓库状态。

### 调用规范（必读）

凡是需要使用某地区 IMS 缓存的任务，**在业务逻辑执行前都必须主动更新一次该地区缓存**：执行一次对应预留入口即可。

这样设计的效果是：

1. **每个 IMS 任务都会声明「我要最新缓存」**，不会默默沿用磁盘上可能过旧的数据。
2. **同一次 Resource 生命周期里，每个地区入口只有第一个真正执行扫库**；A2 成功后会关闭后续扫库入口。
3. **后续任务同样调用该节点，但会直接跳过**，复用第一个任务刚写入的缓存。

不要因为「感觉缓存应该还在」而跳过入口调用；也不要在任务里另写一套扫库。统一走预留入口，才能既防数据过旧，又避免每个任务都重复进同一界面。

### 参数（IconRecognition:Item ID）

缓存键与识别 ID 统一使用 [`IconRecognition:Item`](./item-recognition.md) catalog 顶层 key（如 `item_char_break_stage_1_2`）。IMS **不**维护缓存物品白名单：屏上扫到什么就缓存什么；UI 汇总可通过 `report_item_ids` 单独选择播报物品。

| 字段 | 说明 |
| --- | --- |
| `grid_type` | 网格界面。培养/珍品页用 `valuables`；走 IconRecognition:Item 扫库时必填 |
| `roi` | 可选；省略则用 IconRecognition:Item 参考 ROI（贵重品库 Win32 `[24,76,950,570]` / ADB `[100,85,790,540]`）；`transfer` 没有默认值，必须显式传入 |
| `item_filters` | 缩小 IconRecognition:Item **候选模板**（如培养页 `ValuableDepot:SpecialItem`）；不限制「只缓存哪些 ID」 |
| `items` | **定点数量节点**（地区重建仍需保留）：缓存 ID → Pipeline 识别节点。节点可以是纯 OCR，或 And 且 `box_index` 指向 OCR 数字结果（顶栏货币、采购中心等） |
| `deduplicate` | IconRecognition:Item 去重；A2 默认 `true` |
| `merge_mode` | 写入模式；默认 `replace`。`sum` 用于把第二个绝对库存区域合并到首个区域基准，不是奖励增量 |
| `page_dedup` | 配合 `merge_mode` 区分首页面与后续页面，见下表 |
| `transaction_mode` | 可选的 TaskID 级暂存：`begin` 开始并扫描、`continue` 继续扫描、`commit` 不识别画面而只提交完整 staging；省略时保持扫描后立即落盘 |
| `notify_ui` | 是否播报命中物品；默认 `true`。扫描结束后输出一条带图标的 HTML 汇总；事务扫描阶段按页汇总，`commit` 则汇总本事务实际命中物品的最终去重数量 |
| `report_item_ids` | 可选的播报物品 ID 列表；省略或空列表保持全部播报。仅过滤本次调用的 UI 汇总，不影响识别、库存缓存或落盘；事务 `commit` 使用该次调用的列表 |

提供 `grid_type`（IconRecognition:Item 扫库）与 `items` 至少其一。采购中心等可只传 `items`（如 `item_originium_recharge` / `item_diamond`）。`items` 里的键在 `merge_mode: replace` 且 `page_dedup=false` 时一律参与地区重建（未命中则从缓存删除）。

示例（培养素材页）：

```json
{
    "grid_type": "valuables",
    "item_filters": ["ValuableDepot:SpecialItem"],
    "items": {
        "item_gold": "item_gold_NUMBER",
        "item_diamond": "item_diamond_NUMBER"
    },
    "page_dedup": false
}
```

### 运行时做了什么

1. 若有 `grid_type`：用 `item_filters`（或 grid 默认候选）**一次整屏扫格**，根据网格标准尺寸与实际 `cell_box` 计算底部数量文字带，OCR 数量并写入缓存。当前数量路径支持 `transfer`、`valuables`、`rewards`；标准 Win32 数量带高 18px，ADB 实际格子按 1.25 倍映射为 22px。
2. 若有 `items`：按键名排序跑定点识别节点，沿 `box_index` 取 OCR 数量。
3. **命中且数量合法**：记录 `物品 ID → 数量`。
4. **未命中**：本轮不记录该 ID（见下方「地区重建 / 覆写」）。
5. 非事务调用在本次扫描后写入内存与 `./debug/record/IMS.json` 并更新 `updated_at`；事务调用的 `begin` / `continue` 只更新 staging，只有 `commit` 才更新正式缓存和时间戳。

命中时默认会在本次扫描结束后通过 UI Focus 输出一条 HTML 汇总（含 16px 物品图标与数量，模板 `ims.sync_item_summary`），不再逐件刷屏。可用参数 `notify_ui: false` 关闭（省略默认 `true`）；商店万能跳转顺手缓存使用 `SyncShopItemDataRunNoNotify`。事务模式可让 `begin` / `continue` 保持静默，并在 `commit` 设置 `notify_ui: true`；此时仅在持久化成功后，汇总播报本事务实际命中物品的最终去重数量，不包含其他 IMS 缓存区域。若 `begin` / `continue` 也开启 `notify_ui`，则按页各输出一次当页汇总。

图标在播报前由 Go 侧缩放到 16×16 并编码成 PNG data URL 再写进 HTML：客户端会把渲染后的 Focus HTML 存进 localStorage，直接内联原始尺寸（128×128 或 256×256）的 PNG 会让每条汇总按物品数占用十几到几十 KB。

### 写入模式与分页（`merge_mode` + `page_dedup`）

| `merge_mode` | `page_dedup` | 模式 | 行为 |
| --- | --- | --- | --- |
| `replace`（默认） | `false`（默认） | **地区重建** | 清空本地区候选后再写入命中：① `item_filters`（或 grid 默认）在 IconRecognition:Item `recognition_items.json` 展开的 ID；② 本轮 `items` 的全部键（定点 OCR / And+`box_index`）。未命中则删除；**其他地区**已缓存的 ID 保留。 |
| `replace` | `true` | **覆写** | 在已有缓存上，按本轮命中的 ID **覆盖数量**；没扫到的 ID **保留旧值**。 |
| `sum` | `false` | **开始求和** | 保存当前任务、本次候选区域的不可变基准；不清除基准，按「基准 + 当前页识别绝对值」写入。 |
| `sum` | `true` | **继续求和** | 必须与开始求和处于同一个 Pipeline 任务；继续按相同基准计算并覆写，因此重叠页面是幂等的。 |

`sum` 合并的是两个界面上的**绝对库存快照**，不能替代 A3 的奖励增量语义，也不应脱离完整的「首区域 replace → 第二区域 sum」流程单独调用。普通翻页仍使用默认 `replace`：第 1 页地区重建；后续页只覆写当页可见 ID，避免抹掉前面页。预留入口 `SyncItemData` 的默认链路为：

```text
初次：SyncItemDataRunFull（page_dedup = false，地区重建）
  next[0]：[JumpBack]SyncItemDataScrollPage → 滑动后 SyncItemDataRunInc（page_dedup = true）
  next[1]：SyncItemDataLock（扫描结束）
```

额外翻页由 `SyncItemDataScrollPage` 控制：该节点默认 `enabled=false`，目前没有任何控制器资源开启它，因此实际只扫描首屏。需要翻页时先在对应控制器的资源里开启该节点，再用 `max_hit`（当前为 1）控制额外翻页次数；`max_hit` 用尽后 JumpBack 不再命中，走 Lock。

跨多个页面或库存区域且要求“中断时不污染正式缓存”时，可在同一 Pipeline TaskID 内使用：

```text
首个实际扫描：transaction_mode = begin
其余页面/区域：transaction_mode = continue
完整成功终点：transaction_mode = commit
```

`begin` 会替换同 runner 上一次未完成的 staging；`continue` / `commit` 必须与 staging 的 TaskID 一致。`commit` 不要求 `grid_type` 或 `items`，也不会再次截图；当 `notify_ui: true` 时，会在提交成功后按本地化物品名排序并输出一条带图标的 HTML 汇总。省略 `transaction_mode` 时，兼容原有每次 A2 调用立即持久化的行为。

### 同 Resource 只真正扫库一次（实现细节）

上述规范由各入口节点内部自动完成，业务侧只需反复调用对应入口：

1. **首次调用**：真正进入目标界面扫库，写好缓存后，用 Resource 级覆盖把「再扫一次」的通路关掉，且本次运行内不再打开（切换账号会重新打开全部入口）。
2. **再次调用**：入口仍可进入，但会立刻判定「本轮已经同步过」，跳过扫库并继续后续业务。
3. **下次冷启动**：重新加载 Resource / 重启客户端后，通路恢复；下一个 IMS 任务会重新扫库。

`SyncDepotItemData` 的 AutoCollect 消费周期是例外：目标库存模式取得并验证完整两仓快照后，会在路线执行前立即重新开启入口，因此任务中途停止也不会把采集前快照继续锁给后续消费者。

> 预留入口与扫库参数见 `assets/resource/pipeline/IMS/SyncItemData.json`、`SyncShopItemData.json`、`SyncValuablesItemData.json`、`SyncDepotItemData.json`。
>
> `EnsureItemDataReadyMain` 仅用于「按 R2 过期策略决定要不要进 A2」的特殊场景；常规 IMS 任务应直接调对应 `Sync*ItemData`，而不是只靠过期门禁。

---

## A1：`UpdateItemQuantity`

在已知「刚获得 / 刚消耗了多少」时，不必整表重扫，直接改缓存里某一个物品。

| 参数 | 说明 |
| --- | --- |
| `item` | 物品 ID，或 `scratch_` 前缀的虚拟键 |
| `delta` | 有符号变化量：正数增加，负数减少 |

结果下限为 `0`。物品 ID 成功后写回内存并更新 `IMS.json` 的 `items`，**但不会改**就绪状态与同步时间戳（`hasData` / `updated_at` 仍只由 A2 确立）；`scratch_` 虚拟键只改内存，不落盘，见下文「虚拟物品」一节。

> 要写的是「某个绝对值」而不是加减时，用 A4 `SetItemQuantity`，见下文 A4 一节。

---

## A3：`AddItemData`

A3 在**奖励播报界面**用与 A2 相同的路径：一次 IconRecognition:Item（默认 `grid_type: rewards`，`deduplicate: false` 保留同屏多堆）解析命中，再对每个 `cell_box` OCR 数量，作为**正增量**写入缓存。

| 参数 | 说明 |
| --- | --- |
| `grid_type` | 默认 `rewards` |
| `roi` | 可选；默认奖励界面参考 ROI（Win32 `[39,82,1205,511]` / ADB `[178,140,935,440]`） |
| `item_filters` | 可选；省略则用 rewards 默认候选（`Isolate:*` + `ValuableDepot:*`） |
| `item_ids` | 可选；与 `item_filters` **取并集**（先展开 filter 再合并 ID）。仅有 `item_ids` 时按 catalog 推导覆盖用 filter。用于从大类中精确选取子集（如选剑演武的 `TrialOfSwordmancyFightSuccess` 只传 `item_domain_jinlong_coupon`：只累加武陵调度券，不含同属 `Isolate:DomainGold` 的谷地调度券） |

`custom_action_param` 可为 `{}`。**不会**更新同步时间戳 / 就绪状态。

### 和 A2 的本质区别

| | A2 | A3 |
| --- | --- | --- |
| 写入方式 | **绝对值**：把扫到的数量记成当前库存 | **计算**：把扫到的数量加到已有库存上 |
| 典型场景 | 贵重品库整表同步（`valuables`） | 奖励弹窗「又获得了多少」（`rewards`） |
| 是否建立就绪 | 是（写 `updated_at`，置 `hasData`） | 否 |

### 不依赖缓存也能跑

A3 **不要求 IMS 缓存已经存在**。

若从未成功做过 A2（`hasData=false`），A3 仍会识别奖励，但**不写入缓存**，且动作仍返回成功，避免卡住关奖励等后续流程。空奖励（IconRecognition:Item `no_match` / `grid_detection_failed`）以及磁盘 hydrate 失败同样视为成功。IconRecognition:Item `exception`，以及带 `item_ids` 时在候选项解析阶段读不到 `recognition_items.json`，都会记录错误并按空奖励继续，随后仍走到关闭奖励的点击。参数非法（JSON 无法解析、空值、重复、未知 `item_id`）仍然失败。命中物品时在识别结束后输出一条 HTML 汇总（同 ID 多堆数量先合并，模板 `ims.add_item_summary`，含图标），不提示「未初始化 / 不写入缓存」等 IMS 头尾信息。

有缓存时同样输出一条汇总；不叠 Pipeline Starting/Succeeded focus。

> 奖励弹出入场动画期间，调用前应对物品区域使用 `pre_wait_freezes`（协议空间见 `ProtocolSpaceRewardAddItemData`）。
>
> 参考 Pipeline：`AddItemDataOnRewards` → `AddItemDataCloseRewards`。
>
> 已接入 A3 的关闭奖励路径：`SceneNoticeRewardsConfirm`（日常奖励等）、`DijiangRewardsFastCollectAddItemData`（基建快速收取，独立候选）、`CreditShoppingClaimConfirm`（信用商店：玉/折金票/武库配额/信用 + `ValuableDepot:SpecialItem`）、`MFGCabinClaimRewardClose`、`GrowthChamberClaimRewardClose`、`SceneNoticeRewardsConfirmWithAnchor`、`ReceptionRoomSendCluesQuickGiveClose`（会客室快速赠予）、`AutoDeliveryCloseRewardDialog`（自动送货）、`ProtocolSpaceRewardAddItemData`（协议空间）、`TrialOfSwordmancyFightSuccess`（选剑演武）、`AutoStockStapleQuantityControlCloseRewards`（稳定物资购买：`Normal:Usable` + `ValuableDepot:CommercialItem` + `ValuableDepot:SpecialItem`，取代原先各物品买节点上的「购买 XXX」Focus 播报）、`OutpostTradingTradeResultAddItemData` / `OutpostTradingTradeResultAddItemDataWithReserve`（据点交易结算：`Isolate:DomainGold` 调度券）。

---

## A4：`SetItemQuantity`

把一个**绝对值**写进缓存，不做加减。写进哪一层由键名决定：`scratch_` 前缀是虚拟物品（只存内存），其它键是 IconRecognition:Item catalog 里的真实物品（与 A1 一样落盘）。它主要用来把运行期才知道的数字（尤其是现场 OCR 出来的数量）带进 IMS，供后续 R1 比较，例如「清单上这项现在还差多少」。

| 参数 | 说明 |
| --- | --- |
| `item` | `scratch_` 前缀的虚拟键，或 catalog 里的物品 ID；真实物品会先校验 catalog，未命中直接失败 |
| `value` | 可选。整数，或与 R1 同语法的表达式（`{物品ID}` 读**写入前**的缓存，两层都能读）；**省略时**从本节点自身的识别结果取数值 |

`value` 省略时按 `ExpressionRecognition` 相同的方式取数：`And` 节点沿原生 `box_index` 下钻，OCR 数值支持 `1.38万`、`13.8K` 这类缩写。取数失败（没有识别结果、没有可解析的 OCR 数值）会让**动作失败且不写缓存**，不会把「没识别到」当成 `0`。

示例：现场 OCR 出一个数量写进虚拟键，再由 R1 和库存比较。

```json
{
    "MyChecklistDemand": {
        "recognition": {
            "type": "OCR",
            "param": {
                "roi": [100, 200, 120, 40],
                "expected": ["^\\d+$"]
            }
        },
        "action": {
            "type": "Custom",
            "param": {
                "custom_action": "SetItemQuantity",
                "custom_action_param": {
                    "item": "scratch_demand_item_char_break_stage_1_2"
                }
            }
        },
        "next": ["MyChecklistCompare"]
    }
}
```

```json
{
    "custom_recognition": "ItemQuantitySatisfied",
    "custom_recognition_param": {
        "expression": "{item_char_break_stage_1_2}<{scratch_demand_item_char_break_stage_1_2}"
    }
}
```

### 虚拟物品（`scratch_` 前缀）

键名以 `scratch_` 开头时，A1 / A4 写入的是**虚拟物品**：它和真实物品共用同一套运算、表达式和 R1 读取，只是存在另一层。

| | 虚拟物品（`scratch_`） | 真实物品（catalog ID） |
| --- | --- | --- |
| 写入方式 | A1 加减 / A4 绝对值 | A1 加减 / A4 绝对值 |
| 落盘 | 不写 `IMS.json` | 写 `IMS.json`（`updated_at` 不变） |
| catalog 校验 | 不做 | A4 必须命中，否则失败 |
| A2 区域重建 | 不参与，不会被「未命中删除」 | 参与 |

`item` 由调用方按节点静态给定（一个物品一个节点，节点命中即代表该物品）；A4 不负责从识别结果反推物品 ID。真实物品的 catalog 校验只保证 ID 存在，不保证数量此刻正确——数量是否准确由调用方负责。

### 关键语义

- **虚拟物品参与同一套运算**：`{scratch_demand_item}` 可以和 `{item_char_break_stage_1_2}` 出现在同一个 R1 表达式或 A4 的 `value` 表达式里，语法一致。
- **真实物品写入不是一次同步**：`updated_at` 保持原值、`hasData` 不变，真实库存快照仍只由 A2 建立，下一次 A2 会把它覆盖成屏幕真值。
- **不占 A2 扫描名额**：A4 不碰各 `Sync*` 的 Begin 锁，其它任务照常真正扫库。
- **catalog 加载失败不缓存**：下一次调用会重新读，启动阶段 Resource 未就绪不会永久禁用 A4 写真实物品。
- 结果下限为 `0`；负数按 `0` 落值。
- 与 A1 的区别：A1 是增量，A4 是绝对值；写入哪一层由键名决定，动作本身不区分。

---

## R1：`ItemQuantitySatisfied`

判断缓存里的物品数量是否满足条件表达式；也可进入只播报模式。

与通用识别器 [`ExpressionRecognition`](../custom.md#expressionrecognition) 语法相同，但占位符读取的是 **IMS 缓存中的物品键**（IconRecognition:Item 物品 ID 或 `scratch_` 虚拟键），而不是画面 OCR 节点。

| 参数 | 说明 |
| --- | --- |
| `expression` | 布尔表达式；用 `{物品ID}` 引用缓存数量（缺失按 `0`）。`report_only` 时必须恰好包含一个 `{物品ID}` |
| `notify_ui` | 是否向 UI 播报展开后的表达式；默认 `false`（关闭）。`report_only` 时忽略（始终播报） |
| `report_only` | 只播报模式：拒绝多物品表达式，输出「当前 XXX：数量」，并**始终命中**；默认 `false` |

### 条件判断（默认）

支持的运算：

- 算术：`+` `-` `*` `/` `%`
- 比较：`<` `<=` `>` `>=` `==` `!=`
- 逻辑：`&&` `||` `!`
- 分组：`(...)`

示例：

```json
{
    "custom_recognition": "ItemQuantitySatisfied",
    "custom_recognition_param": {
        "expression": "({item_char_break_stage_1_2}+{item_weapon_break_low})>=100",
        "notify_ui": false
    }
}
```

再例如：

- `{item_char_break_stage_1_2}>=40`
- `{item_char_break_stage_1_2}+{item_weapon_break_low}>=100 && {item_gold}<50`
- `!({item_weapon_break_high}<10)`

表达式结果必须是布尔值。

仅当 `notify_ui` 为 `true` 时，才会向 UI Focus 输出展开后的表达式（约 10 秒内相同文案会节流）。调度类 `next` 扫描建议保持默认关闭，避免刷屏。

### 只播报（`report_only`）

用于「读缓存并告诉用户当前数量」，不参与够不够判断：

```json
{
    "custom_recognition": "ItemQuantitySatisfied",
    "custom_recognition_param": {
        "expression": "{item_gold}",
        "report_only": true
    }
}
```

约束与行为：

- `expression` 必须恰好包含一个 `{物品ID}`；`{a}+{b}` 等会被拒绝
- UI 播报：`当前 折金票：40`（文案键 `ims.item_current`）
- 识别结果**始终返回 true**（缓存缺失按 `0`）
- 约 10 秒内相同文案会节流

R1 **不检查**缓存是否就绪。若需要「数据可用且数量够」，用 `And` 同时挂上 R2（`ItemDataReady`）与 R1，避免把「还没同步」误判成「数量不够去刷」。

---

## R2：`ItemDataReady`

判断**整份** IMS 缓存当前是否合格、能不能拿来做业务判断。

### 检测条件

1. **有没有缓存**  
   至少成功做过一次 A2（内存 / 磁盘里有同步记录，`hasData=true`）。没有 → 未命中（日志 `reason=no_data`）。

2. **缓存过没过期**  
   用参数 `refresh_days` 看同步时间戳 `updated_at`（或内存中的上次同步时间）距今是否仍在有效期内。过期 → 未命中（日志 `reason=stale`）。

两项都满足才命中。

### 什么是「过期」

A2 落盘时会写下 `updated_at`。R2 用「现在 − 同步时间」是否超过 `refresh_days` 天来判断这份数据是否还新鲜：

| `refresh_days` | 含义 |
| --- | --- |
| `7`（默认） | 同步后 7 天内视为有效 |
| `1` / `30` | 同步后 1 天 / 30 天内有效 |
| `0` | **不因时间过期**：只要曾经成功同步过，就一直视为未过期 |

注意：

- `refresh_days = 0` 只表示「不因时间失效」，**没有数据时仍然未命中**。
- 「永不因过期失效」≠「永远不用扫库」：无数据时，`EnsureItemDataReadyMain` 仍会走向 A2。

冷启动后，首次访问 IMS 可能把磁盘上的 `IMS.json` 灌进内存一次（lazy hydrate）；之后热路径只读内存。

---

## 推荐用法（怎么串起来）

```text
任务入口
  └─ 执行一次 SyncItemData          ← 同 Resource 仅首次真正扫库
       └─ 业务判断
            ├─ R2 ItemDataReady          （可选：确认缓存合格）
            ├─ R1 ItemQuantitySatisfied  （够不够）
            ├─ A1 UpdateItemQuantity     （已知消耗/获得时微调）
            ├─ A4 SetItemQuantity        （绝对值写入：虚拟键只写内存，catalog 键落盘）
            └─ A3 AddItemData            （领奖界面累加 / 播报）
```

需要「就绪且数量满足」时：

```json
"all_of": [
    "ItemDataReady",
    "ItemQuantitySatisfied"
]
```

---

## 附录

### 实现位置

| 路径 | 说明 |
| --- | --- |
| `agent/go-service/ims/` | Custom 组件与缓存 |
| `agent/go-service/pkg/iconqty/` | A2/A3 共用：IconRecognition:Item 扫格 + `cell_box` 数量 OCR |
| `assets/data/IconRecognition/recognition_items.json` | IconRecognition:Item 物品 catalog；A2 地区重建按 `item_filters` 展开 |
| `assets/resource/pipeline/IMS/` | Pipeline（按接口分文件） |
| `assets/resource/pipeline/IMS/item/` | 定点 OCR 节点（如 `item_gold` / `item_diamond` / `ORIGEOMETRY.json`） |
| `tools/schema/components/ims.schema.json` | 参数 JSON Schema |
| [`IconRecognition:Item`](./item-recognition.md) | 图标识别与多语言名 `iconRecognition.item.name.*` |

| Pipeline 文件 | 内容 |
| --- | --- |
| `SyncItemData.json` | A2 培养素材页入口与同 Resource 锁定 |
| `SyncShopItemData.json` | A2 采购中心入口 |
| `SyncValuablesItemData.json` | A2 珍贵物品页入口 |
| `SyncDepotItemData.json` | A2 帝江号四号谷地 + 武陵两座左侧仓库普通采集物总量入口 |
| `UpdateItemQuantity.json` | A1 |
| `SetItemQuantity.json` | A4（调用方覆盖 `item`：`scratch_` 虚拟键或 catalog 键；可选 `value`） |
| `AddItemData.json` | A3 最佳实践（领奖后关闭） |
| `ItemQuantitySatisfied.json` | R1（调用方覆盖 `expression`） |
| `ItemDataReady.json` | R2 + `EnsureItemDataReady*` |
| `item/*.json` | 定点 OCR（`item_gold` / `item_diamond` / `item_originium_recharge`） |

### 缓存约定

- 会话内以进程内存为准；热路径不反复读盘。
- A2 非事务调用、A2 事务 `commit`、A1、A3（在 `hasData` 时）、A4 写 catalog 键成功时都会同步落盘，供下次冷启动恢复；A2 的事务 `begin` / `continue` 不会修改正式缓存。
- `scratch_` 虚拟键只写内存：**不落盘**、不改就绪状态。
- `ClearCache` 清空内存，且**不会**再从磁盘灌回。
- 缓存允许小幅偏差，靠周期 A2 纠偏。

### Go 辅助 API（测试）

| 函数 | 说明 |
| --- | --- |
| `ims.MarkSynced(at, items)` | 标记一次成功同步 |
| `ims.ClearCache()` | 清空缓存（不从磁盘重载） |
| `ims.ItemsSnapshot()` | 返回缓存物品数量副本 |

### 落盘格式示例

```json
{
    "updated_at": "2026-07-29T12:00:00Z",
    "items": {
        "item_expcard_stage2_high": 12,
        "item_char_break_stage_1_2": 40
    }
}
```
