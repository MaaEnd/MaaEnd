# 开发手册 - 基质去重整理

本文沿 `EssenceReserve` 规则版本 8 追踪一次筛选、盘点、标记和回放，说明各模块如何交接数据。  
更新于 2026 年 12 月 28 日。

任务按能力值、属性、系列技能三个词条分组。每组最多锁定 N 颗未装备的金色基质，其余合格项标记为弃置。已装备和非金色基质只参与数量核对。武器适配关系不参与选择。

**已锁定或已强化的基质也可能被标记为弃置。** 任务只修改标记，不执行分解。排查误弃时，先在日志中查 `decision.reason`。若为 `early_surplus_111`，查盘点时剩余的候选数。若为 `surplus_gold`，查盘点结束时的 `winners` 和回访记录。

## 一组基质如何处理

```mermaid
flowchart TD
    A["检查品质降序，初始化任务"] --> B["选择下一组合"]
    B --> C{"筛选结果数量"}
    C -->|零| D["确认空组"]
    C -->|非零| E["保存筛选，读取首格"]
    E --> F{"是否为单屏且满足提前操作条件"}
    F -->|能| G["标记并确认详情与缩略图"]
    G --> H{"盘点是否完整"}
    F -->|不能或无需操作| H
    H -->|还有格子| E2["读取下一格或翻页"] --> F
    H -->|数量一致| I["Select 生成本组计划"]
    I --> J{"还有待确认的标记"}
    J -->|有| K["单屏复核原格，跨屏或重排后重新定位"]
    K --> L["先锁定再弃置，每次操作后复核"] --> J
    J -->|无| M{"还有组合"}
    D --> M
    M -->|有| B
    M -->|无| N["汇总并结束"]
```

图中只画正常路径。每个非空组只生成一次计划。布局变化会使旧坐标失效，重扫在当前筛选结果里找回待操作项。数量、组合或标记无法核实时，任务停止。

## 从入口找到代码

| 入口或模块 | 负责的工作 |
| --- | --- |
| [interface.json](../../../../assets/interface.json) · [任务选项](../../../../assets/tasks/EssenceReserve.json) | 在 `valuables_vault` 注册任务，限定 `Win32-Front`，将两个输入写到 `EssenceReserveInit.attach`。 |
| [EssenceReserve.json](../../../../assets/resource/pipeline/EssenceReserve.json) | 定义界面识别、点击、滑动、等待与错误出口。 |
| [C++ 注册](../../../../agent/cpp-algo/source/main.cpp) · [Recognition.cpp](../../../../agent/cpp-algo/source/EssenceReserve/Recognition.cpp) · [Scanner.cpp](../../../../agent/cpp-algo/source/EssenceReserve/Scanner.cpp) | 按任务和扫描轮次管理队列，向 Go 返回格子状态，点击前后重新读取同一格。 |
| [Go 注册](../../../../agent/go-service/essencefilter/register.go) · [reserve_actions.go](../../../../agent/go-service/essencefilter/reserve_actions.go) | 把筛选、网格、详情和确认结果转成 `reserve.Event`。 |
| [events.go](../../../../agent/go-service/essencefilter/reserve/events.go) · [state.go](../../../../agent/go-service/essencefilter/reserve/state.go) · [items.go](../../../../agent/go-service/essencefilter/reserve/items.go) | `State.Apply` 校验事件顺序，维护组合、扫描轮次和已确认标记，返回 `Decision`。 |
| [select.go](../../../../agent/go-service/essencefilter/reserve/select.go) · [revisit.go](../../../../agent/go-service/essencefilter/reserve/revisit.go) | 前者决定保留谁，后者从计划中筛出需要更改标记的项并安排复核。 |
| [reserve.go](../../../../agent/go-service/essencefilter/reserve.go) · [reserve_routes.go](../../../../agent/go-service/essencefilter/reserve_routes.go) | 记录观测与决策，将操作意图映射到 Pipeline 节点，更新下一跳和回访参数。 |

