# 开发手册 - 基建任务维护文档

本文说明 `DijiangRewards` 的文件分布与执行流程。  
设计核心是「总控中枢分发 + 子阶段回跳」：各子阶段彼此独立，选项只改阶段入口或分支，不动主流程骨架。  
该文档更新于 2027 年 1 月 1 日。

## 文件路径

| 路径 | 作用 |
| -------------------------------------------------------------------- | --------------------------------------- |
| `assets/interface.json` | 任务挂载（`dijiang_ship` 组；另被 `DailyFull` / `QuickDaily` 预设引用） |
| `assets/tasks/DijiangRewards.json` | 任务入口、阶段开关、会客室与培养舱选项 |
| `assets/resource/pipeline/DijiangRewards/Entry.json` | 进入帝江号总控中枢 |
| `assets/resource/pipeline/DijiangRewards/MainFlow.json` | 总控中枢按顺序分发各子阶段 |
| `assets/resource/pipeline/DijiangRewards/FastCollect.json` | 总控中枢一键收取产物 / 线索 |
| `assets/resource/pipeline/DijiangRewards/RecoveryEmotion.json` | 好友助力恢复心情 |
| `assets/resource/pipeline/DijiangRewards/ReceptionRoom.json` | 会客室线索收集、交流、赠予 |
| `assets/resource/pipeline/DijiangRewards/Manufacturing.json` | 制造舱收菜、补货、助力 |
| `assets/resource/pipeline/DijiangRewards/GrowthChamber.json` | 培养舱领奖、再次种植、选材培养 |
| `assets/resource/pipeline/DijiangRewards/Entry.json` → `NeedCredit` | 供信用点商店联动的补信用入口，进入会客室流程 |
| `assets/resource/pipeline/DijiangRewards/Template/Location.json` | 各舱室界面定位 |
| `assets/resource/pipeline/DijiangRewards/Template/TextTemplate.json` | 按钮与状态 OCR 模板 |
| `assets/resource/pipeline/DijiangRewards/Template/Status.json` | 红点、数量、库存等辅助识别 |
| `agent/go-service/common/attachregex/action.go` | 根据节点 `attach` 动态生成 OCR 白名单 |
| `assets/locales/interface/*.json` | 任务、选项与 focus 文案 |

## 执行流程

