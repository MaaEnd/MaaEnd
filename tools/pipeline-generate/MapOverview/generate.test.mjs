import assert from "node:assert/strict";
import {test} from "node:test";

import {overviewLevels} from "../SceneTeleport/map-levels.mjs";
import {shipMapPosition} from "../SceneTeleport/model.mjs";
import {buildOverviewClicks, extractClicks, nodeName, successName} from "./generate.mjs";
import {buildMapScenes, mapNamePatterns} from "./map-scenes.mjs";

function sourceFixture() {
    return {
        version: "1.6.4+11262943-8",
        sha256: "fcf2e154faccd6343de2278f0c253c61e7414931bfc31ae525c73f43b1c59250",
        region01: {
            name: "四号谷地",
            area: {
                map01_lv001: {
                    polygon: [
                        [
                            0,
                            0,
                        ],
                        [
                            1,
                            1,
                        ],
                    ],
                    click: [
                        455,
                        478,
                    ],
                },
                map01_lv002: {
                    click: [
                        295,
                        261,
                    ],
                },
            },
        },
    };
}

test("按地区 name/area 和地图 click 提取数据，忽略 version、sha256 和 polygon", () => {
    const source = sourceFixture();
    assert.deepEqual(extractClicks(source), {
        region01: {
            name: "四号谷地",
            area: {
                map01_lv001: {
                    click: [
                        455,
                        478,
                    ],
                },
                map01_lv002: {
                    click: [
                        295,
                        261,
                    ],
                },
            },
        },
    });
});
test("拒绝非法点击点和缺失地区结构", () => {
    const source = sourceFixture();
    for (const invalid of [
        null,
        [],
        {},
        {version: "1.6.4", sha256: "hash"},
        {invalid: source.region01},
    ]) {
        assert.throws(() => extractClicks(invalid), /地区/);
    }
    for (const point of [
        undefined,
        [
            1280,
            478,
        ],
        [
            -1,
            0,
        ],
        [
            0,
            720,
        ],
        [
            1.5,
            2,
        ],
        [1],
        "455,478",
    ]) {
        source.region01.area.map01_lv001.click = point;
        assert.throws(() => extractClicks(source), /坐标非法/);
    }
    for (const invalid of [
        {name: "四号谷地"},
        {name: "四号谷地", area: []},
        {name: "四号谷地", area: {}},
    ]) {
        assert.throws(() => extractClicks({region01: invalid}), /area|没有地图/);
    }
    source.region01 = {
        name: " ",
        area: {
            map01_lv001: {
                click: [
                    1,
                    2,
                ],
            },
        },
    };
    assert.throws(() => extractClicks(source), /缺少地区名称/);
});

const settings = {
    regions: {Wuling: {map: "map02", overview: "region02", name: "武陵"}},
    levels: {},
};

function mapsFixture() {
    const clicks = extractClicks({
        region02: {
            name: "武陵",
            area: {
                map02_lv011: {
                    click: [
                        237,
                        513,
                    ],
                },
                indie_dg016: {
                    click: [
                        878,
                        529,
                    ],
                },
                map02_lv099: {
                    click: [
                        955,
                        380,
                    ],
                },
            },
        },
    });
    const anchors = {
        levels: {
            map02_lv011: {names: {zh_cn: "旧水坝", en_us: "Old Dam"}},
            indie_dg016: {names: {zh_cn: "遂明", en_us: "Suiming"}},
        },
        anchors: [
            {level: "map02_lv011", map: "map02"},
            {level: "indie_dg016", map: "indie_dg016"},
        ],
        maps: {map02: {zone: "map02base"}, indie_dg016: {zone: "indie_dg016"}},
    };
    return {clicks, anchors, cores: {points: [], levels: {}, maps: {}}};
}