一次常规回调的调用链如下。排查跳转时要同时看 JSON 和 `routeReserve`，后者会通过 `OverrideNext` 改写静态出口。

```text
Pipeline → CustomAction.Run → applyReserve
    → RunState.evaluateReserve → reserve.State.Apply(Event) → Decision
    → routeReserve → OverridePipeline / OverrideNext → Pipeline
```

### 节点、回调与事件对照

下表前两列省略共同前缀 `EssenceReserve`。例如 `GridAdvance` 对应 `EssenceReserveGridAdvance`，其识别结果由 `EssenceReserveAdvanceAction` 送入状态机。

| Pipeline 节点 | Go 回调 | 事件 | 正常出口 |
| --- | --- | --- | --- |
| `NextCombination`、`NextEmptyCombination` | `StepAction` | `next_group` | 准备筛选，或在所有组处理后结束。 |
| `FilterConfirm` | `StepAction` | `filter_confirmed` | 核对当前槽位，配置下一槽位或读取结果数。 |
| `CheckFilterCount` | `CountAction` | `count` | 非空时先保存筛选，空组跳过盘点。 |
| `ReadCount`、`AtTop` | `StepAction` | `begin_scan` | 下发扫描轮次和组内总数，开始读格。 |
| `BelowTop` | `StepAction` | `below_top` | 在剩余回滑次数内继续回顶。 |
| `GridAdvance` | `AdvanceAction` | `grid_observed` | 打开详情、跳过、翻页或结束扫描。 |
| `DecisionLocked`、`DecisionDiscarded`、`Decision` | `DecisionAction` | `detail_observed` | 继续读格、请求标记或重新定位。 |
| `StageEnd` | `StepAction` | `scan_end` | 盘点结束时调用 `Select`，安排待操作项或完成本组。 |
| `ConfirmLocked`、`ConfirmDiscarded` | `StepAction` | `mark_confirmed` | 更新统计，等缩略图检查结束后再跳转。 |

`EssenceReserveStepAction` 通过 [reserveSteps](../../../../agent/go-service/essencefilter/reserve_actions.go) 转发 8 个节点的固定事件。三个槽位共用 `EssenceReserveFilterConfirm`，回调从 C++ 的 `Custom` 结果读取 `slot` 和 `selection`。只有 `slot` 对应首个未确认槽位且 `selection` 为 `target` 时才接受确认。

## 筛选组合与数量核对

1. `EssenceReserveMain` 关闭残留弹窗、切到基质页，必要时通过 `[JumpBack]SceneEnterMenuValuables` 进入贵重品库。`EssenceReserveValidateSort` 检查品质降序，失败进入 `EssenceReserveWrongSort`。
2. `EssenceReserveInitAction` 加载词条池，读取每种词条组合保留数量 `keep_count` 和起始组合编号 `start_group`。留空均按 1 处理。保留数量为正整数，最多 9 位有效数字。起始编号从 1 开始，包含指定组。
3. [reserve_order.go](../../../../agent/go-service/essencefilter/reserve_order.go) 按界面顺序排列词条 ID。`NewWithCount` 生成 5 × 12 × 14 = 840 个组合。能力值每组切换，属性每 5 组切换，系列技能每 60 组切换。[进度模块](../../../../agent/go-service/essencefilter/reserve_progress.go) 从本次起点计数，例如从 815 开始显示 0/26，日志仍使用全局组号 815。
4. 从库存进入新组合时，`EssenceReserveNextCombination` 核对基质页。Go 处理 `PrepareGroup` 并配置首个待处理槽位，随后直达 `EssenceReserveOpenFilter`。该节点再次核对页面、识别筛选按钮，点击后等待弹窗稳定。
5. 本次首组重置筛选，即使指定了起始组也一样。第一槽先尝试 `EssenceReserveFilterSelect`。后续组只处理变化的槽位，第一槽先尝试 `EssenceReserveFilterClear`。两种情况都在首槽核验未命中时才滚回顶部重新核验。第二、三槽需要更换时先滚动。
6. 每次确认后，Go 处理 `Continue`。[reserve_filter.go](../../../../agent/go-service/essencefilter/reserve_filter.go) 根据 `FilterConfirmed` 找到首个未确认槽位，重新设置旧词条、目标词条、节点启用状态和下一跳。`EssenceReserveFilterScroll` 的终点按槽位依次为 `(1097, 200)`、`(1097, 338)`、`(1097, 510)`。
7. 三个槽位全部确认后，`EssenceReserveCheckFilterCount` 读取筛选结果数。中间空组经 `EssenceReserveNextEmptyCombination` 在弹窗内继续。末组为空则关闭弹窗。非空组保存后进入 `EssenceReserveReadCount`，该节点发送 `begin_scan`，沿用已确认的数量。

