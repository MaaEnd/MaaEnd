# 地图总览与进入确认

使用 zmdmap 的总览点击坐标与多语言关卡名称，在 `assets/resource/pipeline/SceneManager/Teleport/` 生成 `SceneMapOverview.json` 和 `Interface/SceneMapRegions.json`。

```shell
pnpm generate:MapOverview
pnpm fetch:zmdmap --only region3d --only teleport_anchors --only teleport_cores
node tools/pipeline-generate/MapOverview/generate.mjs
node --test tools/pipeline-generate/MapOverview/generate.test.mjs
```

`pnpm generate:MapOverview` 下载并校验总览、营地和核心数据，再运行生成器。单独执行脚本使用 `tools/zmdmap/data/` 已有的数据。`pnpm generate:SceneTeleport` 也会生成这些地图节点。

## 数据和命名

- 数据结构为 `region01: {name: "四号谷地", area: {map01_lv001: {polygon: [...], click: [455, 478]}}}`。生成器读取地区 `name` 和 `area` 内各地图的 `click`，不保留 `polygon`。
- 总览位置来自 `tools/zmdmap/data/region3d.json`。生成器只用地区的 `name`、`area` 和地图的 `click`。
- 地区名称和非空 `area` 必须存在，坐标必须是 1280×720 基准下的两个整数。不满足时直接报错。
- 总览入口节点按 `__ScenePrivateMapOverview_地区key_EnterMap_地图key` 命名，例如 `__ScenePrivateMapOverview_region01_EnterMap_map01_lv001`，保留“从该地区总览进入目标地图”的语义。
- 点击节点的 `next` 自动指向 `__ScenePrivateMapAnyEnterMap_地区key_地图key_Success`，表示已从任意地图界面进入目标地图，无需逐张地图登记。
- 点击节点的 `desc` 使用“在四号谷地总览界面，点击进入枢纽区地图”这样的描述，地区名来自远端地区 `name`。
- 地图标题取 `teleport_anchors.json` 与 `teleport_cores.json` 的 `levels.<地图 key>.names`。

## 流程边界

总览里同时具备关卡名和识别用底图的地图会生成点击节点。已登记地图从数据移除时，生成器先报告关卡编号并停止写入。

普通地图确认使用左上角的关卡标题。需要特殊标题规则的地图在 `settings.json` 声明，识别与确认节点在手写场景配置维护。 [传送生成配置](../SceneTeleport/settings.json)

生成器根据数据完整写入两份地图文件。已有手写进图流程继续引用同名总览点击节点。
