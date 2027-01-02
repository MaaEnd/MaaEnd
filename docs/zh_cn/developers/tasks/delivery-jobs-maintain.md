# 开发手册 - DeliveryJobs 转交委托

`DeliveryJobs`（任务名「转交委托」）按用户配置的地区与仓储节点遍历全部仓储节点，完成送货委托的装箱、接取与转交，可选把货物交给 [AutoDelivery](../components/auto-delivery.md) 全自动送掉。  
该文档更新于 2027 年 1 月 2 日。

本任务的三条结构性约定：

1. **生成产物不要手改**：`pipeline/DeliveryJobs.json`、`pipeline/DeliveryJobs/{Region,Depot}/**`、`PriorityItems.json`、`assets/tasks/DeliveryJobs.json` 全部由 `tools/pipeline-generate/DeliveryJobs/` 生成。手写流程只在 `PackCargo.json`、`TransferJob.json`、`AutoDelivery.json` 三个文件里。
2. **anchor 是这套流程的骨架**：同一个共享节点会被多个仓储节点、多种处理方式复用，它不知道自己在为谁服务，「下一步去哪」几乎全靠 anchor 传递。改流程前先看 [anchor 一览](#anchor-一览)。
3. **回跳落点由发起遍历的地区循环声明**：`DeliveryJobsReturnToDepotNode` 表示「本次遍历所在地区的仓储节点落点」，与残留委托的归属地无关。

Go Service 只提供 `DeliveryJobsResolveOngoingDepotAction`（`agent/go-service/deliveryjobs/`），用于从任务详情解析残留任务归属哪个仓储节点。任务遵循「Pipeline 管流程，Go 管算法」。

## 要点速览

- **入口**：`assets/tasks/DeliveryJobs.json` 的 `DeliveryJobs` 任务 → Pipeline 入口 `DeliveryJobsMain`，分组 `regional_development`。任务名与全部 option 名是配置持久化键，改名会让用户已有配置失效。
- **两级配置**：先开关地区（四号谷地 / 武陵），再逐个仓储节点选处理方式（六选一）。处理方式决定该仓储节点走哪条流程。
- **遍历粒度是仓储节点**：地区循环的每个候选都带 `[JumpBack]`，子链跑完回到循环节点再试下一个候选。所以「处理完一个仓储节点自动继续下一个」是循环重入实现的，不需要每个仓储节点自己声明后继。
- **同一个仓储节点在一次任务里可能被访问两次**：「接取并转交」在仓储节点满 3 级时可当场快速转交；未满 3 级时先接取，再由地区循环下一轮的「查看任务」入口转交。该入口也会处理仓储节点里已有、尚未转交的普通委托（见[三条转交路径](#三条转交路径)）。

## 流程总览

图中节点标签里的 `设 X` / `用 X` 标出锚点：六边形 `{{}}` 声明 anchor，菱形 `{}` 读取 anchor（`next` 里写 `[Anchor]X`），虚线表示由 option 覆盖产生的连线。`{Depot}` / `{Region}` 指代当前仓储节点与地区的 MaaEnd 标识（如 `OriginiumSciencePark` / `ValleyIV`）。

### 图 1：入口、地区循环与两个仓储节点入口

```mermaid
flowchart TD
    Main(["DeliveryJobsMain"]) --> Loop(["DeliveryJobsLoop\n主循环，只支持从地区建设界面开始"])
    Main --> Menu["[JumpBack] SceneEnterMenuRegionalDevelopment\n回地区建设界面"]
    Loop --> Auto(["DeliveryJobsAuto\n首次进入：按当前所在地区选起始地区"])
    Loop --> RTask(["DeliveryJobs{Region}\nSubTask 进入本地区地区建设"])
    Loop --> Fin(["DeliveryJobsFinished"])
    Auto --> RAuto["DeliveryJobsAuto{Region}\nOr(InRegionalDevelopment{Region}, In{Region}LocalDepotNode)"]
    RAuto --> RTask
    RAuto --> Loop
    RTask --> RLoop(["DeliveryJobs{Region}Loop\nSubTask 进入本地区仓储节点场景\n设 DeliveryJobsGoToDepot / DeliveryJobsReturnToDepotNode / DeliveryJobsAfterAutoDelivery"])
    RLoop -->|"[JumpBack] × 本地区每个仓储节点"| EJob{{"DeliveryJobsEnter{Depot}DeliveryJob\n识别「查看任务」\n设 DeliveryJobsReturnToDepotNode = InLocalDepotNode"}}
    RLoop -->|"[JumpBack] × 本地区每个仓储节点"| ECargo{{"DeliveryJobsEnter{Depot}Cargo\n识别「查看报价」/「货物装箱」\n设 4 个 anchor"}}
    RLoop --> Next(["DeliveryJobsLoop\n下一个地区"])
    RLoop --> Menu
```

`In{Region}LocalDepotNode` 是「站在本地仓储节点界面」的判定，由 `And(InLocalDepotNode, DeliveryJobsCheckLocalDepotNode{Region}Text)` 组成。同一地区有多个仓储节点时（如武陵的武陵城与试验园区），后一个名称文本节点用 `Or` 覆盖本地区全部仓储节点，站在其中任何一个都算命中。

### 图 2：装箱 → 调度申请界面 → 按处理方式分派

```mermaid
flowchart TD
    ECargo{{"DeliveryJobsEnter{Depot}Cargo（详见图 1）"}} --> Pack["DeliveryJobsPackCargo\n等「货物装箱」或「调度申请」任一界面"]
    Pack --> PackGoods["DeliveryJobsInCargoPackGoods\n「货物装箱」界面"]
    Pack -->|"点入口后直接落在调度申请页（货箱已满）"| Bid
    PackGoods --> Sel["DeliveryJobsSelectTypeOfGoodsToPackNextStep\n选好装箱货物类型后点下一步"]
    Sel -->|默认| Fill["DeliveryJobsCargoFillToMax\n装满货物"]
    Sel -.->|"启用「填入指定货物」\nnext = [Anchor]DeliveryJobsSelectPriorityItems"| Prio["装箱货物优先级，见「装箱货物优先级」"]
    Fill --> FillNext["DeliveryJobsFillToMaxNextStep\n装满后点下一步"]
    Prio --> FillNext
    FillNext --> CargoBid["DeliveryJobsCargoBid\n货物竞价（可选中转界面）"]
    CargoBid --> Bid
    FillNext --> Bid{"DeliveryJobsInCargoRedistributionBid\n「调度申请」界面\n用 DeliveryJobsRedistributionBidAction"}
    Bid -->|识别到已有待运送货物| Ong["DeliveryJobsOngoingDelivery\n残留委托，见「残留送货任务」"]
    Bid -->|"[Anchor]DeliveryJobsRedistributionBidAction"| Mode{"本仓储节点的处理方式"}
    Mode -->|接取并转交| QD["DeliveryJobsDecideQuickTransfer\n等底部按钮稳定，看有没有白底「快速转交」"]
    Mode -->|全自动送货 / 仅接取委托| RB["DeliveryJobsRedistributionBidNextStep\n点确认接取任务"]
    Mode -->|按报价处理| Decide["DeliveryJobsDecide{Depot}Quote，见「按报价处理」"]
    Mode -->|仅装箱货物| Close["DeliveryJobsCloseRedistributionBid\n关闭调度申请界面 → InLocalDepotNode"]
    QD -->|"有白底「快速转交」（仓储节点满 3 级）"| QT["DeliveryJobsQuickTransfer\n点击快速转交"]
    QD -->|"没有（仓储节点未满 3 级，只有黄底「开始运送」）"| RB
    QT --> QTC["DeliveryJobsQuickTransferConfirm\n确认快速转交"]
    QTC --> QTR["DeliveryJobsQuickTransferReward\n关闭「获得奖励」界面"]
    QTR --> QTB["DeliveryJobsQuickTransferBackToLocalDepotNode\n点回「本地仓储节点」标签页"]
    QTB --> Local["InLocalDepotNode\n回本地仓储节点（不经过 GoToDepot）"]
    RB -->|"停在提示页"| Quick["DeliveryJobsDeliverQuickly / DeliveryJobsClickScreenToContinue\n点掉「尽快送达」等提示"]
    RB --> Back["DeliveryJobsBackToDepot\n等回到大世界（InWorld）"]
    Quick --> Back
    Back -->|"[Anchor]DeliveryJobsGoToDepot"| Land{"接取后去向（各方式不同）"}
    Land -->|接取并转交 / 仅接取委托| LandScene["本仓储节点场景\n「接取并转交」回退接取时在循环重入后由入口 A 转交；「仅接取委托」不转交"]
    Land -->|全自动送货| LandAuto["DeliveryJobsAutoDelivery{Depot}，见「全自动送货」"]
    Land -->|按报价处理| LandRT["DeliveryJobsReturnAndTransfer{Depot} / DeliveryJobsAutoDelivery{Depot} / 本仓储节点场景\n由报价分支决定，见「按报价处理」"]
```

## 仓储节点处理方式

每个仓储节点一个 `select`，默认「接取并转交」。六种方式通过覆盖该仓储节点的节点属性实现（`deliveryEnabled` / `cargoEnabled` 即 `DeliveryJobsEnter{Depot}DeliveryJob` / `DeliveryJobsEnter{Depot}Cargo` 的 `enabled`）：

| 处理方式 | 入口启用 | 装箱识别文本 | 调度申请界面动作 | 后续去向 |
| ------------------ | ---------------- | ------------------------ | -------------------------------------- | -------------------------------------------------- |
| 接取并转交 | 两者都启用 | 查看报价 / 货物装箱 | `DeliveryJobsDecideQuickTransfer`（有白底「快速转交」就快速转交，否则回退 `DeliveryJobsRedistributionBidNextStep`） | 快速转交经确认、关奖励后回本地仓储节点；回退接取时处理提示并回仓储节点，再由循环重入后的入口 A 转交 |
| 全自动送货 | 两者都启用 | 查看报价 / 货物装箱 | `DeliveryJobsRedistributionBidNextStep` | `DeliveryJobsAutoDelivery{Depot}` |
| 按报价处理 | 只启用货物入口 | 查看报价 / 货物装箱 | `DeliveryJobsDecide{Depot}Quote` | 由报价分支决定 |
| 仅接取委托 | 只启用货物入口 | 查看报价 / 货物装箱 | `DeliveryJobsRedistributionBidNextStep` | 回仓储节点，不转交 |
| 仅装箱货物 | 只启用货物入口 | 只有货物装箱 | `DeliveryJobsCloseRedistributionBid` | 关闭调度申请界面回仓储节点 |
| 不处理 | 两者都停用 | — | — | — |

几处容易误读的地方：

- **「接取并转交」的转交可能在装箱流程里就完成，也可能推迟到循环重入后。** 仓储节点满 3 级时，调度申请界面会并排给出白底「快速转交」与黄底「开始运送」，装箱流程经快速转交确认、关闭奖励、点回本地仓储节点，当场就把委托交出去（见[三条转交路径](#三条转交路径)路径 1）；未满 3 级时界面只有黄底「开始运送」，只能先接取，再等地区循环下一轮命中入口 A（识别「查看任务」）转交。
- **入口 A 也处理已有的普通委托。** 「接取并转交」下，仓储节点里已有、尚未转交的普通委托（例如上次运行留下的）会在命中入口 A 时由 `DeliveryJobsClickTransferJob` → `DeliveryJobsConfirmTaskTransfer` 转交。快速转交本身不消耗这个入口的 `max_hit` 名额。
- **「仅接取委托」和「仅装箱货物」靠停用入口 A 实现「不转交」**，不是靠流程判断；因此该仓储节点已有的送货任务在这两种方式下不会被转交；但两种方式都会进调度申请界面，手上若有抢来的委托，仍会按[残留送货任务](#残留送货任务)一律送掉。
- **「仅装箱货物」的装箱识别只认「货物装箱」**，不认「查看报价」：货箱已装满时入口显示「查看报价」，未装满时才显示「货物装箱」。
- **「不处理」不覆盖残留任务分派节点**，它走模板默认的 `DeliveryJobsSkipOngoingDelivery`（见[残留送货任务](#残留送货任务)）。
- **处理方式还决定残留委托的去向**：`deliveryEnabled` / `cargoEnabled` 只管入口开关，同一个 select 的残留委托动作另由生成器写进 `DeliveryJobsOngoingDeliveryFor{Depot}.next`（见[残留送货任务](#残留送货任务)）。

### 三条转交路径

同一个仓储节点里，「把箱子里的委托交出去」有三条独立路径，排查时不要只盯一条：

| # | 触发方式 | 经过的节点 | 何时走这条 |
| --- | ------------------------------ | ------------------------------------------------------------------------ | ------------------------------------------------ |
| 1 | 调度申请界面并排给出白底「快速转交」与黄底「开始运送」 | `DeliveryJobsDecideQuickTransfer` → `DeliveryJobsQuickTransfer` → `DeliveryJobsQuickTransferConfirm` → `DeliveryJobsQuickTransferReward` → `DeliveryJobsQuickTransferBackToLocalDepotNode` | 「接取并转交」（仓储节点处理方式或报价动作）且该仓储节点满 3 级：装箱流程里当场把委托交出去，不接取 |
| 2 | 循环重入后命中入口 A「查看任务」 | `DeliveryJobsClickTransferJob` → `DeliveryJobsConfirmTaskTransfer` | 「接取并转交」下入口 A 启用且该仓储节点还有 `max_hit` 名额时（「全自动送货」把入口 A 的 `next` 改接到送货） |
| 3 | 调度申请界面识别到已有待运送货物 | `DeliveryJobsOngoingDelivery` → `DeliveryJobsEnsureOngoingDeliveryMission` → `DeliveryJobsWaitOngoingMissionDetail`：**先判这条委托能不能转交**（详情里有「转交运送委托」= 普通接取的委托；没有 = 抢来的）。能转交才按它归属仓储节点的方式走 `DeliveryJobsOngoingDeliveryFor{Depot}`（「接取并转交」→ `DeliveryJobsTransferOngoingJob`；「全自动送货」与「按报价处理」→ `DeliveryJobsAutoDelivery{DepotId}`；其余方式 → `DeliveryJobsSkipOngoingDelivery`）；抢来的一律走 `DeliveryJobsTransferUnavailable` → `DeliveryJobsDeliverOngoingByAutoDelivery` 送掉 | 手里的委托还没有交出去，又进了这个仓储节点的装箱/调度申请流程时 |

> [!NOTE]
>
> **路径 1 只在仓储节点满 3 级时存在，未满 3 级自动回退接取。** 白底「快速转交」是 3 级仓储节点才解锁的按钮，未满 3 级时调度申请界面只有黄底「开始运送」。所以「接取并转交」先进 `DeliveryJobsDecideQuickTransfer`：它用 `And(YellowConfirmButtonType1, DeliveryJobsInCargoRedistributionBid)` 确认底部按钮行已经渲染（黄底「开始运送」任何等级都有，用它当「按钮行已就位」的信号），再对按钮行做 `pre_wait_freezes` 等画面稳定，稳定后先试 `DeliveryJobsQuickTransfer`（只认白底快速转交），命中就走路径 1，否则回退 `DeliveryJobsRedistributionBidNextStep` 按老流程接取。回退接取后由哪条路转交随配置不同：仓储节点处理方式是「接取并转交」时由地区循环下一轮命中入口 A 转交（路径 2）；「按报价处理」的报价动作是「接取并转交」时由 `DeliveryJobsReturnAndTransfer{Depot}` 进入 [`DeliveryJobsEnter{Depot}PriceDeliveryJob`](#deliveryjobsenterdepotpricedeliveryjob) 转交，不经过入口 A（该方式下入口 A 停用）。**不要在按钮渲染完成前就判「没有快速转交」**，那会把本该快速转交的委托误走接取。

### `DeliveryJobsEnter{Depot}PriceDeliveryJob`

它与 `DeliveryJobsEnter{Depot}DeliveryJob` 的识别、anchor、`next` 完全相同，两者都带 `max_hit: 1`。「按报价处理」下入口 A 为 `enabled: false`，本节点仍启用；该方式的报价动作选「接取并转交」且没有快速转交按钮时，先经 `DeliveryJobsRedistributionBidNextStep` 接取，处理提示并回到大世界，再由 `DeliveryJobsGoToDepot` 指向的 `DeliveryJobsReturnAndTransfer{Depot}` 调本节点转交。有快速转交按钮时当场转交，不经过本节点。

## 按报价处理

选择「按报价处理」后，该仓储节点会额外出现三个选项：

| 选项 | 类型 | 默认 | 作用 |
| ---------------------------------------- | ------ | -------------- | ------------------------------------------------------ |
| 报价处理阈值 | input | 按仓储节点，见[默认报价阈值](#默认报价阈值) | 与当前选中报价比较的整数值，校验 `^\d+$` |
| 达到或高于阈值时 | select | 接取并转交 | 报价 ≥ 阈值时执行哪个动作 |
| 低于阈值时 | select | 仅接取委托 | 报价 < 阈值时执行哪个动作 |

阈值与两侧动作的选项都是**每个仓储节点独立**的（`DeliveryJobsQuoteThreshold{DepotId}`、`DeliveryJobsAtLeastMinimumQuoteAction{DepotId}`、`DeliveryJobsBelowMinimumQuoteAction{DepotId}`），只在该仓储节点选「按报价处理」时才出现。

```mermaid
flowchart TD
    Bid{"调度申请界面\n[Anchor]RedistributionBidAction = DeliveryJobsDecide{Depot}Quote"} --> Decide["DeliveryJobsDecide{Depot}Quote\n按报价决定如何处理"]
    Decide --> AtLeast{{"DeliveryJobs{Depot}QuoteAtLeastMinimum\n报价 ≥ 阈值\n设 GoToDepot"}}
    Decide --> Below{{"DeliveryJobs{Depot}QuoteBelowMinimum\n报价 < 阈值\n设 GoToDepot"}}
    Decide --> Fail["DeliveryJobsBidPriceRecognitionFailed\n识别不到报价：停在报价页提示用户，不接取"]
    AtLeast --> QA{"报价动作\n（option 覆盖 next 与 GoToDepot）"}
    Below --> QA
    QA -->|接取并转交| QD["DeliveryJobsDecideQuickTransfer，见「三条转交路径」"]
    QA -->|全自动送货 / 仅接取委托| RB["DeliveryJobsRedistributionBidNextStep\n点确认接取任务"]
    QA -->|不处理| Close["DeliveryJobsCloseRedistributionBid → InLocalDepotNode"]
    QD -->|"有白底「快速转交」（仓储节点满 3 级）"| QT["DeliveryJobsQuickTransfer"]
    QD -->|没有| RB
    QT -->|确认、关闭奖励、点回本地仓储节点| Local["InLocalDepotNode"]
    RB --> Back["DeliveryJobsBackToDepot"]
    Back -->|"[Anchor]DeliveryJobsGoToDepot"| Land["ReturnAndTransfer{Depot} / AutoDelivery{Depot} / 本仓储节点场景"]
```

实现要点：

- 阈值以 `pipeline_type: string` 注入 `ExpressionRecognition.expression`，实际比较式是 `{DeliveryJobsSelectedBidPrice}>={阈值}` 与 `{DeliveryJobsSelectedBidPrice}<{阈值}`。**`pipeline_type` 必须保持 `string`**：设为 `int` 会尝试把整个表达式转成整数，最终得到 `null`。
- 两侧动作都是四选一，取值与仓储节点处理方式**不共用**：`接取并转交` / `全自动送货` / `仅接取委托` / `不处理`，没有「按报价处理」和「仅装箱货物」两种取值。
- **「怎么接取」由节点的 `next` 表达，「接取后去哪」只由 `DeliveryJobsGoToDepot` 表达。** 「全自动送货」「仅接取委托」两个动作共用 `DeliveryJobsRedistributionBidNextStep`，「接取并转交」多了前置的 `DeliveryJobsDecideQuickTransfer`（有白底「快速转交」就快速转交、不接取，没有才回退到同一个 `DeliveryJobsRedistributionBidNextStep`）；接取后的差别只在锚点取值：`DeliveryJobsReturnAndTransfer{Depot}`（回仓储节点并转交）、`DeliveryJobsAutoDelivery{Depot}`（交给全自动送货）或本仓储节点场景（只回去）。
- **有快速转交按钮时不接取任务，也不消耗 `DeliveryJobsEnter{Depot}PriceDeliveryJob` 的 `max_hit` 名额。** 没有按钮时才回退接取，经提示页和大世界后进入 `DeliveryJobsReturnAndTransfer{Depot}`；快速转交确认节点只进入奖励流程，不回退到接取后的链路。
- 这些覆盖由 option 直接改写 `DeliveryJobs{Depot}QuoteAtLeastMinimum` / `DeliveryJobs{Depot}QuoteBelowMinimum` 的 `next` 与 `anchor.DeliveryJobsGoToDepot`。「不处理」把 `next` 指向 `DeliveryJobsCloseRedistributionBid`，此时不经过 `DeliveryJobsBackToDepot`，`DeliveryJobsGoToDepot` 不参与。
- `pipeline_override` 对 `anchor` 对象和数组 `next` 都是**整体替换**，覆盖时必须给全该字段，不要只写想改的那一项。
- 报价 OCR 失败（`DeliveryJobsBidPriceRecognitionFailed`）直接 `StopTask` 并停在报价页，不猜、不自动接取。
- **残留委托不走报价判断**：`DeliveryJobsOngoingDeliveryFor{Depot}.next` 被覆盖为 `DeliveryJobsAutoDelivery{Depot}`（无归属终点的仓储节点为 `DeliveryJobsSkipOngoingDelivery`），理由与影响见[残留送货任务](#残留送货任务)。

### 默认报价阈值

基础报价由 zmdmap 的 `datasets/delivery_jobs.py` 读取 `DomainDepotLevelTable`、`DomainDepotPackValueTable`、`DomainDepotDeliverItemTypeTable` 与 `DomainDataTable` 计算：逐个仓储节点枚举每一级实际允许的货物类型与货箱大小组合，对各组合计算 `floor(maxLimit * priceFactor * domainDepotOfferPriceRatio)`，再取最大值。它不含买家随机倍率或转交后的尾款比例。

计算结果写入 `delivery_jobs.json` 的 `depots[id].max_base_quote`，为正整数。生成器的 `model.mjs` 在 `validateData()` 中逐个检查该字段必须是正安全整数，`buildDepot()` 再将其暴露为 `MaxBaseQuote`；缺失或非法时，在本次 locale 写入和 `prepare.mjs` 清理产物目录之前报错，不使用兜底价格。

生成器保留常见买家倍率 `1.1` 和界面截千单位 `1000`，通过 `defaultQuoteThreshold(depot) = floor(depot.MaxBaseQuote * 1.1 / 1000) * 1000` 得到默认阈值。Pipeline 的两条阈值表达式与任务选项的 `input.default` 继续共用这个函数，不再维护逐节点的手写价格表。

下表是游戏版本 `1.6.4+11262943-8` 的当前生成结果。该版本各节点的最大基础报价恰好对应 **4 级仓储节点、装满工业品的大型货箱**；计算不写死等级或组合，未来新增等级或仓储节点时按实际允许的组合自动重算。

| 仓储节点 | MaaEnd 标识 | 最大基础报价（调度券） | 默认阈值（调度券） |
| --- | --- | --- | --- |
| 源石研究园 | `OriginiumSciencePark` | 192000 | 211000 |
| 矿脉源区 | `OriginLodespring` | 312000 | 343000 |
| 供能高地 | `PowerPlateau` | 336000 | 369000 |
| 武陵城 | `WulingCity` | 129600 | 142000 |
| 试验园区 | `TestArea` | 172800 | 190000 |

常见买家倍率 `1.1` 的依据是[社区 Wiki 的 Depot Node 页面](https://endfield.wiki.gg/wiki/Depot_Node)，并非原始游戏表直接给出的买家倍率；该页面还列出罕见的 `1.5` 倍报价。`1.5` 倍罕见报价仍高于上述默认下限，无需以其为默认下限。

阈值比较的是**发货侧买家报价**；15.9 万是转交后的尾款显示，不参与发货侧阈值计算。

## 残留送货任务

在调度申请界面识别到「有待运送的货物，请先完成送货」时，`DeliveryJobsInCargoRedistributionBid` 的 `next` 会先命中 `DeliveryJobsOngoingDelivery`，进入残留任务处理，而不是执行本仓储节点的调度申请动作：

```mermaid
flowchart TD
    Bid{"DeliveryJobsInCargoRedistributionBid\n调度申请界面"} -->|识别到已有待运送货物| Ong["DeliveryJobsOngoingDelivery"]
    Ong --> Ensure["DeliveryJobsEnsureOngoingDeliveryMission\nSubTask AutoDeliveryEnsureDeliveryMissionSelected\n进任务界面并选中那条送货任务"]
    Ensure --> Wait["DeliveryJobsWaitOngoingMissionDetail\nAnd(AutoDeliveryInDeliveryMissionDetail)\n+ pre_wait_freezes 200ms\n等详情稳定后再判能不能转交"]
    Wait -->|"详情里有「转交运送委托」\n= 普通接取的委托"| Chk["DeliveryJobsCheckTransferJobAvailable"]
    Wait -->|"详情里没有转交按钮\n= 抢来的委托，一律送掉"| Unavail["DeliveryJobsTransferUnavailable → DeliverOngoingByAutoDelivery\n送不掉则停止任务"]
    Chk --> Resolve["DeliveryJobsResolveOngoingDepot\nAnd(AutoDeliveryInDeliveryMissionDetail, AutoDeliveryCheckAreaText)\nGo: DeliveryJobsResolveOngoingDepotAction"]
    Resolve -.->|"运行时把 next 覆盖为 DeliveryJobsOngoingDeliveryFor{DepotId}"| For["DeliveryJobsOngoingDeliveryFor{DepotId}\n只覆盖 next（处理方式），不声明回跳落点"]
    For -->|接取并转交| T["DeliveryJobsTransferOngoingJob → ClickTransferJob → ConfirmTaskTransfer → [Anchor]ReturnToDepotNode"]
    For -->|全自动送货 / 按报价处理| A["DeliveryJobsAutoDelivery{DepotId} → DeliverByAutoDelivery → [Anchor]AfterAutoDelivery"]
    For -->|其余三种| S["DeliveryJobsSkipOngoingDelivery → [Anchor]ReturnToDepotNode"]
```

`DeliveryJobsResolveOngoingDepotAction` 用任务详情「当前区域」的 OCR 文本匹配仓储节点，把 `next` 覆盖为对应的分派节点。分派依据是**残留任务归属仓储节点**的处理方式，与当前正在遍历哪个仓储节点无关——残留任务可能来自上一个仓储节点，也可能来自本次根本没遍历到的节点：

| 归属仓储节点的处理方式 | 去向 | 结果 |
| ------------------------------------------- | ---------------------------------- | ------------------------------------------ |
| 接取并转交 | `DeliveryJobsTransferOngoingJob`；界面上没有转交按钮时降级为 `DeliveryJobsDeliverOngoingByAutoDelivery` | 转交后回本地区仓储节点，继续地区循环；降级送货成功后回地区循环，送货失败则停止任务 |
| 全自动送货 / 按报价处理 | `DeliveryJobsAutoDelivery{DepotId}` | 送掉后回地区循环 |
| 仅接取委托 / 仅装箱货物 | `DeliveryJobsSkipOngoingDelivery` | 退出任务界面，回本地区仓储节点继续遍历 |
| 不处理 | 同上（不覆盖分派节点，走模板默认） | 同上 |

上表只对**能转交的委托**生效：抢来的委托在 `DeliveryJobsWaitOngoingMissionDetail` 就已经被分走（一律送掉），不会走到 `DeliveryJobsResolveOngoingDepot`，也不看任何仓储节点的配置。

> [!NOTE]
>
> **「按报价处理」的残留委托不做报价判断，直接交给全自动送货。** 已接取的委托已经没有报价可看，而跳过它会一直挡着调度申请界面，后续仓储节点连新委托都接不了；`delivery_destinations.json` 里没有归属终点的仓储节点无处可送，这种仓储节点才退回 `DeliveryJobsSkipOngoingDelivery`（当前五个仓储节点都有终点，该分支只在新增无终点仓储节点时生效）。自动送货失败仍由公共调用节点 `DeliveryJobsDeliverByAutoDelivery` 的 `on_error` 处理：默认停止任务，打开「送货失败后自动转交任务」则转交后继续。
>
> **抢来的委托一律送掉，不看仓储节点配置。** 抢委托（🏍️抢委托送货）拿到的送货任务，游戏不允许再转交：任务详情里没有「转交运送委托」，只有「开始追踪」。`DeliveryJobsWaitOngoingMissionDetail` 判出「没有按钮」后就走 `DeliveryJobsTransferUnavailable` → `DeliveryJobsDeliverOngoingByAutoDelivery` 把它送掉；送货失败即停止任务并输出「自动送货未能送达」。普通接取的委托不受这条影响（即使货物已经在手上也照样能转交），所以这不是「货在手上」的通用兜底，而是抢委托这条路特有的分支。这条规则与抢委托任务对身上已有委托的处理同源：`SeizeDeliveryJobsHandleOngoingJob` 的 `next` 同样是「有转交按钮就转交，没有就交给后处理选项」（它能撞上转交按钮，是因为它也可能在处理普通接取的委托）。
>
> **判断「能不能转交」之前必须先让页面稳定。** 转交按钮在不在，同时决定「按仓储节点配置处理」和「一律送掉」两个去向：页面还在渲染时先判，会把本该转交的委托当成抢来的直接送掉。所以 `DeliveryJobsEnsureOngoingDeliveryMission` 之后先过 `DeliveryJobsWaitOngoingMissionDetail`（`And(AutoDeliveryInDeliveryMissionDetail)` + 详情区域 `pre_wait_freezes 200ms`），稳定后才由 `DeliveryJobsCheckTransferJobAvailable` 判断——这与入口 A 边上那个门节点 `DeliveryJobsWait{Depot}DeliveryMissionDetail` 是同一个思路。

任务详情里的区域名与仓储节点名在五种语言下逐字一致（`model.mjs` 在生成期断言），Go 侧才能用区域 ID 直接拼出 `DeliveryJobsOngoingDeliveryFor{ID}` 这个节点名；仓储节点名取自 `global.region.{DepotId}`，与节点名后缀同源。

这条链路会改动正常流程，因此每一步都向用户输出 Focus 提示，说明原因与采取的行为；本任务的提示都以 🚚 开头，与其他模块的提示（如全自动送货阶段的 🚛）在运行日志里区分开：

| 节点 | 提示内容 | 文案来源 |
| ------------------------------------------ | ------------------------------------------------------ | ------------------------------------------ |
| `DeliveryJobsOngoingDelivery` | 🚚 检测到未完成的送货任务，将打开送货任务查看详情 | `task.DeliveryJobs.OngoingDeliveryDetected`（interface locale） |
| `DeliveryJobsResolveOngoingDepotAction`（Go） | 🚚 该送货任务属于〈仓储节点名〉 | `deliveryjobs.focus.ongoing_depot_resolved`（go-service locale） |
| 同上，解析失败 | 🚚 未能确定未完成的送货任务属于哪个仓储节点，详见运行日志 | `deliveryjobs.focus.ongoing_depot_unresolved`（go-service locale） |
| `DeliveryJobsSkipOngoingDelivery` | 🚚 该送货任务所属的仓储节点不处理它，已跳过并回到仓储节点继续遍历 | `task.DeliveryJobs.OngoingDeliverySkipped`（interface locale） |
| `DeliveryJobsDeliverByAutoDelivery`（动作失败） | 🚚 自动送货未能送达 | `task.DeliveryJobs.AutoDeliveryFailed`（interface locale） |
| `DeliveryJobsTransferOngoingJob` | 🚚 按该送货任务所属仓储节点的设置转交它 | `task.DeliveryJobs.OngoingDeliveryTransferred`（interface locale） |
| `DeliveryJobsTransferUnavailable` | 🚚 抢来的送货委托不能转交，准备自动送货 | `task.DeliveryJobs.OngoingDeliveryTransferUnavailable`（interface locale） |
| `DeliveryJobsDeliverOngoingByAutoDelivery`（动作失败） | 🚚 自动送货未能送达 | `task.DeliveryJobs.AutoDeliveryFailed`（interface locale） |

检测提示由 `DeliveryJobsOngoingDelivery` 认出提示文字时输出，归属提示由 Go 侧解析出区域后输出；两个出口各说明自己采取的动作，每条提示只讲这一步新增的信息。自动送货失败原因挂在公共调用节点的动作失败上，因此无论开关开还是关都会显示；开关只决定失败后是否继续转交。该开关只作用于 `DeliveryJobsDeliverByAutoDelivery`，降级路径 `DeliveryJobsDeliverOngoingByAutoDelivery` 不读它。

## 全自动送货

```mermaid
flowchart TD
    EJob{{"DeliveryJobsEnter{Depot}DeliveryJob\n该方式把 next 覆盖为\nDeliveryJobsWait{Depot}DeliveryMissionDetail"}} --> Wait["DeliveryJobsWait{Depot}DeliveryMissionDetail\nAnd(AutoDeliveryInDeliveryMissionDetail)\n+ pre_wait_freezes 200ms\n等任务详情界面稳定"]
    Wait --> AutoD
    GoTo{"[Anchor]DeliveryJobsGoToDepot\n= DeliveryJobsAutoDelivery{Depot}（装箱接取后的入口）"} --> AutoD
    AutoD{{"DeliveryJobsAutoDelivery{Depot}\n设 AfterAutoDelivery = 本地区循环\n设 ReturnToDepotNode = 本地区仓储节点场景"}} --> ByAuto["DeliveryJobsDeliverByAutoDelivery\nSubTask AutoDelivery（strict）\n失败时输出「自动送货未能送达」"]
    ByAuto -->|成功| Done{"[Anchor]DeliveryJobsAfterAutoDelivery\n回到本地区循环节点"}
    ByAuto -->|"失败：开关关闭（默认）"| Stop["停止整个任务"]
    ByAuto -->|"失败：开关开启（on_error）"| TOng["DeliveryJobsTransferOngoingJob → ClickTransferJob → ConfirmTaskTransfer → [Anchor]ReturnToDepotNode\n（点不到按钮时同样直接送掉，见「残留送货任务」）"]
```

「全自动送货」只在 `delivery_destinations.json` 中有归属终点的仓储节点上提供——没有终点的仓储节点无处可送，仓储节点处理方式与两侧报价动作都不给出这个选项。

- **入口 A 的边上多一个门节点 `DeliveryJobsWait{Depot}DeliveryMissionDetail`**：识别 `And(AutoDeliveryInDeliveryMissionDetail)`，等任务详情区域静止 200ms（等待区域与组件的 `AutoDeliveryInDeliveryMissionDetail` 相同），通过后进 `DeliveryJobsAutoDelivery{Depot}`。
- 进入 `DeliveryJobsAutoDelivery{Depot}` 的另外两个入口不经过这个门：装箱接取后的 `[Anchor]DeliveryJobsGoToDepot`，以及残留委托的 `DeliveryJobsOngoingDeliveryFor{DepotId}`。
- DeliveryJobs 不直接把 `AutoDelivery` 放进 `next`。各仓储节点的 `DeliveryJobsAutoDelivery{Depot}` 只负责声明回跳锚点（`DeliveryJobsAfterAutoDelivery`、`DeliveryJobsReturnToDepotNode`），再交给公共调用节点 `DeliveryJobsDeliverByAutoDelivery`；残留委托的降级送货（抢来的委托，或转交流程里点不到按钮）直接调 `DeliveryJobsDeliverOngoingByAutoDelivery`（见[残留送货任务](#残留送货任务)）。
- 两个公共调用节点都用 strict `SubTask` 包裹 `AutoDelivery`，组件内部任意环节失败都会浮现在自身动作上，`on_error` 只需在这一处配置：`DeliveryJobsDeliverByAutoDelivery` 的失败由「送货失败后自动转交任务」开关决定；`DeliveryJobsDeliverOngoingByAutoDelivery` 故意不配 `on_error`，失败即停止任务，避免与转交互相打转。当前处于取货还是送货阶段由组件根据任务详情自行判断，调用方无需为详情切换配置额外入口或 anchor。
- 「送货时优先使用滑索」开关通过 `AutoDeliveryNavigateDepot` / `AutoDeliveryNavigateDestination` 的 `attach.zip` 传给 AutoDelivery（Go 侧读的就是这两个节点的 `attach`）。它只允许导航在预计更快且滑索已供电、可正常上下索时使用滑索，不保证每条路线都会选择滑索。`routes.json` 中声明 `zipline_only` 的目标（如裴令容）例外：它们只能坐滑索送达，开关为关时 AutoDelivery 会直接输出提示并让动作失败，不会尝试步行（见 [AutoDelivery 组件维护](../components/auto-delivery.md)）。
- 「送货失败后自动转交任务」开关把 `DeliveryJobsDeliverByAutoDelivery.on_error` 设为 `DeliveryJobsTransferOngoingJob`。关闭（默认）时全自动送货失败即停止整个任务，只输出失败原因；开启时由转交节点接管，自动转交当前任务并继续地区循环。该功能仍处于测试阶段。开关只作用于 `DeliveryJobsDeliverByAutoDelivery`；转交不可用时的降级送货（`DeliveryJobsDeliverOngoingByAutoDelivery`）不读这个开关，送货失败即停止任务，因此开关开着也不会「转交 → 送货 → 转交」打转。

## 装箱货物优先级

启用「填入指定货物」后，`DeliveryJobsSelectTypeOfGoodsToPackNextStep` 的 `next` 从默认的「装满货物」改为 `[Anchor]DeliveryJobsSelectPriorityItems`，流程改走优先级查找。该选项按地区展开，每个地区可设 4 个优先级槽位（`WhatToFill{Region}Priority1..4`）。

```mermaid
flowchart TD
    Sel["DeliveryJobsSelectTypeOfGoodsToPackNextStep"] -.->|"启用「填入指定货物」"| Entry{"[Anchor]DeliveryJobsSelectPriorityItems\n= DeliveryJobsSelectPriorityItems{Region}"}
    Entry -->|"该地区启用了优先级"| Start{{"DeliveryJobsStartFill{Region}Priority{n}\n设 CurrentPriorityItem、NextPriority"}}
    Entry -->|"该地区未启用"| Max["DeliveryJobsCargoFillToMax\n用游戏默认的填充至满"]
    Start --> Reset["DeliveryJobsResetItemListLoop\n先把列表滚到顶部"]
    Reset --> Loop["DeliveryJobsSelectPriorityItemLoop\n用 [Anchor]CurrentPriorityItem 查找该物品"]
    Loop -->|找到| Item["DeliveryJobsSelectItemToFill{Region}Priority{n}\nIconRecognition:Item（grid_type=shipment）"]
    Item --> Fill["DeliveryJobsFillCorrespondingGoods\n单击进度条最右侧填到最大"]
    Loop -->|"逐屏向上滑到列表底部仍未找到"| Bottom["DeliveryJobsItemListAtBottom"]
    Fill -->|未认出装满| Recheck["DeliveryJobsRecheckCargoFilledAfterSettle"] -->|仍未装满| Next{"[Anchor]DeliveryJobsNextPriority"}
    Bottom --> Next
    Next -->|还有已配置槽位| Start
    Next -->|所有已配置槽位都不行| Err["DeliveryJobsConfiguredFillItemsInsufficient\n停在装箱界面并报错"]
```

- 每个槽位独立配置物品，取值是稳定 item ID，显示名复用 `iconRecognition.item.name.*`；默认优先级 1 为砂叶粉末，优先级 2 至 4 为「不指定」。
- 每个优先级槽位使用同一份地区物品列表，由生成器按地区各仓储节点 `fillable_items` 的交集算出；`DeliveryJobsSelectItemToFill*` 在 ADB 下有一套独立 roi（`resource_adb/pipeline/DeliveryJobs/PriorityItems.json`）。
- 所有已配置物品都装不满时 `DeliveryJobsConfiguredFillItemsInsufficient` 报错并停在装箱界面，不静默继续。
- 未启用该选项时走 `DeliveryJobsCargoFillToMax`，使用游戏默认的填充至满。

## anchor 一览

DeliveryJobs 的共享节点不知道自己在为哪个仓储节点服务，全靠 anchor 传递上下文。当前用到七个，全部声明点与读取点都在 Pipeline 内，唯一例外是 `DeliveryJobsSelectPriorityItems`（读者在 `assets/tasks/DeliveryJobs.json` 的 option 里）：

| anchor | 声明者 | 消费者 | 读取时所处界面 |
| ------------------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------ | -------------------------------------- |
| `DeliveryJobsReturnToDepotNode` | `DeliveryJobs{Region}Loop`、`DeliveryJobsEnter{Depot}DeliveryJob`、`DeliveryJobsEnter{Depot}PriceDeliveryJob`、`DeliveryJobsEnter{Depot}Cargo`、`DeliveryJobsAutoDelivery{Depot}` | `DeliveryJobsConfirmTaskTransfer`、`DeliveryJobsSkipOngoingDelivery` | 任务界面（转交确认弹窗 / 任务详情） |
| `DeliveryJobsGoToDepot` | `DeliveryJobs{Region}Loop`、`DeliveryJobsEnter{Depot}Cargo`、`DeliveryJobs{Depot}QuoteAtLeastMinimum/BelowMinimum` | `DeliveryJobsBackToDepot` | 大世界 |
| `DeliveryJobsSelectPriorityItems` | `DeliveryJobsEnter{Depot}Cargo` | `DeliveryJobsSelectTypeOfGoodsToPackNextStep`（在任务 option 里） | 货物装箱界面 |
| `DeliveryJobsRedistributionBidAction` | `DeliveryJobsEnter{Depot}Cargo` | `DeliveryJobsInCargoRedistributionBid` | 调度申请界面 |
| `DeliveryJobsCurrentPriorityItem` | `DeliveryJobsStartFill{Region}Priority{1..4}` | `DeliveryJobsSelectPriorityItemLoop` | 装箱物品列表 |
| `DeliveryJobsNextPriority` | `DeliveryJobsStartFill{Region}Priority{1..4}` | `DeliveryJobsRecheckCargoFilledAfterSettle`、`DeliveryJobsItemListAtBottom` | 装箱物品列表 |
| `DeliveryJobsAfterAutoDelivery` | `DeliveryJobs{Region}Loop`、`DeliveryJobsAutoDelivery{Depot}` | `DeliveryJobsDeliverByAutoDelivery`、`DeliveryJobsDeliverOngoingByAutoDelivery` | 送货结束后的界面 |

表中除 `DeliveryJobsReturnToDepotNode` 外的 anchor，读取方都是跨仓储节点或跨地区的共享节点，取值随声明方变化：`DeliveryJobsSelectPriorityItems` 取本地区的优先级入口，`DeliveryJobsRedistributionBidAction` 随仓储节点的处理方式变化，`DeliveryJobsGoToDepot` 随接取后的去向变化。`DeliveryJobsQuickTransfer*` 系列不使用 anchor，按界面顺序直接走到 `InLocalDepotNode`。

### `DeliveryJobsReturnToDepotNode`：本地区仓储节点的落点

转交确认后要回到哪里，取决于这次转交是在哪个界面发起的：仓储节点界面发起的转交仍在仓储节点界面结束；任务界面发起的转交会落在菜单列表，需要重新进仓储节点。`DeliveryJobsConfirmTaskTransfer` 不判断界面，只按这个锚点跳转。

规则是**回跳归发起遍历的那个地区循环，谁在遍历谁就声明它**：

| 声明者 | 值 | 场景 |
| ------------------------------------------ | ---------------- | ------------------------------------------------ |
| `DeliveryJobs{Region}Loop` | 本地区仓储节点场景 | 循环入口：供本轮迭代中未经过更具体声明者的流程使用 |
| `DeliveryJobsEnter{Depot}DeliveryJob` | `InLocalDepotNode` | 在仓储节点界面发起转交，转交后只需等界面加载 |
| `DeliveryJobsEnter{Depot}PriceDeliveryJob` | `InLocalDepotNode` | 同上（报价达标路径） |
| `DeliveryJobsEnter{Depot}Cargo` | 本地区仓储节点场景 | 从仓储节点界面进入装箱，遇到残留委托时转到任务界面处理；`DeliveryJobsSkipOngoingDelivery` 的落点由它给出 |
| `DeliveryJobsAutoDelivery{Depot}` | 本地区仓储节点场景 | 全自动送货失败后转交，需要从任务界面退出 |

消费者有两个，都是「离开任务界面后要回到仓储节点」：`DeliveryJobsConfirmTaskTransfer`（转交确认）与 `DeliveryJobsSkipOngoingDelivery`（跳过不处理的残留任务）。

> [!IMPORTANT]
>
> **落点由发起遍历的地区循环决定，不由残留任务的归属地决定。** `DeliveryJobsOngoingDeliveryFor{DepotId}` 的 id 来自 `DeliveryJobsResolveOngoingDepot` 的区域 OCR，可以指向别的地区，因此它只覆盖 `next`（处理方式），不声明落点。同理，`DeliveryJobsTransferOngoingJob`、`DeliveryJobsClickTransferJob`、`DeliveryJobsDeliverByAutoDelivery` 都排在声明者之后、消费者之前执行，也不声明。`DeliveryJobs{Region}Loop` 声明 `DeliveryJobsAfterAutoDelivery`（指回它自己），是为了让「残留委托不能转交 → 降级送货」在这条循环下任何位置发生时都能回到**发起遍历**的地区循环；`DeliveryJobsAutoDelivery{Depot}` 声明 `DeliveryJobsReturnToDepotNode`，是因为「送货失败后自动转交任务」的 `on_error` 直接接到转交流程，不经过 `DeliveryJobsOngoingDeliveryFor{DepotId}`。

排查同类问题的通用问法：**这个节点的落点是否取决于从哪个界面进入？** 如果是，落点就必须由发起方声明；写死或由共享节点兜底，都会在某个入口上失效。

## 选项配置一览

| 选项 | 类型 | 默认 | 作用 |
| ------------------------------------------------ | ------ | -------------- | ------------------------------------------------ |
| 四号谷地 / 武陵 | switch | 开 | 启停地区；关闭即 `enabled: false` 该地区节点 |
| `{仓储节点}` | select | 接取并转交 | 该仓储节点的处理方式（六选一） |
| 报价处理阈值 | input | 按仓储节点，见[默认报价阈值](#默认报价阈值) | 仅「按报价处理」时出现 |
| 达到或高于阈值时 / 低于阈值时 | select | 接取并转交 / 仅接取委托 | 仅「按报价处理」时出现 |
| 填入指定货物 | switch | 关 | 启用后展开每地区 4 个优先级槽位 |
| `{地区} · 优先级 1..4` | select | 砂叶粉末 / 不指定 | 仅启用「填入指定货物」时出现 |
| 送货时优先使用滑索 | switch | 关 | 传给 AutoDelivery 的 `attach.zip` |
| 送货失败后自动转交任务 | switch | 关 | 设置 `DeliveryJobsDeliverByAutoDelivery.on_error` |

旧版的全局「仅接取任务」「仅装箱货物」开关已被逐仓储节点选项取代，旧版的单货物配置也不会迁移到新的优先级配置；升级后需要重新选择各仓储节点的处理方式。

## 运行期提示与失败行为

- 报价识别失败：停在报价页并提示用户手动确认，不自动接取。
- 装箱物品不足：停在装箱界面并报错，提示调整优先级或补充库存。
- 全自动送货失败：由「送货失败后自动转交任务」决定停止任务还是转交后继续。
- 仓储节点未解锁：SceneManager 进不去对应场景，任务终止。

## 已知边界

- **「按报价处理」下，回退接取后经 `DeliveryJobsEnter{Depot}PriceDeliveryJob` 转交的路径，每个仓储节点每次运行最多命中一次。** 没有快速转交按钮（仓储节点未满 3 级）且报价动作选「接取并转交」时，`DeliveryJobsDecideQuickTransfer` 回退 `DeliveryJobsRedistributionBidNextStep` 接取，再经 `DeliveryJobsBackToDepot` → `DeliveryJobsReturnAndTransfer{Depot}` → `DeliveryJobsEnter{Depot}PriceDeliveryJob` 转交；最后这个入口带 `max_hit: 1`。有快速转交按钮时不经过该入口，也不消耗它的名额。未在该入口转交的已接委托，后续再次识别到「有待运送的货物」时按归属仓储节点的处理方式处理：「按报价处理」下交给 `DeliveryJobsAutoDelivery{Depot}` 送完；无归属终点的仓储节点仍走跳过。本条由节点配置推得，尚未实机确认。
- `DeliveryJobsCheck{Depot}Cargo.expected` 的识别文本只有一个来源：`constants.mjs` 的 `ALL_CARGO_EXPECTED`，由 depot 模板经数据注入成节点默认值；只有「仅装箱货物」用同文件的 `PACK_CARGO_EXPECTED` 覆盖，其余处理方式沿用节点默认。改文本只改 `constants.mjs` 并重新生成。
- 报价阈值默认值由 `delivery_jobs.json` 的 `depots[id].max_base_quote` 经 `model.mjs` 的 `MaxBaseQuote` 传给 `defaultQuoteThreshold(depot)`，Pipeline 的两条阈值表达式与任务选项的 `input.default` 共用其计算结果。报价字段缺失或不是正安全整数时，生成器在本次 locale 写入和产物目录清理之前报错；取值与依据见[默认报价阈值](#默认报价阈值)。

## 生成器与维护

生成、数据来源、新增地区或仓储节点的步骤，见 [`tools/pipeline-generate/DeliveryJobs/README.md`](../../../../tools/pipeline-generate/DeliveryJobs/README.md)。这里只列改流程时需要知道的手写文件：

| 文件 | 职责 |
| --------------------------------- | --------------------------------------------------------------------------------- |
| `DeliveryJobs/PackCargo.json` | 装箱、调度申请界面、报价动作、残留任务处理、回仓储节点 |
| `DeliveryJobs/TransferJob.json` | 等详情稳定 → 判断这条委托能不能转交（有转交按钮 = 普通接取的委托，按归属仓储节点配置继续；没有 = 抢来的，交给 `DeliveryJobsDeliverOngoingByAutoDelivery`）→ 点击转交 → 确认转交 → 按 `DeliveryJobsReturnToDepotNode` 跳转 |
| `DeliveryJobs/AutoDelivery.json` | `DeliveryJobsDeliverByAutoDelivery`（正常全自动送货，失败后由开关决定是否转交）与 `DeliveryJobsDeliverOngoingByAutoDelivery`（残留委托降级送货，失败即停止），全自动送货的两个调用点 |
| `DeliveryJobs.json` | 任务入口与主循环（生成，但流程结构变更需改 `core-template.jsonc`） |

数据版本未变时，可以跳过网络直接重新生成：

```bash
node tools/pipeline-generate/DeliveryJobs/sync-locales.mjs
node tools/pipeline-generate/DeliveryJobs/prepare.mjs
node tools/pipeline-generate/run-all.mjs DeliveryJobs
```

改动检查清单：

- 新增「离开任务界面后回仓储节点」的流程 → 先确认发起方声明了 `DeliveryJobsReturnToDepotNode`。
- 给共享节点加 anchor → 确认它在所有声明者之后、消费者之前都不会覆盖发起方的值。
- 改 anchor 取值或节点名 → 全仓库搜旧值，`assets/tasks/DeliveryJobs.json`、`tools/pipeline-generate/DeliveryJobs/README.md` 与测试里可能有硬编码。
- 改 option 的覆盖内容 → 覆盖 `anchor` / `next` 是整体替换，注意不要漏字段。
- 提交前默认只需格式化；改动包含 `tests/**` 时本地跑 `pnpm test`，若同时改了 `assets/**` 或 `tools/schema/**`，一并跑 `pnpm check`；其余情况不必在本地跑这两条命令，提 PR 后跟进相应 CI 即可，详见[编码规范](../coding-standards.md#提交前检查)。
