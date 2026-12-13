# 干员培养与材料副本

先用 `operator_growth.json` 查一名干员达到某档培养期望所需的材料，再用物品 ID 查 `material_dungeons.json` 里的产出关卡。正式和前瞻干员都有累计清单，只有正式干员有逐步消耗。示例取自 `1.7.2+12026241-3`。[干员生成器](../datasets/operator_growth.py) · [副本生成器](../datasets/material_dungeons.py)

## 干员数据结构

| 顶层字段 | 内容 | 来源 |
| --- | --- | --- |
| `version`、`sha256` | 客户端版本与数据构建号、原始数据的内容指纹 | `zmdmap generate` |
| `stages[stage_id]` | 所有干员共用的培养目标 | `ForesightGrowthStageTable` |
| `level_up[current_level]` | 干员从当前等级升一级的 `{ exp, gold }`，单位为经验点、折金票 | `CharLevelUpTable`，过滤 `exp == -1` 或 `gold < 0` 的占位行后检查等级连续性 |
| `experience.level_bands` | 经验类型对应的目标等级范围，两端均包含 | `CharBreakTable.maxLevel`、`expType`，合并相邻同类型区间 |
| `experience.cards_by_exp_type[exp_type][item_id]` | 单张经验卡提供的经验点数 | `ExpItemDataMap.expType`、`expGain` |
| `operators[char_id]` | 干员身份、培养明细和按档累计的材料 | `CharacterTable`、`CharGrowthTable` 或 `ForesightCharGrowthTable` |

`stages` 和 `operators` 同级，通过档位 ID 关联。`stages["1"]` 表示基础档的目标。`operators[char_id].stage_materials["1"]` 才是该干员的基础档材料。材料对象的键都是物品 ID，值都是数量。显示材料名、稀有度和图标时，用相同物品 ID 查[物品简表](../data/item_mini_table.json)。折金票 `item_gold` 是货币，现有物品简表未收录，可单独呈现。

### 培养档位

每个档位包含五语 `names`、干员目标等级 `level`、目标突破阶段 `break_stage`、四组目标技能等级 `skill_levels`、是否纳入天赋 `contain_talent` 和武器目标等级 `weapon_level`。技能组按普攻、战技、连携技、终结技的顺序展示。当前原表每档的四个等级相同，生成器遇到不一致时会报错，需重新核对原表顺序。`weapon_level` 供展示武器目标，档位材料统计的范围是干员培养。

| 档位 ID | 期望 | 干员等级 | 突破阶段 | 四组技能各自等级 | 纳入天赋 | 武器等级 |
| --- | --- | --- | --- | --- | --- | --- |
| `1` | 基础 | 60 | 2 | 6 | 否 | 60 |
| `2` | 进阶 | 80 | 3 | 9 | 否 | 80 |
| `3` | 精通 | 90 | 4 | 9 | 是 | 90 |
| `4` | 卓越 | 90 | 4 | 12 | 是 | 90 |

### 干员记录

| 字段 | 含义 |
| --- | --- |
| `names` | 五语干员名，语言键为 `zh_cn`、`zh_tw`、`en_us`、`ja_jp`、`ko_kr`。档位名和技能名用同一套语言键。 |
| `rarity`、`profession`、`char_type` | 星级、游戏职业枚举、伤害属性枚举，属性取原表的 `charTypeId`。 |
| `weapon_type` | 正式干员可用的武器类型。 |
| `growth` | 正式干员的逐步消耗，字段见下节。 |
| `stage_materials_source` | `derived_char_growth` 表示正式数据推算，`foresight_table` 表示直接整理前瞻表。 |
| `stage_materials[stage_id]` | 对应期望下的两页累计消耗。`level` 是等级页，`skills` 是技能页。两页均为 `{ item_id: count }`，零数量省略。 |

前瞻记录省略 `growth` 和 `weapon_type`。前瞻表提供 `weaponIds` 武器推荐，逐步培养和武器类型仍以干员进入正式表后的数据为准。正式记录按干员 ID 保留，男女管理员的 ID 各自独立。前瞻记录使用 `charId`，跳过复刻及已在正式表出现的 ID，解析五语名称后再按整组名称与已有记录去重。`chr_9000_endmin` 明确排除。

### 正式明细 `growth`

