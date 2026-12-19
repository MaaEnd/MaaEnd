"""AutoCollect 路线生成：选中的采集物 -> 采集顺序与路径 -> 路线文件与登记表。"""

import json
import math
import threading
from collections.abc import Callable, Iterable
from pathlib import Path
from typing import Any

import registry
from registry import COLLECT_POINTS_PATH, PROJECT_ROOT, read_json, read_jsonc, route_kind

# (zone_id, 起点, 终点) -> 运行时规划出的步行长度（底图像素），规划失败时为失败类别
WalkFn = Callable[[str, dict[str, Any], dict[str, Any]], "float | str"]
DeckFn = Callable[[str, dict[str, Any]], "float | None"]

TELEPORT_ANCHORS_PATH = PROJECT_ROOT / "tools" / "zmdmap" / "data" / "teleport_anchors.json"
ANCHOR_NAMES_PATH = PROJECT_ROOT / "tools" / "pipeline-generate" / "SceneTeleport" / "anchors.json"
TELEPORT_SETTINGS_PATH = ANCHOR_NAMES_PATH.with_name("settings.json")

# 相邻两点（含高度折算）超过此距离就补一个 NAVMESH，由运行时规划前往。
# 现有手写路线里采集点之间直走的段最长 13.1 px，更远的都靠录制的路点或 NAVMESH
STRAIGHT_LEG_MAX_PX = 15.0
# 步行长度比直线多出这么多即需绕行，直走会被地形挡住，同样补 NAVMESH
BEND_SLACK_PX = 1.0
# 规划失败的类别：端点不在可走面上，规划器无从判断；端点在禁行区内；两端确实不连通
OFF_MESH = "off_mesh"
NO_GO = "no_go"
APART = "apart"
# 判不连通、但相距与高差都在此以内的两点站在一处就能采到，按寻路地图缺块处理，照直走
SAME_SPOT_PX = 1.0
LEVEL_GAP_M = 2.0
# 直线距离在这以内的点归成一簇：簇与簇之间按步行距离排，簇内按直线排、绕开走不到的点
CLUSTER_PX = 20.0
ASSERT_HALF_PX = 10.0
ANCHOR_CANDIDATES = 6
TWO_OPT_ROUNDS = 50
TWO_OPT_NEIGHBORS = 6

KIND_NAMES = {"rare": "稀有", "common": "常规"}
# 任务物品只在任务里出现，不进采集路线
EXCLUDED_ITEM_TYPES = {"MissionItem"}
# 写入请求在线程池里并发执行，从分配路线 id 到生成完成须串行
APPLY_LOCK = threading.Lock()


class RouteError(ValueError):
    """选点或仓库现状不满足生成条件。"""


def straight_walk(zone_id: str, a: dict[str, Any], b: dict[str, Any]) -> float:
    """没有规划器时的步行长度：直线。"""
    return math.hypot(a["u"] - b["u"], a["v"] - b["v"])


def no_deck(zone_id: str, point: dict[str, Any]) -> float | None:
    return None


def same_spot(a: dict[str, Any], b: dict[str, Any]) -> bool:
    if "y" not in a or "y" not in b:
        return False
    return math.hypot(a["u"] - b["u"], a["v"] - b["v"]) <= SAME_SPOT_PX and abs(a["y"] - b["y"]) <= LEVEL_GAP_M


