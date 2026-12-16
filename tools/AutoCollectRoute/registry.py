"""AutoCollect 路线登记表 -> 调度节点、任务选项与五语文案。"""

import json
import math
import re
from collections import Counter
from collections.abc import Callable, Iterable
from dataclasses import dataclass, field
from itertools import groupby
from pathlib import Path
from typing import Any

import json5

PROJECT_ROOT = Path(__file__).resolve().parents[2]
REGISTRY_PATH = PROJECT_ROOT / "tools" / "AutoCollectRoute" / "routes.json"
COLLECT_POINTS_PATH = PROJECT_ROOT / "tools" / "zmdmap" / "data" / "collect_points.json"
ROUTE_DIR = PROJECT_ROOT / "assets" / "resource" / "pipeline" / "AutoCollect"
DISPATCH_PATH = ROUTE_DIR / "Dispatch.json"
TASK_PATH = PROJECT_ROOT / "assets" / "tasks" / "AutoCollect.json"
LOCALE_DIR = PROJECT_ROOT / "assets" / "locales" / "interface"
SCENE_INTERFACE_DIR = PROJECT_ROOT / "assets" / "resource" / "pipeline" / "Interface"

LOCALES = ("zh_cn", "zh_tw", "en_us", "ja_jp", "ko_kr")
GENERATED_FILES = (DISPATCH_PATH, TASK_PATH, *(LOCALE_DIR / f"{locale}.json" for locale in LOCALES))
KINDS = ("rare", "common")
KIND_DEFAULT_LIMITS = {"rare": 32, "common": 0}
RARE_SHOWING_TYPE = "Nurturance"

HAND_WRITTEN_OPTIONS = (
    "AutoCollectSchedule",
    "AutoCollectStashBackpackSubTask",
    "AutoCollectMidSweepStash",
    "AutoCollectMidSweepStashEvery",
    "AutoCollectMode",
    "AutoCollectTargetInventory",
    "AutoCollectSkipEmptyStock",
)
# 存量区域的 MapIcons 图标名 -> (collect_points.json 中的点位类型前缀, 图标重叠时选择列表项的模板)
STOCK_ICONS = {
    "RareCollectArea": ("int_doodad_core_plant_rabbithole", "AutoCollect/RareCollectListEntry.png"),
    "RareMineralArea": ("int_doodad_core_spcstone", "AutoCollect/RareMineralListEntry.png"),
}
STOCK_ICON_NAMES = {"RareCollectArea": "稀有采集物区", "RareMineralArea": "稀有矿物区"}
# 生成路线时，采集点这个距离以内的区域写入登记表
STOCK_AREA_RADIUS = 15.0
# 登记的区域坐标与 collect_points.json 中区域点位允许的偏差
STOCK_AREA_MATCH_PX = 1.0
REGION_MAPS = {"ValleyIV": "map01", "Wuling": "map02"}
STOCK_PANEL_COUNT_ROI = [1120, 160, 105, 40]
STOCK_PANEL_TIMEOUT_MS = 5000
STOCK_PANEL_RATE_LIMIT_MS = 250
STOCK_PANEL_EXIT = ["AutoCollectStockPanelClose", "AutoCollectStockPanelLeave"]
# 关闭详情面板后等右侧面板区域静止：确认回到地图后再等（PanelGone），无法确认时动作后等（PanelClose）
STOCK_PANEL_FREEZE = {"time": 300, "target": [940, 45, 320, 555]}
# 区域节点命中时记下：当前要点开的区域，以及它存量不足时接着检查的节点（下一片区域或停用路线）
STOCK_ANCHOR_AREA = "AutoCollectStockArea"
STOCK_ANCHOR_AFTER = "AutoCollectStockAfter"
# 打开地图或停用路线失败时，照常执行路线并返回调度。
STOCK_ABORTED = "AutoCollectStockCheckAborted"
# 找不到区域图标时，照常执行路线并返回调度。
STOCK_KEPT = "AutoCollectStockKept"
HAND_WRITTEN_KEYS = (
    "option.AutoCollectMode.",
    "option.AutoCollectTargetInventory.description",
    "option.AutoCollectTargetInventory.label",
    "option.AutoCollectTargetInventory.pattern_msg",
)
GENERATED_TASK_KEYS = ("task.AutoCollect.item.", "task.AutoCollect.route.")
REFERENCE_GLOBS = (
    "assets/tasks/**/*.json",
    "assets/resource*/pipeline/**/*.json",
    "tests/*/*.json",
    "tests/*/*/*.json",
)
NODE_NAME = re.compile(r"AutoCollect[A-Za-z0-9_]+")