### 筛选弹窗的同帧核验

Go 从[简中界面词条表](../../../../assets/locales/interface/zh_cn.json)的 `option.AutoEssenceSkill.s{槽位}_{ID}` 读取 31 个完整名称。词条池中的“力量”在筛选页显示为“力量提升”。这些文本与简中类别标题配套，客户端切换显示语言不会改变 OCR 目标。缺失或同槽重名会使初始化失败。

`__EssenceReserveFilterHeadingOCR` 的 `expected` 按能力值、属性、系列技能排列。同屏可能有两个标题，C++ 按槽位取出其中一个表达式，只在本次识别中覆盖 `expected`，要求目标标题完整匹配且只出现一次。

每次核验由 [FilterSelection.cpp](../../../../agent/cpp-algo/source/EssenceReserve/FilterSelection.cpp) 中的 `EssenceReserveFilterSelectionRecognition` 完成。它在一张截图上检查弹窗和唯一类别标题，根据标题位置及该类的行数计算 ROI。在此范围内调用 `__EssenceReserveFilterOptionOCR`，用 Go 传入的 `expected` 匹配完整词条。通用 OCR 节点保留“进发”到“迸发”的纠错。目标必须唯一，且所在类别须完整可见。

| 节点后缀 | `selection` | 必须满足的条件 | Pipeline 操作 |
| --- | --- | --- | --- |
| `FilterClear` | `previous` | 唯一勾选位于上一组的词条所在行和列 | 点击旧词条并等待画面稳定。首组跳过。 |
| `FilterSelect` | `empty` | 检查勾选模板成功，结果为零，且能定位新词条 | 点击新词条并等待画面稳定。 |
| `FilterConfirm` | `target` | 唯一勾选位于新词条所在行和列 | 通过 `EssenceReserveStepAction` 上报槽位。 |

C++ 不保留组合状态，也不点击。识别失败不能证明类别已清空。若卡在 `FilterSelect`，先检查类别是否被裁切、目标是否唯一、旧勾选是否消失。若卡在 `EssenceReserveCheckFilterCount`，应单独检查 Pipeline 的 `__EssenceReserveCheckFilterCountOCR` 和 Go 的 `parseReserveCount`，包括空组的数字 0。

## 从一格截图到一次决策

### 扫描与详情

`EssenceReserveGridAdvance` 调用 `EssenceReserveGridAdvanceRecognition`。C++ 的 `Scanner::advance` 从队列取格，换页时通过 [InventoryLayout](../../../../agent/cpp-algo/source/EssenceGridScan/InventoryLayout.cpp) 定位格子，再由 [GridTracker](../../../../agent/cpp-algo/source/GridTracker/GridTracker.cpp) 识别重叠区域，避免重复计数。单屏最多 9 列 × 5 行。能放在单屏的组合，首次占用格数与筛选数量不符时不接受该帧。

两个任务共用 [InventoryCell.cpp](../../../../agent/cpp-algo/source/EssenceGridScan/InventoryCell.cpp) 的品质、标记和角标识别。原筛选任务保留自己的跳过条件和仓库报告提前结束规则。去重任务单独保存扫描进度，逐格报告装备状态。两者的装备模板、搜索范围和阈值有差异，修改时要分别回归。详见 [网格组件文档](../components/recogrid-engine.md)。

