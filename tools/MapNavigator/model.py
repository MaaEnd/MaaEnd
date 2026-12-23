import math
import re
from collections.abc import Mapping
from enum import IntEnum
from pathlib import Path
from typing import TypedDict

try:
    from typing import NotRequired
except ImportError:
    class NotRequired:  # type: ignore[no-redef]
        def __class_getitem__(cls, item):
            return item


BASE_NAV_ZONE_IMAGE_PARTS = {
    "map01base": ("MapLocator", "ValleyIV", "Base.png"),
    "map02base": ("MapLocator", "Wuling", "Base.png"),
    "base01": ("MapLocator", "OMVBase", "OMVBase01.png"),
    "dung01": ("MapLocator", "Dung", "Dung01Base.png"),
    "indie_dg005": ("MapLocator", "IndieDg005", "IndieDg005Base.png"),
    "indie_dg007": ("MapLocator", "IndieDg007", "IndieDg007Base.png"),
    "indie_dg016": ("MapLocator", "IndieDg016", "IndieDg016Base.png"),
}
BASE_NAV_DISPLAY_ZONE_IDS = tuple(BASE_NAV_ZONE_IMAGE_PARTS)


class PathPoint(TypedDict):
    """路径点统一结构，录制与导出都复用该格式。"""

    x: float
    y: float
    action: int
    actions: list[int]
    zone: str
    strict: bool
    required: NotRequired[bool]
    target_tier: NotRequired[str]
    target_deck_y: NotRequired[float]
    find_target: NotRequired[str]
    find_text: NotRequired[list[str]]
    find_stop: NotRequired[str]
    find_arrive: NotRequired[list[float]]
    trigger_node: NotRequired[str]
    interact_text: NotRequired[list[str] | dict[str, str]]
    interact_scan: NotRequired[str]
    interact_rec: NotRequired[bool]
    auto_portal: NotRequired[bool]
    suppress_auto_portal: NotRequired[bool]


class ActionType(IntEnum):
    """轨迹点动作类型。"""

    NONE = -1
    RUN = 0
    SPRINT = 1
    JUMP = 2
    FIGHT = 3
    INTERACT = 4
    PORTAL = 5
    TRANSFER = 6
    COLLECT = 7
    DIG = 8
    NAVMESH = 9
    FIND = 10
    TRIGGER = 11
    JUMP_PAD = 12


ACTION_COLORS: dict[int, str] = {
    ActionType.NONE: "#64748b",
    ActionType.RUN: "#3498db",
    ActionType.SPRINT: "#e67e22",
    ActionType.JUMP: "#e74c3c",
    ActionType.FIGHT: "#9b59b6",
    ActionType.INTERACT: "#2ecc71",
    ActionType.PORTAL: "#facc15",
    ActionType.TRANSFER: "#fb7185",
    ActionType.COLLECT: "#22d3ee",
    ActionType.DIG: "#a16207",
    ActionType.NAVMESH: "#14b8a6",
    ActionType.FIND: "#e11d48",
    ActionType.TRIGGER: "#84cc16",
    ActionType.JUMP_PAD: "#f472b6",
}

ACTION_NAMES: dict[int, str] = {
    ActionType.NONE: "None",
    ActionType.RUN: "Run",
    ActionType.SPRINT: "Sprint",
    ActionType.JUMP: "Jump",
    ActionType.FIGHT: "Fight",
    ActionType.INTERACT: "Interact",
    ActionType.PORTAL: "Portal",
    ActionType.TRANSFER: "Transfer",
    ActionType.COLLECT: "Collect",
    ActionType.DIG: "Dig",
    ActionType.NAVMESH: "Navmesh",
    ActionType.FIND: "Find",
    ActionType.TRIGGER: "Trigger",
    ActionType.JUMP_PAD: "JumpPad",
}

ACTION_TOKENS: dict[int, str] = {
    ActionType.RUN: "RUN",
    ActionType.SPRINT: "SPRINT",
    ActionType.JUMP: "JUMP",
    ActionType.FIGHT: "FIGHT",
    ActionType.INTERACT: "INTERACT",
    ActionType.PORTAL: "PORTAL",
    ActionType.TRANSFER: "TRANSFER",
    ActionType.COLLECT: "COLLECT",
    ActionType.DIG: "DIG",
    ActionType.NAVMESH: "NAVMESH",
    ActionType.FIND: "FIND",
    ActionType.TRIGGER: "TRIGGER",
    ActionType.JUMP_PAD: "JUMP_PAD",
}