class WalkDistances:
    """节点间的步行距离：按需向规划器要实走长度，直线距离是它的下界，用来剪掉不必问的点对。

    簇与簇之间排序时把距离当作对称的；簇内顺序与最终路线逐段用 measure 按真实方向实测。
    连通关系随查询记录：已知不连通的一对，与两端各自连通的点之间不再查询。
    """

    def __init__(self, zone_id: str, nodes: list[dict[str, Any]], walk: WalkFn) -> None:
        self.zone_id = zone_id
        self.nodes = nodes
        self.walk = walk
        self._sorting: dict[tuple[int, int], float] = {}
        self._measured: dict[tuple[int, int], float] = {}
        self._parent = list(range(len(nodes)))
        self._apart: list[tuple[int, int]] = []

    def _root(self, i: int) -> int:
        while self._parent[i] != i:
            self._parent[i] = self._parent[self._parent[i]]
            i = self._parent[i]
        return i

    def _known_apart(self, i: int, j: int) -> bool:
        ri, rj = self._root(i), self._root(j)
        # 同一分量内的点彼此连通：分量内实测不通的一对，或之后被合并进同一分量的旧记录，都不作数
        return ri != rj and any({self._root(a), self._root(b)} == {ri, rj} for a, b in self._apart)

    def lower(self, i: int, j: int) -> float:
        a, b = self.nodes[i], self.nodes[j]
        return math.hypot(a["u"] - b["u"], a["v"] - b["v"])

    def exact(self, i: int, j: int) -> float:
        key = (min(i, j), max(i, j))
        if key not in self._sorting:
            length = math.inf if self._known_apart(i, j) else self.measure(i, j)
            if math.isinf(length):
                self._apart.append((i, j))
            else:
                self._parent[self._root(i)] = self._root(j)
            self._sorting[key] = length
        return self._sorting[key]

    def measure(self, i: int, j: int) -> float:
        """从 i 走到 j 的实走长度，不连通为 inf。"""
        if (i, j) not in self._measured:
            a, b = self.nodes[i], self.nodes[j]
            walked = self.walk(self.zone_id, a, b)
            if walked == OFF_MESH or (walked == APART and same_spot(a, b)):
                walked = self.lower(i, j)
            self._measured[(i, j)] = math.inf if isinstance(walked, str) else walked
        return self._measured[(i, j)]


def walk_order(dist: WalkDistances, start: int, targets: Iterable[int]) -> tuple[list[int], list[int]]:
    """从 start 出发、不回头的采集顺序：最近邻起手，2-opt 收短（起点固定）。

    返回 (顺序, 不连通的点)；顺序以 start 开头。已加入顺序的点彼此连通，与其中任一点不连通的点
    与整条路线均不连通，当即剔除，不再重复查询。
    """
    rest = set(targets)
    unreachable: set[int] = set()
    order = [start]
    while rest:
        best, best_length = None, math.inf
        for j in sorted(rest, key=lambda index: dist.lower(order[-1], index)):
            if dist.lower(order[-1], j) >= best_length:
                break
            length = dist.exact(order[-1], j)
            if math.isinf(length):
                unreachable.add(j)
            elif length < best_length:
                best, best_length = j, length
        rest -= unreachable
        if best is None:
            continue
        rest.remove(best)
        order.append(best)

    # 换边只在直线最近的几个点之间尝试：远处的换法几乎不会更短，每一对却都要查询规划器
    nearby = {
        a: set(sorted((c for c in order if c != a), key=lambda c: dist.lower(a, c))[:TWO_OPT_NEIGHBORS])
        for a in order
    }
    for _ in range(TWO_OPT_ROUNDS):
        improved = False
        for i in range(1, len(order) - 1):
            for j in range(i + 1, len(order)):
                a, b, c = order[i - 1], order[i], order[j]
                if c not in nearby[a]:
                    continue
                d = order[j + 1] if j + 1 < len(order) else None
                before = dist.exact(a, b) + (dist.exact(c, d) if d is not None else 0.0)
                bound = dist.lower(a, c) + (dist.lower(b, d) if d is not None else 0.0)
                if bound + 1e-6 >= before:
                    continue
                after = dist.exact(a, c) + (dist.exact(b, d) if d is not None else 0.0)
                if after + 1e-6 < before:
                    order[i : j + 1] = reversed(order[i : j + 1])
                    improved = True
        if not improved:
            break
    return order, sorted(unreachable)


def clusters_of(points: list[dict[str, Any]]) -> list[list[int]]:
    """单链聚类：直线距离在 CLUSTER_PX 以内的点归为一簇，返回各簇成员下标。"""
    parent = list(range(len(points)))

    def root(i: int) -> int:
        while parent[i] != i:
            parent[i] = parent[parent[i]]
            i = parent[i]
        return i

    for i in range(len(points)):
        for j in range(i + 1, len(points)):
            if straight_walk("", points[i], points[j]) < CLUSTER_PX:
                parent[root(i)] = root(j)
    groups: dict[int, list[int]] = {}
    for i in range(len(points)):
        groups.setdefault(root(i), []).append(i)
    return list(groups.values())


