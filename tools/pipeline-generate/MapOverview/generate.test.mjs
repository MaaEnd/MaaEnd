import assert from "node:assert/strict";
import {test} from "node:test";

import {overviewLevels} from "../SceneTeleport/map-levels.mjs";
import {buildOverviewClicks, extractClicks, nodeName, successName} from "./generate.mjs";
import {buildMapScenes} from "./map-scenes.mjs";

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
    manual_map_entries: [],
    manual_map_titles: [],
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
    const title = new RegExp(interfaces.InMapWulingOldDam.all_of[1].expected[0]);
    assert.match("武陵 旧水坝  ", title);
    assert.doesNotMatch("旧水坝内部", title);
    assert.ok(interfaces.SceneEnterMapWulingOldDam.next.includes("__ScenePrivateMapAnyEnterMapWulingOldDam"));
    assert.equal(scenes.__ScenePrivateMapOverviewEnterMapWulingOldDam.next.at(-1), damClick);
    assert.deepEqual(scenes.__ScenePrivateMapWulingOldDamEnterWorldAnchorWithPick.all_of, ["InMapWulingOldDam"]);
});

test("手写地图接口和标题确认由各自的场景文件维护", () => {
    const {clicks, anchors, cores} = mapsFixture();
    const levels = overviewLevels(clicks, anchors, cores, {
        ...settings,
        manual_map_entries: ["map02_lv011"],
        manual_map_titles: ["map02_lv011"],
    });
    const {interfaces, scenes} = buildMapScenes(levels);
    assert.equal(interfaces.InMapWulingOldDam, undefined);
    assert.equal(interfaces.SceneEnterMapWulingOldDam, undefined);
    assert.equal(scenes[successName("region02", "map02_lv011")], undefined);
    assert.ok(buildOverviewClicks(clicks, levels)[nodeName("region02", "map02_lv011")]);
    assert.ok(interfaces.SceneEnterMapWulingSuiming);
});

test("已登记的关卡从总览移除时报告关卡编号", () => {
    const {clicks, anchors, cores} = mapsFixture();
    delete clicks.region02.area.map02_lv011;
    const level = {region: "Wuling", sub_region: "OldDam", anchors: {}};
    const config = {...settings, levels: {map02_lv011: level}};
    assert.throws(() => overviewLevels(clicks, anchors, cores, config), /总览没有已登记的关卡 map02_lv011/);
});
