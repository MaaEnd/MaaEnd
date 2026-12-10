// 目的地来自 zmdmap。这里描述地图界面上通用的识别与点击步骤。
const TITLE_ROI = [
    0,
    0,
    250,
    60,
];
const REGION_TAB_ROI = [
    -450,
    -150,
    350,
    150,
];
const LINK_LABEL_OFFSET = [
    -120,
    -52,
    240,
    104,
];
const NO_DELAY = {pre_delay: 0, post_delay: 0, rate_limit: 0};

export function mapNamePatterns(names, prefix = "^") {
    return [
        ...new Set(
            Object.entries(names).map(
                ([
                    locale,
                    name,
                ]) => {
                    const literal = name.replace(/[.*+?^$(){}|[\]\\]/g, "\\$&");
                    const text = locale === "en_us" ? literal.replace(/ +/g, "\\s*") : literal;
                    return `${locale === "en_us" ? "(?i)" : ""}${prefix}${text}\\s*$`;
                },
            ),
        ),
    ];
}

function overviewTab(regionKey, state) {
    return {
        recognition: "TemplateMatch",
        roi: REGION_TAB_ROI,
        template: [`SceneManager/MapOverview${regionKey}${state}.png`],
        threshold: 0.9,
    };
}

function overviewRoute({region, regionKey, levelId, prefix, target, success}, scenes) {
    const tab = `__ScenePrivateMapOverviewSwitchMapOverview${regionKey}`;
    const overview = `__ScenePrivateMapOverviewEnterMap${prefix}`;
    scenes[tab] ??= {
        desc: `切到${region.name}总览`,
        ...overviewTab(regionKey, "NotChoose"),
        action: "Click",
        post_wait_freezes: 400,
    };
    scenes[overview] = {
        desc: `从总览进入${target}地图`,
        ...overviewTab(regionKey, "Choose"),
        ...NO_DELAY,
        next: [`__ScenePrivateMapOverview_${region.overview}_EnterMap_${levelId}`],
    };
    const enter = `__ScenePrivateMapAnyEnterMap${prefix}`;
    scenes[enter] = {
        desc: `在任意地图界面进入${target}地图`,
        recognition: "And",
        all_of: ["InMapAny"],
        ...NO_DELAY,
        next: [
            success,
            overview,
            `[JumpBack]${tab}`,
            "[JumpBack]__ScenePrivateMapAnyEnterMapOverview",
        ],
    };
    return {
        desc: `进入${target}地图`,
        ...NO_DELAY,
        next: [
            enter,
            "[JumpBack]SceneEnterMapAny",
        ],
    };
}

function submapRoute({prefix, target, names, parent, link, success}, scenes) {
    const fromParent = `__ScenePrivateMapEnterSubMap${prefix}`;
    const locate = `${fromParent}Locate`;
    const click = `${fromParent}Click`;
    const tier = link.display_tier ?? 0;
    const pending = tier > 0 ? `TODO 需要在${parent.names.zh_cn}选择楼层 ${tier}。` : undefined;
    scenes[fromParent] = {
        desc: pending ?? `从${parent.names.zh_cn}切到${names.zh_cn}地图`,
        ...(pending ? {enabled: false} : {}),
        recognition: "And",
        all_of: [`InMap${parent.prefix}`],
        ...NO_DELAY,
        next: [
            "[JumpBack]SceneMapLayerSwitchToMain",
            locate,
        ],
    };
    scenes[locate] = {
        desc: `定位${names.zh_cn}切图按钮的底图坐标（${link.id}）`,
        recognition: "Custom",
        custom_recognition: "MapFind",
        custom_recognition_param: {
            zone: parent.zone,
            at: [
                link.u,
                link.v,
            ],
        },
        ...NO_DELAY,
        next: [click],
    };
    // 用坐标附近实际显示的目标地图名确认按钮。入口随游戏进度出现时才能点中。
    scenes[click] = {
        desc: `点击${names.zh_cn}切图按钮`,
        recognition: "OCR",
        roi: locate,
        roi_offset: LINK_LABEL_OFFSET,
        expected: mapNamePatterns(names),
        ...NO_DELAY,
        action: "Click",
        next: [success],
    };
    return {
        desc: pending ?? `进入${target}地图`,
        ...(pending ? {enabled: false} : {}),
        ...NO_DELAY,
        next: [
            success,
            fromParent,
            `[JumpBack]SceneEnterMap${parent.prefix}`,
        ],
    };
}

function shipRoute({target, ship, success}, scenes) {
    const button = "__ScenePrivateMapEnterDijiang";
    scenes[button] = {
        desc: `点击地图右上角的${target}切图按钮`,
        recognition: "And",
        all_of: [
            "InMapAny",
            {
                recognition: "OCR",
                roi: [
                    -260,
                    0,
                    260,
                    160,
                ],
                expected: mapNamePatterns(ship.button_names),
            },
        ],
        box_index: 1,
        ...NO_DELAY,
        action: "Click",
        next: [success],
    };
    return {
        desc: `进入${target}地图`,
        ...NO_DELAY,
        next: [
            success,
            button,
            "[JumpBack]SceneEnterMapAny",
        ],
    };
}