def reaches_all(legs: WalkDistances, start: int, targets: set[int]) -> bool:
    """从 start 出发、途经 targets 里的点能否走遍 targets。"""
    seen, frontier = {start}, [start]
    while frontier:
        here = frontier.pop()
        for j in targets - seen:
            if not math.isinf(legs.measure(here, j)):
                seen.add(j)
                frontier.append(j)
    return targets <= seen


def sweep_cluster(legs: WalkDistances, members: list[int], entry: int) -> tuple[list[int], list[int]]:
    """簇内顺序：按直线最近邻走到可达点，优先选走过去后其余点仍都到得了的；返回 (走得到的顺序, 走不到的点)。"""
    rest = set(members)
    order: list[int] = []
    here = entry
    while rest:
        nearest = sorted(rest, key=lambda j: legs.lower(here, j))
        reachable = [j for j in nearest if not math.isinf(legs.measure(here, j))]
        if not reachable:
            break
        keeps = (c for c in reachable if reaches_all(legs, c, rest - {c}))
        here = next(keeps, reachable[0])
        rest.remove(here)
        order.append(here)
    return order, sorted(rest)


class Library:
    """采集物、营地与传送入口；构造时一次读齐，之后只读。"""

    def __init__(self) -> None:
        collect = read_json(COLLECT_POINTS_PATH)
        if "types" not in collect or any("showing_type" not in info for info in collect["types"].values()):
            raise RouteError(
                "tools/zmdmap/data/collect_points.json 缺少采集物类型表或产物分类，"
                "请执行 uv run zmdmap generate --only collect_points 重新生成"
            )
        self.types: dict[str, Any] = {
            detail_id: {**info, "kind": route_kind(info)}
            for detail_id, info in collect["types"].items()
            if info["item_type"] not in EXCLUDED_ITEM_TYPES
        }
        self.frames: dict[str, Any] = collect["maps"]
        regions = read_jsonc(TELEPORT_SETTINGS_PATH)["regions"]
        # 主地图默认以地区名作为底图目录和定位区域前缀，例如 Wuling / Wuling_Base。
        self.regions = {
            region["map"]: {"id": region_id, "zone": region_id, **region} for region_id, region in regions.items()
        }
        self.points = {
            point["id"]: point
            for point in collect["points"]
            if point["detail_id"] in self.types and point["map"] in self.regions
        }

        entries: dict[str, str] = {}
        for level in read_jsonc(ANCHOR_NAMES_PATH)["levels"].values():
            prefix = f"{level['region']}{level['sub_region']}"
            for name, anchor_id in level["anchors"].items():
                entries[anchor_id] = f"SceneEnterWorld{prefix}{name}"
        teleport = read_json(TELEPORT_ANCHORS_PATH)
        self.anchors = [
            {**anchor, "entry": entries[anchor["id"]]}
            for anchor in teleport["anchors"]
            if anchor["id"] in entries and anchor["map"] in self.regions
        ]

    def catalog(self) -> dict[str, Any]:
        groups: dict[str, Any] = {}
        for detail_id, info in self.types.items():
            group = groups.setdefault(
                info["item"],
                {"item": info["item"], "icon": info["icon"], "action": info["action"], "kind": info["kind"],
                 "names": info["names"], "item_names": info["item_names"], "detail_ids": [], "counts": {}},
            )
            group["detail_ids"].append(detail_id)
        for point in self.points.values():
            counts = groups[self.types[point["detail_id"]]["item"]]["counts"]
            counts[point["map"]] = counts.get(point["map"], 0) + 1
        return {
            "maps": [
                {"map": map_id, "region": region["id"], "name": region["name"],
                 "image": f"MapLocator/{region['zone']}/Base.png"}
                for map_id, region in self.regions.items()
            ],
            "groups": sorted(groups.values(), key=lambda group: -sum(group["counts"].values())),
            "points": [
                {"id": point["id"], "item": self.types[point["detail_id"]]["item"], "map": point["map"],
                 "u": point["u"], "v": point["v"]}
                for point in self.points.values()
            ],
            "anchors": [
                {"id": anchor["id"], "entry": anchor["entry"], "map": anchor["map"], "u": anchor["u"],
                 "v": anchor["v"], "name": anchor["area_names"].get("zh_cn", "")}
                for anchor in self.anchors
            ],
        }

    def distance(self, a: dict[str, Any], b: dict[str, Any]) -> float:
        rise = (a.get("y", 0.0) - b.get("y", 0.0)) * self.frames[a["map"]]["sx"] if "y" in a and "y" in b else 0.0
        return math.sqrt((a["u"] - b["u"]) ** 2 + (a["v"] - b["v"]) ** 2 + rise**2)

    def plan(
        self,
        map_id: str,
        point_ids: list[str],
        walk: WalkFn = straight_walk,
        target_deck: DeckFn = no_deck,
        kind: str | None = None,
    ) -> dict[str, Any]:
        region = self.regions.get(map_id)
        if region is None:
            raise RouteError(f"不支持的底图 {map_id}")
        points = [self.points[point_id] for point_id in dict.fromkeys(point_ids) if point_id in self.points]
        if not points:
            raise RouteError("未选择采集物")
        if any(point["map"] != map_id for point in points):
            raise RouteError("选中的采集物不在同一张底图上")
        if kind is not None:
            mixed = sum(self.types[point["detail_id"]]["kind"] != kind for point in points)
            if mixed:
                other = next(name for key, name in KIND_NAMES.items() if key != kind)
                raise RouteError(f"所选采集物中有 {mixed} 个属于{other}路线，稀有路线与常规路线需分别生成")
        anchors = [anchor for anchor in self.anchors if anchor["map"] == map_id]
        if not anchors:
            raise RouteError(f"{region['name']} 没有可用的传送点")

        def reach(anchor: dict[str, Any]) -> float:
            return min(straight_walk("", anchor, point) for point in points)

        zone_id = f"{region['zone']}_Base"
        groups = clusters_of(points)
        reps = []
        for members in groups:
            cu = sum(points[i]["u"] for i in members) / len(members)
            cv = sum(points[i]["v"] for i in members) / len(members)
            reps.append(points[min(members, key=lambda i: math.hypot(points[i]["u"] - cu, points[i]["v"] - cv))])
        candidates = sorted(anchors, key=reach)[:ANCHOR_CANDIDATES]
        dist = WalkDistances(zone_id, [*reps, *candidates], walk)

        def first_leg(start: int) -> float:
            """从传送点走到最近一簇的步行长度；直线下界剪掉不可能更近的簇。"""
            best = math.inf
            for c in sorted(range(len(reps)), key=lambda index: dist.lower(start, index)):
                if dist.lower(start, c) >= best:
                    break
                best = min(best, dist.measure(start, c))
            return best

        # 起点取首段步行最短的传送点，只排一次序
        start = min(range(len(reps), len(reps) + len(candidates)), key=first_leg)
        if math.isinf(first_leg(start)):
            raise RouteError("所选采集物与附近的传送点均不连通")
        order, cut_off = walk_order(dist, start, range(len(reps)))
        cluster_order = order[1:]
        anchor = dist.nodes[start]
        legs = WalkDistances(zone_id, [*points, anchor], walk)
        origin = len(points)
        indices: list[int] = []
        here = origin
        for c in cluster_order:
            swept, stranded = sweep_cluster(legs, groups[c], here)
            indices += swept + stranded
            if swept:
                here = swept[-1]
        unreachable = [i for c in cut_off for i in groups[c]]

        # 首点与超出直走上限的一段补 NAVMESH，由运行时规划；其余直走的一段按真实方向实测，
        # 需绕行时同样补 NAVMESH，实测不连通的点单独报出并排除在路线外
        path: list[Any] = [{"action": "ZONE", "zone_id": zone_id}]
        order: list[dict[str, Any]] = []
        blocked: list[str] = []
        previous = origin
        for index in indices:
            point = points[index]
            straight = legs.lower(previous, index)
            walked = legs.measure(previous, index)
            if math.isinf(walked):
                blocked.append(point["id"])
                continue
            navmesh = (
                previous == origin
                or self.distance(legs.nodes[previous], point) > STRAIGHT_LEG_MAX_PX
                or walked > straight + BEND_SLACK_PX
            )
            target = [round(point["u"], 2), round(point["v"], 2)]
            if navmesh:
                step: dict[str, Any] = {"action": "NAVMESH", "target": target}
                deck_y = target_deck(zone_id, point)
                if deck_y is not None:
                    step["target_deck_y"] = deck_y
                path.append(step)
            path.append([*target, self.types[point["detail_id"]]["action"], True])
            order.append(point)
            previous = index
        if not order:
            raise RouteError("所选采集物与附近的传送点均不连通")

        return {
            "map": map_id,
            "region": region["id"],
            "zone_id": zone_id,
            "anchor": {"id": anchor["id"], "entry": anchor["entry"], "u": anchor["u"], "v": anchor["v"],
                       "name": anchor["area_names"].get("zh_cn", "")},
            "assert_target": [
                round(anchor["u"] - ASSERT_HALF_PX, 2),
                round(anchor["v"] - ASSERT_HALF_PX, 2),
                ASSERT_HALF_PX * 2,
                ASSERT_HALF_PX * 2,
            ],
            "order": [point["id"] for point in order],
            "unreachable": [points[index]["id"] for index in unreachable],
            "blocked": blocked,
            "path": path,
            "items": self.route_items(order),
        }

    def route_items(self, order: list[dict[str, Any]]) -> list[dict[str, Any]]:
        """路线覆盖的产物，按点数从多到少；名字取该产物下点数最多的采集物类型。"""
        tally: dict[str, dict[str, int]] = {}
        for point in order:
            info = self.types[point["detail_id"]]
            per_type = tally.setdefault(info["item"], {})
            per_type[point["detail_id"]] = per_type.get(point["detail_id"], 0) + 1
        items = []
        for item, per_type in sorted(tally.items(), key=lambda kv: -sum(kv[1].values())):
            main_type = max(per_type, key=per_type.get)
            info = self.types[main_type]
            items.append({"item": item, "icon": info["icon"], "names": info["names"],
                          "item_names": info["item_names"], "count": sum(per_type.values())})
        return items