KIND_LABELS = {
    "rare": {
        "zh_cn": "稀有采集物",
        "zh_tw": "稀有採集物",
        "en_us": "Rare collectibles",
        "ja_jp": "レア採集物",
        "ko_kr": "희귀 채집물",
    },
    "common": {
        "zh_cn": "一般采集物",
        "zh_tw": "一般採集物",
        "en_us": "Common collectibles",
        "ja_jp": "一般採集物",
        "ko_kr": "일반 채집물",
    },
}
ROUTE_LABELS = {
    "zh_cn": "采集{name}",
    "zh_tw": "採集{name}",
    "en_us": "Collecting {name}",
    "ja_jp": "{name}を採集",
    "ko_kr": "{name} 채집",
}
ROUTE_NUMBERED = {
    "zh_cn": "{name}（路线{n}）",
    "zh_tw": "{name}（路線{n}）",
    "en_us": "{name} (route {n})",
    "ja_jp": "{name}（ルート{n}）",
    "ko_kr": "{name} (경로 {n})",
}
FAILED_TEXTS = {
    "zh_cn": "{name}采集失败",
    "zh_tw": "{name}採集失敗",
    "en_us": "{name} collection failed",
    "ja_jp": "{name}：採集失敗",
    "ko_kr": "{name} 채집 실패",
}
FAILED_STYLE = '<span style="color: red; font-weight: bold;">{}</span>'
SKIPPED_TEXTS = {
    "zh_cn": "{name} 库存已达目标，本次跳过",
    "zh_tw": "{name} 庫存已達目標，本次跳過",
    "en_us": "{name} — target inventory reached, skipped this run",
    "ja_jp": "{name} 在庫が目標に達したため、今回はスキップします",
    "ko_kr": "{name} 재고가 목표에 도달하여 이번에는 건너뜁니다",
}
STOCK_EMPTY_TEXTS = {
    "zh_cn": "{name}跳过",
    "zh_tw": "{name}跳過",
    "en_us": "Skipped: {name}",
    "ja_jp": "スキップ：{name}",
    "ko_kr": "건너뜀: {name}",
}


class RegistryError(ValueError):
    """登记表与采集物数据或路线文件对不上。"""


@dataclass(frozen=True)
class Item:
    id: str
    key: str
    icon: str
    kind: str
    names: dict[str, str]

    @property
    def series(self) -> str:
        """去掉末尾阶数/变体号：item_plant_mushroom_1_2 -> item_plant_mushroom_1"""
        return self.id.rsplit("_", 1)[0]

    @property
    def grade(self) -> int:
        tail = self.id.rsplit("_", 1)[-1]
        return int(tail) if tail.isdigit() else 0


@dataclass(frozen=True)
class StockArea:
    """路线经过的一片稀有采集物区或稀有矿物区：地图图标名、底图坐标，以及需要另开的子区域地图。"""

    icon: str
    at: tuple[float, float]
    # 子区域名，对应 SceneEnterMap<区域><子区域>；为空时用传送所在的子区域地图
    map: str | None = None

    @property
    def list_entry(self) -> str:
        return STOCK_ICONS[self.icon][1]


@dataclass(frozen=True)
class Route:
    id: str
    region: str
    items: tuple[Item, ...]
    number: int
    # 登记表声明的存量区域；为空时不做存量检查
    stock_areas: tuple[StockArea, ...] = ()

    @property
    def stem(self) -> str:
        return route_stem(self.region, self.items)


@dataclass
class Group:
    region: str
    item: Item
    routes: list[Route] = field(default_factory=list)

    @property
    def node(self) -> str:
        return f"__AutoCollect{self.region}{self.item.key}"


# zmdmap 数据与 locale 是机器写出的严格 JSON，体积大，用 json 读；手写的配置按 JSONC 读
def read_json(path: Path) -> Any:
    return json.loads(path.read_text(encoding="utf-8"))


def read_jsonc(path: Path) -> Any:
    return json5.loads(path.read_text(encoding="utf-8"))


def write_json(path: Path, data: Any) -> None:
    text = json.dumps(data, ensure_ascii=False, indent=4)
    if path == DISPATCH_PATH:
        text = add_stock_comments(text)
    path.write_text(text + "\n", encoding="utf-8", newline="\n")


def add_stock_comments(text: str) -> str:
    """为存量 OCR 节点保留完整界面文本。"""
    stock_indent = None
    output = []
    for line in text.split("\n"):
        stripped = line.lstrip()
        indent = line.removesuffix(stripped)
        if stripped in ('"AutoCollectStockPanelEmpty": {', '"AutoCollectStockPanelStocked": {'):
            stock_indent = len(indent)
        elif stock_indent is not None and len(indent) <= stock_indent:
            stock_indent = None
        elif stock_indent is not None and stripped == '"expected": [':
            output.append(f"{indent}// 完整文本为「当前存量/上限」（如 0/8、7/8、10/8），上限可能漏读，只判断斜杠左侧的存量。")
        output.append(line)
    return "\n".join(output)


def to_pascal(text: str) -> str:
    return "".join(part[:1].upper() + part[1:] for part in re.split(r"[^A-Za-z0-9]+", text.replace("'s", "")) if part)


def route_kind(info: dict[str, Any]) -> str:
    """采集物归哪类：看主产物的展示分类。"""
    return "rare" if info["showing_type"] == RARE_SHOWING_TYPE else "common"


def route_stem(region: str, items: Iterable[Item]) -> str:
    return region + "".join(item.key for item in items)


def route_file(region: str, route_id: str) -> Path:
    return ROUTE_DIR / region / f"{route_id}.json"


def join_names(locale: str, names: list[str]) -> str:
    if len(names) == 1:
        return names[0]
    if locale == "en_us":
        return ", ".join(names[:-1]) + " and " + names[-1]
    if locale == "ja_jp":
        return "と".join(names)
    if locale == "ko_kr":
        head = ", ".join(names[:-1])
        last_char = head[-1]
        has_final = "가" <= last_char <= "힣" and (ord(last_char) - ord("가")) % 28 != 0
        return f"{head}{'과' if has_final else '와'} {names[-1]}"
    return "、".join(names)


def load_items() -> dict[str, Item]:
    return {
        info["item"]: Item(
            info["item"], to_pascal(info["names"]["en_us"]), info["icon"], route_kind(info), info["names"]
        )
        for info in read_json(COLLECT_POINTS_PATH)["types"].values()
    }