function anyAnchorRoute({prefix, target, names, pointNodes, ship}, interfaces, scenes) {
    const select = `__ScenePrivateMap${prefix}EnterTeleport`;
    if (!pointNodes.length) throw new Error(`[SceneTeleport] ${names.zh_cn} 缺少可用的协议传送点`);
    interfaces[`SceneEnterWorld${prefix}`] = {
        desc: `从任意界面进入${target}大世界`,
        ...NO_DELAY,
        next: [
            ...(ship ? ["__ScenePrivateAnyEnterWorldDijiangSuccess"] : []),
            select,
            `[JumpBack]SceneEnterMap${prefix}`,
        ],
    };
    scenes[select] = {
        desc: `在${target}选择一个协议传送点`,
        recognition: "And",
        all_of: [`InMap${prefix}`],
        ...NO_DELAY,
        next: [
            "[JumpBack]SceneMapLayerSwitchToMain",
            ...pointNodes,
        ],
    };
}

function addSpecialTeleportPanels(scenes, marks) {
    for (const {icon, names} of marks) {
        const confirm = `__ScenePrivateMapTeleportConfirm${icon}`;
        const choose = `__ScenePrivateMapTeleportChoose${icon}`;
        const expected = mapNamePatterns(names);
        scenes[choose] ??= {
            desc: `在重叠标记中选择${names.zh_cn}`,
            recognition: "OCR",
            roi: [
                -500,
                350,
                400,
                300,
            ],
            expected,
            ...NO_DELAY,
            action: "Click",
        };
        scenes[confirm] ??= {
            desc: `确认打开${names.zh_cn}详情`,
            recognition: "And",
            all_of: [
                {
                    recognition: "OCR",
                    roi: [
                        -340,
                        36,
                        330,
                        88,
                    ],
                    expected,
                },
                "TeleportButton",
            ],
            ...NO_DELAY,
            next: ["__ScenePrivateMapTeleportConfirm"],
        };
    }
}

export function buildMapScenes(levels, anchorEntries = [], specialMarks = []) {
    const interfaces = {};
    const scenes = {};
    for (const map of levels) {
        const {region, levelId, names, prefix, link, ship} = map;
        const target = ship ? names.zh_cn : `${region.name}-${names.zh_cn}`;
        const inMap = `InMap${prefix}`;
        const success = `__ScenePrivateMapAnyEnterMap_${region.overview ?? prefix}_${levelId}_Success`;
        // 标题常被 OCR 读错的字符按关卡配置纠正，例如武陵「旧水坝」的「旧」会读成「日」。
        const title = {
            recognition: "OCR",
            roi: TITLE_ROI,
            expected: mapNamePatterns(names, "^.*"),
            ...(map.titleReplace ? {replace: map.titleReplace} : {}),
        };
        interfaces[inMap] = {
            desc: `在${target}地图界面`,
            recognition: "And",
            all_of: [
                "InMapAny",
                title,
                // 拜访地图和本船可能同名。船形按钮的标题只在非本船地图显示。
                ...(ship
                    ? [
                          {
                              recognition: "OCR",
                              roi: [
                                  -260,
                                  0,
                                  260,
                                  160,
                              ],
                              expected: mapNamePatterns(ship.button_names),
                              inverse: true,
                          },
                      ]
                    : []),
            ],
        };
        scenes[success] = {
            desc: `确认已进入${target}地图`,
            recognition: "And",
            all_of: [inMap],
            ...NO_DELAY,
        };
        const route = {...map, target, success};
        interfaces[`SceneEnterMap${prefix}`] = ship
            ? shipRoute(route, scenes)
            : link
              ? submapRoute(route, scenes)
              : overviewRoute(route, scenes);
        scenes[`__ScenePrivateMap${prefix}EnterWorldAnchorWithPick`] = {
            desc: `在${target}地图选择传送点`,
            recognition: "And",
            all_of: [inMap],
            ...NO_DELAY,
            next: [
                "__ScenePrivateMapTeleportSuccess",
                "[JumpBack]SceneMapLayerSwitchToMain",
                "[JumpBack][Anchor]__ScenePrivateMapTeleportPickAnchor",
            ],
        };
        if (map.region.any_anchor_level === levelId) {
            const pointNodes = anchorEntries
                .filter((entry) => entry.Level === levelId && entry.Icon === "TeleportAnchor" && entry.Enabled)
                .map((entry) => entry.Node);
            anyAnchorRoute({...route, pointNodes}, interfaces, scenes);
        }
    }
    addSpecialTeleportPanels(scenes, specialMarks);
    return {interfaces, scenes};
}
