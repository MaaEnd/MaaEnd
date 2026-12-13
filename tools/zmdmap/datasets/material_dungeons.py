"""培养材料的副本来源（``material_dungeons.json``）。

候选物品取自 ForesightGrowthConfigTable 和正式、前瞻干员消耗。沿 ItemTable、SystemJumpTable、
DungeonSeriesTable、DungeonTable 查找副本，并用 RewardTable 核实产出。只保留有匹配来源的
物品，顶层按物品 ID 索引，值为中文名称和各系列可选关卡。
"""

from collections import defaultdict
from typing import Any

import msgspec

from ..utils.inputs import TableCfg
from ..utils.tables import (
    CharGrowthRow,
    DungeonEntryArgs,
    DungeonRow,
    DungeonSeriesRow,
    DungeonTypeRow,
    ExpItemRow,
    ForesightCharGrowthRow,
    GrowthConfigRow,
    ItemRow,
    RewardRow,
    SystemJumpRow,
    TextRef,
    WeaponExpItemRow,
)
from .base import Dataset, DatasetError
from .operator_growth import IGNORED_OPERATOR, PREVIEW_FIELDS

MATERIAL_CATEGORIES = ("Gold", "Exp", "Nurture", "Collect", "Precious", "PreciousItem")


def _require[T](rows: dict[str, T], key: str, table: str) -> T:
    if key not in rows:
        raise DatasetError(f"{table} 缺少引用：{key}")
    return rows[key]


def _materials(table_cfg: TableCfg) -> list[str]:
    config = table_cfg.table("ForesightGrowthConfigTable", GrowthConfigRow)
    materials = {
        item
        for category in MATERIAL_CATEGORIES
        for item in _require(config, category, "ForesightGrowthConfigTable").string_list
    }
    # 分类表还包含武器材料，但没有列全干员消耗。只补原表里的物品 ID，无需先生成干员档位。
    growth = table_cfg.table("CharGrowthTable", CharGrowthRow)
    for char_id, row in growth.items():
        if char_id == IGNORED_OPERATOR:
            continue
        for nodes in (row.char_break_cost_map, row.talent_node_map):
            materials.update(item.id for node in nodes.values() for item in node.required_item)
        materials.update(item.id for step in row.skill_level_up for item in step.item_bundle)
    for preview in table_cfg.table("ForesightCharGrowthTable", ForesightCharGrowthRow).values():
        if preview.is_replica or preview.char_id in growth or preview.char_id == IGNORED_OPERATOR:
            continue
        for stage in preview.stage_materials.values():
            for prefixes in PREVIEW_FIELDS.values():
                for prefix in prefixes:
                    materials.update(getattr(stage, f"{prefix}_ids"))
    return sorted(materials)


def _exp_groups(table_cfg: TableCfg) -> dict[str, set[str]]:
    groups: dict[str, set[str]] = defaultdict(set)
    for item, row in table_cfg.table("ExpItemDataMap", ExpItemRow).items():
        groups[row.exp_type].add(item)
    for card in table_cfg.table("WeaponExpItemTable", WeaponExpItemRow).values():
        if card.exp_item_id and card.item_exp > 0:
            groups["Weapon"].add(card.exp_item_id)
    return {item: group for group in groups.values() for item in group}


def _drops(reward: RewardRow, item: str, eligible: set[str], hunting: bool) -> dict[str, Any] | None:
    fixed = [bundle for bundle in reward.item_bundles if hunting or bundle.count > 0]
    drops = {bundle.id for bundle in fixed} | {bundle.id for bundle in reward.prob_item_bundles}
    if not eligible.intersection(drops):
        return None
    if item not in drops:
        # 同类型经验卡可以替代，count 只统计当前物品本身。
        return {"count": 0, "via_exp_group": True}
    counts = [bundle.count for bundle in fixed if bundle.id == item]
    # 概率奖励没有固定产量，狩猎奖励表的零数量也是占位值。
    return {"count": sum(counts) if counts and 0 not in counts else None}


