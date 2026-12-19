# 开发手册 - OutpostTrading 据点交易

`OutpostTrading` 按用户配置的地区/据点自动完成据点交易。任务遵循「Pipeline 管流程，Go 管算法」：Pipeline（`assets/resource/pipeline/OutpostTrading*.json`）负责界面识别与点击；Go Service（`agent/go-service/outposttrading/`）负责选品策略、保留规则、干员规划与缓存。  
该文档更新于 2026 年 12 月 19 日。

## 要点速览

- **入口**：`assets/tasks/OutpostTrading.json` 的 `SellProduct` 任务 → Pipeline 入口 `OutpostTradingSchedule`（按星期门控）。task 名与全部 option 名是 MXU 配置 `config/mxu-MaaEnd.json` 的持久化键，刻意保留旧名 `SellProduct*`，只有目录/文件/节点名改为 `OutpostTrading`。
- **职责边界**：Go 侧只有两个业务包——`goods/`（货品选品、保留、缺货、优先表）与 `operator/`（干员识别、派驻规划、缓存），两者互不依赖；顶层 `runtime.go` 组合两者输出据点计划提示。
- **生成产物不要手改**：`assets/data/OutpostTrading/selection_data.json`、`assets/tasks/OutpostTrading.json`、`pipeline/OutpostTrading/{OperatorSession.json, Loop.json, {地区}/}`。一律改 `tools/pipeline-generate/OutpostTrading/` 下的模型/模板/投影后重新生成；通用售卖及 ADB 坐标覆盖手工维护。
- **状态分两类**：缺货集合、已尝试、已满足保留量都是**任务级会话状态**，不落盘，下次任务初始化时清空；唯一落盘的是 `debug/record/OutpostTradingCache.json`（按掩码 UID 隔离的干员快照 + 据点发展值状态）。

## 流程总览

```text
OutpostTradingSchedule ──命中星期──> OutpostTradingMain
  └─ OutpostTradingEnterRegionalDevelopment   SceneManager 进地区建设
  └─ OutpostTradingCaptureUid                 捕获掩码 UID（隔离账号缓存）
  └─ OutpostTradingPrepareSession             SubTask 顺序执行 5 段初始化（先重置后配置）：
  │    ├─ InitializeReserveSession → RegisterReserveRule1..6   重置并注册保留规则（空槽位 no-op）
  │    ├─ InitializeOperatorSession → RegisterLocation × 6     重置干员会话并注册启用据点
  │    ├─ ConfigurePrioritySession                             优先售卖总开关/严格模式
  │    ├─ ConfigureSelectionStrategy                           选品策略（稀有度/单价/库存）
  │    └─ ConfigureMinimumPrice                                最低售卖单价（对所有策略生效）
  └─ OutpostTradingLoop                       按新地区优先遍历：武陵 → 四号谷地 → OutpostTradingTaskEnd

每个地区（OutpostTrading{Region} → OutpostTrading{Region}Sell）
  ├─ SceneManager 先进本地区，再进本地区据点管理（两段 SubTask）
  ├─ {Region}InitializePrioritySession → RegisterPriorityItem1..6   切换本地区优先表
  ├─ {Region}PrepareOperatorCache → ScanOperatorList     无快照时完整扫描干员列表
  └─ [JumpBack] 按固定顺序逐个执行本地区据点 → 回到 OutpostTradingLoop

每个据点（OutpostTrading{LocationId}Sell）
  ├─ 绑定 CurrentLocation（指向入口节点的 attach.location）
  ├─ 识别据点发展值是否已满 → ReportLocationPlan（输出本据点售卖计划）
  ├─ OutpostTradingSellStart
  │    ├─ SubTask：PrepareSellingOperatorLiaison   售前：切换或沿用售卖干员，无候选则直接返回地区循环
  │    ├─ OutpostTradingSellLoop                 派驻成功或关闭自动派驻时进入售卖循环（见下）
  │    └─ OutpostTradingSellEnd
  │         └─ SubTask：RestoreProductionOperatorLiaison   售后：按全局方案派驻生产干员
  └─ 返回地区节点继续下一个据点

OutpostTradingSellLoop（不限次数，每轮先查调度券）
  ├─ InsufficientStockBills     调度券不足 → 提示 → OutpostTradingSellEnd（进售后）
  ├─ CurrentGoodsReady    当前货品符合当前选品规则 → adopt 沿用 → OutpostTradingBeforeFirstTrade
  └─ OutpostTradingChangeGoods    点「更换货品」→ ResetGoodsSelection → ChangeGoodsRelay
       ├─ SelectPriorityItem → SelectNewGoodConfirm → CommitPriorityItem
       │    → OutpostTradingBeforeFirstTrade：再查调度券 → 提示需选货则重换一次 → 库存为 0 则记缺货
       │      → ApplyReserve 应用保留规则 → BetterSliding → 交易
       │      → 成交后 OutpostTradingCloseTradeResult → OutpostTradingBeforeNextTrade 复查剩余库存：
       │        0～999 则 OutpostTradingLowStockAfterTrade → MarkOutOfStock 记缺货，
       │        否则继续 ApplyReserve → BetterSliding 卖同一货品
       └─ PriorityItemsExhausted → CloseGoodsAfterExhausted → SellEnd
```