def load_area_points() -> dict[str, list[tuple[float, float, str]]]:
    """collect_points.json 中的稀有采集物区与稀有矿物区点位：底图 -> [(u, v, 图标名)]。"""
    areas: dict[str, list[tuple[float, float, str]]] = {}
    for point in read_json(COLLECT_POINTS_PATH)["points"]:
        icon = next((icon for icon, (prefix, _) in STOCK_ICONS.items() if point["detail_id"].startswith(prefix)), None)
        if icon is not None:
            areas.setdefault(point["map"], []).append((point["u"], point["v"], icon))
    return areas


def is_number(value: Any) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def match_area_point(
    areas: list[tuple[float, float, str]], icon: str, at: list[float]
) -> tuple[float, float, str] | None:
    """登记的区域坐标对应的 collect_points.json 区域点位：同类图标且相差不超过 STOCK_AREA_MATCH_PX。"""
    return next(
        (point for point in areas if point[2] == icon and math.dist(point[:2], at) <= STOCK_AREA_MATCH_PX), None
    )


def parse_stock_areas(entry: dict[str, Any], kind: str, areas: list[tuple[float, float, str]]) -> tuple[StockArea, ...]:
    """登记表里的 stock_areas：稀有路线必须声明（不检查时写空列表），常规路线不能声明。"""
    route_id = entry["id"]
    declared = entry.get("stock_areas")
    if kind != "rare":
        if declared is not None:
            raise RegistryError(f"{route_id}: 常规路线不做存量检查，不应声明 stock_areas")
        return ()
    if not isinstance(declared, list):
        raise RegistryError(
            f"{route_id}: 稀有路线需声明 stock_areas，列出路线经过的稀有采集物区或稀有矿物区；不做检查时写空列表"
        )
    result = []
    matched = set()
    for area in declared:
        if not isinstance(area, dict) or not {"icon", "at"} <= set(area) <= {"icon", "at", "map"}:
            raise RegistryError(f"{route_id}: stock_areas 的每一项写 icon 与 at，另开子区域地图时再写 map：{area}")
        icon, at, sub_map = area["icon"], area["at"], area.get("map")
        if icon not in STOCK_ICONS:
            raise RegistryError(f"{route_id}: 未知的存量区域图标 {icon}，可选 {', '.join(STOCK_ICONS)}")
        if not isinstance(at, list) or len(at) != 2 or not all(is_number(value) for value in at):
            raise RegistryError(f"{route_id}: 存量区域坐标应为底图坐标 [u, v]：{at}")
        if "map" in area and not (isinstance(sub_map, str) and sub_map):
            raise RegistryError(f"{route_id}: 存量区域的 map 应为子区域名，如 SwordVaultDale：{sub_map}")
        point = match_area_point(areas, icon, at)
        if point is None:
            raise RegistryError(f"{route_id}: {icon} {at} 对不上 collect_points.json 中的区域点位")
        if point in matched:
            raise RegistryError(f"{route_id}: stock_areas 中有重复的区域 {icon} {at}")
        matched.add(point)
        result.append(StockArea(icon, (at[0], at[1]), sub_map))
    return tuple(result)


def suggest_stock_areas(region: str, points: Iterable[tuple[float, float]]) -> list[dict[str, Any]]:
    """采集点 STOCK_AREA_RADIUS 以内的区域，按路线先经过的顺序排列，供生成路线时写入登记表。"""
    areas = load_area_points().get(REGION_MAPS[region], [])
    found: dict[tuple[float, float, str], None] = {}
    for point in points:
        for area in areas:
            if math.dist(area[:2], point) <= STOCK_AREA_RADIUS:
                found.setdefault(area, None)
    return [{"icon": icon, "at": [round(u, 2), round(v, 2)]} for u, v, icon in found]


def load_routes(registry: dict[str, Any], items: dict[str, Item]) -> list[Route]:
    area_points = load_area_points()
    routes = []
    for entry in registry["routes"]:
        route_id = entry["id"]
        unknown = [item for item in entry["items"] if item not in items]
        if unknown:
            raise RegistryError(f"{route_id}: 未知采集物 {', '.join(unknown)}")
        route_items = tuple(items[item] for item in entry["items"])
        if len({item.kind for item in route_items}) > 1:
            raise RegistryError(f"{route_id}: 稀有与常规采集物需分别成线")
        stem = route_stem(entry["region"], route_items)
        match = re.fullmatch(rf"{stem}([1-9]\d*)", route_id)
        if match is None:
            raise RegistryError(f"{route_id}: 应命名为 {stem}<序号>")
        path = route_file(entry["region"], route_id)
        if not path.is_file() or f"AutoCollect{route_id}Start" not in read_jsonc(path):
            raise RegistryError(f"{route_id}: {path.relative_to(PROJECT_ROOT)} 缺少 AutoCollect{route_id}Start")
        areas = area_points.get(REGION_MAPS.get(entry["region"], ""), [])
        stock_areas = parse_stock_areas(entry, route_items[0].kind if route_items else "common", areas)
        routes.append(Route(route_id, entry["region"], route_items, int(match.group(1)), stock_areas))
    duplicated = [route_id for route_id, count in Counter(route.id for route in routes).items() if count > 1]
    if duplicated:
        raise RegistryError(f"路线 id 重复: {', '.join(duplicated)}")
    return routes


