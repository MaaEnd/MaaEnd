import {mapZone, toPascalCase} from "./model.mjs";

/** 标题 OCR 的字符纠正表，例如把常被读错的「日」纠正成「旧」。 */
function titleReplaceOf(levelId, known) {
    const pairs = known?.title_replace;
    if (pairs === undefined) return undefined;
    if (!Array.isArray(pairs) || pairs.length === 0) {
        throw new Error(`[SceneTeleport] ${levelId} 的 title_replace 必须是非空的「原文, 替换」数组`);
    }
    for (const pair of pairs) {
        if (!Array.isArray(pair) || pair.length !== 2 || pair.some((text) => typeof text !== "string" || !text)) {
            throw new Error(
                `[SceneTeleport] ${levelId} 的 title_replace 每项必须是两个非空字符串: ${JSON.stringify(pair)}`,
            );
        }
    }
    return pairs;
}

/** 已登记的入口名保持稳定，新关卡从游戏总览或父地图的切图标记发现。 */
export function overviewLevels(overview, anchors, cores, config, links = []) {
    const maps = {...cores.maps, ...anchors.maps};
    const namesByLevel = {...cores.levels, ...anchors.levels};
    const mapByLevel = new Map(
        [
            ...anchors.anchors,
            ...cores.points,
        ].map((point) => [
            point.level,
            point.map,
        ]),
    );
    const prefixes = new Map();
    const result = new Map();

    function add(levelId, regionKey, parent, link) {
        const region = config.regions[regionKey];
        const names = namesByLevel[levelId]?.names;
        const known = config.levels[levelId];
        const map = mapByLevel.get(levelId);
        const zone = mapZone(maps, map);
        if (!names?.zh_cn || !names.en_us || !zone) {
            if (known) throw new Error(`[SceneTeleport] 已接入关卡 ${levelId} 缺少名称或地图底图`);
            return;
        }
        if (known && (known.region !== regionKey || (known.map ?? region.map) !== map)) {
            throw new Error(`[SceneTeleport] 已接入关卡 ${levelId} 的地区或底图与游戏数据不符`);
        }
        const subRegion = known?.sub_region ?? toPascalCase(names.en_us);
        const prefix = `${regionKey}${subRegion}`;
        if (!subRegion) throw new Error(`[SceneTeleport] ${levelId} 无法从 ${names.en_us} 得到入口名`);
        if (prefixes.has(prefix)) {
            throw new Error(`[SceneTeleport] 关卡 ${prefixes.get(prefix)} 和 ${levelId} 的地图入口重名：${prefix}`);
        }
        prefixes.set(prefix, levelId);
        const level = known ?? {
            region: regionKey,
            sub_region: subRegion,
            ...(map !== region.map ? {map} : {}),
            anchors: {},
        };
        result.set(levelId, {
            levelId,
            regionKey,
            region,
            level,
            names,
            prefix,
            zone,
            parent,
            link,
            titleReplace: titleReplaceOf(levelId, known),
        });
    }

    for (const [
        regionKey,
        region,
    ] of Object.entries(config.regions)) {
        for (const levelId of Object.keys(overview[region.overview]?.area ?? {}).sort()) {
            add(levelId, regionKey);
        }
    }
    for (const parent of result.values()) {
        for (const link of links) {
            if (link.level === parent.levelId && !result.has(link.target_level)) {
                add(link.target_level, parent.regionKey, parent, link);
            }
        }
    }
    for (const levelId of Object.keys(config.levels)) {
        if (!result.has(levelId)) {
            throw new Error(`[SceneTeleport] 总览和切图数据没有已登记的关卡 ${levelId}，请核对地图数据和引用`);
        }
    }
    return [...result.values()];
}
