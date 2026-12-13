"""干员培养（``operator_growth.json``）。

``stages`` 取自 ForesightGrowthStageTable，``level_up`` 和 ``experience`` 来自
CharLevelUpTable、CharBreakTable、ExpItemDataMap。``operators`` 优先用 CharacterTable
与 CharGrowthTable 生成正式明细及档位汇总，再由 ForesightCharGrowthTable 补充未上线干员。
复刻与同名预览不重复入库，跳过 chr_9000_endmin。
"""

from collections import Counter
from typing import Any

from ..utils.inputs import TableCfg
from ..utils.log import logger
from ..utils.tables import (
    CharacterRow,
    CharBreakRow,
    CharGrowthRow,
    CharLevelUpRow,
    ExpItemRow,
    ForesightCharGrowthRow,
    ForesightGrowthStageRow,
    GrowthNode,
    ItemStack,
    TextRef,
)
from .base import Dataset, DatasetError

GOLD = "item_gold"
IGNORED_OPERATOR = "chr_9000_endmin"
SKILL_ORDER = ("NormalAttack", "NormalSkill", "ComboSkill", "UltimateSkill")
NODE_TYPE_BY_NAME = {"CharBreak": 1, "EquipBreak": 2, "Attr": 3, "PassiveSkill": 4, "FactorySkill": 5}
PREVIEW_FIELDS = {
    "level": ("up_adv", "up_col", "up_exp", "up_gold", "up_pre"),
    "skills": ("sk_col", "sk_gold", "sk_nur", "sk_pre_itm", "sk_pre_mat"),
}


def node_type(node: GrowthNode) -> int:
    return node.node_type if isinstance(node.node_type, int) else NODE_TYPE_BY_NAME.get(node.node_type, 0)


def item_cost(stack: list[ItemStack]) -> dict[str, int]:
    costs: Counter[str] = Counter()
    for item in stack:
        if not item.id or item.count <= 0:
            raise DatasetError(f"培养节点的材料无效：{item}")
        costs[item.id] += item.count
    return dict(sorted(costs.items()))


def sorted_cost(costs: Counter[str]) -> dict[str, int]:
    return {item: count for item, count in sorted(costs.items()) if count}


def level_experience(
    break_rows: dict[str, CharBreakRow], exp_items: dict[str, ExpItemRow], max_level: int
) -> tuple[dict[str, Any], dict[int, str], dict[str, tuple[str, int]]]:
    # maxLevel 到下一等级需要使用下一档突破的经验类型。
    bands: list[dict[str, int | str]] = []
    target_types: dict[int, str] = {}
    cap = 1
    for row in sorted(break_rows.values(), key=lambda row: row.max_level):
        if not cap < row.max_level <= max_level or not row.exp_type:
            raise DatasetError(f"CharBreakTable 的等级或经验类型无效：{row}")
        for target in range(cap + 1, row.max_level + 1):
            target_types[target] = row.exp_type
        if bands and bands[-1]["exp_type"] == row.exp_type:
            bands[-1]["target_level_max"] = row.max_level
        else:
            bands.append({"target_level_min": cap + 1, "target_level_max": row.max_level, "exp_type": row.exp_type})
        cap = row.max_level
    if cap != max_level:
        raise DatasetError(f"CharBreakTable 和 CharLevelUpTable 的最高等级不一致：{cap} / {max_level}")

    cards: dict[str, dict[str, int]] = {exp_type: {} for exp_type in dict.fromkeys(target_types.values())}
    for item_id, row in sorted(exp_items.items()):
        if row.exp_type in cards:
            if row.exp_gain <= 0:
                raise DatasetError(f"经验卡 {item_id} 的经验点数无效：{row.exp_gain}")
            cards[row.exp_type][item_id] = row.exp_gain
    lowest: dict[str, tuple[str, int]] = {}
    for exp_type, group in cards.items():
        if not group:
            raise DatasetError(f"ExpItemDataMap 缺少 {exp_type} 的经验卡")
        gain = min(group.values())
        candidates = [item for item, points in group.items() if points == gain]
        if len(candidates) != 1:
            raise DatasetError(f"{exp_type} 存在多张最低经验卡：{candidates}")
        lowest[exp_type] = (candidates[0], gain)
    return {"level_bands": bands, "cards_by_exp_type": cards}, target_types, lowest