| 路径 | 值 | 来源 |
| --- | --- | --- |
| `break_nodes[node_id]` | `break_stage`、`equip_tier_limit`（装备档位上限）、`items`（消耗） | `charBreakCostMap` 中的 `CharBreak` 节点 |
| `equip_break_nodes[node_id]` | 同上，表示独立的装备档位解锁 | `charBreakCostMap` 中的 `EquipBreak` 节点 |
| `talent_nodes[node_id]` | `node_type`、`break_stage`（解锁要求）、`items`（消耗） | `talentNodeMap` 中的 `Attr`（3，属性）、`PassiveSkill`（4，被动）、`FactorySkill`（5，基建）。`break_stage` 取各类型自己的内嵌节点信息。 |
| `skills[group_id]` | 技能组五语 `names`、按目标等级索引的 `levels` | `skillGroupMap[group_id].name` 解析本地化。`skillLevelUp[].skillGroupId` 关联消耗。 |
| `skills[group_id].levels[target_level]` | `gold`（折金票）和 `items`（其他素材），消耗一次，从 `target_level - 1` 升至 `target_level` | `skillLevelUp` 的 `goldCost`、`itemBundle` |

这些集合均为对象，组 ID、节点 ID 和目标等级已经在键上给出。JSON 的数字键使用字符串。`level_up["60"]` 是干员 60 → 61 的消耗，`levels["2"]` 是技能 1 → 2 的消耗。突破和天赋的折金票直接在 `items.item_gold` 内，技能和干员升级的折金票取各级的 `gold`。

## 累计材料的计算

1. 正式干员的 `level` 累加从 1 级到该档目标等级的 `level_up`、目标突破阶段以内的干员突破和装备档位解锁。先按经验类型累计经验点，再以该类型单张经验最少的卡向上取整。当前目标等级 2–60 使用 `ExpTypeJunior`，61–90 使用 `ExpTypeSenior`，因此 60 → 61 使用高级经验卡。
2. 正式干员的 `skills` 累加四组技能从 1 级到各自目标等级的费用。`contain_talent` 为真时，加入已达到突破要求的属性、被动及基建节点。天赋树里也出现的突破和装备节点已经由等级页计算一次。
3. 前瞻干员按 `ForesightCharGrowthTable.stageMaterials[stage_id]` 的各组 `Ids` 与 `Cnt` 一一配对，同页同物品数量相加。`upAdv`、`upCol`、`upExp`、`upGold`、`upPre` 进入 `level`，`skCol`、`skGold`、`skNur`、`skPreItm`、`skPreMat` 进入 `skills`。`showSkill` 是展示字段，米米诺为 `false` 时原表仍有两页材料。`ForesightGrowthConfigTable` 提供界面分类等配置，累计数量来自上面列出的表。

档位材料是从初始状态达到目标的总量。要预算正式干员从当前进度到目标的材料，按当前等级、已解锁节点和各组技能等级，累加剩余步骤，再按经验类型将剩余的经验点折算成卡。两档总量已各自取整，直接相减可能得到不同的经验卡数量。

## 查询示例

以下 JavaScript 假设已经解析 `operator_growth.json`。基础档佩丽卡的等级页含 33 个协议圆盘。普攻 `chr_0004_pelica_NormalAttack` 从 1 升 2 需 1,000 折金票、6 个协议棱柱和 1 个晶化多齿叶。米米诺可查询同一档位的两页材料。

```js
const stageId = "1";
const goal = data.stages[stageId];
const perlica = data.operators.chr_0004_pelica;
const disks = perlica.stage_materials[stageId].level.item_char_break_stage_1_2;
const normalAttack = perlica.growth.skills.chr_0004_pelica_NormalAttack;
const skillName = normalAttack.names.zh_cn;
const upgrade = normalAttack.levels["2"];
const miminoMaterials = data.operators.chr_0039_mimino.stage_materials[stageId];
```

按任意 `charId` 查询时，先取档位材料，再判断是否有 `growth`。前瞻干员只能查询累计材料，不能计算逐级消耗。遍历 `skills` 可以直接取得原表的技能组 ID，无需拼接。

```js
function showGrowth(data, charId, stageId) {
    const operator = data.operators[charId];
    const materials = operator?.stage_materials[stageId];
    if (!materials) return;

    console.log(materials.level, materials.skills);
    if (!operator.growth) return;

    for (const [groupId, skill] of Object.entries(operator.growth.skills)) {
        console.log(groupId, skill.names.zh_cn, skill.levels);
    }
}
```

## 材料副本索引

`material_dungeons.json` 的顶层除 `version`、`sha256` 外是物品 ID。候选集取 `ForesightGrowthConfigTable` 中 `Gold`、`Exp`、`Nurture`、`Collect`、`Precious`、`PreciousItem` 六类，补入 `CharGrowthTable` 和 `ForesightCharGrowthTable` 的消耗物品。只收录存在匹配副本的物品。查不到某个 ID 时，可能需要采集、兑换或通过其他途径获得。