各据点入口通过 `OutpostTradingCurrentLocation` 锚点指向自身，`attach.location` 保存地点标识。通用干员选择、货品以及售卖计划节点只从当前任务的锚点和节点附加信息读取地点，不接受显式地点覆盖。全量干员扫描使用 `usage: "all"`，与当前据点无关；仅注册据点时显式传入地点。需要当前据点的操作在缺失锚点时返回失败，不猜测地点。

整任务级终止：据点管理未解锁时 SceneManager 进不去，任务终止；超出据点可兑换调度券上限的弹窗由 `OutpostTradingStopOnSupportStockBillLimitExceeded` 直接 StopTask，不自动确认。

> [!IMPORTANT]
>
> `InitializeReserveSession` 必须排在三个 `Configure*` 之前：其 `reset` 会连带重置整个优先售卖会话（总开关、严格模式、选品策略、最低单价），顺序颠倒会吞掉配置。`InitializeOperatorSession` 与货品会话完全独立，位置可自由调整。

## 自动售卖规则（Go `goods/`）

### 选品策略（任务选项三选一）

| 策略 | 排序 | 备注 |
| ------------------ | ------------------------------------- | ------------------------------------ |
| 稀有度优先（默认） | 稀有度降序 → 单价降序 → 来源稳定序 | 允许选底部只露名称、库存未知的货品 |
| 单价优先 | 单价降序 → 稀有度降序 → 稳定序 | 同上 |
| 库存优先 | 仓储数量降序 → 单价 → 稀有度 → 稳定序 | 要求库存已识别 |

最低售卖单价（任务选项 `SellProductStockMinimumUnitPrice`，默认 10）对**所有**策略生效：单价低于门槛的货品不会被选择，运行时计划里单独列为「低于最低单价排除」。优先货品是用户明确指定的，不受这条限制。

### 选品识别（`OutpostTradingPriorityItem` 自定义识别器）

- 只扫第一页，不为读第二页低等级商品滑动列表。
- 用详情图标模板锚定完整格子再 OCR 商品名；格子的名称/库存/点击相对区域由 Win32、ADB 两套 Pipeline 以 `stock_*_offset` 传入，Go 不硬编码平台坐标。
- 名称数 < 图标数视为 OCR 漏识 → 保持画面重新识别，不做选择；底部半截格子记录为「库存未知」。
- 先排除：零库存、已尝试、已缺货、永不售卖、已达保留量。
- 选中只记为「待提交」，确认返回售卖界面后 `commit` 才标记已尝试——点击失败或单帧 OCR 波动不会跳过高优先级货品。
- 候选全部不可用时，连续两次稳定识别到相同集合 → `PriorityItemsExhausted`，关闭列表结束本据点售卖。空 OCR 结果不算「无剩余货品」。

