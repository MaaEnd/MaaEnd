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

const ZH_DIRECTIONS = {east: "东侧", west: "西侧", south: "南侧", north: "北侧"};
const EN_DIRECTIONS = {east: "East", west: "West", south: "South", north: "North"};

export function readTeleportAnchors() {
    let data;
    try {
        data = readJsonc(TELEPORT_ANCHORS_PATH);
    } catch {
        throw new Error("[SceneTeleport] 缺少营地数据，请先运行 pnpm fetch:zmdmap --only teleport_anchors");
    }
    if (!data.levels) {
        throw new Error(
            "[SceneTeleport] 营地数据缺少区域名（levels / area_names），请等 zmdmap 用当前代码重新发布后再生成",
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

/** 同一关卡里名字相同的营地，按各自相对这几个点中心的方位加后缀；方位还撞就再按营地 ID 编号。 */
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
    return disambiguatedNames(levelAnchors, (anchor) => toPascalCase(anchor.area_names.en_us), EN_DIRECTIONS);
}

const round1 = (value) => Math.round(value * 10) / 10;

function levelPrefix(levelConfig) {
    return `${levelConfig.region}${levelConfig.sub_region}`;
}

/** 某个已登记营地的入口节点名，其它任务按它传送到这个营地。 */
export function entryNode(levelConfig, name) {
    return `SceneEnterWorld${levelPrefix(levelConfig)}${name}`;
}

function teleportEntry(
    levelConfig,
    region,
    {point, name, entryName = name, levelName, areaName, zone, icon = "TeleportAnchor"},
) {
    const prefix = levelPrefix(levelConfig);
    const next = [
        "[JumpBack]__ScenePrivateMapTeleportChoose",
        "[JumpBack]__ScenePrivateMapMarkerPanelClose",
        "__ScenePrivateMapTeleportConfirm",
    ];
    if (icon === "TeleportAnchor") {
        next.push("__ScenePrivateMapTeleportAnchorLocked");
    }
    next.push("__ScenePrivateMapTeleportSuccess");
    return {
        Node: `__ScenePrivateMap${prefix}EnterWorld${prefix}${name}`,
        Entry: entryName && entryNode(levelConfig, entryName),
        EnterMap: `SceneEnterMap${prefix}`,
        PickAnchor: `__ScenePrivateMap${prefix}EnterWorldAnchorWithPick`,
        Zone: zone,
        Icon: icon,
        At: [
            round1(point.u),
            round1(point.v),
        ],
        Next: next,
        Desc: `在地图界面找锚点 (${levelName}-${areaName})`,
        EntryDesc: `从任意界面进入${region.name}-${levelName}-${areaName}大世界`,
    };
}

/** 已登记营地及其入口名，供需要选择起点的任务使用。 */
export function registeredAnchors() {
    const data = readTeleportAnchors();
    const config = readAnchorsConfig();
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
                    `[SceneTeleport] 营地 ${id}（${levelId}）已不在数据里，请从 anchors.json 移除并处理引用它的节点`,
                );
            }
            registered.push({...anchor, entry: entryNode(levelConfig, name)});
        }
    }
    return registered;
}

export function buildTeleportAnchors() {
    const data = readTeleportAnchors();
    const config = readAnchorsConfig();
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
        const missingArea = levelAnchors.find((anchor) => !anchor.area_names?.zh_cn);
        if (missingArea) {
            throw new Error(`[SceneTeleport] 营地 ${missingArea.id}（${levelId}）没有区域名`);
        }
        const areaNames = disambiguatedNames(levelAnchors, (anchor) => anchor.area_names.zh_cn, ZH_DIRECTIONS);
        const levelName = data.levels[levelId].names.zh_cn;

        for (const [
            name,
            id,
        ] of Object.entries(levelConfig.anchors)) {
            const anchor = anchorsById.get(id);
            if (!anchor || anchor.level !== levelId || anchor.map !== map) {
                throw new Error(
                    `[SceneTeleport] 营地 ${id}（${levelId}）已不在数据里，请从 anchors.json 移除并处理引用它的节点`,
                );
            }
            entries.push(
                teleportEntry(levelConfig, region, {point: anchor, name, levelName, areaName: areaNames.get(id), zone}),
            );
        }
    }
    return entries;
}

export function buildTeleportCores() {
    const {points, levels, maps} = readTeleportCores();
    const config = readAnchorsConfig();
    const manualEntries = new Set(config.manual_core_entries);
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
        const areaName = point.kind === "hub" ? "核心区" : point.names?.zh_cn;
        if (!levelName || !areaName) {
            throw new Error(`[SceneTeleport] 核心传送点 ${point.id}（${point.level}）缺少名称`);
        }
        const suffix = point.kind === "hub" ? "Core" : "SettlementCore";
        entries.push(
            teleportEntry(levelConfig, region, {
                point,
                name: suffix,
                entryName: manualEntries.has(point.id) ? null : `${suffix}Icon`,
                levelName,
                areaName,
                zone,
                icon: "Core",
            }),
        );
        manualEntries.delete(point.id);
    }
    if (manualEntries.size) {
        throw new Error(`[SceneTeleport] 手写入口缺少对应的核心传送点：${[...manualEntries].join("、")}`);
    }
    return entries;
}
