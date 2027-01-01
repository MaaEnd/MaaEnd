import {LOCALES} from "./common.mjs";
import {monitoringMissions} from "./model.mjs";

export {environmentMonitoringData, MONITORING_TERMINAL_IDS} from "./model.mjs";

function escapeRegex(str) {
    return str.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

// 任务详情与监测终端的英文文案不同。只对这两个完整目标兼容两种写法。
const ENGLISH_OBJECTIVE_PATTERNS = new Map([
    [
        "Photograph a Vigorous Cistern Originium Slug",
        String.raw`(?i)Photograph\s*(?:a\s*)?Vigorous\s*Cistern\s*Originium\s*Slug`,
    ],
    [
        "Photograph an Inflated and Glowing Bugspitting Lankybeast",
        String.raw`(?i)Photograph\s*an\s*Inflated\s*and\s*Glowing\s*(?:Bugspitting\s*)?Lankybeast`,
    ],
]);

// 英文展开成忽略大小写的宽松正则：词间空白匹配 \s*，连字符两侧也允许有空白。
function toFlexibleEnglishRegex(text) {
    const override = ENGLISH_OBJECTIVE_PATTERNS.get(text.trim());
    if (override) {
        return override;
    }
    const escaped = escapeRegex(text.trim());
    return `(?i)${escaped.replace(/\s+/g, "\\s*").replace(/-/g, "\\s*-\\s*")}`;
}

// 移动端 OCR 对拍照任务标题里的引号识别不稳定：可能认成别的字符，也可能整个丢掉。
// 把引号放宽成「任意单字符、可缺省」，落在末尾的那一个直接去掉（后面没有内容可对齐）。
// 英文已经过 escapeRegex，但它不转义引号，所以各语言的引号都按原字符匹配。
const UNSTABLE_QUOTE_PATTERN = /["'“”‘’「」『』]/g;

function toQuoteTolerantExpected(expected) {
    return expected.replace(UNSTABLE_QUOTE_PATTERN, ".?").replace(/\.\?$/, "");
}

function buildExpectedFromLocaleMap(localeMap, {looseQuotes = false} = {}) {
    return LOCALES.map((locale) => {
        const value = localeMap?.[locale];
        if (!value) {
            return null;
        }
        const expected = locale === "en_us" ? toFlexibleEnglishRegex(value) : value;
        return looseQuotes ? toQuoteTolerantExpected(expected) : expected;
    }).filter(Boolean);
}

function rawJson(value) {
    return {
        value,
        raw: JSON.stringify(value, null, 4),
    };
}

function buildGoToMonitoringTerminal(station) {
    // Locations.json 中节点统一遵循 EnvironmentMonitoringGoTo{Station} 命名，新终端在 Locations.json 手写补齐。
    return `EnvironmentMonitoringGoTo${station}`;
}

export function buildRow(mission) {
    const {Station, Id, Name, LocalizedName, ShotTargetName, route} = mission;
    const GoToMonitoringTerminal = buildGoToMonitoringTerminal(Station);

    // 游戏内未追踪时无法完成任务，已适配点也要先走追踪确认。
    const TrackOrGoToNext = [
        `Track${Id}`,
        `AlreadyTracked${Id}`,
    ];
    const defaultAfterTrackedNext = route.isAdapted ? [`GoTo${Id}`] : [`${Id}NotAdapted`];
    const afterTrackNext =
        route.isAdapted && route.QuickTeleport ? [`${Id}InQuickTeleportMap`] : defaultAfterTrackedNext;
    const afterAlreadyTrackedNext =
        route.isAdapted && route.QuickTeleport ? [`${Id}OpenTrackedMissionMap`] : defaultAfterTrackedNext;
    // 传送点可直接拍照时不需要位置断言：统一先进入大世界，再无条件执行真实传送。
    const GoToNext =
        route.IsDirectPhoto && !route.QuickTeleport
            ? [`GoTo${Id}NotAtStartPos`]
            : [
                  `GoTo${Id}StartPos`,
                  `GoTo${Id}NotAtStartPos`,
              ];
    // NavMesh 可处理传送点附近落点，快捷传送的手录路径也可从固定落点开始；未适配条目才需复核起点。
    const AfterTeleportDescription = route.IsDirectPhoto
        ? route.HasHeading
            ? "传送后调整朝向并拍照"
            : "传送后直接拍照"
        : route.ShouldAssertAfterTeleport
          ? "先传送再检查落点"
          : "先传送再继续寻路";
    const AfterTeleportNext = route.IsDirectPhoto
        ? [route.HasHeading ? `GoTo${Id}Move` : `${Id}TakePhoto`]
        : route.ShouldAssertAfterTeleport
          ? [`GoTo${Id}StartPos`]
          : [`GoTo${Id}Move`];
    const GoToNotAtStartPosDescription = route.IsDirectPhoto
        ? `前往${Name}传送点，${AfterTeleportDescription}`
        : `不在${Name}任务开始位置附近，${AfterTeleportDescription}`;
    const MoveDescription = route.IsDirectPhoto ? `在${Name}传送点调整拍照朝向` : `自动寻路前往${Name}`;
    // 沿途稳定遇敌的线路先清场，再沿独立归位路线返回拍照点。
    // AutoFight 自带进战识别，没打起来时直接落到归位节点。
    const MoveNext = route.FightAfterMove
        ? [
              "[JumpBack]AutoFight",
              `GoTo${Id}MoveAfterFight`,
          ]
        : [
              `${Id}TakePhoto`,
          ];

    return {
        Station,
        Id,
        Name,
        FailureKey: `task.EnvironmentMonitoring.route.${Id}.failed`,
        GoToMonitoringTerminal,
        EnterMap: route.EnterMap,
        MapAssertRecognition: route.MapAssertRecognition,
        MapAssertParam: rawJson(route.MapAssertParam),
        ExpectedText: buildExpectedFromLocaleMap(LocalizedName),
        InExpectedText: buildExpectedFromLocaleMap(ShotTargetName, {looseQuotes: true}),
        OcrReplace: rawJson(route.Replace),
        TrackOrGoToNext: rawJson(TrackOrGoToNext),
        AfterTrackNext: rawJson(afterTrackNext),
        AfterAlreadyTrackedNext: rawJson(afterAlreadyTrackedNext),
        GoToNext: rawJson(GoToNext),
        GoToNotAtStartPosDescription,
        MoveDescription,
        MoveNext: rawJson(MoveNext),
        AfterTeleportDescription,
        AfterTeleportNext: rawJson(AfterTeleportNext),
        RouteAction: route.RouteAction,
        RouteActionParam: rawJson(route.RouteActionParam),
        FightAfterMoveRouteActionParam: rawJson(route.FightAfterMoveRouteActionParam ?? route.RouteActionParam),
    };
}

export default monitoringMissions.map(buildRow);
