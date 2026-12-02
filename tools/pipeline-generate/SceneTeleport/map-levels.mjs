import {resolve} from "node:path";

import {readJsonc} from "../jsonc.mjs";
import {dataDir} from "../utils/paths.mjs";
import {mapZone, toPascalCase} from "./model.mjs";

export function readMapOverview() {
    return readJsonc(resolve(dataDir, "region3d.json"));
}

/** 只接入有总览位置、关卡名称及 MapFind 底图的关卡。登记过的入口名不随游戏译名变动。 */
export function overviewLevels(overview, anchors, cores, config) {
    const maps = {...cores.maps, ...anchors.maps};
    const levelNames = {...cores.levels, ...anchors.levels};
    const mapByLevel = new Map(
        [
            ...anchors.anchors,
            ...cores.points,
        ].map((point) => [
            point.level,
            point.map,
        ]),
    );
    const reserved = new Set(Object.values(config.levels).map(({region, sub_region}) => `${region}${sub_region}`));
    const result = [];
    for (const [
        regionKey,
        region,
    ] of Object.entries(config.regions)) {
        for (const levelId of Object.keys(overview[region.overview]?.area ?? {}).sort()) {
            const names = levelNames[levelId]?.names;
            const known = config.levels[levelId];
            const map = mapByLevel.get(levelId);
            const zone = mapZone(maps, map);
            if (!names?.zh_cn || !names.en_us || !zone) {
                if (known) throw new Error(`[SceneTeleport] 已接入关卡 ${levelId} 缺少名称或地图底图`);
                continue;
            }
            if (known && (known.region !== regionKey || (known.map ?? region.map) !== map)) {
                throw new Error(`[SceneTeleport] 已接入关卡 ${levelId} 的地区或底图与游戏数据不符`);
            }
            const subRegion = known?.sub_region ?? toPascalCase(names.en_us);
            const prefix = `${regionKey}${subRegion}`;
            if (!known && (!subRegion || reserved.has(prefix))) {
                throw new Error(`[SceneTeleport] ${levelId} 无法从 ${names.en_us} 得到唯一的入口名`);
            }
            reserved.add(prefix);
            const level = known ?? {
                region: regionKey,
                sub_region: subRegion,
                ...(map !== region.map ? {map} : {}),
                anchors: {},
            };
            result.push({
                levelId,
                regionKey,
                region,
                level,
                names,
                prefix,
                generateEntry: !config.manual_map_entries.includes(levelId),
                generateTitle: !config.manual_map_titles.includes(levelId),
            });
        }
    }
    const available = new Set(result.map(({levelId}) => levelId));
    for (const levelId of Object.keys(config.levels)) {
        if (!available.has(levelId)) {
            throw new Error(`[SceneTeleport] 总览没有已登记的关卡 ${levelId}，请核对地图数据和引用`);
        }
    }
    return result;
}
