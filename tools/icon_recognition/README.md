# IconRecognition 资源下载与发布

本目录维护物品和角色数据、各语言名称和图标下载工具。最终运行资源发布到 `assets`，生产代码与测试均不读取工具缓存。

## 角色资源

```powershell
uv run zmdmap fetch --only operator_growth
uv run tools/icon_recognition/character.py --workers 16
```

`character.py` 按 `operator_growth.operators` 的干员 ID 下载 `charicon`、`charbattleicon` 和 `charroundicon` 三类 Sprite（`.spr.png@raw`），以 `.png` 发布到 `assets/resource/image/IconRecognition/char/` 对应子目录。下载失败时保留已有头像。没有旧图时，单张 404 不移除角色，整类缺失或其他下载错误会中止发布。

发布时生成 `assets/data/IconRecognition/recognition_characters.json`、五语 `iconRecognition.character.name.<char_id>` 和[角色 UI 图标](ui_icons/README.md#角色图标)。前瞻干员缺少武器类型时 `weapon_type` 为 `null`。

## 数据来源

物品表与武器表来自 zmdmap（`tools/zmdmap/data/`，由 `uv run zmdmap fetch` 下载或 `uv run zmdmap generate` 本地生成）：`item_mini_table.json` 与 `weapons.json`，它们自带多语言名字，因此不再下载 `lang_*.json`（原先每份约 950 KB）。

只有图标仍从站点下载（与 zmdmap 数据同一个源站，但走有海外节点的 `voice.fz.wiki`，海外 runner 不必绕回国内 CDN）：

- `https://voice.fz.wiki/output_image/itemicon/<url-encoded-iconId>.png@raw`
- `https://voice.fz.wiki/output_image/itemiconbig/<url-encoded-iconId>.png@raw`（仅备用大图名单）

zmdmap 那份物品表比原先站点的 `output_beyondmap/item_mini_table.json` 多了 `names`（多语言真名，站点那份是名字的文本 id 哈希）与 `nameId`（文本 id，按「名字 + 图标」去重时用，等价于按哈希去重）。

## 下载

```powershell
python tools/icon_recognition/download.py
```

只列出将访问的远端资源（图标地址）与本地表的位置，不写缓存：

```powershell
python tools/icon_recognition/download.py --dry-run
```

`--data-dir` 可指定 zmdmap 数据目录，默认 `tools/zmdmap/data`。下载结果写入 `tools/icon_recognition/.cache/downloads/`。该目录只作为下载工具缓存，不参与生产或测试运行。图标来源不变时通过 ETag/Last-Modified 检查更新，切换来源地址时重新下载。

普通图标从 `itemicon` 下载。`big_icon_ids.json` 按 `iconId` 维护备用大图名单；名单内的图标额外从 `itemiconbig` 下载到独立的 `big_images/` 缓存。两类图标都要求源 PNG 是边长为 2 的整数次幂的正方形；不合规的图片会下载失败，不自动缩放或补边。新增名单条目后须先重新下载，再发布。

物品黑名单维护在 `tools/icon_recognition/blacklist.json`，按 `storageKind`、`categoryType` 和物品 ID 规则过滤，不直接写入下载脚本。

上游表中缺失但必须发布的固定物品集中维护在 `tools/icon_recognition/fixed_items.json`，每项自带 `names`（多语言）。下载、catalog 和多语言生成都从该文件读取，不要在各脚本内重复硬编码物品字段。

## 生成发布资源

缓存完整后，一条命令同时生成 catalog 和各语言名称：

```powershell
python tools/icon_recognition/publish.py
```

只同步 `fixed_items.json` 中的图标、catalog 和多语言名称，不引入本次上游全量数据变化：

```powershell
python tools/icon_recognition/publish.py --fixed-only
```

默认输入：

- `tools/icon_recognition/.cache/downloads/item.json`（下载步骤合并出的物品总表）
- `tools/zmdmap/data/item_mini_table.json`
- `tools/zmdmap/data/weapons.json`
- `tools/icon_recognition/.cache/downloads/images/`
- `tools/icon_recognition/.cache/downloads/big_images/`（仅备用大图）

默认输出：

- `assets/data/IconRecognition/recognition_items.json`
- `assets/locales/interface/{zh_cn,zh_tw,en_us,ja_jp,ko_kr}.json`

有特殊目录需求时运行 `python tools/icon_recognition/publish.py --help` 覆盖单个路径。`catalog.py` 与 `localization.py` 仍可用于单独调试生成阶段，普通发布不需要分别调用。

## 背包存取与补给任务

运行 `pnpm generate:StashBackpack` 时，任务模板会从 zmdmap 的 `item_mini_table.json` 按 `storageKind == "Normal"`、`categoryType == "Usable"`、`type == "TacticalItem"` 生成战术物品选项，并校验物品已加入 IconRecognition:Item catalog。四个消耗品选项继续由现有的消耗品数据生成。

## 发布数据结构

`recognition_items.json` 的顶层 key 是识别 API 使用的 `item_id`。每项包含：

| 字段 | 说明 |
| --- | --- |
| `name` | 对应 i18n 的中文名称，仅用于提高 catalog 可读性；运行时名称仍按 `item_id` 查询 locale |
| `category` | 中文分类标签 |
| `storageKind` / `categoryType` | 候选过滤分类 |
| `rarity` | 图标目录与物品稀有度 |
| `sortId1` / `sortId2` | 上游物品排序字段；仅 mini table 物品包含，武器和固定物品不补默认值 |
| `iconId` | 原始图标文件名，不等同于 `item_id` |
| `fluidIconId` | 复合图标的内容物图标；普通图标为空 |
| `regionRestricted` | 可选 boolean；仅上游明确为 true 时导出，表示物品可能因地区限制显示为禁用态 |

运行时多语言 key 为 `iconRecognition.item.name.<item_id>`。发布脚本会删除 locale 中已不在 catalog 的旧 key，并要求各语言 key 数与 catalog 完全一致。

固定物品的 `iconId`、多语言名字、rarity、`storageKind` 和 `categoryType` 均以 `fixed_items.json` 为唯一事实来源。这些物品都使用“独立资源”分类，并发布到各自的 `Isolate:<categoryType>` 候选集。

普通图标仍位于 `assets/resource/image/IconRecognition/<rarity>/<iconId>.png`，名单中的备用图位于 `assets/resource/image/IconRecognition/Big/<rarity>/<iconId>.png`；地区禁用标识仍位于 `Overlay/`。识别器先使用普通图的现有尺寸与亚像素搜索，仍拒识时才尝试 Big（先常规尺寸，再尝试贵重品库或奖励界面的备用尺寸）。Big 不作为独立物品或 UI 图标发布；增加备用图只需维护名单并重新下载、发布。

## 校验与故障恢复

```powershell
python -m unittest discover -s tools/icon_recognition -p "test_*.py"
```

下载失败时保留已成功缓存的文件，并把失败项写入 `download_report.json`。按项目约定等待 10 分钟后重试原下载命令；发布阶段可离线复用已经完整校验的缓存。

源表仍引用且仓库已有的图标，下载失败时记入 `preservedIcons`。发布时跳过该图，不用旧缓存覆盖它，识别目录和名称仍按当前表生成。没有已发布图片时，404 记入 `unpublishedIcons`，其他错误记入 `failures` 并让下载命令以非零码退出。