| 观测 | Go 的判断与下一步 |
| --- | --- |
| `scan_epoch`、`cols`、`cumulative_grid` | 拒绝过期轮次、列数变化、累计数量回退或超出总数。 |
| `selected_row`、`selected_col` 均为 -1 | `reached_end` 为假时进入 `EssenceReserveGridSwipeNext`，为真时进入 `EssenceReserveStageEnd`。 |
| `selected_quality`、`selected_equipped` | 紫色或已装备项计数后继续。未装备的金色项交给 `EssenceReserveGridClickPending` 通过 `EssenceReserveGridPendingRecognition` 复核并打开详情。 |
| `remaining_eligible` | 只统计当前格之后、本页队列内的未装备金色基质。字段缺失与数值 0 含义不同，未知时不提前操作。 |

`EssenceReserveCheckItemSlot1` 到 `EssenceReserveCheckItemSlot3Level` 交替读取名称和等级，复用 [actions.go](../../../../agent/go-service/essencefilter/actions.go) 中的 `EssenceFilterCheckItemAction` 和 `EssenceFilterCheckItemLevelAction`。`itemOCRDetail` 从组合识别的结果里提取 OCR 子结果。[ResolveOCR](../../../../agent/go-service/essencefilter/matchapi/resolve.go) 按词条池排列技能 ID 和等级，缺项或重复词条池不能构成有效详情。

每个 `And` 先检查页面，第一槽还要确认未装备。`box_index` 为 1，取第二项的 OCR 结果。三个词条名和前两个等级引用 [CheckItem.json](../../../../assets/resource/pipeline/EssenceFilter/CheckItem.json) 中的识别定义。`reserveDetailOverride` 仅在去重任务初始化时把这五项的阈值从 0.3 调到 0.5。第三槽等级保留独立的 `y=330` 和 0.5，原筛选仍用 `y=329` 和 0.3。两项任务各自控制动作、跳转与失败出口。

`EssenceReserveDecisionLocked`、`EssenceReserveDecisionDiscarded` 和 `EssenceReserveDecision` 分别上报 `lock`、`discard`、`none`。选中边框可能遮挡缩略图，因此打开详情后以右侧按钮组合为准。`State.visit` 核对三个技能 ID 与当前组合完全一致，再处理等级。

### 评分与提前操作

`score` 将三个词条各自的累计强化材料消耗相加。例如 `121` 表示等级 1、2、1，得分 30。`221` 得 60 分，低于 `131` 的 90 分。等级越界时停止。

| 词条 | 1 级 | 2 级 | 3 级 | 4 级 | 5 级 | 6 级 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 能力值、属性（各自计分） | 0 | 30 | 90 | 210 | 460 | 910 |
| 系列技能 | 0 | 120 | 420 | — | — | — |

- **提前弃置**。仅限单屏且剩余候选数已知。对尚未标为弃置的 `111`，如果后续候选数与此前已读强化项数之和至少为 N，`canDiscardEarly` 允许提前弃置。
- **提前锁定**。仅限单屏且剩余候选数已知。`canLockEarly` 先为所有未读候选预留名额，再扣除已读且排名更高的候选。仍有空位才锁定当前项。已弃置的副本仍参与排名。
- **最终选择**。盘点结束时，筛选数量、累计跟踪格数与已见位置数必须相等。`Select` 按得分降序保留至多 N 颗，同分优先已锁定项，再按行列顺序。单屏零分项例外，优先保留靠后的合格副本，即使前面的 `111` 已锁定。

以 N 为 2 的单屏为例。若只有两颗无标记的合格项 `121` 和 `131`，第一颗即使排在第二名也能保留，两颗都可以当场锁定，共打开两次详情。若有四颗合格的 `111`，则保留最后两颗。可对照 [keep_count_test.go](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go) 中的 `TestEarlyLockAvoidsRevisits` 和 `TestKeepCount111ReservesLastEligibleCopies`。

### 六颗基质为什么访问八次

假设单屏六颗均未装备、金色且无标记，N 为 2。表中位置从 1 开始，访问指打开详情。