def node_custom_action(node: dict[str, Any]) -> tuple[str, dict[str, Any]]:
    """节点的 Custom 动作名与参数，兼容扁平与 v2 写法。"""
    action = node.get("action")
    if isinstance(action, dict):
        param = action.get("param") or {}
        return param.get("custom_action", ""), param.get("custom_action_param") or {}
    return node.get("custom_action", ""), node.get("custom_action_param") or {}


def teleport_scene(route: Route, scenes: dict[str, Any]) -> str | None:
    """起点只执行一次传送时，返回传送前打开的子区域地图入口 SceneEnterMap<子区域>。"""
    start = read_jsonc(route_file(route.region, route.id))[f"AutoCollect{route.id}Start"]
    action, param = node_custom_action(start)
    if action != "SubTask":
        return None
    match param.get("sub"):
        case [str() as teleport]:
            value = scenes.get(teleport, {}).get("next", [])
        case _:
            return None
    entries = [value] if isinstance(value, (str, dict)) else value
    # next 条目可写成 "[JumpBack]节点名" 或对象 {"name": "节点名", "jump_back": true}
    names = (entry.get("name", "") if isinstance(entry, dict) else entry for entry in entries)
    return next((name.removeprefix("[JumpBack]") for name in names if "SceneEnterMap" in name), None)


def stock_scenes(routes: list[Route]) -> dict[str, tuple[str, ...]]:
    """声明了存量区域的路线 -> 每片区域要打开的子区域地图入口；推不出或找不到入口时报错，不静默跳过检查。"""
    scenes: dict[str, Any] = {}
    for path in sorted(SCENE_INTERFACE_DIR.glob("*.json")):
        scenes.update(read_jsonc(path))
    result = {}
    for route in routes:
        if not route.stock_areas:
            continue
        teleport = teleport_scene(route, scenes) if any(not area.map for area in route.stock_areas) else None
        entries = []
        for area in route.stock_areas:
            scene = f"SceneEnterMap{route.region}{area.map}" if area.map else teleport
            if scene is None:
                raise RegistryError(
                    f"{route.id}: 起点需只执行一个传送入口，且能在 Interface/ 中找到对应的 SceneEnterMap<子区域>；"
                    "否则为区域写 map"
                )
            if scene not in scenes:
                raise RegistryError(f"{route.id}: Interface/ 中没有子区域地图入口 {scene}")
            entries.append(scene)
        result[route.id] = tuple(entries)
    return result


def validate_series_order(series_order: list[str], items: dict[str, Item]) -> None:
    """登记的系列名对不上任何采集物的 series 视为拼写错误，避免静默失效。"""
    known = {item.series for item in items.values()}
    invalid = [name for name in series_order if name not in known]
    if invalid:
        raise RegistryError(f"series_order 中的名字对不上任何采集物系列: {', '.join(invalid)}")


def validate() -> None:
    registry = read_jsonc(REGISTRY_PATH)
    items = load_items()
    validate_series_order(registry.get("series_order", []), items)
    # 地图入口也在写入前校验，避免改动文件后才在生成时报错
    stock_scenes(load_routes(registry, items))


def next_route_id(region: str, item_ids: list[str]) -> str:
    items = load_items()
    stem = route_stem(region, (items[item] for item in item_ids))
    taken = [
        int(match.group(1))
        for entry in read_jsonc(REGISTRY_PATH)["routes"]
        if (match := re.fullmatch(rf"{stem}(\d+)", entry["id"]))
    ]
    return f"{stem}{max(taken, default=0) + 1}"


def route_entry(route_id: str) -> dict[str, Any]:
    entry = next((entry for entry in read_jsonc(REGISTRY_PATH)["routes"] if entry["id"] == route_id), None)
    if entry is None:
        raise RegistryError(f"路线登记表中没有 {route_id}")
    return entry


def add_route(entry: dict[str, Any]) -> None:
    registry = read_jsonc(REGISTRY_PATH)
    registry["routes"].append(entry)
    write_json(REGISTRY_PATH, registry)


def replace_route(old_id: str, entry: dict[str, Any] | None) -> None:
    """在原位置换掉一条登记，entry 为 None 时删去。"""
    registry = read_jsonc(REGISTRY_PATH)
    index = next(index for index, item in enumerate(registry["routes"]) if item["id"] == old_id)
    registry["routes"][index : index + 1] = [] if entry is None else [entry]
    write_json(REGISTRY_PATH, registry)


def node_references() -> dict[str, list[str]]:
    """生成的文件与路线文件以外，引用了 AutoCollect 节点的文件，按节点名索引。"""
    owned = {*GENERATED_FILES, *ROUTE_DIR.glob("*/*.json")}
    found: dict[str, list[str]] = {}
    for pattern in REFERENCE_GLOBS:
        for path in sorted(PROJECT_ROOT.glob(pattern)):
            if path in owned:
                continue
            for name in set(NODE_NAME.findall(path.read_text(encoding="utf-8"))):
                found.setdefault(name, []).append(path.relative_to(PROJECT_ROOT).as_posix())
    return found


def item_rank(routes: list[Route], series_order: list[str]) -> Callable[[Item], tuple[int, int, int]]:
    """排序键：登记了顺序的系列在前；未登记的系列按路线登记表首次出现排其后；同系列按阶数。"""
    appeared = (item.series for route in routes for item in route.items)
    ranks = {name: index for index, name in enumerate(dict.fromkeys([*series_order, *appeared]))}
    return lambda item: (KINDS.index(item.kind), ranks[item.series], item.grade)