def wait10sec_node(node: str) -> dict[str, Any]:
    return {
        "desc": "等待10s完成收集",
        "pre_delay": 0,
        "post_delay": 10000,
        "next": [f"{node}End"],
        "focus": {"Node.Recognition.Succeeded": "等待10s完成收集"},
    }


def route_document(route_id: str, plan: dict[str, Any]) -> dict[str, Any]:
    node = f"AutoCollect{route_id}"
    has_dig = any(isinstance(step, list) and len(step) >= 3 and step[2] == "DIG" for step in plan["path"])
    following = f"{node}Wait10sec" if has_dig else f"{node}End"
    document = {
        f"{node}Start": {
            "enabled": False,
            "action": "Custom",
            "custom_action": "SubTask",
            "custom_action_param": {"sub": [plan["anchor"]["entry"]]},
            "next": [f"{node}AssertLocation"],
            "focus": {"Node.Recognition.Succeeded": f"$task.AutoCollect.route.{route_id}.label"},
        },
        f"{node}End": {"pre_delay": 0, "post_delay": 0},
        f"{node}AssertLocation": {
            "desc": "传送到采集点",
            "recognition": "Custom",
            "custom_recognition": "MapLocateAssertLocation",
            "custom_recognition_param": {"zone_id": plan["zone_id"], "target": plan["assert_target"]},
            "action": "DoNothing",
            "next": [f"{node}Goto"],
        },
        f"{node}Goto": {
            "desc": "前往采集点",
            "action": {
                "type": "Custom",
                "param": {"custom_action": "MapNavigateAction", "custom_action_param": {"path": plan["path"]}},
            },
            "next": [following],
            "focus": {"Node.Action.Succeeded": {"trace": True}, "Node.Action.Failed": {"trace": True}},
        },
    }
    if has_dig:
        document[f"{node}Wait10sec"] = wait10sec_node(node)
    return document


