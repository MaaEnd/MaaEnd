# 开发手册 - 信用点商店维护文档

本文说明 `CreditShopping` 的文件分布与执行流程。  
购买条件不是几个独立开关，而是从 `Item/` 串到 `Flow/` 的整条筛选链，维护时需按链路理解。  
该文档更新于 2026 年 12 月 7 日。

## 文件路径

```text
CreditShopping/
├── Flow/                  # 主购物流程
│   ├── Entry.json         # 页签检测 + 进入扫描循环
│   ├── Scan.json          # 货架扫描门控（触发购买决策循环）
│   ├── BuyAction.json     # 三档购买 / 买不起提示 / 强制购买 / 余额不足改直购 / 次数用尽
│   ├── BuyItem.json       # 购买确认 / 保留阈值检查
│   └── Special.json       # 刷新时无法购买 / 刷新商品
├── Credit/                # 信用点管理
│   ├── Reserve.json       # 保留阈值检测 + 当前信用点 OCR
│   ├── AutoGetCredits.json# 自动补信用（买不起时播报并跳基建）
│   └── ClaimCredit.json   # 领取待收取信用（含 IMS A3 累加）
├── Item/                  # 货架商品识别（识别链）
│   ├── Priority1Items.json# 购买物品选项1：IconRecognition item_ids
│   ├── Priority2Items.json# 购买物品选项2：IconRecognition item_ids
│   ├── Priority3Items.json# 购买物品选项3：IconRecognition item_ids
│   ├── AnyItems.json      # 任意可买物品：全 catalog IconRecognition
│   └── ShelfChecks.json   # 买得起 / 折扣（相对物品框偏移）
├── GoToShop.json           # 导航到商店并切到信用交易所页签
└── Reflash.json            # 刷新按钮 / 花费 / 次数用尽 / 无法刷新
```

其他关联文件：

| 路径 | 作用 |
| --------------------------------------------------------- | -------------------------------------- |
| `assets/interface.json` | 任务挂载（`other_menu` 组；另被 `DailyFull` / `QuickDaily` 预设引用） |
| `assets/tasks/CreditShopping.json` | 任务入口、三档购买、保留阈值、刷新选项 |
| `assets/resource/pipeline/DijiangRewards/Entry.json`（`NeedCredit`）、`ReceptionRoom.json` | 信用不足时回基建补信用 |
| `assets/locales/interface/*.json` | 任务、选项与 focus 文案 |

## 执行流程