def build_groups(routes: list[Route], rank: Callable[[Item], tuple[int, int, int]]) -> list[Group]:
    groups: dict[tuple[str, str], Group] = {}
    for route in routes:
        for item in route.items:
            groups.setdefault((route.region, item.id), Group(route.region, item)).routes.append(route)
    regions = list(dict.fromkeys(route.region for route in routes))
    return sorted(groups.values(), key=lambda group: (regions.index(group.region), rank(group.item)))


def route_names(routes: list[Route]) -> dict[str, dict[str, str]]:
    siblings = Counter(route.stem for route in routes)
    names = {}
    for route in routes:
        names[route.id] = {}
        for locale in LOCALES:
            name = join_names(locale, [item.names[locale] for item in route.items])
            names[route.id][locale] = (
                ROUTE_NUMBERED[locale].format(name=name, n=route.number) if siblings[route.stem] > 1 else name
            )
    return names


def limit_input(item: Item) -> str:
    return f"AutoCollectLimit_{item.id}"


def satisfied_expression(item: Item) -> str:
    limit = limit_input(item)
    return f"{{{limit}}}>0 && {{{item.id}}}>={{{limit}}}"


def quantity_check(expression: str) -> dict[str, Any]:
    return {
        "type": "Custom",
        "param": {
            "custom_recognition": "ItemQuantitySatisfied",
            "custom_recognition_param": {"expression": expression, "notify_ui": False},
        },
    }


def route_entries(route: Route, stocks: dict[str, tuple[str, ...]]) -> list[str]:
    """调度入口里一条路线占的位置：有存量检查时先检查，再执行。"""
    check = [f"[JumpBack]__AutoCollect{route.id}StockCheck"] if route.id in stocks else []
    return [*check, f"[JumpBack]__AutoCollect{route.id}Run"]


def group_nodes(group: Group, stocks: dict[str, tuple[str, ...]]) -> dict[str, Any]:
    node = group.node
    name = group.item.names["zh_cn"]
    return {
        f"{node}Dispatch": {
            "desc": f"{name}调度入口：勾选后启用，依次执行名下路线",
            "enabled": False,
            "max_hit": 1,
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
            "next": [*(entry for route in group.routes for entry in route_entries(route, stocks)), "AutoCollectEnd"],
        },
        f"{node}Skipped": {
            "desc": f"{name}目标库存预判：已达标时停用调度入口",
            "enabled": False,
            "max_hit": 1,
            # 默认不命中，目标库存输入覆盖为实际阈值
            "recognition": quantity_check(f"!({{{group.item.id}}}>=0)"),
            "pre_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "PipelineOverride",
                    "custom_action_param": {"patch": {f"{node}Dispatch": {"enabled": False}}},
                },
            },
            "post_delay": 0,
            "rate_limit": 0,
            "focus": {"Node.Recognition.Succeeded": f"$task.AutoCollect.item.{group.item.id}.skipped"},
        },
    }


def route_nodes(route: Route, name: str) -> dict[str, Any]:
    node = f"__AutoCollect{route.id}"
    return {
        f"{node}Run": {
            "desc": f"执行路线 {name}，同一轮只执行一次，失败计入汇总",
            "max_hit": 1,
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "FailureCollectorRunTask",
                    "custom_action_param": {
                        "key": "AutoCollect",
                        "task": f"AutoCollect{route.id}Start",
                        "failure_task": f"{node}Failed",
                    },
                },
            },
            "post_delay": 0,
            "rate_limit": 0,
            # 检查未命中时同轮落到终止符，避免框架反复评估检查节点把计数当成评估次数
            "next": ["AutoCollectMidSweepStashCheck", "AutoCollectEnd"],
        },
        f"{node}Failed": {
            "desc": f"路线 {name} 失败提示",
            "pre_delay": 0,
            "post_delay": 0,
            "rate_limit": 0,
            "focus": {"Node.Recognition.Succeeded": f"$task.AutoCollect.route.{route.id}.failed"},
        },
    }


def stock_panel_count(expected: str, threshold: float | None = None) -> dict[str, Any]:
    """稀有采集物区 / 稀有矿物区详情面板右上角的「存量/上限」。"""
    param: dict[str, Any] = {"roi": STOCK_PANEL_COUNT_ROI, "expected": [expected]}
    if threshold is not None:
        param["threshold"] = threshold
    return {"type": "OCR", "param": param}


def stock_panel_list_node(template: str) -> str:
    return f"AutoCollectStockPanel{Path(template).stem}"


def stock_panel_type_node(icon: str) -> str:
    return f"AutoCollectStockPanel{icon}"


def stock_open_node(icon: str) -> str:
    return f"AutoCollectStock{icon}Open"


def stock_pick_node(icon: str) -> str:
    return f"AutoCollectStock{icon}Pick"


def stock_low_node(icon: str) -> str:
    return f"AutoCollectStock{icon}Low"