def relative(path: Path) -> str:
    return path.relative_to(PROJECT_ROOT).as_posix()


def references(nodes: Iterable[str], index: dict[str, list[str]] | None = None) -> list[dict[str, Any]]:
    """引用了这些节点的文件，及各自引用到的节点。"""
    index = registry.node_references() if index is None else index
    files: dict[str, list[str]] = {}
    for node in sorted(nodes):
        for file in index.get(node, []):
            files.setdefault(file, []).append(node)
    return [{"file": file, "nodes": nodes} for file, nodes in files.items()]


def preview(
    library: Library,
    map_id: str,
    point_ids: list[str],
    kind: str,
    walk: WalkFn = straight_walk,
    target_deck: DeckFn = no_deck,
    replace: str | None = None,
) -> dict[str, Any]:
    """replace 给出已登记的路线时，生成结果用来替换它：采集物不变就沿用原 id，否则按新的采集物重新命名。"""
    if kind not in KIND_NAMES:
        raise RouteError(f"未知的路线类别 {kind}")
    plan = library.plan(map_id, point_ids, walk, target_deck, kind)
    item_ids = [item["item"] for item in plan["items"]]
    old = registry.route_entry(replace) if replace else None
    if old is not None and old["region"] != plan["region"]:
        raise RouteError(f"{replace} 不在当前地图上")
    if old is not None and set(old["items"]) == set(item_ids):
        route_id = replace
    else:
        route_id = registry.next_route_id(plan["region"], item_ids)
    route_path = registry.route_file(plan["region"], route_id)
    document = route_document(route_id, plan)
    # 沿用原 id 时也沿用原采集物顺序，路线 id 由它命名，登记表校验要求两者一致
    entry: dict[str, Any] = {
        "id": route_id,
        "region": plan["region"],
        "items": old["items"] if route_id == replace else item_ids,
    }
    if kind == "rare":
        points = [library.points[point_id] for point_id in plan["order"]]
        entry["stock_areas"] = registry.suggest_stock_areas(plan["region"], [(p["u"], p["v"]) for p in points])
        # 重录时沿用同一片区域手写的子区域地图：按对应的区域点位比较，手写坐标精度不同也能对上
        areas = registry.load_area_points().get(registry.REGION_MAPS[plan["region"]], [])
        maps = {
            registry.match_area_point(areas, area["icon"], area["at"]): area["map"]
            for area in (old or {}).get("stock_areas", [])
            if "map" in area
        }
        maps.pop(None, None)
        for area in entry["stock_areas"]:
            if (point := registry.match_area_point(areas, area["icon"], area["at"])) in maps:
                area["map"] = maps[point]

    files = [(route_path, "覆盖" if route_id == replace else "新建")]
    removed: list[dict[str, Any]] = []
    if old is not None:
        old_path = registry.route_file(old["region"], replace)
        removed = references(set(read_jsonc(old_path)) - set(document))
        if route_id != replace:
            files.append((old_path, "删除"))
    if entry != old:
        files.append((registry.REGISTRY_PATH, "修改"))
    files += [(path, "修改") for path in registry.GENERATED_FILES]
    return {
        **plan,
        "kind": kind,
        "id": route_id,
        "replace": replace,
        "item_ids": item_ids,
        "entry": entry,
        "route_file": relative(route_path),
        "files": [{"path": relative(path), "action": action} for path, action in files],
        "references": removed,
        "route_text": json.dumps(document, ensure_ascii=False, indent=4),
        "path_text": json.dumps(plan["path"], ensure_ascii=False, indent=4),
    }


