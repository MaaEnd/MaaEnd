# EssenceFilter matchapi

`essencefilter` 和 `autoessence` 用的匹配引擎：把基质三条词条的 OCR 文本和等级，解析成技能池 ID 并匹配武器，不依赖 `maa`，不包含点击、滑动等动作逻辑。

## 数据加载

`NewEngineFromDirWithLocale(dir, locale)` 从 `dir`（运行时为 `data/EssenceFilter`，仓库里是 `assets/data/EssenceFilter`）加载 `matcher_config.json`、`skill_pools.json`、`weapons_output.json`、`locations.json`。其中 `weapons_output.json` 由 `tools/essence_filter/sync_zmdmap.py` 从 zmdmap 的 `tools/zmdmap/data/weapons.json` 同步，`skill_pools.json` / `locations.json` 由 `tools/essence_filter/` 下的生成脚本产出。`locale` 是游戏语言，仅支持 `CN` / `TC` / `EN` / `JP` / `KR`（与 `attach.input_language` 一致），非法值回退到 `CN`；`NewEngineFromDir` 等价于 `locale=CN`。

matchapi 只返回结构化匹配结果；面向用户的文案由上层 `essencefilter` 集成层基于 `MatchResult.Kind` 与扩展字段自行渲染。

## 用法

`engine.InventorySkills(ocr)` 按显示顺序解析三条词条，每条保留池、ID 和等级。重复词条池也完整返回。技能池的 `term_id` 对应游戏 GemTable 的 `gemTermId`。`engine.TermID(pool, id)` 和 `engine.ResolveTermID(termID)` 用于双向查询，缺少映射时返回 `false`。`engine.InventoryMatch(skills)` 给出精确适配的四至六星武器。

```go
engine, err := matchapi.NewEngineFromDirWithLocale("data/EssenceFilter", matchapi.LocaleCN)
if err != nil {
    panic(err)
}

ocr := matchapi.OCRInput{
    Skills: [3]string{"力量提升", "攻击提升", "寒冷伤害提升"}, // 基质面板上显示的词条名；不要求按 slot1/slot2/slot3 顺序，引擎按词条名判定所属的池
    Levels: [3]int{1, 1, 3},                     // 对应等级（1..6）
}

opts := matchapi.EssenceFilterOptions{
    // exact 精确匹配只在你选择了稀有度时才启用
    Rarity6Weapon: true,

    KeepFuturePromising: false,
    KeepSlot3Level3Practical: false,

    DiscardUnmatched: false,
}

res, err := engine.MatchOCR(ocr, opts)
if err != nil {
    panic(err)
}

// res.Kind: MatchExact / MatchFuturePromising / MatchSlot3Level3Practical / MatchNone / MatchUnresolved
// res.ShouldLock / res.ShouldDiscard: 供你决定上锁/废弃策略
// res.Weapons: exact 命中时返回候选武器列表（可能多把）
// res.SkillIDs / res.SkillsChinese: 命中的技能ID与中文名
// res.Ext*: 扩展规则命中时提供 UI/日志所需的附加信息
// res.Unresolved: MatchUnresolved 时列出读不出的 OCR 原文（此时 err 仍为 nil）
```

## 规则开关怎么对应你描述的需求？

1. “等效总等级不低于 x（6）”

- 使用 `KeepFuturePromising=true`
- 设置 `FuturePromisingMinTotal=x`（例如 6）
- 比较的是等效总等级：按游戏 `GemEnhanceTable` 里每升一级的冷却脂（词条 1、2 依次为 30、60、120、250、450，词条 3 为 120、300），算出三条词条从 1 级升到当前等级要多少冷却脂，再看它够得上哪个总等级里最便宜的组合。例如 1-1-2 和 3-2-1 都要 120，都算 6。等效总等级不会低于等级之和，同一个阈值下，按等级之和会保留的基质照样保留
- `LockFuturePromising` 决定是否命中后应该锁定

1. “slot3 大于（3）”