1. 从任务入口进入帝江号总控中枢（`Entry.json`）。
2. 在总控中枢按固定顺序尝试各子阶段（`MainFlow.json`）；每完成一阶段即回到中枢，再继续下一项：
    - （可选）[一键收取](#一键收取)产物与线索
    - [恢复心情](#恢复心情)
    - [会客室](#会客室)
    - 制造舱：领取产出 → 补货 → 助力 → 退出
    - [培养舱](#培养舱选项)（选项覆盖最多）
3. 各阶段均不再命中后结束任务。

各阶段由任务级的阶段开关（`FastCollect`、`AssistSetting`、`ReceptionRoomStage`、`ManufacturingStage`、`GrowthChamberStage`）单独控制，默认全开，即默认走推荐全流程。`使用助力`、`会客室`、`培养舱` 下的子选项只在对应开关为开时展开并生效。

## 子阶段说明

### 一键收取

实现位于 `FastCollect.json`，在总控中枢直接点击「产物」「线索」快捷收取，无需进入对应舱室。  
由 `FastCollect` 开关控制，默认开启。可在 `FastCollect` 中分别选择 `FastCollectClue` 和 `FastCollectProduction` 对应线索和产物，默认全选，全部取消时跳过一键收取。

### 恢复心情

本阶段由 `使用助力` → `回复心情` 控制，关闭时把 `RecoveryEmotionMain` 置为 `enabled: false`。`RecoveryEmotionCabins` 默认全选五个舱室；全部取消时跳过本阶段。按游戏的心情升序列表，每页从左到右、从上到下检查 12 位干员的固定舱室标签。总控中枢、会客室、培养舱按对应颜色或完整名称识别；制造舱要求黄色和包含 I/II 的完整舱名，并优先判断 II。无安排卡片继续扫描下一位。

按可用助力点数选择一至两名。点击后，以当前舱名框的固定偏移识别右上角黄色选中标记，命中后继续选人或确认，未命中则继续下一位；遍历完当前页才翻页。滑动先在起点按住并启动拖动，再翻过两排干员，终点保持 1 秒。每次翻页前后比较右侧滑条顶部位置，偏移不超过 3 px 视为未移动；连续三次未移动时结束查找，偏移超过 3 px 则扫描新页并重新计数。确认已选干员后返回总控中枢；首名未找到时关闭助力窗口、返回中枢并提示未找到。

### 会客室

进入会客室后依次尝试：处理交流结束弹窗 → 收集线索 → 接收线索 → 放置/替换线索 →（可选）开始线索交流 → 退出。

开启赠送线索（`ClueSetting=Yes`）时，线索库存满会走[线索赠予](#线索赠予)分支，不是独立顶层阶段；`ClueSetting=No`（默认）时爆仓赠送和直接主动赠送两个入口都会关闭，不会进入赠送界面。  
是否主动「开始线索交流」由会客室阶段下的子选项 `AutoStartExchange` 控制，默认开启，与 `ClueSetting` 无关。

自定义赠送线索，默认关闭，允许用户选择哪些线索应进行赠送，未被选中的线索将会进行保留。赠送逻辑沿用 `ReceptionRoomSendCluesClickSend` 的逻辑。

接收好友赠送的线索由子选项 `ReceiveClues` 控制，默认开启，关闭时不打开接收线索面板（禁用入口节点 `ReceptionRoomReceiveClues`）。开启后由 `ReceiveCluesCount` 决定接收张数：默认 `All` 沿用原流程，用 `ReceptionRoomReceiveClickReceive` 点「全部接收」；选 `1`/`2`/`3` 时禁用该节点，改由 `ReceptionRoomReceiveCluesOne` 识别卡片上的线索名并点击该卡片，`max_hit` 等于所选张数，收满后退回 `ReceptionRoomReceiveExit`。该节点的 `roi` 覆盖整个卡片列表区，win32 与 ADB 共用一套。

### 制造舱

进入后依次：领取产出 → 补货 → 使用助力 → 退出。维护重点在按钮识别稳定性，选项覆盖较少。制造舱助理由 `使用助力` → `制造舱助力` 控制，关闭时禁用入口节点 `MFGCabinAssist`，整段助力流程不执行。

### 培养舱

默认行为：领取成熟奖励 → 普通选材培养 → 退出。「再次种植」默认关闭，须由选项显式开启。

详情页循环：领奖 →（可选）再次种植 →（可选）进入选材列表 → 找目标 → 确认培养或提取基核 → 回详情页继续。  
选材逻辑几乎全部由[培养舱选项](#培养舱选项)覆盖，是维护重点。

## 特殊处理

### 线索赠予

实现位于 `ReceptionRoom.json`。开启赠送线索且线索溢出时进入赠予流程：识别线索种类与库存数量 → 选出达到阈值的线索 → 结合好友缺失颜色或发送按钮完成赠予。`ClueSetting=No`（默认）时通过 `enabled: false` 禁用 `ReceptionRoomSendCluesEntry` 与 `ReceptionRoomSendCluesDirect`，并把 `ReceptionRoomSendCluesClueCollectionFullClose.next` 重定向为 `InReceptionRoom`，两条赠送路径都不会进入赠送界面，满库关闭侧栏后也能继续会客室流程。

| 配置 | 行为 |
| -------------------------------- | ------------------------------------------------------ |
| `ClueSetting=No`（默认） | 不赠送线索，也不进入赠送界面（爆仓赠送与直接主动赠送入口均禁用） |
| `ClueSetting=Yes` | 展开 `QuickGiveDuplicateClues`、`SendCluesDirect`、`ClueOverflowSend`、`ClueSend`、`ClueStockLimit`、`CustomSendClues` 自定义入口/次数/库存阈值；默认单次最多赠 3 次、每种线索库存 ≥ 3 才送（保留 2 个）、7 种线索全送 |
| `QuickGiveDuplicateClues=No`（默认） | 不点击游戏内「快速赠予重复线索」，按库存阈值逐条赠送 |
| `QuickGiveDuplicateClues=Yes` | 进入赠予界面后优先一键赠送重复线索 |

次数限制改赠予循环的 `max_hit`；库存阈值改数量 OCR 正则。

两种赠送入口（`ClueSend.MaxClueSend` 与 `CreditShoppingClueSend.MaxClueSendWhenInsufficient`）写的是同一个 `ReceptionRoomSendCluesSendMain.max_hit`，可选范围统一为 `0`–`20`（上限与单种线索库存上限 20 对齐），`0` 表示不赠送。

注意 `max_hit` 计的是「进入赠予循环的轮数」，其中包含 7 种线索都未达阈值而空转的轮次，因此它不等于实际送出的线索条数。

### 培养舱选项

实现位于 `GrowthChamber.json` + `DijiangRewards.json` 的 `pipeline_override`。

#### `SelectToGrow`：培养大方向

| 模式 | 实际行为 |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `DoNothing`（不种植） | 只收成熟奖励，不进选材 |
| `GrowAgain`（再次种植） | 关闭普通培养；领奖关闭后尝试「再次种植」并确认（[#2003](https://github.com/MaaEnd/MaaEnd/pull/2003) 后由领奖关闭触发，非详情页直接点） |
| `Any`（界面显示「指定材料」） | 展开材料多选、提取基核和排序子选项，再从勾选材料中寻找可用目标 |

#### `SelectToGrowItems`：指定培养材料

`SelectToGrowItems` 是 checkbox，可在 18 种材料中多选，默认全选。

每个材料 case 通过 `pipeline_override` 将该材料的五语言别名写入 `GrowthChamberSelectTarget.attach`。进入选材列表后，`GrowthChamberInitSelectTarget` 调用 `AttachToExpectedRegexAction`，合并已勾选 case 的别名，并在运行时为 `GrowthChamberSelectTarget.expected` 生成 `^(别名1|别名2|...)$` 形式的 OCR 精确白名单。若未勾选任何材料，白名单为空，生成恒不匹配的 `a^`，因此不会误选其他材料。

#### `AutoExtractSeed`：缺基核时怎么办

这是「指定材料」模式下独立于材料多选的开关。

| 配置 | 实际行为 |
| ---- | ------------------------------------------------------------------------------------- |
| 是 | 接受「有基核」或「有本体可提取」的目标；缺基核时走提取分支 |
| 否 | 筛选收紧为必须有基核；误入提取入口则退回列表继续找（兼作连续种植后误返回的 fallback） |

#### `PreferLowestStock`（优先种植库存最少的材料）

默认关闭，沿用先查所有基核、再查本体的顺序。开启后，`GrowthChamberStockOrderReady` 确认游戏内已按拥有数量升序排列。`GrowthChamberLowestStockRecognition` 从上到下遍历当前画面中命中白名单的材料，每行先查基核，允许提取时再查本体。点击、翻页、提取和确认仍由 Pipeline 处理。

`GrowthChamberSelectionPhase` 标记返回列表的原因。`GrowthChamberFindLowestStock.attach.tried` 记录本轮尝试过的材料名。提取成功后只查同一材料的基核，原料不足时跳过该材料，新一轮培养重新选择。

#### `SortBy` / `SortOrder`

仅在「指定材料」下关闭「优先种植库存最少的材料」时显示，只影响列表顺序，不改变勾选范围。

维护培养舱问题时先确认：当前 `SelectToGrow` 模式、`SelectToGrowItems` 勾选范围、运行时白名单、排序设置，以及 `AutoExtractSeed` 是否改变了可接受目标范围。

### 选项层级

```text
DijiangRewards
├── FastCollect                 # 一键收取
│   ├── FastCollectClue            # 决定是否收取线索的子选项
│   └── FastCollectProduction      # 决定是否收取产物的子选项
├── AssistSetting               # 使用助力，默认开启
│   ├── RecoveryEmotionStage       # 回复心情，关掉时禁用 RecoveryEmotionMain
│   │   └── RecoveryEmotionCabins      # 指定舱室，默认全选五个
│   └── ManufacturingAssist        # 制造舱助力，关掉时禁用 MFGCabinAssist
├── ReceptionRoomStage          # 会客室
│   ├── AutoStartExchange          # 会客室是否主动开线索交流，默认开启
│   │   └── WaitExchangeBeforeStart  # 交流剩余时间在阈值内时等待当前交流结束；开启后展开 WaitExchangeBeforeStartThreshold
│   ├── ReceiveClues               # 接收赠送线索，默认开启
│   │   └── ReceiveCluesCount          # 接收数量：全部（默认）/ 1 / 2 / 3
│   └── ClueSetting                # 开启赠送线索；关闭时不进入赠送界面
│       ├── QuickGiveDuplicateClues # 使用快速赠予重复线索，默认关
│       ├── SendCluesDirect         # 主动赠予
│       ├── ClueOverflowSend        # 溢出后赠送线索，默认开启；关掉时不进入溢出赠送流程
│       ├── ClueSend                # 最大赠送次数
│       ├── ClueStockLimit          # 单种线索库存上限
│       └── CustomSendClues         # 自定义赠送线索
│           └── Checkbox
│               ├── ClueOne
│               ├── ClueTwo
│               ├── ClueThree
│               ├── ClueFour
│               ├── ClueFive
│               ├── ClueSix
│               └── ClueSeven
├── ManufacturingStage         # 制造舱
└── GrowthChamberStage         # 培养舱
    └── SelectToGrow               # 培养舱主模式
        ├── DoNothing
        ├── GrowAgain
        └── Any（界面显示「指定材料」）
            ├── SelectToGrowItems  # 18 种材料多选，默认全选
            ├── AutoExtractSeed
            └── PreferLowestStock
                └── No
                    ├── SortBy
                    └── SortOrder
```

## 新增培养材料时需改的路径

1. `assets/tasks/DijiangRewards.json` — 在 `SelectToGrowItems.default_case` 加入材料名，并在 `SelectToGrowItems.cases` 新增 checkbox case；该 case 须向 `GrowthChamberSelectTarget.attach` 写入简中、英文、日文、繁中、韩文五语言别名
2. `assets/locales/interface/{zh_cn,en_us,ja_jp,zh_tw,ko_kr}.json` — 补充该材料的 `$item.*` 显示文案
3. 若游戏按钮/舱室文案变化 — 同步 `Template/TextTemplate.json`、`Template/Location.json`

无需为新材料修改 `GrowthChamber.json`，也无需新增逐材料的 `ColorMatch` 或行识别覆盖；通用 OCR 白名单流程会读取 `attach`。

## 维护要点

| 现象 | 优先查 |
| ---------------- | ------------------------------------------------------- |
| 进不了总控中枢 | `Entry.json`、SceneManager 跳转 |
| 某阶段不执行、或阶段子选项不生效 | 任务级的对应阶段开关（默认全开）；子选项只在所属 case 被选中时应用 |
| 会客室不赠线索 | `ClueSetting=No` 时两条赠送入口均关闭；`ClueSetting=Yes` 时检查 `ClueOverflowSend`、`SendCluesDirect` 及次数/库存设置 |
| 只接收了固定张数就退出 | `接收赠送线索` → `接收数量`；限量模式禁用 `ReceptionRoomReceiveClickReceive`，改用 `ReceptionRoomReceiveCluesOne`（`max_hit` = 张数） |
| 领奖后没再次种植 | `SelectToGrow=GrowAgain`；领奖关闭后的 next 链 |
| 培养点错材料 | `SelectToGrowItems` 勾选范围、各 case 的五语言 `attach`、`GrowthChamberInitSelectTarget` 生成的精确白名单 |
| 所有材料都不命中 | 是否未勾选材料而生成 `a^`；目标别名是否完整；初始化动作是否成功执行 |
| 有本体却不提取 | `AutoExtractSeed` 与 `GrowthChamberFindTargetByPlant` 任务选项禁用 |
| 排序不符合预期 | `PreferLowestStock` 开启时固定为拥有数量升序，关闭时检查 `SortBy` / `SortOrder` |
| 其他 OCR 识别漂移 | `Template/` 下三文件的多语言 `expected` |

维护时分三层：主流程层（去哪一舱）→ 阶段业务层（舱内做什么）→ 界面配置层（选项改哪些分支）。
