import {mkdirSync, writeFileSync} from "node:fs";
import {dirname, resolve} from "node:path";
import {fileURLToPath} from "node:url";

import {format, resolveConfig} from "prettier";

import {overviewLevels} from "../SceneTeleport/map-levels.mjs";
import {
    buildShipTeleports,
    buildTeleportAnchors,
    mapZone,
    readAnchorsConfig,
    readMapOverview,
    readTeleportAnchors,
    readTeleportCores,
    readTeleportExtras,
    specialTeleportIcon,
} from "../SceneTeleport/model.mjs";
import {repoRoot} from "../utils/paths.mjs";
import {buildMapScenes} from "./map-scenes.mjs";

const teleportDir = resolve(repoRoot, "assets/resource/pipeline/SceneManager/Teleport");
const outputPath = resolve(teleportDir, "SceneMapOverview.json");
const interfacePath = resolve(teleportDir, "Interface/SceneMapRegions.json");
const nodePrefix = "__ScenePrivateMapOverview";

export function nodeName(region, map) {
    return `${nodePrefix}_${region}_EnterMap_${map}`;
}

export function successName(region, map) {
    return `__ScenePrivateMapAnyEnterMap_${region}_${map}_Success`;
}

function validateClicks(clicks) {
    if (!clicks || typeof clicks !== "object" || Array.isArray(clicks)) {
        throw new Error("[MapOverview] 点击数据为空或不是地区字典");
    }
    // 顶层发布元数据不参与地区校验，也不写入点击缓存。
    clicks = Object.fromEntries(Object.entries(clicks).filter(([key]) => key !== "version" && key !== "sha256"));
    if (Object.keys(clicks).length === 0) throw new Error("[MapOverview] 点击数据为空或不是地区字典");
    for (const [
        region,
        data,
    ] of Object.entries(clicks)) {
        if (!/^region\d+$/.test(region) || !data || typeof data !== "object" || Array.isArray(data)) {
            throw new Error(`[MapOverview] 非法地区: ${region}`);
        }
        if (typeof data.name !== "string" || !data.name.trim()) {
            throw new Error(`[MapOverview] ${region} 缺少地区名称`);
        }
        const maps = data.area;
        if (!maps || typeof maps !== "object" || Array.isArray(maps)) {
            throw new Error(`[MapOverview] ${region} 缺少 area 地图字典`);
        }
        if (Object.keys(maps).length === 0) throw new Error(`[MapOverview] ${region} 没有地图`);
        for (const [
            map,
            entry,
        ] of Object.entries(maps)) {
            const point = entry?.click;
            // 总览点击坐标采用 1280×720 基准；拒绝缺失、越界和非整数数据，避免写入错误点击。
            if (
                !/^[a-z0-9_]+$/.test(map) ||
                !Array.isArray(point) ||
                point.length !== 2 ||
                !point.every(Number.isInteger) ||
                point[0] < 0 ||
                point[0] >= 1280 ||
                point[1] < 0 ||
                point[1] >= 720
            ) {
                throw new Error(`[MapOverview] ${region}/${map} 的点击坐标非法: ${JSON.stringify(point)}`);
            }
        }
    }
    return clicks;
}

export function extractClicks(source) {
    source = validateClicks(source);
    const clicks = {};
    for (const [
        region,
        data,
    ] of Object.entries(source)) {
        clicks[region] = {name: data.name, area: {}};
        for (const [
            map,
            entry,
        ] of Object.entries(data.area)) {
            // 只缓存地区名称和点击点，不保留 polygon。
            clicks[region].area[map] = {click: entry.click};
        }
    }
    return clicks;
}

export function buildOverviewClicks(clicks, levels) {
    const nodes = {};
    for (const {levelId, region, names, link} of levels) {
        if (!region.overview || link) continue;
        const {name, area} = clicks[region.overview];
        nodes[nodeName(region.overview, levelId)] = {
            desc: `在${name.trim()}总览界面，点击进入${names.zh_cn}地图`,
            recognition: "DirectHit",
            action: {type: "Click", param: {target: area[levelId].click}},
            next: [successName(region.overview, levelId)],
            focus: {"Node.PipelineNode.Failed": "$task.SceneManager.focus.enter_map_failed"},
        };
    }
    return nodes;
}

async function formatOutput(path, nodes) {
    const config = await resolveConfig(path);
    return format(JSON.stringify(nodes, null, 4), {...config, filepath: path});
}

async function main() {
    if (process.argv.length > 2) {
        throw new Error("用法: node tools/pipeline-generate/MapOverview/generate.mjs");
    }
    const clicks = extractClicks(readMapOverview());
    const {links, points, ship_map: ship, maps} = readTeleportExtras();
    const levels = overviewLevels(clicks, readTeleportAnchors(), readTeleportCores(), readAnchorsConfig(), links);
    const zone = mapZone(maps, ship?.map);
    if (!zone || !ship?.level || !ship.names?.zh_cn || !ship.button_names?.zh_cn) {
        throw new Error("[SceneTeleport] 帝江号缺地图名、切图按钮文字或对应底图");
    }
    levels.push({
        levelId: ship.level,
        names: ship.names,
        prefix: "Dijiang",
        zone,
        ship,
        region: {name: ship.names.zh_cn, any_anchor_level: ship.level},
    });
    const specialMarks = points.map((point) => ({icon: specialTeleportIcon(point), names: point.names}));
    const {interfaces, scenes} = buildMapScenes(
        levels,
        [
            ...buildTeleportAnchors(),
            ...buildShipTeleports(),
        ],
        specialMarks,
    );
    const overview = buildOverviewClicks(clicks, levels);
    const [
        entries,
        nodes,
    ] = await Promise.all([
        formatOutput(interfacePath, interfaces),
        formatOutput(outputPath, {...overview, ...scenes}),
    ]);
    mkdirSync(dirname(interfacePath), {recursive: true});
    writeFileSync(interfacePath, entries, "utf8");
    writeFileSync(outputPath, nodes, "utf8");
    console.log(
        `[MapOverview] 已生成 ${Object.keys(overview).length} 个总览点击节点和 ${Object.keys(interfaces).length} 个地图接口`,
    );
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    await main();
}