class OperatorGrowth(Dataset):
    """正式培养明细和正式、前瞻干员的统一档位材料。"""

    @classmethod
    def build(cls, table_cfg: TableCfg) -> dict[str, Any]:
        characters = table_cfg.table("CharacterTable", CharacterRow)
        growth_rows = table_cfg.table("CharGrowthTable", CharGrowthRow)
        level_rows = table_cfg.table("CharLevelUpTable", CharLevelUpRow)
        stage_rows = table_cfg.table("ForesightGrowthStageTable", ForesightGrowthStageRow)
        level_up = {
            level: {"exp": row.exp, "gold": row.gold}
            for level, row in sorted(level_rows.items(), key=lambda pair: int(pair[0]))
            if row.exp != -1 and row.gold >= 0
        }
        max_level = len(level_up) + 1
        if not level_up or set(level_up) != {str(level) for level in range(1, max_level)}:
            raise DatasetError("CharLevelUpTable 的等级消耗不连续")
        experience, target_types, lowest_cards = level_experience(
            table_cfg.table("CharBreakTable", CharBreakRow), table_cfg.table("ExpItemDataMap", ExpItemRow), max_level
        )
        stages: dict[str, dict[str, Any]] = {}
        base_costs: dict[str, Counter[str]] = {}
        for stage_id, stage in sorted(stage_rows.items(), key=lambda pair: pair[1].stage_id):
            if stage.stage_id <= 0 or stage_id != str(stage.stage_id) or not 1 <= stage.level <= max_level:
                raise DatasetError(f"培养期望 {stage_id} 的编号或等级无效")
            # 目前四组目标等级一致。若原表改为不同等级，需要先核对数组的实际顺序。
            if (
                len(stage.skill_level) != len(SKILL_ORDER)
                or len(set(stage.skill_level)) != 1
                or stage.skill_level[0] < 1
            ):
                raise DatasetError(f"培养期望 {stage_id} 的技能等级需要核实：{stage.skill_level}")
            stages[stage_id] = {
                "names": cls._names(stage.name, table_cfg, f"培养期望 {stage_id}"),
                "level": stage.level,
                "break_stage": stage.break_stage,
                "skill_levels": stage.skill_level,
                "contain_talent": stage.contain_talent,
                "weapon_level": stage.weapon_level,
            }
            points: Counter[str] = Counter()
            cost: Counter[str] = Counter()
            for target in range(2, stage.level + 1):
                step = level_up[str(target - 1)]
                points[target_types[target]] += step["exp"]
                cost[GOLD] += step["gold"]
            for exp_type, amount in points.items():
                item, gain = lowest_cards[exp_type]
                cost[item] = (amount + gain - 1) // gain
            base_costs[stage_id] = cost
        if not stages:
            raise DatasetError("ForesightGrowthStageTable 缺少培养期望")

        operators: dict[str, Any] = {}
        for char_id, row in sorted(growth_rows.items()):
            if char_id == IGNORED_OPERATOR:
                logger.warning(f"跳过干员 {char_id}：黑名单")
                continue
            character = characters.get(char_id)
            if character is None:
                raise DatasetError(f"CharacterTable 缺少干员 {char_id}")
            growth = cls._growth(row, table_cfg, char_id)
            operators[char_id] = {
                "names": cls._names(character.name, table_cfg, f"干员 {char_id}"),
                "rarity": character.rarity,
                "profession": character.profession,
                "char_type": character.char_type_id,
                "weapon_type": character.weapon_type,
                "growth": growth,
                "stage_materials_source": "derived_char_growth",
                "stage_materials": {
                    stage_id: cls._stage_cost(growth, base_costs[stage_id], stage, char_id)
                    for stage_id, stage in stages.items()
                },
            }

        cls._add_foresight(operators, stages, table_cfg, characters)
        logger.info(f"Built operator growth: {len(operators)} operators, {len(stages)} growth stages")
        return {
            "stages": stages,
            "level_up": level_up,
            "experience": experience,
            "operators": dict(sorted(operators.items())),
        }

    @classmethod
    def _names(cls, ref: TextRef, table_cfg: TableCfg, label: str) -> dict[str, str]:
        return cls.plain_names(cls.localized_names(ref, table_cfg, label), label)

    @classmethod
    def _growth(cls, row: CharGrowthRow, table_cfg: TableCfg, char_id: str) -> dict[str, Any]:
        break_nodes = {}
        equip_break_nodes = {}
        talent_nodes = {}
        for key, node in sorted(row.char_break_cost_map.items()):
            kind = node_type(node)
            if key != node.node_id or not key or kind not in (1, 2):
                raise DatasetError(f"干员 {char_id} 的突破节点无效：{key} / {node.node_id} / {node.node_type}")
            destination = break_nodes if kind == 1 else equip_break_nodes
            destination[key] = {
                "break_stage": node.break_stage,
                "equip_tier_limit": node.equip_tier_limit,
                "items": item_cost(node.required_item),
            }
        for key, node in sorted(row.talent_node_map.items()):
            kind = node_type(node)
            if key != node.node_id or not key:
                raise DatasetError(f"干员 {char_id} 的天赋节点 ID 无效：{key} / {node.node_id}")
            if kind in (1, 2):
                # 突破和装备在天赋树也有记录，消耗由 charBreakCostMap 提供。
                if key not in (break_nodes if kind == 1 else equip_break_nodes):
                    raise DatasetError(f"干员 {char_id} 的天赋树节点 {key} 缺少对应的突破消耗")
                continue
            info = {3: node.attribute_node_info, 4: node.passive_skill_node_info, 5: node.factory_skill_node_info}.get(
                kind
            )
            if info is None or info.break_stage < 0:
                raise DatasetError(f"干员 {char_id} 的天赋节点 {key} 缺少类型或突破要求：{node.node_type}")
            talent_nodes[key] = {
                "node_type": kind,
                "break_stage": info.break_stage,
                "items": item_cost(node.required_item),
            }

        costs: dict[str, dict[str, Any]] = {}
        for step in sorted(row.skill_level_up, key=lambda step: step.level):
            group_id = step.skill_group_id
            levels = costs.setdefault(group_id, {})
            level = str(step.level)
            if group_id not in row.skill_group_map or level in levels or step.level < 2:
                raise DatasetError(f"干员 {char_id} 的技能消耗无效：{group_id} / {level}")
            levels[level] = {"gold": step.gold_cost, "items": item_cost(step.item_bundle)}
        skills = {}
        for group_type in SKILL_ORDER:
            groups = [
                (key, group) for key, group in row.skill_group_map.items() if group.skill_group_type == group_type
            ]
            if len(groups) != 1:
                raise DatasetError(f"干员 {char_id} 的技能类型 {group_type} 应对应一个技能组")
            group_id, group = groups[0]
            if not group_id or group_id != group.skill_group_id or group_id not in costs:
                raise DatasetError(f"干员 {char_id} 的技能组 {group_id} 缺少有效 ID 或升级消耗")
            skills[group_id] = {
                "names": cls._names(group.name, table_cfg, f"技能组 {group_id}"),
                "levels": costs[group_id],
            }
        if skills.keys() != costs.keys():
            raise DatasetError(f"干员 {char_id} 存在未知类型的可升级技能组：{costs.keys() - skills.keys()}")
        return {
            "break_nodes": break_nodes,
            "equip_break_nodes": equip_break_nodes,
            "skills": skills,
            "talent_nodes": talent_nodes,
        }

    @staticmethod
    def _stage_cost(growth: dict[str, Any], base: Counter[str], stage: dict[str, Any], char_id: str) -> dict[str, Any]:
        level = base.copy()
        for key in ("break_nodes", "equip_break_nodes"):
            for node in growth[key].values():
                if node["break_stage"] <= stage["break_stage"]:
                    level.update(node["items"])

        skills: Counter[str] = Counter()
        target = stage["skill_levels"][0]
        for group_id, group in growth["skills"].items():
            for skill_level in range(2, target + 1):
                step = group["levels"].get(str(skill_level))
                if step is None:
                    raise DatasetError(f"干员 {char_id} 的技能组 {group_id} 缺少 {skill_level} 级消耗")
                skills[GOLD] += step["gold"]
                skills.update(step["items"])
        if stage["contain_talent"]:
            for node in growth["talent_nodes"].values():
                if node["break_stage"] <= stage["break_stage"]:
                    skills.update(node["items"])
        return {"level": sorted_cost(level), "skills": sorted_cost(skills)}

    @classmethod
    def _add_foresight(
        cls, operators: dict[str, Any], stages: dict[str, Any], table_cfg: TableCfg, characters: dict[str, CharacterRow]
    ) -> None:
        seen_names = {tuple(operator["names"].values()) for operator in operators.values()}
        rows = table_cfg.table("ForesightCharGrowthTable", ForesightCharGrowthRow)
        for row in sorted(rows.values(), key=lambda row: row.char_id):
            char_id = row.char_id
            if not char_id:
                raise DatasetError("ForesightCharGrowthTable 缺少 charId")
            if char_id == IGNORED_OPERATOR:
                logger.warning(f"跳过前瞻记录 {char_id}：黑名单")
                continue
            if row.is_replica:
                logger.warning(f"跳过前瞻记录 {char_id}：复刻干员（isReplica）")
                continue
            if char_id in characters:
                logger.warning(f"跳过前瞻记录 {char_id}：正式干员表中已存在")
                continue
            if char_id in operators:
                logger.warning(f"跳过前瞻记录 {char_id}：干员 ID 重复")
                continue
            names = cls._names(row.name, table_cfg, f"前瞻干员 {char_id}")
            name_key = tuple(names.values())
            if name_key in seen_names:
                logger.warning(f"跳过前瞻记录 {char_id}：五语名称与已有干员相同")
                continue
            if row.stage_materials.keys() != stages.keys():
                raise DatasetError(f"前瞻干员 {char_id} 的材料档位与培养期望不一致")
            materials = {}
            for stage_id in stages:
                raw = row.stage_materials[stage_id]
                if str(raw.stage_id) != stage_id:
                    raise DatasetError(f"前瞻干员 {char_id} 的材料档位 ID 不一致：{stage_id} / {raw.stage_id}")
                tabs = {}
                for tab, prefixes in PREVIEW_FIELDS.items():
                    cost: Counter[str] = Counter()
                    for prefix in prefixes:
                        ids, counts = getattr(raw, f"{prefix}_ids"), getattr(raw, f"{prefix}_cnt")
                        if (
                            len(ids) != len(counts)
                            or any(not item for item in ids)
                            or any(count < 0 for count in counts)
                        ):
                            raise DatasetError(f"前瞻干员 {char_id} 的材料无效：档位 {stage_id} / {prefix}")
                        for item, count in zip(ids, counts, strict=True):
                            cost[item] += count
                    tabs[tab] = sorted_cost(cost)
                materials[stage_id] = tabs
            operators[char_id] = {
                "names": names,
                "rarity": row.rarity,
                "profession": row.profession,
                "char_type": row.char_type_id,
                "stage_materials_source": "foresight_table",
                "stage_materials": materials,
            }
            seen_names.add(name_key)