ACTION_NAME_LOOKUP: dict[str, int] = {
    "NONE": int(ActionType.NONE),
    "RUN": int(ActionType.RUN),
    "SPRINT": int(ActionType.SPRINT),
    "JUMP": int(ActionType.JUMP),
    "FIGHT": int(ActionType.FIGHT),
    "INTERACT": int(ActionType.INTERACT),
    "PORTAL": int(ActionType.PORTAL),
    "TRANSFER": int(ActionType.TRANSFER),
    "COLLECT": int(ActionType.COLLECT),
    "DIG": int(ActionType.DIG),
    "NAVMESH": int(ActionType.NAVMESH),
    "FIND": int(ActionType.FIND),
    "TRIGGER": int(ActionType.TRIGGER),
    "JUMP_PAD": int(ActionType.JUMP_PAD),
}
ACTION_MENU_TYPES: tuple[ActionType, ...] = (
    ActionType.RUN,
    ActionType.SPRINT,
    ActionType.JUMP,
    ActionType.FIGHT,
    ActionType.INTERACT,
    ActionType.PORTAL,
    ActionType.TRANSFER,
    ActionType.JUMP_PAD,
    ActionType.COLLECT,
    ActionType.DIG,
    ActionType.NAVMESH,
    ActionType.FIND,
    ActionType.TRIGGER,
)
ACTION_MENU_NAMES: tuple[str, ...] = tuple(ACTION_NAMES[action_type] for action_type in ACTION_MENU_TYPES)
INVALID_ZONE_IDS = {"NONE", "NULL", "N/A"}


def _normalize_action_chain(actions: list[int]) -> list[int]:
    non_run_actions = [action for action in actions if action not in (int(ActionType.NONE), int(ActionType.RUN))]
    if non_run_actions:
        return non_run_actions
    return [int(ActionType.RUN)]


def try_parse_action_type(value: object) -> int | None:
    """宽松解析动作值，兼容数字、枚举名和 UI 展示名。"""
    if isinstance(value, ActionType):
        return int(value)
    if isinstance(value, bool):
        return None
    if isinstance(value, int):
        try:
            return int(ActionType(value))
        except ValueError:
            return None
    if isinstance(value, float) and value.is_integer():
        return try_parse_action_type(int(value))
    if not isinstance(value, str):
        return None

    text = value.strip()
    if not text:
        return None
    if re.fullmatch(r"-?\d+", text):
        return try_parse_action_type(int(text))

    upper_text = text.upper()
    if upper_text in ACTION_NAME_LOOKUP:
        return ACTION_NAME_LOOKUP[upper_text]

    for action_type, display_name in ACTION_NAMES.items():
        if display_name.upper() == upper_text:
            return int(action_type)
    return None


def coerce_action_type(value: object, default: int = int(ActionType.RUN)) -> int:
    parsed = try_parse_action_type(value)
    return default if parsed is None else parsed


def coerce_action_chain(value: object, default: int = int(ActionType.RUN)) -> list[int]:
    if isinstance(value, (list, tuple)):
        actions = [parsed for item in value if (parsed := try_parse_action_type(item)) is not None]
        return _normalize_action_chain(actions or [default])

    return _normalize_action_chain([coerce_action_type(value, default=default)])


def normalize_zone_id(value: object, default: str = "") -> str:
    if not isinstance(value, str):
        return default

    zone_id = value.strip()
    if not zone_id:
        return default
    if zone_id.upper() in INVALID_ZONE_IDS:
        return default
    return zone_id


def get_point_actions(point: PathPoint) -> list[int]:
    fallback_action = coerce_action_type(point.get("action"), default=int(ActionType.RUN))
    return coerce_action_chain(point.get("actions"), default=fallback_action)


def get_display_action(actions: list[int]) -> int:
    normalized_actions = _normalize_action_chain(actions)
    return normalized_actions[-1]