test("按总览坐标、地图底图和关卡名称生成已接入的地图节点", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const levels = overviewLevels(clicks, anchors, cores, settings);
    const generated = buildOverviewClicks(clicks, levels);
    assert.deepEqual(
        levels.map(({prefix}) => prefix),
        [
            "WulingSuiming",
            "WulingOldDam",
        ],
    );
    assert.equal(levels[0].level.map, "indie_dg016");
    const damClick = nodeName("region02", "map02_lv011");
    const confirm = successName("region02", "map02_lv011");
    assert.deepEqual(
        generated[damClick].action.param.target,
        [
            237,
            513,
        ],
    );
    assert.deepEqual(generated[damClick].next, [confirm]);
    assert.equal(generated[nodeName("region02", "map02_lv099")], undefined);
    const {interfaces, scenes} = buildMapScenes(levels);
    assert.deepEqual(scenes[confirm].all_of, ["InMapWulingOldDam"]);
    // 英文长标题（如 Valley IV / Originium Science Park）在 250 像素处会被截断。
    assert.deepEqual(
        interfaces.InMapWulingOldDam.all_of[1].roi,
        [
            0,
            0,
            420,
            60,
        ],
    );
    const title = new RegExp(interfaces.InMapWulingOldDam.all_of[1].expected[0]);
    assert.match("武陵 旧水坝  ", title);
    assert.doesNotMatch("旧水坝内部", title);
    assert.ok(interfaces.SceneEnterMapWulingOldDam.next.includes("__ScenePrivateMapAnyEnterMapWulingOldDam"));
    assert.equal(scenes.__ScenePrivateMapOverviewEnterMapWulingOldDam.next.at(-1), damClick);
    assert.deepEqual(scenes.__ScenePrivateMapWulingOldDamEnterWorldAnchorWithPick.all_of, ["InMapWulingOldDam"]);
});

test("英文地图标题允许漏识别撇号，但不能匹配其他地图的后缀", () => {
    const [pattern] = mapNamePatterns({en_us: "Si's Painting"}, "^.*");
    assert.ok(pattern.startsWith("(?i)"));
    const title = new RegExp(pattern.slice(4), "i");
    assert.match("Wuling / Si's Painting", title);
    assert.match("Wuling / SISPAINTING", title);
    assert.doesNotMatch("Wuling / Sis Painting Interiors", title);
});

test("两个已登记关卡不能覆盖同名地图入口", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const config = {
        ...settings,
        levels: {
            map02_lv011: {region: "Wuling", sub_region: "OldDam"},
            indie_dg016: {region: "Wuling", sub_region: "OldDam", map: "indie_dg016"},
        },
    };
    assert.throws(() => overviewLevels(clicks, anchors, cores, config), /WulingOldDam/);
});

test("旧水坝和遂明都使用同一条总览坐标流程", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const levels = overviewLevels(clicks, anchors, cores, settings);
    const {interfaces, scenes} = buildMapScenes(levels);
    assert.ok(interfaces.SceneEnterMapWulingOldDam);
    assert.ok(interfaces.SceneEnterMapWulingSuiming);
    assert.deepEqual(scenes.__ScenePrivateMapOverviewEnterMapWulingOldDam.next, [nodeName("region02", "map02_lv011")]);
    assert.deepEqual(scenes.__ScenePrivateMapOverviewEnterMapWulingSuiming.next, [nodeName("region02", "indie_dg016")]);
});

test("关卡配置的 title_replace 会写到标题识别节点上", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const config = {
        ...settings,
        levels: {
            map02_lv011: {
                region: "Wuling",
                sub_region: "OldDam",
                title_replace: [
                    [
                        "日",
                        "旧",
                    ],
                ],
            },
        },
    };
    const levels = overviewLevels(clicks, anchors, cores, config);
    const {interfaces} = buildMapScenes(levels);
    assert.deepEqual(interfaces.InMapWulingOldDam.all_of[1].replace, [
        [
            "日",
            "旧",
        ],
    ]);
    assert.equal(interfaces.InMapWulingSuiming.all_of[1].replace, undefined);
});

