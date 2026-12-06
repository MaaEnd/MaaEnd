import {writeFileSync} from "node:fs";
import {overviewLevels} from "./map-levels.mjs";
import {
    ANCHORS_CONFIG_PATH,
    englishNames,
    readAnchorsConfig,
    readMapOverview,
    readTeleportAnchors,
    readTeleportCores,
    readTeleportExtras,
} from "./model.mjs";

const data = readTeleportAnchors();
const config = readAnchorsConfig();
const newLevels = [];
const {links} = readTeleportExtras();
for (const {levelId, level} of overviewLevels(readMapOverview(), data, readTeleportCores(), config, links)) {
    if (!config.levels[levelId]) {
        config.levels[levelId] = level;
        newLevels.push(levelId);
    }
}

const added = [];
const anchorsByLevel = Map.groupBy(data.anchors, (anchor) => anchor.level);
for (const [
    levelId,
    levelConfig,
] of Object.entries(config.levels)) {
    const levelAnchors = anchorsByLevel.get(levelId) ?? [];
    const known = levelConfig.anchors;
    const knownIds = new Set(Object.values(known));
    const names = englishNames(levelAnchors);
    for (const anchor of [...levelAnchors].sort((a, b) => Number(a.id) - Number(b.id))) {
        if (knownIds.has(anchor.id)) {
            continue;
        }
        const base = names.get(anchor.id);
        let name = base;
        for (let ordinal = 2; name in known; ordinal++) {
            name = `${base}${ordinal}`;
        }
        known[name] = anchor.id;
        added.push(`${levelId} ${levelConfig.sub_region}${name} <- ${anchor.id}`);
    }
}

if (newLevels.length > 0 || added.length > 0) {
    writeFileSync(ANCHORS_CONFIG_PATH, `${JSON.stringify({levels: config.levels}, null, 4)}\n`, "utf8");
    if (newLevels.length > 0) console.log(`[SceneTeleport] 新增地图：${newLevels.join("、")}`);
    if (added.length > 0) console.log(`[SceneTeleport] 新增 ${added.length} 个协议传送点：\n  ${added.join("\n  ")}`);
} else {
    console.log("[SceneTeleport] anchors.json 无变化");
}