def apply(
    library: Library,
    map_id: str,
    point_ids: list[str],
    kind: str,
    walk: WalkFn = straight_walk,
    target_deck: DeckFn = no_deck,
    replace: str | None = None,
) -> dict[str, Any]:
    with APPLY_LOCK:
        result = preview(library, map_id, point_ids, kind, walk, target_deck, replace)
        route_id = result["id"]
        route_path = PROJECT_ROOT / result["route_file"]
        if route_id != replace and route_path.exists():
            raise RouteError(f"{route_path.name} 已存在")

        registry.validate()
        route_path.parent.mkdir(parents=True, exist_ok=True)
        route_path.write_text(result["route_text"] + "\n", encoding="utf-8")
        if replace is None:
            registry.add_route(result["entry"])
        else:
            registry.replace_route(replace, result["entry"])
            if route_id != replace:
                registry.route_file(result["region"], replace).unlink()
        registry.generate()
    return {**result, "written": [file["path"] for file in result["files"]]}


def remove(route_id: str) -> dict[str, Any]:
    with APPLY_LOCK:
        entry = registry.route_entry(route_id)
        registry.validate()
        registry.replace_route(route_id, None)
        route_path = registry.route_file(entry["region"], route_id)
        route_path.unlink()
        written = [route_path, registry.REGISTRY_PATH, *registry.generate()]
    return {"id": route_id, "written": [relative(path) for path in written]}