| 位置 | 等级 | 得分 | 后续合格数 | 盘点时的处理 |
| --- | --- | ---: | ---: | --- |
| 1 | `121` | 30 | 5 | 后续仍可能有两颗更好，暂不锁定。 |
| 2 | `111` | 0 | 4 | 后续四颗可填满两个名额，提前弃置。 |
| 3 | `131` | 90 | 3 | 后续仍可能有两颗更好，暂不锁定。 |
| 4–6 | `111` | 0 | 2、1、0 | 已读到两颗强化项，三颗都提前弃置并逐次确认。 |

`Plan.Keep` 按分数列出 3、1。`Plan.changes` 跳过已弃置的四颗，按盘点顺序回访 1、3 并锁定，所以共访问 6 + 2 = 8 次。若只差一次锁定，则为 7 次。再次运行且标记不变时只需 6 次。对应 [TestKeepCountSixItemsEightVisits](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go)。

## 执行计划与回访复核

只有单屏可在 `inventory` 阶段就地提前操作。多屏即使到达最后一格，也要等 `ScanEnd` 核对整组后再修改标记。盘点完成后，`Plan.changes` 先排需要锁定的保留项，再排需要弃置的多余项。队首目标决定当前阶段是 `lock` 还是 `cleanup`。`nextMark` 在生成计划和每次确认后调用，队列为空时才结束非空组。

| 情况 | 执行路径 |
| --- | --- |
| 单屏回访 | `reserveScanOverride` 传入行、列和 `scan_epoch`。`Scanner::revisit` 重新读格，`observeRevisit` 比较数量、列数、位置、装备、品质和缩略图标记。通过后只允许打开详情。 |
| 布局或详情变化 | `revisit_grid_changed` 或 `revisit_detail_changed` 使旧坐标失效。保留计划和已确认操作，递增轮次，重新定位。同组内等级或标记改变可以触发重扫，技能 ID 不属于当前组合则直接报错。 |
| 多屏或回访失效 | 未滑动时原地重扫。已滑动时经 `EssenceReserveReturnToTop` 检查顶部，最多按此前滑动次数回滑。按品质、装备、标记、技能 ID 和等级组成的 `fingerprint` 查找队首项。相同副本按数量核对，坐标不参与匹配。 |
| 成员变化或目标丢失 | 观察到的副本数超过 `ExpectedItems`，或完整重扫仍找不到目标时停止。不会重新排名来替换丢失的目标。 |

### 点击后如何确认

1. `EssenceReserveClickLock` 或 `EssenceReserveClickDiscard` 同时校验未装备详情、待操作格和按钮。复用 [LockDiscard.json](../../../../assets/resource/pipeline/EssenceFilter/LockDiscard.json) 的按钮识别，去重任务保留自己的点击与确认出口。筛选弹窗后仍可能看见按钮，因此单个模板命中不足以允许操作。
2. `EssenceReserveConfirmLocked` 或 `EssenceReserveConfirmDiscarded` 核对两个互斥按钮，发送 `mark_confirmed`。`State.confirm` 只接受预期标记，更新副本计数和统计。一次点击可能同时清除相反标记。
3. `EssenceReserveAwaitThumb` 通过 `EssenceGridPendingThumbRecognition` 等待原格缩略图更新。`EssenceReserveThumbResultAction` 记录结果。若仍需复用当前页面，超时会终止任务。若下一步已安排重扫或结束本组，记录超时后沿原计划继续。
4. `EssenceReserveRescan` 是确认后的分发节点。`reserveRoute` 将下一跳写在这里，让缩略图检查先使用旧轮次的待操作格。出口可能是继续盘点、回访、重扫、回顶或下一组合。

### 完成与中止

`nextGroup` 在切换组合时增加 `CompletedGroups`。只有产生保留项的组才计入 `CoveredGroups`，空组和全被排除的组也能正常完成。`finishReserve` 核对 `CompletedGroups == TotalGroups()` 后汇总锁定与弃置标记的增减。

