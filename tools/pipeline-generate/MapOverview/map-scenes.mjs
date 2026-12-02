// 游戏地图标题使用 LevelDescTable 的显示名，常规地图共用左上角标题位置。
const TITLE_ROI = [
    0,
    0,
    250,
    60,
];
const OVERVIEW_ROI = [
    -450,
    -150,
    350,
    150,
];

function titlePatterns(names, matchEnding) {
    const values = Object.entries(names).map(
        ([
            locale,
            name,
        ]) => {
            const literal = name.replace(/[.*+?^$(){}|[\]\\]/g, "\\$&");
            const pattern = locale === "en_us" ? literal.replace(/\s+/g, "\\s*") : literal;
            const title = matchEnding ? `^.*${pattern}\\s*$` : pattern;
            return locale === "en_us" ? `(?i)${title}` : title;
        },
    );
    return [...new Set(values)];
}

function buildNewMapEntry({regionKey, region, levelId, prefix, target, inMap, success}) {
    const enter = `__ScenePrivateMapAnyEnterMap${prefix}`;
    const overview = `__ScenePrivateMapOverviewEnterMap${prefix}`;
    return {
        entry: {
            desc: `从任意界面进入${target}地图界面`,
            pre_delay: 0,
            post_delay: 0,
            rate_limit: 0,
            next: [
                enter,
                "[JumpBack]SceneEnterMapAny",
            ],
        },
        scenes: {
            [enter]: {
                desc: `在任意地图界面，进入${target}地图`,
                recognition: "And",
                all_of: ["InMapAny"],
                pre_delay: 0,
                post_delay: 0,
                rate_limit: 0,
                next: [
                    success,
                    overview,
                    "[JumpBack]__ScenePrivateMapAnyEnterMapOverview",
                ],
            },
            [overview]: {
                desc: `在地图总览界面，进入${target}地图`,
                recognition: {
                    type: "TemplateMatch",
                    param: {
                        roi: OVERVIEW_ROI,
                        template: [
                            `SceneManager/MapOverview${regionKey}Choose.png`,
                            `SceneManager/MapOverview${regionKey}NotChoose.png`,
                        ],
                        threshold: 0.9,
                    },
                },
                pre_delay: 0,
                post_delay: 0,
                rate_limit: 0,
                next: [
                    `[JumpBack]__ScenePrivateMapOverviewSwitchMapOverview${regionKey}`,
                    `__ScenePrivateMapOverview_${region.overview}_EnterMap_${levelId}`,
                ],
            },
            [`__ScenePrivateMap${prefix}EnterWorldAnchorWithPick`]: {
                desc: `在${target}地图界面，进入[锚点]大世界`,
                recognition: "And",
                all_of: [inMap],
                pre_delay: 0,
                post_delay: 0,
                rate_limit: 0,
                next: [
                    "__ScenePrivateMapTeleportSuccess",
                    "[JumpBack]SceneMapLayerSwitchToMain",
                    "[JumpBack]__ScenePrivateMapZoomOut",
                    "[JumpBack][Anchor]__ScenePrivateMapTeleportPickAnchor",
                ],
            },
        },
    };
}

export function buildMapScenes(levels) {
    const interfaces = {};
    const scenes = {};
    for (const map of levels) {
        const {levelId, region, names, prefix, generateEntry, generateTitle} = map;
        const target = `${region.name}-${names.zh_cn}`;
        const inMap = `InMap${prefix}`;
        const success = `__ScenePrivateMapAnyEnterMap_${region.overview}_${levelId}_Success`;
        if (generateTitle) {
            const title = {roi: TITLE_ROI, expected: titlePatterns(names, generateEntry)};
            interfaces[inMap] = {
                desc: `在${target}地图界面`,
                recognition: "And",
                all_of: [
                    "InMapAny",
                    {recognition: "OCR", ...title},
                ],
            };
            const recognition =
                region.title_only && !generateEntry
                    ? {recognition: {type: "OCR", param: title}}
                    : {recognition: "And", all_of: [inMap]};
            scenes[success] = {
                desc: `在地图界面，成功进入${target}地图`,
                ...recognition,
                pre_wait_freezes: 100,
                pre_delay: 0,
                post_delay: 0,
            };
        }
        if (generateEntry) {
            const {entry, scenes: enterScenes} = buildNewMapEntry({...map, target, inMap, success});
            interfaces[`SceneEnterMap${prefix}`] = entry;
            Object.assign(scenes, enterScenes);
        }
    }
    return {interfaces, scenes};
}