### 当前货品沿用（`OutpostTradingCurrentGoods` 自定义识别器）

- 据点主界面的货品槽位用 IconRecognition `single_roi` 识别当前选中的货品，候选只含本据点可售物品；Win32、ADB 两套 Pipeline 分别通过 `roi` 传入 `[1177,450,54,54]` 与 `[1151,393,66,66]`，Go 不硬编码平台坐标。
- 稀有度和单价策略会复用正式选品规则，只有当前货品恰好是应用优先槽位、已尝试/缺货状态和保留规则后的下一候选时才沿用；否则落回「更换货品」流程扫描列表。
- 优先槽位先于库存策略生效，因此库存策略也可沿用排除已尝试、缺货和保留规则后第一个可用的优先货品；当前货品不是该优先候选，或已无可用优先货品时，必须打开列表重新读取实时仓储数量，不能沿用普通候选。
- 命中后由 `adopt` 操作把识别 detail 中的 `item_id` 登记为据点当前物品，状态效果与换货 `commit` 一致（记录已尝试、更新保留规则选中项），后续售卖、保留规则与缺货标记流程不区分货品来源。

### 优先售卖（默认关闭的总开关，与地区售卖开关解耦）

- 展开「仅售卖优先货品」+ 每地区独立开关和 6 个槽位（只列本地区可售物品）。
- 进入地区时切换该地区优先表；槽位 1→6 依次尝试；同一物品重复配置只保留最靠前槽位。
- 严格模式（仅售卖优先货品）只对**同时开启地区优先配置**的地区生效：这些地区只卖明确配置的物品，其余地区仍按所选策略正常售卖；已开启但无适用物品的地区在稳定确认两次空候选后正常结束。

### 保留规则（6 个独立槽位）

- 两种模式：保留指定数量 / 永不售卖（内部为数量 `-1`）；数量 `0` 等价于不保留；同一物品重复配置时后面的槽位覆盖前面的。
- 活动物品按活动额度整批卖出，保留规则对其无效，因此槽位选项只列非活动物品；优先售卖选项不受影响。
- 「保留指定数量」用 BetterSliding `ReverseTarget` 只卖超出部分；单次交易达到保留量、或库存本就不高于保留量，都会 `satisfy` 标记本次任务已满足，后续据点选品直接跳过。
- 「永不售卖」在选品识别阶段排除，不切货品、不记缺货。

### 缺货

首次选中或沿用（`OutpostTradingBeforeFirstTrade`）时通过 `OutpostTradingCheckZeroStockText` **仅将库存为 0 的货品判为缺货**；库存为 1～999 的货品仍可首次成交，避免跳过本来库存就少的货品。

当前货品在本据点成交后且仍需继续售卖时，`OutpostTradingBeforeNextTrade` 通过 `OutpostTradingCheckLowStockText` 将剩余库存 0～999 判为不足，以免反复处理交易后立即生产的少量同类货品。两种缺货分支均通过 `OutpostTradingMarkOutOfStock` 将据点当前物品（最后一次 `commit` / `adopt`）的 `item_id` 写入任务级缺货集合，后续据点选品跳过；不落盘，下次任务初始化时清空。已达到保留数量的货品仍优先按保留规则处理，不标记为缺货。

## 自动选择干员规则（Go `operator/`）

售前（切售卖干员）与售后（恢复生产派驻）共用同一闭环：**检查当前干员 → 打开列表 → 逐页扫描 → 按完整快照重规划**。