def set_point_actions(point: PathPoint, actions: list[int]) -> None:
    normalized_actions = coerce_action_chain(actions, default=int(ActionType.RUN))
    point["actions"] = normalized_actions
    point["action"] = get_display_action(normalized_actions)


def set_manual_point_actions(point: PathPoint, actions: list[int]) -> None:
    set_point_actions(point, actions)
    point.pop("auto_portal", None)
    if get_point_actions(point) == [int(ActionType.RUN)]:
        point["suppress_auto_portal"] = True
    else:
        point.pop("suppress_auto_portal", None)


def coerce_strict_arrival(value: object, default: bool = False) -> bool:
    if isinstance(value, bool):
        return value
    if isinstance(value, int):
        if value in (0, 1):
            return bool(value)
        return default
    if isinstance(value, float) and value.is_integer():
        return coerce_strict_arrival(int(value), default=default)
    if not isinstance(value, str):
        return default

    text = value.strip().lower()
    if text in {"true", "1", "yes", "y", "on"}:
        return True
    if text in {"false", "0", "no", "n", "off"}:
        return False
    return default


def export_action_token(value: object) -> str:
    return ACTION_TOKENS.get(coerce_action_type(value), "RUN")


def coerce_find_text(value: object) -> list[str]:
    """find_text 只认非空字符串表：单个字符串按一项处理，其他形状一律当没写。"""
    if isinstance(value, str):
        text = value.strip()
        return [text] if text else []
    if not isinstance(value, list):
        return []
    texts: list[str] = []
    for item in value:
        if not isinstance(item, str):
            return []
        text = item.strip()
        if not text:
            return []
        texts.append(text)
    return texts


def coerce_find_arrive(value: object) -> list[float]:
    """find_arrive 只认两个有限数字的坐标：其他形状一律当没写。"""
    if isinstance(value, bool) or not isinstance(value, (list, tuple)) or len(value) != 2:
        return []
    numbers: list[float] = []
    for item in value:
        if isinstance(item, bool) or not isinstance(item, (int, float)):
            return []
        number = float(item)
        if not math.isfinite(number):
            return []
        numbers.append(number)
    return numbers


def find_fields_of(point: PathPoint) -> dict[str, object]:
    """FIND 点要带出去的字段，任何一个没写就整个不出现在导出结果里。"""
    fields: dict[str, object] = {}
    target = str(point.get("find_target", "") or "").strip()
    if target:
        fields["find_target"] = target
    texts = coerce_find_text(point.get("find_text"))
    if texts:
        fields["find_text"] = texts
    stop = str(point.get("find_stop", "") or "").strip()
    if stop:
        fields["find_stop"] = stop
    arrive = coerce_find_arrive(point.get("find_arrive"))
    if arrive:
        fields["find_arrive"] = arrive
    return fields


def _apply_find_fields(point: PathPoint, normalized: PathPoint) -> None:
    for key, value in find_fields_of(point).items():
        normalized[key] = value  # type: ignore[literal-required]


def trigger_node_of(point: PathPoint) -> str:
    value = point.get("trigger_node", "")
    return value.strip() if isinstance(value, str) else ""


def coerce_interact_text(value: object) -> list[str] | dict[str, str]:
    if not isinstance(value, dict):
        return coerce_find_text(value)
    node = value.get("node")
    return {"node": node.strip()} if isinstance(node, str) and node.strip() else {}


def interact_fields_of(point: PathPoint) -> dict[str, object]:
    fields: dict[str, object] = {}
    text = coerce_interact_text(point.get("interact_text"))
    if text:
        fields["interact_text"] = text
    scan = str(point.get("interact_scan", "") or "").strip()
    if scan:
        fields["interact_scan"] = scan
    if point.get("interact_rec") is True:
        fields["interact_rec"] = True
    return fields


def _sync_portal_flags(point: PathPoint) -> None:
    if bool(point.get("auto_portal")) and get_point_actions(point) == [int(ActionType.PORTAL)]:
        point["auto_portal"] = True
    else:
        point.pop("auto_portal", None)

    if bool(point.get("suppress_auto_portal")) and get_point_actions(point) == [int(ActionType.RUN)]:
        point["suppress_auto_portal"] = True
    else:
        point.pop("suppress_auto_portal", None)