test("title_replace 不是成对的字符串时报错", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const config = {
        ...settings,
        levels: {
            map02_lv011: {
                region: "Wuling",
                sub_region: "OldDam",
                title_replace: [
                    [
                        "日",
                    ],
                ],
            },
        },
    };
    assert.throws(() => overviewLevels(clicks, anchors, cores, config), /title_replace/);
});
test("子图先定位父地图上的坐标，再按目标地图名确认并点击", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const childId = "indie_dg007";
    anchors.levels[childId] = {names: {zh_cn: "首墩内部", en_us: "Marker Stone Interiors"}};
    anchors.anchors.push({level: childId, map: childId});
    anchors.maps[childId] = {zone: childId};
    const link = {
        id: "parent_se_1",
        level: "map02_lv011",
        target_level: childId,
        u: 321.12,
        v: 2239.2,
        display_tier: 0,
    };
    const links = [link];
    const levels = overviewLevels(clicks, anchors, cores, settings, links);
    const {interfaces, scenes} = buildMapScenes(levels);
    const jump = "__ScenePrivateMapEnterSubMapWulingMarkerStoneInteriors";
    const locate = `${jump}Locate`;
    const click = `${jump}Click`;
    assert.equal(buildOverviewClicks(clicks, levels)[nodeName("region02", childId)], undefined);
    assert.ok(interfaces.SceneEnterMapWulingMarkerStoneInteriors.next.includes(jump));
    assert.deepEqual(scenes[jump].all_of, ["InMapWulingOldDam"]);
    assert.equal(scenes[jump].next[0], "[JumpBack]SceneMapLayerSwitchToMain");
    assert.deepEqual(scenes[locate].custom_recognition_param, {
        zone: "Wuling",
        at: [
            321.12,
            2239.2,
        ],
    });
    assert.equal(scenes[locate].action, undefined);
    assert.equal(scenes[click].roi, locate);
    assert.match("首墩内部", new RegExp(scenes[click].expected[0]));
    assert.deepEqual(scenes[click].next, [successName("region02", childId)]);
    link.display_tier = 337;
    assert.equal(buildMapScenes(levels).interfaces.SceneEnterMapWulingMarkerStoneInteriors.enabled, false);
});

test("帝江号跟随游戏地图按钮文字和换轴配置", () => {
    const point = {u: 141.532, v: 191.708};
    const ship = {inverse_xz: true, button_names: {zh_cn: "O.M.V.帝江号"}};
    assert.deepEqual(
        shipMapPosition(point, ship, {
            size: [
                384,
                384,
            ],
        }),
        {u: 192.292, v: 141.532},
    );
    assert.deepEqual(
        shipMapPosition(
            point,
            {inverse_xz: false},
            {
                size: [
                    384,
                    384,
                ],
            },
        ),
        point,
    );
    const levels = [
        {
            levelId: "base01_lv001",
            prefix: "Dijiang",
            region: {name: "帝江号"},
            names: {zh_cn: "O.M.V.帝江号"},
            ship,
        },
    ];
    const {interfaces, scenes} = buildMapScenes(levels);
    const button = "__ScenePrivateMapEnterDijiang";
    assert.ok(interfaces.SceneEnterMapDijiang.next.includes(button));
    assert.match("O.M.V.帝江号", new RegExp(scenes[button].all_of[1].expected[0]));
    assert.deepEqual(buildOverviewClicks({}, levels), {});
});

test("已登记的关卡从总览移除时报告关卡编号", () => {
    const {clicks, anchors, cores} = mapsFixture();
    delete clicks.region02.area.map02_lv011;
    const level = {region: "Wuling", sub_region: "OldDam", anchors: {}};
    const config = {...settings, levels: {map02_lv011: level}};
    assert.throws(() => overviewLevels(clicks, anchors, cores, config), /总览和切图数据没有已登记的关卡 map02_lv011/);
});