def _choices(dungeon: DungeonRow, rewards: dict[str, RewardRow], item: str, eligible: set[str]) -> list[dict[str, Any]]:
    # 客户端按 rewardId、customRewardId 的顺序绑定 A、B，奖励 ID 尾缀未必与槽位相同。
    options: list[dict[str, Any]] = []
    for group, key in (("A", dungeon.reward_id), ("B", dungeon.custom_reward_id)):
        if key and (drop := _drops(_require(rewards, key, "RewardTable"), item, eligible, False)):
            if dungeon.reward_id and dungeon.custom_reward_id:
                drop["group"] = group
            options.append({"stamina": dungeon.cost_stamina, **drop})
    if options:
        return options
    # 同关只展示一次，优先使用可重复狩猎的消耗和产量，避免把首通数量当成每次产量。
    for key, hunting in (
        (dungeon.hunter_mode_reward_id, True),
        (dungeon.first_pass_reward_id, False),
        (dungeon.extra_reward_id, False),
    ):
        if key and (drop := _drops(_require(rewards, key, "RewardTable"), item, eligible, hunting)):
            return [{"stamina": dungeon.hunter_mode_cost_stamina if hunting else dungeon.cost_stamina, **drop}]
    return []


class MaterialDungeons(Dataset):
    """按物品索引有实际产出的副本系列、难度和可选奖励。"""

    @classmethod
    def build(cls, table_cfg: TableCfg) -> dict[str, Any]:
        items = table_cfg.table("ItemTable", ItemRow)
        jumps = table_cfg.table("SystemJumpTable", SystemJumpRow)
        series = table_cfg.table("DungeonSeriesTable", DungeonSeriesRow)
        dungeons = table_cfg.table("DungeonTable", DungeonRow)
        rewards = table_cfg.table("RewardTable", RewardRow)
        exp_groups = _exp_groups(table_cfg)
        category_names = cls._category_names(table_cfg)
        result: dict[str, Any] = {}
        for item_id in _materials(table_cfg):
            item = _require(items, item_id, "ItemTable")
            eligible = exp_groups.get(item_id, {item_id})
            sources: list[dict[str, Any]] = []
            for way_id in item.obtain_way_ids:
                jump = _require(jumps, way_id, "SystemJumpTable")
                if jump.phase_id != "DungeonEntry":
                    continue
                try:
                    args = msgspec.json.decode(jump.phase_args, type=DungeonEntryArgs)
                except msgspec.DecodeError as error:
                    raise DatasetError(f"副本入口 {way_id} 的 phaseArgs 无效：{error}") from error
                series_id = args.dungeon_series_id
                row = _require(series, series_id, "DungeonSeriesTable")
                if args.dungeon_id and args.dungeon_id not in row.include_dungeon_ids:
                    raise DatasetError(f"入口 {way_id} 指定的关卡 {args.dungeon_id} 不在系列 {series_id} 中")
                levels: list[dict[str, Any]] = []
                for key in [args.dungeon_id] if args.dungeon_id else row.include_dungeon_ids:
                    dungeon = _require(dungeons, key, "DungeonTable")
                    if dungeon.dungeon_series_id != series_id:
                        raise DatasetError(f"关卡 {key} 与系列 {series_id} 不匹配")
                    for choice in _choices(dungeon, rewards, item_id, eligible):
                        levels.append(
                            {
                                "id": key,
                                "name": cls.localized_names(dungeon.dungeon_name, table_cfg, f"关卡 {key}"),
                                "difficulty": cls.localized_names(
                                    dungeon.dungeon_level_desc, table_cfg, f"关卡难度 {key}"
                                ),
                                **choice,
                            }
                        )
                if levels:
                    category = row.game_category
                    source: dict[str, Any] = {"id": series_id, "category": category}
                    if category in category_names:
                        source["category_name"] = category_names[category]
                    source["name"] = cls.localized_names(row.name, table_cfg, f"副本系列 {series_id}")
                    source["levels"] = levels
                    sources.append(source)
            if sources:
                name = table_cfg.ref_text(item.name)
                if not name:
                    raise DatasetError(f"培养材料 {item_id} 缺少中文名称")
                result[item_id] = {"name": name, "sources": sources}
        return result

    @classmethod
    def _category_names(cls, table_cfg: TableCfg) -> dict[str, dict[str, str]]:
        types = table_cfg.table("DungeonTypeTable", DungeonTypeRow)
        text = table_cfg.table("TextTable", TextRef)
        # 协议空间的两个分页共用类型标题，另两类使用玩法索引分页标题。
        refs = {
            "dungeon_resource": _require(types, "dungeon_resource", "DungeonTypeTable").enemy_info_title,
            "dungeon_ss": _require(text, "ui_AdventureDungeonPanel_title_specialResource", "TextTable"),
            "dungeon_bossrush": _require(text, "ui_AdventureDungeonPanel_title_boss", "TextTable"),
        }
        return {key: cls.localized_names(ref, table_cfg, f"副本类别 {key}") for key, ref in refs.items()}