| 路径（相对物品 ID） | 含义 |
| --- | --- |
| `name` | 物品中文名，供阅读。 |
| `sources[]` | 可用副本系列列表，一个物品可能同时来自危境预演和危境再现。 |
| `sources[].id`、`name` | 系列 ID 和五语系列名。 |
| `sources[].category`、`category_name` | `DungeonSeriesTable.gameCategory` 和可选的五语分类名。协议空间 `dungeon_resource` 用 `DungeonTypeTable.enemyInfoTitle`；危境预演 `dungeon_ss`、危境再现 `dungeon_bossrush` 用 `TextTable` 的对应分页标题。 |
| `sources[].levels[]` | 按原表顺序排列的匹配关卡选项。`id` 是关卡 ID，`name`、`difficulty` 是五语关卡名和难度。 |
| `levels[].group` | 有两套常规奖励时为 `A` 或 `B`。没有可选分组时省略。同一关若两个选项均匹配，应按关卡 ID 和分组共同区分。 |
| `levels[].stamina` | 一次消耗的理智。狩猎取 `hunterModeCostStamina`，其余取 `costStamina`。 |
| `levels[].count` | 当前物品的单次固定产量。仅概率掉落或狩猎表用零占位时为 `null`，不能用来计算次数。 |
| `levels[].via_exp_group` | 仅匹配到同类替代经验卡时为 `true`，当前物品产量为 `0`。干员经验按 `ExpItemDataMap.expType` 分组，武器经验按 `WeaponExpItemTable` 单独分组。 |

`ItemTable.obtainWayIds` 指向 `SystemJumpTable` 的跳转记录。只解析 `DungeonEntry` 的 `phaseArgs`，以 `dungeonSeriesId` 查系列，指定 `dungeonId` 时只取该关。再根据 `DungeonTable` 引用的 `RewardTable` 核实掉落，过滤同系列中不产出该物品的选项。优先匹配常规奖励，未匹配时只查狩猎奖励 `hunterModeRewardId`。首通和额外奖励不计入可重复刷取的来源。

客户端 `DungeonRewardSelectPopupCtrl` 依次把 `rewardId`、`customRewardId` 绑定到 A、B 两个槽位。不要按奖励 ID 尾缀推断。以协议圆盘为例，三级 A 产出 20 个，四级 A 产出 27 个，五级 B 产出 34 个。五级 B 对应的奖励 ID 实际是 `reward_dung01_charbreak05_A`。

```js
const itemId = "item_char_break_stage_1_2";
const required = perlica.stage_materials[stageId].level[itemId];
const sources = materialDungeons[itemId]?.sources ?? [];
const choice = sources.flatMap((s) => s.levels).find((l) => l.id === "dung01_charbreak05" && l.group === "B");
const runs = choice?.count > 0 ? Math.ceil(required / choice.count) : null;
```

## 发布、下载与验证

合并生成器后由发布端生成原始数据和 `manifest.json`。两份数据集只依赖 `TableCfg`，可独立生成。`--table-cfg-dir` 传入直接包含各张表的目录，也可设 `ZMDMAP_TABLE_CFG_DIR`；使用 `--workspace` 时默认读取它下面的 `BeyondTableCfg/TableCfg`。发布端须传入真实版本。下面用示例版本演示本地预览，输出仅写入 `.cache`，不要把本地生成的 JSON 随代码提交。

```powershell
uv run zmdmap generate --table-cfg-dir '<TableCfg>' --version '1.7.2+12026241-3' --only operator_growth --only material_dungeons --raw-only --out-dir .cache/growth-preview
```

等上游发布新版 `operator_growth.json` 和 `material_dungeons.json`，并在清单中列出两份产物后，再在仓库根目录手动执行以下命令。`fetch` 会核对清单指纹再写入 `data/`。Python 消费端可用 `tools.zmdmap.read_payload` 剥掉元数据。[工具说明](../README.md)

```shell
uv run zmdmap fetch --only operator_growth --only material_dungeons
```

验证时确认每个干员的档位和两页材料对齐，前瞻平行数组长度相等，技能组五语名称、节点 ID 和关卡奖励与原表一致。示例版本有 36 名正式干员、1 名前瞻干员、148 份双页清单，以及 21 种有副本来源的材料、18 个系列、42 个不同关卡。任务选项和关卡流程仍由[培养干员任务](../../../assets/tasks/OperatorGrowth.json)配置。
