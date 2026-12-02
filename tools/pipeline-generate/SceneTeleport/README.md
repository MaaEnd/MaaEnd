# 地图传送点

普通锚点、基建核心和据点使用 zmdmap 换算好的底图坐标。传送时由 `MapFind` 确认画面上的图标。

生成文件统一放在 `assets/resource/pipeline/SceneManager/Teleport/`。

| 文件 | 内容 |
| --- | --- |
| `SceneMapOverview.json` | 从地图总览点击并确认进入地图的节点 |
| `SceneTeleportAnchor.json` | 在大地图上确认传送图标并点击的 `MapFind` 节点 |
| `Interface/SceneMapRegions.json` | 地图识别和进入地图的接口 |
| `Interface/SceneTeleportAnchor.json` | 普通锚点、基建核心和据点的传送入口 |

生成器每次完整重写这四份文件。帝江号的模板和其他需要人工维护的流程在场景配置中编辑。 [帝江号截图节点](../../../assets/resource/pipeline/SceneManager/SceneTeleportDijiang.json) · [手写地图识别](../../../assets/resource/pipeline/Interface/InScene/Region.json)

## 运行方式

```bash
# 在仓库根目录运行
pnpm generate:SceneTeleport
```

命令下载地图总览、营地和核心数据，登记新增地图和营地，生成地图确认与传送节点。 [地图总览生成规则](../MapOverview/README.md)

## 配置和名称表

- `settings.json` 由人工维护，记录大区映射，以及交由手写场景处理的地图入口、标题规则和历史核心入口。历史核心入口引用生成的坐标识别节点。
- `anchors.json` 由同步脚本登记关卡编号、营地编号及入口名称。遂明等独立地图使用 `map` 字段记录自己的底图。营地重名时按方位和数字区分，已登记的名称供其他任务长期引用。

## desc

子区域名取关卡名；区域名取营地所在的有名字的地下层，否则取同关卡地图上离营地最近的地名。同一关卡里区域名相同的几个营地，按各自相对它们中心的方位加「东侧 / 西侧 / 南侧 / 北侧」区分。

## 新增子区域

只要子区域出现在已接入地区的地图总览里，并且有可识别的底图和关卡名，生成器就会登记关卡并生成地图入口。总桩办公室与首墩内部等经父地图打开的子图需要各自的切图按钮识别。