def stock_kind_nodes(icon: str) -> dict[str, Any]:
    """同一类区域共用的点开、重叠列表点选与存量不足流程；要点开哪片区域、不足后接着做什么由锚点给出。"""
    area = STOCK_ICON_NAMES[icon]
    states = [stock_low_node(icon), "AutoCollectStockPanelStocked"]
    return {
        # 点开区域后轮询存量读数或重叠图标的选择列表，滑入期间未命中时继续识别。
        stock_open_node(icon): {
            "desc": f"点开锚点记下的{area}，轮询详情面板存量或重叠图标的选择列表",
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": {"type": "Click", "param": {"target": f"[Anchor]{STOCK_ANCHOR_AREA}"}},
            "post_delay": 0,
            "timeout": STOCK_PANEL_TIMEOUT_MS,
            "rate_limit": STOCK_PANEL_RATE_LIMIT_MS,
            "next": [*states, stock_pick_node(icon)],
            "on_error": STOCK_PANEL_EXIT,
        },
        stock_pick_node(icon): {
            "desc": f"图标重叠时在选择列表中点选{area}",
            "recognition": "And",
            "all_of": [stock_panel_list_node(STOCK_ICONS[icon][1])],
            "pre_delay": 0,
            "action": "Click",
            "post_delay": 0,
            "timeout": STOCK_PANEL_TIMEOUT_MS,
            "rate_limit": STOCK_PANEL_RATE_LIMIT_MS,
            "next": states,
            "on_error": STOCK_PANEL_EXIT,
        },
        stock_low_node(icon): {
            "desc": f"{area}存量不足：关闭详情面板，确认关闭后再检查锚点记下的下一片区域或停用路线",
            "recognition": "And",
            "all_of": [
                "AutoCollectStockPanelEmpty",
                stock_panel_type_node(icon),
                "CloseButtonType1",
            ],
            "box_index": 2,
            "pre_delay": 0,
            "action": "Click",
            "post_delay": 0,
            "timeout": STOCK_PANEL_TIMEOUT_MS,
            "rate_limit": STOCK_PANEL_RATE_LIMIT_MS,
            "next": ["AutoCollectStockPanelGone"],
            "on_error": ["AutoCollectStockPanelLeave"],
        },
    }


def stock_panel_shared_nodes() -> dict[str, Any]:
    """各路线共用的详情面板、重叠列表项识别与退出流程。"""
    return {
        "AutoCollectStockPanelEmpty": {
            "desc": "存量低于采集要求，低置信度时继续轮询",
            "recognition": stock_panel_count(r"^[0-6]/.*$", threshold=0.9),
        },
        "AutoCollectStockPanelRareCollectArea": {
            "desc": "稀有采集物区详情面板标题图标",
            "recognition": {
                "type": "TemplateMatch",
                "param": {
                    "roi": [940, 45, 50, 40],
                    "template": ["AutoCollect/RareCollectListEntry.png"],
                    "threshold": 0.85,
                },
            },
        },
        "AutoCollectStockPanelRareMineralArea": {
            "desc": "稀有矿物区详情面板标题图标",
            "recognition": {
                "type": "TemplateMatch",
                "param": {
                    "roi": [940, 45, 50, 40],
                    "template": ["AutoCollect/RareMineralListEntry.png"],
                    "threshold": 0.85,
                },
            },
        },
        "AutoCollectStockPanelStocked": {
            "desc": "存量达到采集要求，照常执行路线",
            "recognition": stock_panel_count(r"^([7-9]|[1-9]\d+)/.*$"),
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
            "next": STOCK_PANEL_EXIT,
        },
        **{
            stock_panel_list_node(template): {
                "desc": "重叠地图图标选择列表中的存量区域",
                "recognition": {
                    "type": "TemplateMatch",
                    "param": {"roi": [860, 300, 140, 360], "template": [template], "threshold": 0.8},
                },
            }
            for _, template in STOCK_ICONS.values()
        },
        **{name: node for icon in STOCK_ICONS for name, node in stock_kind_nodes(icon).items()},
        "AutoCollectStockPanelClose": {
            "desc": "关闭稀有采集物区 / 稀有矿物区详情面板：面板仍开着时才点右上角 X，避免误关地图",
            "recognition": "And",
            "all_of": [
                {
                    "recognition": "Or",
                    "any_of": [stock_panel_type_node(icon) for icon in STOCK_ICONS],
                },
                "CloseButtonType1",
            ],
            "box_index": 1,
            "pre_delay": 0,
            "action": "Click",
            "post_wait_freezes": STOCK_PANEL_FREEZE,
            "post_delay": 0,
            "rate_limit": 0,
            "on_error": ["AutoCollectStockPanelLeave"],
        },
        "AutoCollectStockPanelGone": {
            "desc": "详情面板已关闭：回到地图界面且右侧面板区域静止后，接着检查锚点记下的下一片区域或停用路线",
            "recognition": "And",
            "all_of": ["InMapAny"],
            "pre_wait_freezes": STOCK_PANEL_FREEZE,
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
            "next": [f"[Anchor]{STOCK_ANCHOR_AFTER}", STOCK_KEPT],
        },
        STOCK_ABORTED: {
            "desc": "存量检查：动作失败，照常执行并返回调度",
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
        },
        STOCK_KEPT: {
            "desc": "存量检查：未找到区域图标，照常执行并返回调度",
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
        },
        "AutoCollectStockPanelLeave": {
            "desc": "详情面板未能确认关闭，交给随后的传送流程处理",
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
        },
    }


def stock_map_node(desc: str, scene: str, area_node: str) -> dict[str, Any]:
    """打开区域所在的子区域地图，再去大地图上确认这片区域。"""
    return {
        "desc": desc,
        "recognition": "DirectHit",
        "pre_delay": 0,
        "action": {
            "type": "Custom",
            "param": {"custom_action": "SubTask", "custom_action_param": {"sub": [scene]}},
        },
        "post_delay": 0,
        "rate_limit": 0,
        "next": [area_node, STOCK_KEPT],
        "on_error": [STOCK_ABORTED],
    }


