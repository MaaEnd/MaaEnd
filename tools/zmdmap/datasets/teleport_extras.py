"""会客室传送台、牧场、独立子图和帝江号地图入口（``teleport_extras.json``）。

``points`` 从 ``LevelMapMark`` 取会客室传送台和牧场地图标记，按 ``MapMarkTempTable`` 取五语名和
启用时的图标名 ``icon``，用 ``MapTeleportValidationDataTable`` 核对传送目的地关卡。坐标取 ``basicData.pos``。
``links`` 从 ``UILevelMapLoadConfig`` 取类型 1 且指向独立地图（``basic.isSingleLevel``）的切图箭头。
``display_tier`` 取 ``displayTierId``，正值表示只在对应层显示，未指定时按游戏界面规则视为 0（地表）。
``default_visible`` 保留 ``defaultVisible`` 的配置原值。
两者的世界坐标入库时都换成所在底图的像素。
``ship_map`` 的目标关卡取 ``SpaceshipConst.baseSceneName``，名称取 ``LevelDescTable.showName``，
坐标轴旋转和最小缩放倍率取目标关卡的 ``UILevelMapLoadConfig.basic``。
地图按钮的可见文字 ``button_names`` 取 ``TextTable.ui_MapPanelNew_ship``。
"""

from typing import Any

import msgspec

from ..utils.errors import LocalDataError
from ..utils.game_data import level_of, map_of_level
from ..utils.inputs import JsonData, TableCfg
from ..utils.log import logger
from ..utils.tables import (
    LevelDescRow,
    LevelMap,
    LevelMark,
    MapMarkTemplateRow,
    MapTeleportValidation,
    SpaceshipConst,
    TextRef,
)
from .base import Dataset, DatasetError

TELEPORT_MARK_KINDS = {
    "mark_ss_reception_teleport": "reception",
    "mark_bd_ranch_region": "ranch",
}
MAP_LINK_TYPE = 1
SHIP_BUTTON_TEXT_KEY = "ui_MapPanelNew_ship"