售前入口 `OutpostTradingPrepareSellingOperatorLiaison` 和售后入口 `OutpostTradingRestoreProductionOperatorLiaison` 共用 `Operator.json` 中的派驻节点。入口调用 `OutpostTradingOperatorSession` 的 `begin`，把当前阶段（`target` / `restore`）写入会话。派驻识别和后续动作从会话读取阶段，不再传入 `usage`。取消抢占后通过锚点 `OutpostTradingOperatorLiaisonEntry` 回到当前阶段的入口；`complete` 或 `skip` 会清除阶段。

`OutpostTradingReportLocationPlan` 在每个据点将锚点 `OutpostTradingAfterSellingOperator` 重设为 `OutpostTradingSellLoop`。售前子任务结束后，`OutpostTradingSellStart` 按这个锚点继续。无候选时，`OutpostTradingOperatorSkipDone` 确认已返回据点后将锚点改为没有后续节点的 `OutpostTradingInOutpost`，因此不会进入售卖循环。售后入口由 `OutpostTradingSellEnd` 调用，子任务返回后直接结束本据点。

### 售卖干员分档

1. 发展值 + 交易收益双加成；
2. 仅发展值加成；
3. 仅交易收益加成；
4. 同档按游戏列表稳定序（命中该据点特性 `features` 的条数降序 → charId 数字降序，与稀有度无关）。

据点发展值已满时发展值词条失效，只按交易收益分档。「完美候选」= 当前据点最高售卖档 ∩ 该据点恢复候选；账号有完美候选时只从中规划（即使被其他已启用据点占用也不降级绕开），没有才回退最高售卖档。当前派驻已在可用最高档时直接沿用，不打开列表。

### 售后恢复分配

同一干员不能同时占多个据点，按顺序择优：可恢复据点数最多 → 沿用售前售卖干员的据点最多 → 最终派驻仍属最高加成档的据点最多 → 候选 `Priority` 总和更小。已确认的 `location → operator` 立即锁定，后续据点不得复用；新地区先完成先锁定。

### 派驻冲突

候选已在其他据点时弹确认框：来源据点本次已启用 → 确认调走；未启用或无法可靠识别 → 取消，并把该干员加入任务级临时排除集合后重新规划（下次任务初始化时重置）。

### 失败策略

列表扫描失败、或规划出候选但刷新重试一次后仍选不到 → 停止任务（避免带错干员交易）；规划阶段就没有可用候选（售前或售后都一样）→ 关闭列表、记录跳过，完成当前据点后继续下一个据点。失败处理只看原因，不看阶段。

### 干员缓存（`debug/record/OutpostTradingCache.json`）

- 按 CaptureUID 的掩码标识分账号隔离，未捕获时为 `unknown`；键不做二次规范化，避免碰撞串号。
- `operators` 是 `updated_at` + `ids` 的完整列表快照（字段缺失 = 尚未扫描；空数组 = 扫完但没有相关干员）；`locations` 保存各据点发展值是否已满。两者都用 `selection_data.json` 的稳定 ID，不存中文名，与客户端语言无关。
- 无快照 → 先完整扫描再开始售卖；「强制刷新干员缓存」→ 本次任务首次进地区时重扫一次，后续地区复用。据点内局部滚动扫描不覆盖快照。
- 售前识别到已知干员却不在快照 → 快照失效并完整重扫一次（一次任务最多触发一次）。
- 进据点时重新识别发展值并写回缓存；状态变化会让未完成据点立即重新规划，已完成的售后派驻保持锁定。
- 缓存无格式版本、不迁移旧格式；JSON 损坏或顶层结构不兼容时整份视为不存在，单账号分区异常只失效该账号。

## 运行期提示

- 复用干员快照时输出该账号 `updated_at` 的本地时间。
- 进据点后输出：售卖/售后干员目标、货品计划（静态策略列出顺序、库存策略提示扫描后决定）、缺货/已达保留量/永不售卖/低于最低单价的排除项与适用保留规则。
- 之后输出干员沿用/切换结果、交易完成、缺货、保留达成、冲突重规划、扫描失败等动态状态。
- 文本均跟随客户端语言：Pipeline `focus` 用 interface i18n，Go 输出用 go-service i18n。