def stock_nodes(route: Route, name: str, scenes: tuple[str, ...]) -> dict[str, Any]:
    """传送前依次读取路线声明的各片区域存量；全部不足时停用本轮路线，任一片足够就照常执行。

    第一片区域前打开它所在的子区域地图；之后某片区域换了子区域地图时，先打开那张地图再确认。
    """
    node = f"__AutoCollect{route.id}"
    areas = [f"{node}StockArea{index}" for index in range(1, len(route.stock_areas) + 1)]
    # 存量不足后接着去的节点：换了子区域地图的区域先经过打开地图的节点
    steps = [f"{area}Map" if index and scenes[index] != scenes[index - 1] else area for index, area in enumerate(areas)]
    skip = f"{node}StockSkip"
    check = stock_map_node(f"路线 {name} 存量检查：打开第 1 片区域所在的子区域地图", scenes[0], areas[0])
    nodes: dict[str, Any] = {
        f"{node}StockCheck": {"desc": check.pop("desc"), "enabled": False, "max_hit": 1, **check},
    }
    for index, step in enumerate(steps):
        if step != areas[index]:
            nodes[step] = stock_map_node(
                f"路线 {name} 存量检查：打开第 {index + 1} 片区域所在的子区域地图", scenes[index], areas[index]
            )
    for index, (area_node, area) in enumerate(zip(areas, route.stock_areas, strict=True)):
        nodes[area_node] = {
            "desc": f"路线 {name} 存量检查：在大地图上确认第 {index + 1} 片{STOCK_ICON_NAMES[area.icon]}",
            "recognition": {
                "type": "Custom",
                "param": {
                    "custom_recognition": "MapFind",
                    "custom_recognition_param": {
                        "zone": route.region,
                        "icon": area.icon,
                        "at": list(area.at),
                        "max_attempts": 2,
                    },
                },
            },
            "pre_delay": 0,
            "action": "DoNothing",
            "anchor": {
                STOCK_ANCHOR_AREA: area_node,
                STOCK_ANCHOR_AFTER: steps[index + 1] if index + 1 < len(steps) else skip,
            },
            "post_delay": 0,
            "rate_limit": 0,
            "next": [stock_open_node(area.icon)],
        }
    nodes[skip] = {
        "desc": f"路线 {name} 存量检查：声明的区域存量都不足，停用本轮执行",
        "recognition": "DirectHit",
        "pre_delay": 0,
        "action": {
            "type": "Custom",
            "param": {
                "custom_action": "PipelineOverride",
                "custom_action_param": {"patch": {f"{node}Run": {"enabled": False}}},
            },
        },
        "post_delay": 0,
        "rate_limit": 0,
        "on_error": [STOCK_ABORTED],
        # 停用成功后才提示跳过；停用失败时走 on_error 照常执行，不误报
        "focus": {"Node.Action.Succeeded": f"$task.AutoCollect.route.{route.id}.stock_empty"},
    }
    return nodes


def dispatch_document(
    groups: list[Group], routes: list[Route], names: dict[str, dict[str, str]], stocks: dict[str, tuple[str, ...]]
) -> dict[str, Any]:
    document = {
        "AutoCollectLoop": {
            "desc": "依次调度已勾选的采集物，未勾选的不进入库存判断",
            "pre_delay": 0,
            "post_delay": 0,
            "rate_limit": 0,
            "next": [*(f"[JumpBack]{group.node}Dispatch" for group in groups), "AutoCollectAfterStashBackpack"],
        },
        "AutoCollectInventoryPreflight": {
            "desc": "库存同步后、调度循环前，逐个停用已达目标库存的采集物",
            "recognition": "DirectHit",
            "pre_delay": 0,
            "action": "DoNothing",
            "post_delay": 0,
            "rate_limit": 0,
            "next": [*(f"[JumpBack]{group.node}Skipped" for group in groups), "AutoCollectInventoryReleaseSnapshot"],
        },
        "AutoCollectMidSweepStashCheck": {
            "desc": "每完成 every 条采集路线后存放一次背包",
            "enabled": False,
            "recognition": {
                "type": "Custom",
                "param": {
                    "custom_recognition": "EveryNthHit",
                    "custom_recognition_param": {"key": "AutoCollect", "every": 6},
                },
            },
            "pre_delay": 0,
            "action": {
                "type": "Custom",
                "param": {"custom_action": "SubTask", "custom_action_param": {"sub": ["StashBackpackSubTask"]}},
            },
            "post_delay": 0,
            "rate_limit": 0,
            # 存放失败时落到终止符，避免带错终止导致后续路线与失败汇总不执行
            "on_error": ["AutoCollectEnd"],
            "focus": {"Node.Recognition.Succeeded": "$task.AutoCollect.focus.mid_sweep_stash"},
        },
    }
    for group in groups:
        document.update(group_nodes(group, stocks))
    for route in routes:
        document.update(route_nodes(route, names[route.id]["zh_cn"]))
        if route.id in stocks:
            document.update(stock_nodes(route, names[route.id]["zh_cn"], stocks[route.id]))
    document.update(stock_panel_shared_nodes())
    return document


def item_case(group: Group) -> dict[str, Any]:
    return {
        "name": group.item.id,
        "label": f"$option.AutoCollectItem.{group.item.id}.label",
        "icon": f"resource/image/UI/Item/{group.item.icon}.png",
        "pipeline_override": {
            f"{group.node}Dispatch": {"enabled": True},
            f"{group.node}Skipped": {"enabled": True},
            **{f"AutoCollect{route.id}Start": {"enabled": True} for route in group.routes},
        },
    }