1. 进入信用交易所页签；若不在商店则先导航（`GoToShop.json`），再[领取待收取信用](#领取信用)（`Credit/ClaimCredit.json`）。
2. 勾选商品由[各档物品节点的 `attach`](#物品勾选)直接覆盖 `item_ids`，扫描前不再需要额外的初始化步骤。
3. 每轮扫描当前货架，按固定优先级依次判断（`Flow/Scan.json` → `Flow/BuyAction.json`）：
    - 某档目标商品[买不起](#买不起提示)：该档开了「自动获取信用点」且本轮还没补过 → 播报「正在前往帝江号获取信用点」并跳基建；补过之后、或没开这个开关 → 播报「信用点不足，无法购买目标物品」。
    - 是否命中[购买物品选项 1 / 2 / 3](#三档购买优先级) → 直接确认购买。
    - 当前信用是否[低于保留阈值](#保留信用点阈值) → 结束任务。
    - 刷新次数是否已用尽、[刷新前余额检查](#强制策略与刷新)是否命中。
    - 按[强制策略](#强制策略与刷新)购买任意可买品 / 刷新货架 / 直接结束。
4. 点击确认后进入奖励界面：IMS A3 累加培养道具并播报，再关闭回到列表继续扫描。强制购买会在确认前按「持有 − 价格」检查保留阈值。

> 扫描循环的 `next` 顺序即业务优先级；改行为时要看整条链，不要只改单个识别器。

## 特殊处理

### 领取信用

实现位于 `Credit/ClaimCredit.json`。进入信用交易所后先尝试领取待收取信用；没有可领项则直接进入扫描，不阻塞主流程。

### 物品勾选

1. 用户在三档 checkbox 里勾选商品，每个 case 的 `pipeline_override` 往对应档位的 `CreditShoppingPriority{N}Item` 节点写一条 `attach`（`IconRecognition.item_ids.<item_id>: true`）。
2. `IconRecognition` 在识别时读取**调用节点**的 `attach`，把 `IconRecognition.item_ids.*` 覆盖为该档的 `item_ids` 数组，因此勾选即生效，不需要额外的 CustomAction 或启动时 `OverridePipeline`。
3. `attach` 是字典合并（dict merge），多个 case 的键会累积；某档一个都没勾时不会覆盖该档节点，节点保留 Pipeline 默认 `item_ids`（`Priority1` 默认 `item_gold`）。
4. `<item_id>` 必须与 `assets/data/IconRecognition/recognition_items.json` 的顶层键一致；写错时该档每次识别都会失败并在日志里报 `unknown item_id`，但任务本身不会中止，表现为该档一直买不到东西。
5. 三档都设了 `min_count: 1`，界面上每档至少要勾 1 件；`item_ids` 的数组顺序取决于 `attach` 的合并顺序，不影响识别（节点用 `order_by: natural`，按货架位置排序）。

### 商品识别链

实现位于 `Item/` 与 `Item/ShelfChecks.json`，识别分两层：

1. **物品**：`IconRecognition`（`grid_type: credit_trade`）在 `roi` 内识别整排卡片，返回每格的 `cell_box` / `row` / `column` / `item_id`。`CreditShoppingPriority{N}Item` 只认该档 `item_ids`，`CreditShoppingShelfAnyItem` 认全 catalog，两者都取 `index: 0`（货架自然顺序的第一个命中）。
2. **判定**：`ShelfChecks.json` 以物品框为基准偏移，依次给出
    - 买得起 `*CanAfford` / 买不起 `*CanNotAfford`（价格文字颜色）
    - 折扣 `*Discount`（OCR 角标）

售罄卡（卡片变暗 + 「售罄」）不会被 IconRecognition 命中，所以 Pipeline 不再单独判断未售罄。

`CreditShoppingBuyPriority{N}` 是 And 链：物品 → 买得起 → 折扣 → 保留阈值门控。点击取折扣节点的识别框（`box_index: 2`），再按 `target_offset: [-45, 58, 0, 0]` 偏移到物品图标区，所以**折扣节点的识别框必须落在物品格上**——「任意」档换成恒真的颜色匹配时，必须把 `roi` 一起写进覆写（见[折扣选项](#折扣选项)）。**前层未命中则整条链失效**，排查时按 物品 → 买得起 → 折扣 顺序看。

控制器差异分开维护：ADB 的 IconRecognition ROI 在 `assets/resource_adb/pipeline/CreditShopping/IconRecognitionRoi.json`，云端颜色阈值在 `assets/resource_cloud/pipeline/CreditShopping/Item.json`。Pipeline 不写死 ROI，改区域时只改对应资源覆盖。

### 三档购买优先级

三档结构相同，默认策略不同（`CreditShopping.json`）：

| 档位 | 默认「无条件购买」 | 默认「自动获取信用点」 | 典型用途 |
| ---------- | ------------------ | ------------------ | ------------------------ |
| 购买物品选项1 | 开 | 开 | 信用快见底也值得买的刚需 |
| 购买物品选项2 | 关 | 关 | 需满足保留阈值才买 |
| 购买物品选项3 | 关 | 关 | 同上，更低优先级 |

每档可独立配置：勾选商品（每档至少 1 件）、最低折扣、是否跳过保留阈值、买不起时是否允许补信用。  
三档都未命中后，才由统一的保留阈值节点负责兜底退出。

### 买不起提示

买不起的播报都在 `CreditShoppingScanItem.next` 里按顺序尝试，分三种情况：

| 节点 | 触发条件 | 播报 |
| --- | --- | --- |
| `AutoGetCredits` | 该档开了自动补信用，且目标商品买不起 | 正在前往帝江号获取信用点 |
| `CreditShoppingCreditInsufficientNotice` | 同上，但 `AutoGetCredits` 的 `max_hit` 已用尽 | 信用点不足，无法购买目标物品 |
| `CreditShoppingPriority{N}UnaffordableNotice` | 该档没开自动补信用，且目标商品买不起 | 信用点不足，无法购买目标物品 |

`AutoGetCredits` 命中后先经 `CreditShoppingAutoGetCreditsNotice` 播报，再由 `GoToNeedCredit` 跳基建；回到商店仍买不起时 `AutoGetCredits` 已被 `max_hit: 1` 跳过，轮到 `CreditShoppingCreditInsufficientNotice` 打提示。所以一轮任务里只去一次基建，之后只提示。

档位提示节点（`Flow/BuyAction.json`）默认 `enabled: false`，由该档「自动获取信用点」的 `No` 分支打开——开着自动补信用时由 `CreditShoppingCreditInsufficientNotice` 负责，避免同一句播报出现两次。

判据是该档的 `Item` + `CanNotAfford` + `DiscountCannotAfford` 三条子识别同时命中，没达到该档折扣要求的商品不会触发提示。三个播报节点都是 `max_hit: 1`，一轮任务里每档最多一句。提示节点必须写成出现在 `CreditShoppingScanItem.next` 里的独立节点：只给 `CanNotAfford` 加 `focus` 不会生效，`And` / `Or` 的子识别由 `Recognizer` 直接执行，不经过节点回调。

### 保留信用点阈值

`CreditShoppingReserve` 改写保留阈值表达式（`Credit/Reserve.json`）。  
各档是否受阈值限制，由该档的「无条件购买」开关控制，而非扫描 `next` 顺序。  
想某档无视阈值时，改对应档位的「无条件购买」，不要把阈值判断插回购买链中间。

### 自动补信用

某档开启了「自动获取信用点」，且该档「买不起」链命中时，`AutoGetCredits`（`Credit/AutoGetCredits.json`）先经纯播报节点 `CreditShoppingAutoGetCreditsNotice` 播报「正在前往帝江号获取信用点」，再由 `GoToNeedCredit` 跳转到 `NeedCredit` 节点（`DijiangRewards/Entry.json`）：

1. 回基建会客室，按配置赠送线索或开启线索交流。
2. 逐条赠送次数由 `CreditShoppingClueSend` 控制（`0` = 不逐条赠送；开启「快速赠予重复线索」时仍会一键赠送）。
3. 可赠送的线索库存下限由 `CreditShoppingClueStockLimit` 控制（默认保留 2 个，即库存 ≥ 3 才送）。
4. 「快速赠予重复线索」由 `CreditShoppingQuickGiveDuplicateClues` 控制（默认关；开启后进入赠予界面优先一键赠送）。

播报与跳转拆成两个节点：`CreditShoppingAutoGetCreditsNotice` 只做 `DirectHit` + `DoNothing` 播报；`GoToNeedCredit` 只负责跳转，靠 `max_hit: 1` 限制一次，不要把 `focus` 挂回它。补完信用回到商店仍买不起时，由 `CreditShoppingCreditInsufficientNotice` 播报信用点不足。

三档各自独立开关；刷新费不足**不会**触发补信用（旧版 `RefreshGetCredits` 已移除）。

### 折扣选项

每档的折扣选项改写对应档位的折扣 OCR `expected`，或切到「任意」档。
数值档只改写 `expected`（如「-25%及以上」）；「任意」档**不再检查折扣角标**——未打折的商品也会被购买，与 `AutoStockStaple` 的「任意」语义一致。它写的是全色域 `ColorMatch`（`method: 4`、`lower: [0, 0, 0]`、`upper: [255, 255, 255]`），并且**必须在同一个覆写里写死 `roi` 与 `roi_offset`**：覆改写掉 `recognition` 类型时，MaaFramework 会按新类型重新解析识别参数，节点原有的 `roi` / `roi_offset`（含 `assets/resource_adb` 的控制器覆盖）不会被继承，缺省的 `roi` 会在整屏上匹配、识别框退化成整屏，`box_index: 2` 的偏移点击就变成在大框里随机取点。
折扣规则须同时覆盖买得起与买不起两侧（`*Discount` 与 `*DiscountCannotAfford` 一起改）。

### 强制策略与刷新

三档均未命中后的兜底，由 `CreditShoppingForce` 决定（`Flow/BuyAction.json` + `Flow/Special.json`）：

| 策略 | 行为 |
| ---------- | -------------------------------- |
| 退出 | 不买任意品、不刷新，直接结束 |
| 购买所有物品 | 购买任意买得起的商品（售罄卡不会被识别）；确认前用 `BuyItemBelowReserve` 按「持有 − 价格」检查保留阈值，不足则取消并停止 |
| 执行刷新 | 尝试刷新货架；可展开「刷新前检查余额」「直购前检查价格」 |

**刷新前检查余额**（刷新子选项，默认关）：判据是「当前信用 − 刷新花费 < 余额阈值」，由唯一的门节点 `CreditShoppingRefreshBalanceGate` 判定，阈值来自 `CreditShoppingRefreshBalanceThreshold`（默认 400）。命中后走哪条路线，由子选项「余额不足时改为购买任意物品」改写这个门节点的 `next` 决定：

- 关闭（默认）：`next` 直接指向 `CreditShoppingNothingToBuy`，结束任务；同时要求 `CreditShoppingRefreshReserveCreditGate` 读到刷新花费与当前信用，读不到就不刷新。
- 开启：`next` 指向 `CreditShoppingPrudentRefresh` 和 `RefreshItem`——`CreditShoppingPrudentRefresh` 只负责点架上任意可买品（含无折扣），买不到才继续刷新。

两条路线共用一个门节点和一个余额阈值；该阈值与「保留信用点」是两套独立条件，不要混用。

**直购前检查价格**（刷新子选项，默认开）：开启后，刷新用尽直购 / 余额不足改直购在确认前按「持有 − 价格」检查保留阈值，不足则取消并停止；关闭则先买，买完后再由「保留信用点」节点决定是否结束。

## 新增商品时需改的路径

1. `assets/tasks/CreditShopping.json` — 在对应档位 checkbox 增加 case，`icon` 指向 `resource/image/UI/Item/<item_id>.png`，`pipeline_override` 往该档 `CreditShoppingPriority<N>Item` 写一条 `attach`（`IconRecognition.item_ids.<item_id>: true`）
2. `assets/locales/interface/*.json` — `option.CreditShoppingItems.cases.*.label`

`attach` 里的 `<item_id>` 必须与 `icon` 文件名、`assets/data/IconRecognition/recognition_items.json` 的顶层键三者一致；该档勾选后即可购买，奖励播报与数量累加由 IMS A3（`ClaimCredit.json`）负责，不必再为弹窗单独加商品 OCR。
新增 case 后记得检查 `default_case` 是否也要纳入新商品。

## 维护要点

| 现象 | 优先查 |
| ---------------- | --------------------------------------------------------------- |
| 识别不到目标商品 | 该档物品节点的 `attach`（`IconRecognition.item_ids.*`）与 `IconRecognition` ROI |
| 买得起却不买 | 该档保留阈值 / 无条件购买开关 |
| 买不起不补信用 | 该档 AutoGetCredits 开关；买不起侧折扣与价格颜色阈值 |
| 买不起没有提示 / 重复提示 | 该档 `CreditShoppingPriority{N}UnaffordableNotice` 的 `enabled` 与 `max_hit` |
| 刷新行为异常 | `CreditShoppingForce`；`CreditShoppingRefreshBalanceGate`（含余额阈值） |
| 选项间行为不一致 | `CreditShopping.json` 的 `pipeline_override` 与扫描 `next` 顺序 |

维护时分四层定位：入口（`GoToShop.json`）→ 扫描决策（`Flow/`）→ 识别链（`Item/` + `ShelfChecks.json`）→ 参数装配（任务选项 `attach`）。
