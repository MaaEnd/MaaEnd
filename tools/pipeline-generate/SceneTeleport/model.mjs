import {dirname, resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {BASE_NAV_ZONE_IMAGE_PARTS} from "../../MapNavigator/web/static/js/model.js";
import {readJsonc} from "../jsonc.mjs";
import {dataDir} from "../utils/paths.mjs";

const __dirname = dirname(fileURLToPath(import.meta.url));

export const TELEPORT_ANCHORS_PATH = resolve(dataDir, "teleport_anchors.json");
export const ANCHORS_CONFIG_PATH = resolve(__dirname, "anchors.json");
const TELEPORT_SETTINGS_PATH = resolve(__dirname, "settings.json");
const TELEPORT_CORES_PATH = resolve(dataDir, "teleport_cores.json");
const TELEPORT_EXTRAS_PATH = resolve(dataDir, "teleport_extras.json");

const ZH_DIRECTIONS = {east: "东侧", west: "西侧", south: "南侧", north: "北侧"};
const EN_DIRECTIONS = {east: "East", west: "West", south: "South", north: "North"};
// MapMarkTempTable.mark_sp_campfire.name 对应的游戏原文。
const TP_POINT_NAMES = {zh_cn: "协议传送点", en_us: "TP Point"};

export function readTeleportAnchors() {
    let data;
    try {
        data = readJsonc(TELEPORT_ANCHORS_PATH);
    } catch {
        throw new Error("[SceneTeleport] 缺少协议传送点数据，请先运行 pnpm fetch:zmdmap --only teleport_anchors");
    }
    if (!data.levels) {
        throw new Error(
            "[SceneTeleport] 协议传送点数据缺少区域名（levels / area_names），请等 zmdmap 用当前代码重新发布后再生成",
        );
    }
    return data;
}

export function readAnchorsConfig() {
    const {levels} = readJsonc(ANCHORS_CONFIG_PATH);
    return {...readJsonc(TELEPORT_SETTINGS_PATH), levels};
}

export function readTeleportCores() {
    return readJsonc(TELEPORT_CORES_PATH);
}

export function readTeleportExtras() {
    return readJsonc(TELEPORT_EXTRAS_PATH);
}

export function readMapOverview() {
    return readJsonc(resolve(dataDir, "region3d.json"));
}

export function mapZone(maps, map) {
    return BASE_NAV_ZONE_IMAGE_PARTS[maps?.[map]?.zone]?.[1];
}

export function toPascalCase(text) {
    return text
        .replace(/['’]s\b/g, "")
        .split(/[^A-Za-z0-9]+/)
        .filter(Boolean)
        .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
        .join("");
}

function directionFrom(center, anchor) {
    const dx = anchor.u - center.u;
    const dy = anchor.v - center.v;
    if (Math.abs(dx) >= Math.abs(dy)) {
        return dx >= 0 ? "east" : "west";
    }
    return dy >= 0 ? "south" : "north";
}

/** 同一关卡的同名传送点先按相对中心的方位加后缀，再按标记 ID 给同方位的点编号。 */
export function disambiguatedNames(levelAnchors, nameOf, directions) {
    const groups = new Map();
    for (const anchor of levelAnchors) {
        const name = nameOf(anchor);
        groups.set(name, [
            ...(groups.get(name) ?? []),
            anchor,
        ]);
    }

    const names = new Map();
    for (const [
        name,
        group,
    ] of groups) {
        if (group.length === 1) {
            names.set(group[0].id, name);
            continue;
        }
        const center = {
            u: group.reduce((sum, anchor) => sum + anchor.u, 0) / group.length,
            v: group.reduce((sum, anchor) => sum + anchor.v, 0) / group.length,
        };
        const byDirection = new Map();
        for (const anchor of [...group].sort((a, b) => Number(a.id) - Number(b.id))) {
            const direction = directionFrom(center, anchor);
            byDirection.set(direction, [
                ...(byDirection.get(direction) ?? []),
                anchor,
            ]);
        }
        for (const [
            direction,
            members,
        ] of byDirection) {
            members.forEach((anchor, offset) => {
                names.set(anchor.id, `${name}${directions[direction]}${members.length > 1 ? offset + 1 : ""}`);
            });
        }
    }
    return names;
}

export function englishNames(levelAnchors) {
    return disambiguatedNames(
        levelAnchors,
        (anchor) => toPascalCase(anchor.area_names?.en_us || TP_POINT_NAMES.en_us),
        EN_DIRECTIONS,
    );
}

const GAME_MARK_ICONS = {icon_map_ranch: "Ranch", icon_map_ship_teleport: "ShipReception"};

export function specialTeleportIcon(point) {
    const icon = GAME_MARK_ICONS[point.icon];
    if (!icon) throw new Error(`[SceneTeleport] 特殊点 ${point.id} 的图标 ${point.icon} 未登记`);
    return icon;
}

function levelPrefix(levelConfig) {
    return `${levelConfig.region}${levelConfig.sub_region}`;
}

/** 已登记的协议传送点入口名，供其他任务调用。 */
export function entryNode(levelConfig, name) {
    return `SceneEnterWorld${levelPrefix(levelConfig)}${name}`;
}

function teleportEntry(
    levelConfig,
    {point, name, entryName = name, alias, rateLimit = 0, levelName, areaName, zone, icon = "TeleportAnchor", todo},
) {
    const prefix = levelPrefix(levelConfig);
    const special = point.kind === "reception" || point.kind === "ranch";
    const next = [
        `[JumpBack]__ScenePrivateMapTeleportChoose${special ? icon : ""}`,
        "[JumpBack]__ScenePrivateMapMarkerPanelClose",
        `__ScenePrivateMapTeleportConfirm${special ? icon : ""}`,
    ];
    if (icon === "TeleportAnchor") {
        next.push("__ScenePrivateMapTeleportAnchorLocked");
    }
    next.push("__ScenePrivateMapTeleportSuccess");
    return {
        Node: `__ScenePrivateMap${prefix}EnterWorld${prefix}${name}`,
        Level: point.level,
        Entry: entryNode(levelConfig, entryName),
        Alias: alias && entryNode(levelConfig, alias),
        RateLimit: rateLimit,
        Enabled: !todo,
        Action: todo ? "DoNothing" : "Click",
        EnterMap: `SceneEnterMap${prefix}`,
        PickAnchor: `__ScenePrivateMap${prefix}EnterWorldAnchorWithPick`,
        Zone: zone,
        Icon: icon,
        At: [
            point.u,
            point.v,
        ],
        Next: todo ? [] : next,
        Desc: todo ? `TODO ${todo}（${levelName}-${areaName}）` : `在地图界面找锚点 (${levelName}-${areaName})`,
        EntryDesc: todo ? `TODO ${todo}（${levelName}-${areaName}）` : `从任意界面传送到${levelName}-${areaName}`,
    };
}

function campTodo(overview, region, links, point) {
    if (overview[region.overview]?.area?.[point.level]) return undefined;
    const link = links.find((candidate) => candidate.target_level === point.level);
    if (!link || link.display_tier > 0) return "缺少可从父地图进入的主图层切图入口";
    if (!Number.isInteger(point.tier)) return "重新导出协议传送点的楼层编号";
    if (point.tier > 0) return `核对楼层 ${point.tier} 的选择及其传送图标`;
    return undefined;
}

/** 已登记的协议传送点与入口名，供需要选择起点的任务使用。 */
export function registeredAnchors() {
    const data = readTeleportAnchors();
    const config = readAnchorsConfig();
    const overview = readMapOverview();
    const {links} = readTeleportExtras();
    const anchorsById = new Map(
        data.anchors.map((anchor) => [
            anchor.id,
            anchor,
        ]),
    );
    const registered = [];
    for (const [
        levelId,
        levelConfig,
    ] of Object.entries(config.levels)) {
        for (const [
            name,
            id,
        ] of Object.entries(levelConfig.anchors)) {
            const anchor = anchorsById.get(id);
            if (!anchor) {
                throw new Error(
                    `[SceneTeleport] 协议传送点 ${id}（${levelId}）已不在数据里，请从 anchors.json 移除并处理引用它的节点`,
                );
            }
            if (!campTodo(overview, config.regions[levelConfig.region], links, anchor)) {
                registered.push({...anchor, entry: entryNode(levelConfig, name)});
            }
        }
    }
    return registered;
}

export function buildTeleportAnchors() {
    const data = readTeleportAnchors();
    const config = readAnchorsConfig();
    const overview = readMapOverview();
    const {links} = readTeleportExtras();
    const anchorsById = new Map(
        data.anchors.map((anchor) => [
            anchor.id,
            anchor,
        ]),
    );

    const entries = [];
    for (const [
        levelId,
        levelConfig,
    ] of Object.entries(config.levels)) {
        const region = config.regions[levelConfig.region];
        const map = levelConfig.map ?? region.map;
        const zone = mapZone(data.maps, map);
        const levelAnchors = data.anchors.filter((anchor) => anchor.level === levelId);
        if (levelAnchors.length === 0 && Object.keys(levelConfig.anchors).length === 0) continue;
        if (!zone) throw new Error(`[SceneTeleport] 关卡 ${levelId} 的底图 ${map} 无法用于地图识别`);
        const levelName = data.levels[levelId].names.zh_cn;
        const areaNames = disambiguatedNames(
            levelAnchors,
            (anchor) => anchor.area_names?.zh_cn || TP_POINT_NAMES.zh_cn,
            ZH_DIRECTIONS,
        );
        for (const [
            name,
            id,
        ] of Object.entries(levelConfig.anchors)) {
            const anchor = anchorsById.get(id);
            if (!anchor || anchor.level !== levelId || anchor.map !== map) {
                throw new Error(
                    `[SceneTeleport] 协议传送点 ${id}（${levelId}）已不在数据里，请从 anchors.json 移除并处理引用它的节点`,
                );
            }
            entries.push(
                teleportEntry(levelConfig, {
                    point: anchor,
                    name,
                    levelName,
                    areaName: areaNames.get(id),
                    zone,
                    todo: campTodo(overview, region, links, anchor),
                }),
            );
        }
    }
    return entries;
}

export function buildTeleportCores() {
    const {points, levels, maps} = readTeleportCores();
    const config = readAnchorsConfig();
    const legacyNames = new Map(Object.entries(config.core_entry_names));
    const entries = [];
    for (const point of points) {
        const levelConfig = config.levels[point.level];
        if (!levelConfig) {
            continue;
        }
        const region = config.regions[levelConfig.region];
        const zone = mapZone(maps, point.map);
        if (
            !zone ||
            point.map !== (levelConfig.map ?? region.map) ||
            !Number.isFinite(point.u) ||
            !Number.isFinite(point.v)
        ) {
            throw new Error(`[SceneTeleport] 核心传送点 ${point.id}（${point.level}）的底图或坐标无效`);
        }
        if (point.kind !== "hub" && point.kind !== "settlement") {
            throw new Error(`[SceneTeleport] 核心传送点 ${point.id} 的类型无效：${point.kind}`);
        }
        const levelName = levels[point.level]?.names?.zh_cn;
        // 主核心的地图标记名来自 MapMarkTempTable.mark_sp_hub.name。
        const areaName = point.kind === "hub" ? "协议核心" : point.names?.zh_cn;
        if (!levelName || !areaName) {
            throw new Error(`[SceneTeleport] 核心传送点 ${point.id}（${point.level}）缺少名称`);
        }
        const suffix = point.kind === "hub" ? "Core" : "SettlementCore";
        const legacy = legacyNames.get(point.id);
        entries.push(
            teleportEntry(levelConfig, {
                point,
                name: suffix,
                entryName: legacy?.name ?? `${suffix}Icon`,
                alias: legacy?.alias,
                rateLimit: legacy?.rate_limit,
                levelName,
                areaName,
                zone,
                icon: "Core",
            }),
        );
        legacyNames.delete(point.id);
    }
    if (legacyNames.size) {
        throw new Error(`[SceneTeleport] 旧入口缺少对应的核心传送点：${[...legacyNames.keys()].join("、")}`);
    }
    return entries;
}

export function buildRanchTeleports() {
    const {levels} = readTeleportAnchors();
    const config = readAnchorsConfig();
    const {points, maps} = readTeleportExtras();
    return points
        .filter((point) => point.kind === "ranch")
        .map((point) => {
            const level = config.levels[point.level];
            const region = config.regions[level?.region];
            const zone = mapZone(maps, point.map);
            if (!level || !region || !zone || !Number.isFinite(point.u) || !Number.isFinite(point.v)) {
                throw new Error(`[SceneTeleport] 无法生成牧场传送点 ${point.id}（${point.level}）`);
            }
            return teleportEntry(level, {
                point,
                name: "Ranch",
                levelName: levels[point.level].names.zh_cn,
                areaName: point.names.zh_cn,
                zone,
                icon: specialTeleportIcon(point),
            });
        });
}

export function shipMapPosition({u, v}, {inverse_xz}, mapInfo) {
    if (!inverse_xz) return {u, v};
    const [
        width,
        height,
    ] = mapInfo.size;
    if (width !== height) throw new Error("[SceneTeleport] 帝江号换轴要求正方形底图");
    // LevelMapLoader 将界面平面坐标 (x, y) 变成 (y, -x)。底图像素的纵轴朝下。
    return {u: Number((width - v).toFixed(3)), v: u};
}

export function buildShipTeleports() {
    const {anchors} = readTeleportAnchors();
    const {points, maps, ship_map: ship} = readTeleportExtras();
    if (!ship?.level || !ship.names?.zh_cn)
        throw new Error("[SceneTeleport] 缺少帝江号地图数据，请重新导出 teleport_extras");
    const config = readAnchorsConfig();
    const aliases = new Map(Object.entries(config.ship_entry_names));
    const zone = mapZone(maps, ship.map);
    const all = [
        ...anchors.filter((point) => point.level === ship.level),
        ...points.filter((point) => point.kind === "reception" && point.map === ship.map),
    ];
    const entries = all.map((point) => {
        if (!zone || point.map !== ship.map || !Number.isFinite(point.u) || !Number.isFinite(point.v)) {
            throw new Error(`[SceneTeleport] 帝江号点位 ${point.id} 缺少有效的底图坐标`);
        }
        const ownShip = point.level === ship.level;
        const names = point.area_names ?? point.names;
        const alias = aliases.get(point.id);
        aliases.delete(point.id);
        return teleportEntry(
            {region: "Dijiang", sub_region: ""},
            {
                point: {...point, ...shipMapPosition(point, ship, maps[ship.map])},
                name: alias ?? (ownShip ? toPascalCase(names.en_us) : "GuestReception"),
                levelName: ship.names.zh_cn,
                areaName: names.zh_cn,
                zone,
                icon: point.kind ? specialTeleportIcon(point) : "TeleportAnchor",
                todo: ownShip ? undefined : "核对拜访场景的进图方式和传送按钮",
            },
        );
    });
    if (aliases.size) throw new Error(`[SceneTeleport] 帝江号旧入口缺少点位：${[...aliases.keys()].join("、")}`);
    return entries;
}