- 使用 `KeepSlot3Level3Practical=true`
- 设置 `Slot3MinLevel=3`
- 注意：slot3 池的词条可能出现在 OCR 的任意位置，引擎按词条名找出属于 slot3 池的那条
- `LockSlot3Practical` 决定是否命中后应该锁定

1. 未命中怎么处理

- `DiscardUnmatched=true` -> `res.ShouldDiscard=true`
- `DiscardUnmatched=false` -> 不废弃，`res.ShouldDiscard=false`

## 词条识别

OCR 文本按基质面板上显示的词条名查表，不做模糊匹配。词条名取自当前输入语言的武器技能名（`·`、`:`、`[` 之前的部分），另加 `matcher_config.json` 里 `essenceAliases` 中该语言的别名。简中的别名来自实机截图：基质与武器叫法不同的词条（基质上的 `法术伤害提升`、`源石技艺提升`），以及 OCR 每次都读错的字（`迸发` 读成 `进发`）。其他语言还没有实机样本，只用武器技能名，基质上叫法不同的词条要等有样本后再补别名。

仓库界面的识别框会截掉长词条的末尾（`终结技充能效率提升` 读成 `终结技充能效率`），所以至少 5 个字、且只是一个词条名开头的文本也按该词条处理。

其他文本一律不猜：`MatchOCR` 返回 `MatchUnresolved`，既不锁定也不废弃；`InventorySkills` 在检查等级之前返回 `*UnresolvedError`，`Texts` 列出这些文本。三条词条分属三个池时才做武器精确匹配。

## 输出结构（MatchResult）

公共字段：

- `Kind`：命中类型（见下表）
- `Weapons`：精确匹配时为候选武器列表（可能多把同名组合）；扩展规则下多为空或少量关联武器
- `SkillIDs` / `SkillsChinese`：槽位技能 ID 与中文名（exact 为池内规范名；扩展规则可能为 OCR 原文）
- `ShouldLock` / `ShouldDiscard`：由引擎根据规则与选项给出的操作建议；实际是否锁定/废弃由调用方决定
- `ExtEquivTotal` / `ExtMinTotal`：`MatchFuturePromising` 时提供，分别是等效总等级和阈值
- `ExtSlot3Lv` / `ExtMinLevel`：`MatchSlot3Level3Practical` 时提供
- `Unresolved`：`MatchUnresolved` 时列出无法识别的 OCR 文本

### 按 `Kind` 的典型输出

| `Kind` | `Weapons` | `SkillIDs` / `SkillsChinese` | `ShouldLock` | `ShouldDiscard` | 额外字段 / 说明 |
| --------------------------- | ---------------- | -------------------------------------------------------- | --------------------- | ------------------ | ----------------------------------------------------- |
| `MatchExact` | 非空（可能多把） | 长度 3，对应目标组合 | `true` | `false` | 无扩展字段 |
| `MatchFuturePromising` | 通常为空 | 三槽为 OCR 技能文本；`SkillIDs` 为按槽池尽力解析后的结果 | `LockFuturePromising` | `false` | 使用 `ExtEquivTotal` / `ExtMinTotal` 供上层组装提示文案 |
| `MatchSlot3Level3Practical` | 视规则而定 | 规范槽位技能 | `LockSlot3Practical` | `false` | 使用 `ExtSlot3Lv` / `ExtMinLevel` 供上层组装提示文案 |
| `MatchNone` | 空 | `SkillIDs` 空；`SkillsChinese` 仍为 OCR 三槽文本 | `false` | `DiscardUnmatched` | 无内置 `Reason`；是否废弃只看 `ShouldDiscard` |
| `MatchUnresolved` | 空 | `SkillIDs` 空；`SkillsChinese` 为 OCR 三槽文本 | `false` | `false` | `Unresolved` 列出无法识别的文本 |

未命中时废弃与否只看 `ShouldDiscard`（由 `DiscardUnmatched` 决定）；如果需要日志/UI 文案，请由调用方自行根据 `Kind` 和扩展字段生成。