def map_zone_of(zone_id: str, map_zones: Mapping[str, str] | None) -> str:
    """zone 所在地图的底图区名; 表里没有的区就是它自己。"""
    return map_zones.get(zone_id, zone_id) if map_zones else zone_id


def assign_point_frames(points: list[PathPoint], map_zones: Mapping[str, str]) -> list[PathPoint]:
    """导入的点按运行时口径定坐标系: 写了 target_tier 的在那一层上, 其余在所在地图的底图上。"""
    return [
        {**point, "zone": point.get("target_tier") or map_zone_of(point.get("zone", ""), map_zones)} for point in points
    ]


def normalize_path_points(points: list[PathPoint], map_zones: Mapping[str, str] | None = None) -> list[PathPoint]:
    """
    统一清洗轨迹点，并自动在跨地图边界补 PORTAL 动作。

    已存在的 PORTAL 点会被保留；边界点会被强制标成 PORTAL。
    """
    normalized: list[PathPoint] = []
    for point in points:
        action_chain = coerce_action_chain(
            point.get("actions"),
            default=coerce_action_type(point.get("action"), default=int(ActionType.RUN)),
        )
        normalized_point: PathPoint = {
            "x": round(float(point["x"]), 2),
            "y": round(float(point["y"]), 2),
            "action": get_display_action(action_chain),
            "actions": action_chain,
            "zone": normalize_zone_id(point.get("zone", "")),
            "strict": coerce_strict_arrival(point.get("strict"), default=False),
        }
        target_tier = normalize_zone_id(point.get("target_tier", ""))
        if target_tier:
            normalized_point["target_tier"] = target_tier
        target_deck_y = point.get("target_deck_y")
        if not isinstance(target_deck_y, bool):
            try:
                normalized_deck_y = float(target_deck_y)
            except (TypeError, ValueError):
                pass
            else:
                if math.isfinite(normalized_deck_y):
                    normalized_point["target_deck_y"] = normalized_deck_y
        if bool(point.get("required")):
            normalized_point["required"] = True
        _apply_find_fields(point, normalized_point)
        trigger_node = trigger_node_of(point)
        if trigger_node:
            normalized_point["trigger_node"] = trigger_node
        normalized_point.update(interact_fields_of(point))  # type: ignore[typeddict-item]
        if bool(point.get("auto_portal")):
            normalized_point["auto_portal"] = True
        if bool(point.get("suppress_auto_portal")):
            normalized_point["suppress_auto_portal"] = True
        _sync_portal_flags(normalized_point)
        normalized.append(normalized_point)

    boundary_indices: set[int] = set()
    for idx in range(len(normalized) - 1):
        current_zone = normalized[idx]["zone"]
        next_zone = normalized[idx + 1]["zone"]
        if current_zone and next_zone and map_zone_of(current_zone, map_zones) != map_zone_of(next_zone, map_zones):
            boundary_indices.add(idx)
            boundary_indices.add(idx + 1)

    for idx, point in enumerate(normalized):
        actions = get_point_actions(point)
        is_boundary_point = idx in boundary_indices

        if is_boundary_point:
            if bool(point.get("suppress_auto_portal")):
                point.pop("auto_portal", None)
                _sync_portal_flags(point)
                continue

            if actions != [int(ActionType.PORTAL)]:
                set_point_actions(point, [int(ActionType.PORTAL)])
                point["auto_portal"] = True
            _sync_portal_flags(point)
            continue

        if bool(point.get("auto_portal")) and actions == [int(ActionType.PORTAL)]:
            set_point_actions(point, [int(ActionType.RUN)])
        point.pop("auto_portal", None)
        point.pop("suppress_auto_portal", None)

    merged: list[PathPoint] = []
    for point in normalized:
        if (
            merged
            and merged[-1]["x"] == point["x"]
            and merged[-1]["y"] == point["y"]
            and merged[-1]["zone"] == point["zone"]
            and merged[-1]["strict"] == point["strict"]
            and bool(merged[-1].get("required")) == bool(point.get("required"))
            and merged[-1].get("target_tier", "") == point.get("target_tier", "")
            and merged[-1].get("target_deck_y") == point.get("target_deck_y")
            and find_fields_of(merged[-1]) == find_fields_of(point)
            and trigger_node_of(merged[-1]) == trigger_node_of(point)
            and interact_fields_of(merged[-1]) == interact_fields_of(point)
        ):
            merged_auto_portal = bool(merged[-1].get("auto_portal")) or bool(point.get("auto_portal"))
            merged_suppressed = bool(merged[-1].get("suppress_auto_portal")) or bool(point.get("suppress_auto_portal"))
            set_point_actions(merged[-1], get_point_actions(merged[-1]) + get_point_actions(point))
            if merged_auto_portal:
                merged[-1]["auto_portal"] = True
            if merged_suppressed:
                merged[-1]["suppress_auto_portal"] = True
            _sync_portal_flags(merged[-1])
            continue
        merged.append(point)

    return merged


