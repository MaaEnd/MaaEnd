"""定位协议核心和据点所用的底图参考位置（``teleport_cores.json``）。

从 ``UILevelMapLoadConfig`` 的 ``staticElements`` 取类型 3（用于查找附近的协议核心）和 4（据点）。
前者用关卡 ID 标识，后者用 ``SettlementBasicDataTable`` 的据点 ID 和五语名称。
``points`` 保存标记类型、关卡、底图和 x/z 世界坐标，供下游在标记附近识别传送图标。
``levels`` 保存 ``LevelDescTable`` 里的关卡五语名称。
"""

from typing import Any

from ..utils.game_data import map_of_level
from ..utils.inputs import JsonData, TableCfg
from ..utils.log import logger
from ..utils.tables import LevelDescRow, LevelMap, SettlementRow
from .base import Dataset, DatasetError

HUB_MARK_TYPE = 3
SETTLEMENT_MARK_TYPE = 4


class TeleportCores(Dataset):
    """协议核心与据点传送图标（``teleport_cores.json``）。"""

    needs_projection = True
    projection_containers = ("points",)

    @classmethod
    def build(cls, table_cfg: TableCfg, json_data: JsonData) -> dict[str, Any]:
        level_desc = table_cfg.table("LevelDescTable", LevelDescRow)
        settlements = table_cfg.table("SettlementBasicDataTable", SettlementRow)
        levels: dict[str, Any] = {}
        points: list[dict[str, Any]] = []
        for level_id in json_data.map_level_ids():
            level_map = json_data.level(level_id, LevelMap)
            for element_id, element in sorted(level_map.static_elements.items()):
                if element.type == HUB_MARK_TYPE:
                    if element.region_level_id != level_id:
                        raise DatasetError(f"基建标记 {element_id} 的所属关卡 {element.region_level_id!r} 与 {level_id} 不符")
                    point_id, kind = level_id, "hub"
                    names: dict[str, str] = {}
                elif element.type == SETTLEMENT_MARK_TYPE:
                    point_id, kind = element.settlement_id, "settlement"
                    settlement = settlements.get(point_id)
                    if settlement is None:
                        raise DatasetError(f"据点标记 {element_id} 的据点 {point_id!r} 不在 SettlementBasicDataTable 里")
                    label = f"据点 {point_id}"
                    names = cls.plain_names(cls.localized_names(settlement.settlement_name, table_cfg, label), label)
                else:
                    continue

                if level_id not in levels:
                    desc = level_desc.get(level_id)
                    if desc is None:
                        raise DatasetError(f"关卡 {level_id} 不在 LevelDescTable 里")
                    label = f"关卡 {level_id}"
                    levels[level_id] = {
                        "names": cls.plain_names(cls.localized_names(desc.show_name, table_cfg, label), label)
                    }
                points.append(
                    {
                        "id": point_id,
                        "kind": kind,
                        "level": level_id,
                        "map": map_of_level(level_id),
                        "x": element.position.x,
                        "z": element.position.z,
                        "names": names,
                    }
                )

        if not points:
            raise DatasetError("地图配置里没有协议核心的参考位置或据点标记")
        logger.info(f"Built maaend teleport_cores: {len(points)} points")
        return {"levels": levels, "points": points}