## 生成器与维护

生成器位于 `tools/pipeline-generate/OutpostTrading/`。据点数据由 zmdmap 发布，用 `pnpm fetch:zmdmap`（即 `uv run zmdmap fetch`）更新；数据流与生成器各文件的分工见[生成器 README](../../../../tools/pipeline-generate/OutpostTrading/README.md)。

| 维护入口 | 生成产物 |
| ------------------------------- | --------------------------------------------------------------- |
| `pipeline-template.jsonc` | `pipeline/OutpostTrading/{Region}/{Location}.json`（地点专用入口） |
| `sell-template.jsonc` | `pipeline/OutpostTrading/{Region}/OutpostTrading{Region}.json` |
| `loop-template.jsonc` | `pipeline/OutpostTrading/Loop.json` |
| `session-template.jsonc` | `pipeline/OutpostTrading/OperatorSession.json` |
| `task-template.jsonc` | `assets/tasks/OutpostTrading.json` |
| `sync-locales.mjs` | 五语言据点/干员/物品 locale 键 |
| `selection-data.mjs` | `assets/data/OutpostTrading/selection_data.json` |

手工维护（生成器不碰）：

- `pipeline/OutpostTrading.json`：任务入口与初始化链；
- `OutpostTrading/SellCore.json`、`OutpostShared.json`：通用售卖循环（含货品处理与选货界面操作）和据点界面识别（ADB 的坐标差异在 `resource_adb` 共用文件中覆盖）；
- `OutpostTrading/Operator.json`：干员相关的全部手写节点——会话初始化与缓存扫描、售前售后共用的派驻流程（阶段由入口的 `begin` 操作写入会话）、辅助分支与联络干员界面识别；
- `OutpostTrading/ReserveSession.json`：保留规则会话（`ConfigurePrioritySession` 也在此）；
- `agent/go-service/outposttrading/` 全部 Go 代码：`goods/`（货品，含 `strategy/` 三个纯策略实现）、`operator/`（干员）、`internal/selectiondata/`（共享部署数据加载校验）、`internal/ocrmatch/`（共享 OCR 严格匹配）、`internal/location/`（从任务锚点解析当前据点）、`runtime.go`（`OutpostTradingLocationPlan` 组合提示）、`register.go`（聚合注册）。

```shell
# 同步 zmdmap 精简游戏数据并完整重新生成
pnpm generate:OutpostTrading

# 只同步 zmdmap 精简游戏数据
pnpm fetch:zmdmap

# 只用已生成的数据重新渲染
node tools/pipeline-generate/OutpostTrading/sync-locales.mjs
node tools/pipeline-generate/OutpostTrading/selection-data.mjs
node tools/pipeline-generate/run-all.mjs OutpostTrading
```

维护注意：

- 新增货品通常只需同步 zmdmap 精简游戏数据；`sync-locales.mjs` 自动补齐五语言 `item.*` 键（中文名相同的复用旧键）。活动物品临时排除集中在 `selection-data.mjs`，原始数据移除后应清理并重新生成。
- 新增据点后检查生成的地区 `next`、SceneManager 入口及当前据点锚点。
- 新增地区时先在基础资源包的 `OutpostTrading/` 下手动创建地区子目录再运行生成（生成器只创建 `outputDir`）；共用 ADB 坐标无需按地点复制。
- 保留规则的物品 case 通过 `attach` 提供 `item_id`，数量 input 通过 `custom_action_param.quantity` 提供整数值。

提交前检查：

```shell
git diff --check
```

改动包含 `tests/**` 时本地跑 `pnpm test`，若同时改了 `assets/**` 或 `tools/schema/**`，一并跑 `pnpm check`；其余情况不必在本地跑这两条命令，提 PR 后跟进相应 CI 即可，详见[编码规范](../coding-standards.md#提交前检查)。