def region_options(groups: list[Group]) -> dict[str, Any]:
    options = {}
    for region, in_region in groupby(groups, key=lambda group: group.region):
        kinds = {}
        for kind, of_kind in groupby(in_region, key=lambda group: group.item.kind):
            cases = [item_case(group) for group in of_kind]
            kinds[f"AutoCollect{region}{kind.capitalize()}Items"] = {
                "type": "checkbox",
                "label": f"$option.AutoCollect{kind.capitalize()}Items.label",
                "cases": cases,
                "default_case": [case["name"] for case in cases],
            }
        options[f"AutoCollect{region}"] = {
            "type": "switch",
            "label": f"$global.region.{region}",
            "cases": [{"name": "Yes", "option": list(kinds)}, {"name": "No"}],
            "default_case": "Yes",
        }
        options.update(kinds)
    return options


def unique_items(groups: list[Group]) -> list[Item]:
    return list({group.item.id: group.item for group in groups}.values())


def update_task(
    task: dict[str, Any],
    groups: list[Group],
    rank: Callable[[Item], tuple[int, int, int]],
    default_limits: dict[str, int],
    stocks: dict[str, tuple[str, ...]],
) -> dict[str, Any]:
    generated = region_options(groups)
    options = {name: option for name, option in task["option"].items() if name in HAND_WRITTEN_OPTIONS}

    stock = options["AutoCollectSkipEmptyStock"]
    enabled = next(case for case in stock["cases"] if case["name"] == "Yes")
    enabled["pipeline_override"] = {f"__AutoCollect{route_id}StockCheck": {"enabled": True} for route_id in stocks}

    inventory = options["AutoCollectTargetInventory"]
    inventory["inputs"] = [
        {
            "name": limit_input(item),
            "label": f"$option.AutoCollectTargetInventory.inputs.{item.id}.label",
            "default": str(default_limits.get(item.id, KIND_DEFAULT_LIMITS[item.kind])),
            "pipeline_type": "int",
            "verify": "^\\d+$",
            "pattern_msg": "$option.AutoCollectTargetInventory.pattern_msg",
        }
        # 目标库存输入是跨地区的扁平列表，按系列/阶数全局排序，不让地区打乱三阶连续
        for item in sorted(unique_items(groups), key=rank)
    ]
    inventory["pipeline_override"] = {
        f"{group.node}Skipped": {
            "recognition": {"param": {"custom_recognition_param": {"expression": satisfied_expression(group.item)}}}
        }
        for group in groups
    }

    entry = next(item for item in task["task"] if item["name"] == "AutoCollect")
    kept = [name for name in entry["option"] if name in HAND_WRITTEN_OPTIONS]
    after_schedule = kept.index("AutoCollectSchedule") + 1
    switches = [name for name, option in generated.items() if option["type"] == "switch"]
    entry["option"] = [*kept[:after_schedule], *switches, *kept[after_schedule:]]
    task["option"] = {**options, **generated}
    return task


def owned_key(key: str) -> bool:
    if key.startswith(GENERATED_TASK_KEYS):
        return True
    return key.startswith("option.AutoCollect") and not key.startswith(HAND_WRITTEN_KEYS)


def locale_texts(
    locale: str,
    groups: list[Group],
    routes: list[Route],
    names: dict[str, dict[str, str]],
    stocks: dict[str, tuple[str, ...]],
) -> dict[str, str]:
    texts = {f"option.AutoCollect{kind.capitalize()}Items.label": KIND_LABELS[kind][locale] for kind in KINDS}
    for item in unique_items(groups):
        name = item.names[locale]
        texts[f"option.AutoCollectItem.{item.id}.label"] = name
        texts[f"option.AutoCollectTargetInventory.inputs.{item.id}.label"] = name
        texts[f"task.AutoCollect.item.{item.id}.skipped"] = SKIPPED_TEXTS[locale].format(name=name)
    for route in routes:
        name = names[route.id][locale]
        texts[f"task.AutoCollect.route.{route.id}.label"] = ROUTE_LABELS[locale].format(name=name)
        texts[f"task.AutoCollect.route.{route.id}.failed"] = FAILED_STYLE.format(FAILED_TEXTS[locale].format(name=name))
        if route.id in stocks:
            texts[f"task.AutoCollect.route.{route.id}.stock_empty"] = STOCK_EMPTY_TEXTS[locale].format(name=name)
    return texts


def generate() -> list[Path]:
    registry = read_jsonc(REGISTRY_PATH)
    items = load_items()
    series_order = registry.get("series_order", [])
    validate_series_order(series_order, items)
    routes = load_routes(registry, items)
    rank = item_rank(routes, series_order)
    groups = build_groups(routes, rank)
    names = route_names(routes)
    stocks = stock_scenes(routes)

    write_json(DISPATCH_PATH, dispatch_document(groups, routes, names, stocks))
    task = update_task(read_jsonc(TASK_PATH), groups, rank, registry.get("default_limits", {}), stocks)
    write_json(TASK_PATH, task)
    for locale in LOCALES:
        path = LOCALE_DIR / f"{locale}.json"
        messages = {key: value for key, value in read_json(path).items() if not owned_key(key)}
        texts = locale_texts(locale, groups, routes, names, stocks)
        write_json(path, dict(sorted({**messages, **texts}.items())))
    return list(GENERATED_FILES)