class TeleportExtras(Dataset):
    """补充地图传送标记、独立子图和帝江号地图入口。"""

    needs_projection = True
    projection_containers = ("points", "links")

    @classmethod
    def build(cls, table_cfg: TableCfg, json_data: JsonData) -> dict[str, Any]:
        points = cls._build_points(table_cfg, json_data)
        links = cls._build_links(json_data)
        ship_map = cls._build_ship_map(table_cfg, json_data)
        logger.info(f"Built maaend teleport_extras: {len(points)} points, {len(links)} links")
        return {"points": points, "links": links, "ship_map": ship_map}

    @classmethod
    def _build_points(cls, table_cfg: TableCfg, json_data: JsonData) -> list[dict[str, Any]]:
        level_marks = json_data.config("LevelMapMark", dict[str, list[LevelMark]])
        levels = json_data.level_index()
        templates = table_cfg.table("MapMarkTempTable", MapMarkTemplateRow)
        teleports = json_data.config("MapTeleportValidationDataTable", MapTeleportValidation).teleport_validation_datas

        points: list[dict[str, Any]] = []
        for group_id, marks in level_marks.items():
            for mark in marks:
                basic = mark.basic_data
                kind = TELEPORT_MARK_KINDS.get(basic.template_id)
                if kind is None:
                    continue

                label = f"地图传送标记 {basic.mark_inst_id}"
                level_id = level_of(levels, group_id)
                if level_id is None:
                    raise DatasetError(f"{label} 所在分组 {group_id} 没有对应关卡")
                teleport_id = mark.detailed_data.teleport_validation_id
                teleport = teleports.get(teleport_id) if teleport_id else None
                if teleport is None:
                    raise DatasetError(f"{label} 的传送验证 id {teleport_id!r} 不在 MapTeleportValidationDataTable 里")
                if teleport.scene_id != level_id:
                    raise DatasetError(f"{label} 位于 {level_id}，传送目的地关卡是 {teleport.scene_id!r}")

                template = templates.get(basic.template_id)
                if template is None:
                    raise DatasetError(f"{label} 的模板 {basic.template_id} 不在 MapMarkTempTable 里")
                if not template.active_icon:
                    raise DatasetError(f"{label} 的模板 {basic.template_id} 缺少 activeIcon")
                names = cls.plain_names(cls.localized_names(template.name, table_cfg, label), label)
                points.append(
                    {
                        "id": basic.mark_inst_id,
                        "kind": kind,
                        "icon": template.active_icon,
                        "level": level_id,
                        "map": map_of_level(level_id),
                        "x": basic.pos.x,
                        "z": basic.pos.z,
                        "names": names,
                        "teleport_id": teleport_id,
                    }
                )
        return sorted(points, key=lambda point: (point["level"], point["id"]))

    @staticmethod
    def _build_links(json_data: JsonData) -> list[dict[str, Any]]:
        maps = {level_id: json_data.level(level_id, LevelMap) for level_id in json_data.map_level_ids()}
        links: list[dict[str, Any]] = []
        for level_id, level_map in maps.items():
            for element_id, element in sorted(level_map.static_elements.items()):
                if element.type != MAP_LINK_TYPE:
                    continue
                target_level = element.target_level_id
                target_map = maps.get(target_level) if target_level else None
                if target_map is None:
                    raise DatasetError(f"切图箭头 {element_id} 的目标关卡 {target_level!r} 没有地图配置")
                if not target_map.basic.is_single_level:
                    continue
                if element.direction_angle is None:
                    raise DatasetError(f"切图箭头 {element_id} 缺少 directionAngle")
                if element.default_visible is None:
                    raise DatasetError(f"切图箭头 {element_id} 缺少 defaultVisible")
                links.append(
                    {
                        "id": element_id,
                        "level": level_id,
                        "map": map_of_level(level_id),
                        "target_level": target_level,
                        "x": element.position.x,
                        "z": element.position.z,
                        "direction": element.direction_angle,
                        "display_tier": element.display_tier_id or 0,
                        "default_visible": element.default_visible,
                    }
                )
        return links

    @classmethod
    def _build_ship_map(cls, table_cfg: TableCfg, json_data: JsonData) -> dict[str, Any]:
        # SpaceshipConst 的配置字段直接放在文件的最外层。
        try:
            spaceship = msgspec.convert(table_cfg.raw_table("SpaceshipConst"), type=SpaceshipConst)
        except msgspec.ValidationError as error:
            raise LocalDataError(f"SpaceshipConst 的结构与预期不符：{error}") from error
        level_id = spaceship.base_scene_name
        if not level_id:
            raise DatasetError("SpaceshipConst 缺少 baseSceneName")

        level_desc = table_cfg.table("LevelDescTable", LevelDescRow).get(level_id)
        if level_desc is None:
            raise DatasetError(f"帝江号地图关卡 {level_id} 不在 LevelDescTable 里")
        label = f"帝江号地图关卡 {level_id}"
        names = cls.plain_names(cls.localized_names(level_desc.show_name, table_cfg, label), label)
        basic = json_data.level(level_id, LevelMap).basic
        if basic.need_inverse_xz is None or basic.min_scale is None:
            raise DatasetError(f"{label} 的地图配置缺少 needInverseXZ 或 minScale")

        button_label = "帝江号地图按钮"
        button_ref = table_cfg.table("TextTable", TextRef).get(SHIP_BUTTON_TEXT_KEY)
        if button_ref is None:
            raise DatasetError(f"{button_label} 的文字 {SHIP_BUTTON_TEXT_KEY} 不在 TextTable 里")
        button_names = cls.plain_names(cls.localized_names(button_ref, table_cfg, button_label), button_label)
        return {
            "level": level_id,
            "map": map_of_level(level_id),
            "names": names,
            "button_names": button_names,
            "inverse_xz": basic.need_inverse_xz,
            "min_scale": basic.min_scale,
        }