class PathRecorder:
    """录制阶段的数据累积器，负责基础去抖和动作/区域切换保留。"""

    def __init__(self) -> None:
        self.recorded_path: list[PathPoint] = []

    def add_waypoint(self, x: float, y: float, action: int, zone_id: str = "", strict: bool = False) -> None:
        zone_name = normalize_zone_id(zone_id)
        if not zone_name:
            return
        self.recorded_path.append(
            {
                "x": round(x, 2),
                "y": round(y, 2),
                "action": action,
                "actions": [int(action)],
                "zone": zone_name,
                "strict": strict,
            }
        )

    def update(self, current_x: float, current_y: float, current_action: int, zone_id: str = "") -> None:
        zone_name = normalize_zone_id(zone_id)
        if not zone_name:
            return

        if not self.recorded_path:
            self.add_waypoint(current_x, current_y, current_action, zone_name)
            return

        last_wp = self.recorded_path[-1]
        dx = current_x - last_wp["x"]
        dy = current_y - last_wp["y"]
        dist = math.hypot(dx, dy)

        # 保留尽量完整的原始轨迹，仅过滤亚像素级噪声。
        if dist > 0.5 or current_action != last_wp["action"] or zone_name != last_wp["zone"]:
            self.add_waypoint(current_x, current_y, current_action, zone_name)


def resolve_zone_image(zone_id: str, map_image_dir: Path) -> Path | None:
    """
    将 zone_id 映射到地图文件路径。

    支持以下命名模式：
    - MapLocator: Region_L{level}_{tier} -> MapLocator/Region/Lv{level:03d}Tier{tier}.png
    - MapLocator: Region_Base -> MapLocator/Region/Base.png
    - 回退扫描：MapLocator 任意子目录下 `{zone_id}.png`
    """
    normalized_zone_id = normalize_zone_id(zone_id)
    if not normalized_zone_id:
        return None
    if not map_image_dir.exists():
        return None

    alias_parts = BASE_NAV_ZONE_IMAGE_PARTS.get(normalized_zone_id)
    alias_path = map_image_dir.joinpath(*alias_parts) if alias_parts is not None else None
    if alias_path is not None and alias_path.exists():
        return alias_path

    map_locator_dir = map_image_dir if map_image_dir.name.lower() == "maplocator" else map_image_dir / "MapLocator"

    level_match = re.match(r"^(\w+?)_L(\d+)_(\d+)$", normalized_zone_id)
    if level_match:
        region, level, tier = level_match.group(1), int(level_match.group(2)), level_match.group(3)
        candidate = map_locator_dir / region / f"Lv{level:03d}Tier{tier}.png"
        if candidate.exists():
            return candidate

    base_match = re.match(r"^(\w+?)_Base$", normalized_zone_id)
    if base_match:
        region = base_match.group(1)
        candidate = map_locator_dir / region / "Base.png"
        if candidate.exists():
            return candidate

    if not map_locator_dir.exists():
        return None

    for sub_dir in map_locator_dir.iterdir():
        if not sub_dir.is_dir():
            continue
        candidate = sub_dir / f"{normalized_zone_id}.png"
        if candidate.exists():
            return candidate

    return None