`State.Apply` 返回错误时，`applyReserve` 调用 `reserveFailure` 并停止分发操作。`EssenceReserveWrongSort` 和 `EssenceReserveFail` 由 `EssenceReserveFailAction` 处理。若运行在正常收尾前中断，任务事件回调会为仍在记录的运行写入 `interrupted`。

## 从日志追查误弃

[任务事件回调](../../../../agent/go-service/essencefilter/state.go) 在导航前调用 `startReserve`，由 [reserve_log.go](../../../../agent/go-service/essencefilter/reserve_log.go) 写入运行记录。[record.go](../../../../agent/go-service/essencefilter/reservelog/record.go) 定义 `debug/go-service.log` 中的 `reserve` 字段。格式版本 `schema_version` 与决策版本 `rule_version` 分开维护。排查前保留包含 Debug 事件的完整日志。

1. 用 `run_id` 和全局 `group` 找到该组，按 `seq` 查看事件。规则输入在 `event=step` 的 `observation.kind` 中，界面操作结果在 `event=feedback` 的 `feedback` 中。排查筛选时，用 `filter_confirmed` 的 `observation.slot` 定位槽位，回查此前的滚动、清空和选择记录。排查盘点时，先确定 `epoch` 和 `phase`，避免把重排前后的相同坐标当作同一颗基质。
2. 从 `ensure_discarded` 的 `detail_observed` 事件核对 `raw_skills`、`raw_levels` 和归一化后的 `observation.item`。用前一条对应的 `grid_observed` 核对格子和装备状态。
3. 查 `decision.basis` 中的 `score` 和 `keep_count`。提前弃置看 `remaining_eligible`，单屏再看 `upgraded`。计划内弃置看 `cutoff` 和盘点结束时的 `winners`。同分时还要核对锁定状态和位置。
4. 从 `EssenceReserveClickDiscard` 的 `action_sent` 找到 `mark_confirmed`，再查 `thumbnail_updated` 或 `thumbnail_wait_expired`。只有点击记录时，尚不能证明标记已生效。

### 离线回放与验证

在 `agent/go-service` 目录执行。第一条命令用当前规则生成临时日志，验证普通文件和 ZIP 回放。第二条命令用于排查实际运行，请替换组号和 ZIP 路径。

```shell
go test -mod=readonly -count=1 -run TestReplayPlainAndZip ./cmd/essence-reserve-replay
go run -mod=readonly ./cmd/essence-reserve-replay --latest failed --group 7 export.zip
go test -mod=readonly ./essencefilter/... ./cmd/essence-reserve-replay/...
```

[replay.go](../../../../agent/go-service/cmd/essence-reserve-replay/replay.go) 在 `ready` 事件核对 `rule_version`。只有与 `reserve.RuleVersion` 一致时才调用 `reserve.NewWithCount` 创建状态，随后由 `State.Apply` 按观测逐步重算。回放工具核对动作、回访坐标、决策依据、保留项和统计。仅原因文本变化时报告差异并继续。回放不会重新识别截图，无法单独排除 OCR 误读。

| 修改范围 | 优先验证 |
| --- | --- |
| 评分与提前标记 | [select_test.go](../../../../agent/go-service/essencefilter/reserve/select_test.go) 检查分值、同分、排除项和提前操作与最终计划的一致性。 |
| 回访与恢复 | [keep_count_test.go](../../../../agent/go-service/essencefilter/reserve/keep_count_test.go) 覆盖访问次数、跨页副本和部分确认后重排。 |
| 格子与模板 | [GridRegression.cpp](../../../../agent/cpp-algo/tests/RecoGrid/GridRegression.cpp) 对照原任务，覆盖单屏 1–45 格和跨屏 63 格。构建方式见[网格组件文档](../components/recogrid-engine.md)。 |
| 界面与跳转 | [reserve_filter_test.go](../../../../agent/go-service/essencefilter/reserve_filter_test.go) 检查换槽参数和路由。[节点用例](../../../../tests/EssenceReserve/) 覆盖排序、筛选、库存和标记。实机另查弹窗遮挡、翻页和确认时序。 |
