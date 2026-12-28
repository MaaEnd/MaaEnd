# 测试与人工审核

公开测试入口位于 `agent/cpp-algo/source/IconRecognition/test/`。CMake、C++ 测试、`run-tests.ps1`、`dataset-manifest.psd1` 和 `run-tests.local.example.psd1` 随 Git 提交；以下内容只用于本机测试并被忽略：

- `input/<win32|adb>/<网格类型>/*.png`：只叠加到同名数据集的临时人工测试截图；
- `input/<win32|adb>/expected.csv`：显式传入 `-UseLocalExpected` 时使用的候选校验基线；
- `output/`：标注图、detail JSON 和报告；
- `build/`：CMake 构建目录；
- `run-tests.local.psd1`：可选的本机工具链路径配置。

生产代码和测试都读取 `assets/data/IconRecognition`、`assets/resource/image/IconRecognition` 与 `assets/locales/interface`，不维护测试专用 catalog 或模板副本。人工图片回归明确区分两个数据集：

- `win32`：读取子模块 `tests/MaaEndTestset/Win32/Official_CN/IconRecognition`；
- `adb`：读取子模块 `tests/MaaEndTestset/ADB/Official_CN/IconRecognition`。

每套目录分别维护截图、`rois.json` 和 `expected.csv`。`manual` 必须显式指定 `-Dataset win32` 或 `-Dataset adb`，两套正式资源不会混入同一次运行；`test/input/<win32|adb>/` 中的临时图片只在对应数据集的 `manual` 中叠加，并使用该数据集的 ROI 与控制器基准。`quick` 是干净 checkout 可运行的仓库门禁：它先校验 `dataset-manifest.psd1`，再分别运行两套数据集的典型图片，不叠加本地 fixture。数据集资源或典型图片缺失会直接失败。

干员测试读取 `tests/MaaEndTestset/<Win32|ADB>/Official_CN/CharacterRecognition/`，按网格类型扫描图片，统一使用全屏 ROI。`expected.csv` 包含 `image,char_id,count` 三列，逐图校验干员 ID 与数量，同一界面不同截图通过文件名区分。

## 准备图片

临时人工测试时，把 1280x720 截图按截图来源的控制器放入本地忽略目录：

```text
agent/cpp-algo/source/IconRecognition/test/input/
├── win32/transfer/sample.png
└── adb/transfer/sample.png
```

然后通过 `-Dataset win32` 或 `-Dataset adb` 选择数据集，只有同名子目录会被叠加；通过 `-GridType` 指定本地图片所属的网格类型。显式 `-Image sample.png` 命中本地图时，本地图优先于数据集中的同名图片，且默认不校验正式 `expected.csv`。

需要纳入正式回归时，再把截图放入对应数据集的 IconRecognition 网格目录：

```text
tests/MaaEndTestset/<Win32|ADB>/Official_CN/IconRecognition/
├── trade/*.png
├── transfer/*.png
├── port_storager/*.png
├── valuables/*.png
├── shipment/*.png
├── credit_trade/*.png
├── rewards/*.png
└── single_roi/
    └── <x>-<y>-<size>/*.png
```

1. 建议截图前先将鼠标移动到不会遮挡物品网格的位置（例如左上角），再等待目标区域画面稳定。
2. 常规网格从 `rois.json` 自动读取 ROI。需要为单张图片扩展候选集时，在图片旁放同 stem JSON，例如 `rewards/130.png` 对应 `rewards/130.json`：

```json
{
    "item_filters": [
        "Isolate:*",
        "ValuableDepot:SpecialItem"
    ]
}
```

1. `single_roi/<x>-<y>-<size>/` 用目录名描述正方形 ROI。Win32 子模块当前使用 `1177-450-54`，ADB 子模块当前使用 `1151-393-66`；后者会解析为 `[1151,393,66,66]`。

## 运行命令

物品和干员识别测试统一使用 PowerShell 7（`pwsh`），CI 的 quick 测试也使用该环境。请先启动 `pwsh`，再执行以下命令。

可将 `run-tests.local.example.psd1` 复制为被忽略的 `run-tests.local.psd1`，并填写本机工具链路径：

```powershell
@{
    CMakePath      = "C:/path/to/cmake.exe"
    VsDevShellPath = "C:/path/to/Launch-VsDevShell.ps1"
    Jobs           = 16
}
```

脚本只接受以上三个本地配置字段。显式传入的 `-CMakePath`、`-VsDevShellPath`、`-Jobs` 优先于本地配置；未配置工具路径时继续从 `PATH` 查找 `cmake`，并使用当前 PowerShell 7 环境。

配置完成后，在 PowerShell 7 中使用同一个入口：

```powershell
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task configure
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task quick
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task character
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task character -Dataset win32 -GridType character_sidebar
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset win32 -All
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -All
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -GridType transfer
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset win32 -GridType transfer -Image sample.png -Side full
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -GridType transfer -Image sample.png -Side all
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset win32 -GridType transfer -Side all -Jobs 16
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -GridType transfer -Image sample.png
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -GridType rewards -UseLocalExpected
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset win32 -All -RecognizeRegionUnavailable
```

Win32 与 ADB manual 始终显式传入各自的 `rois.json`。正式数据集图片默认读取对应子模块中的 `expected.csv`；显式 `-Image` 命中 `test/input/` 本地图片时默认仅作人工审核，不传 expected。只有显式传入 `-UseLocalExpected` 时，才使用 `test/input/<win32|adb>/expected.csv`；本地 CSV 不与 tracked CSV 叠加，也不会被复制进图片输入树。可从所选数据集的当前基线和一次人工运行报告生成候选文件：

```powershell
python tools/icon_recognition/expected.py `
  --base tests/MaaEndTestset/ADB/Official_CN/IconRecognition/expected.csv `
  --report agent/cpp-algo/source/IconRecognition/test/output/<run>/report.json `
  --output agent/cpp-algo/source/IconRecognition/test/input/adb/expected.csv
```

生成器按图片替换旧 case，因此更新后的 CSV 可与新增图片一起复制回对应数据集。

CSV 中的预期 `item_id` 可匹配实际主 ID 或 `aliases`；每格只计一次，各物品格数及总格数仍严格校验，不检查格内堆叠数量。

`quick` 是干净 checkout 可运行的快速门禁，覆盖类型、参数契约、single ROI、MaaFramework 包装、算法小测试、debug capture，以及 Win32/ADB 每种界面的真实图片回归。quick 还覆盖双端五种干员网格及八种界面的典型截图（每端八张），逐图比较全屏识别结果与干员基线。`character` 运行正式干员数据集的全量截图，可通过 `-Dataset`、`-GridType`、`-Image` 筛选。每端独立输出标注图、内容区标注图与逐图报告，使用仓库头像资源。quick 固定开启当前地区不可用物品后备，以覆盖子模块基线中的地区禁用物品；这不会改变识别接口默认关闭该选项的行为。典型图由 `dataset-manifest.psd1` 统一维护：

| 界面 | Win32 | ADB |
| --- | --- | --- |
| trade | `trade/1.png` | `trade/1.png` |
| transfer | `transfer/25.png`、`transfer/57.png` | `transfer/5.png` |
| port_storager | `port_storager/1.png` | `port_storager/8.png` |
| valuables | `valuables/1.png` | `valuables/2.png` |
| shipment | `shipment/1.png` | `shipment/4.png` |
| credit_trade | `credit_trade/1.png` | `credit_trade/5.png` |
| rewards | `rewards/135.png` | `rewards/3.png` |
| single_roi | `single_roi/1177-450-54/1.png` | `single_roi/1151-393-66/1.png` |

每张 quick 图片都必须生成一个 case、成功识别并至少命中一个物品。整图识别及性能回归使用 `-Task manual -Dataset <win32|adb>` 显式运行，不会被 quick 静默跳过。

无参数、`-Help`、`-h` 会打印完整用法；PowerShell 保留的 `-?` 会显示脚本参数帮助。人工 runner 支持三种选择范围：

- `-All`：遍历所有分类目录；
- `-GridType <type>`：测试某一种网格的全部图片，可与 `-Image` 组合；
- `-Image <basename>`：按完整 basename 精确匹配；未指定网格类型时，同名图片会在所有分类中运行。

`-Side` 只用于 `transfer` 和 `port_storager`，默认是 `full`：

| 值 | 每张图片执行的 ROI |
| ------- | ----------------------- |
| `full` | 完整大 ROI 一次 |
| `left` | 左侧 ROI 一次 |
| `right` | 右侧 ROI 一次 |
| `split` | 左、右 ROI 各一次 |
| `all` | 完整、左、右 ROI 各一次 |

参数冲突、缺值、未知网格类型或非双侧网格使用 `-Side` 时会打印原因和用法，并返回非零退出码。

`-Jobs` 只并行不同测试 case，不改变单张图片内部的生产识别算法。未显式传入时读取本机配置，仍未配置则为 1；C++ runner 直接调用时还支持 `--jobs auto`，按物理核心数选择并最多使用 16 个 worker。多 worker 模式把 OpenCV 内部线程限制为 1，避免 worker 数与 OpenCV 线程数相乘。

`-RecognizeRegionUnavailable` 显式开启当前地区不可用物品后备；C++ runner 对应 `--recognize-region-unavailable`。该选项默认关闭；帝江号不会出现这种状态，相关测试无需开启。全量审核新增命中时，先保留本轮 `output/`，由维护者核对 annotated/detail，再更新 `expected.csv`，不能为让测试通过而自动接受新增结果。

每个 worker 只写自己的 annotated/detail 文件；主线程按 case 发现顺序生成控制台输出和 `report.json`。报告额外记录 `jobs`、`opencv_threads`、`elapsed_seconds` 和 `cases_per_second`。

需要分析性能时，在 PowerShell 命令中加入通用参数 `-Debug`；直接运行 C++ runner 时使用 `--debug`。debug 模式会在控制台打印启动和单 case 耗时，在 detail 的 `diagnostics.performance` 中记录网格检测、模板选择、候选排名、纹理、稀有度、结果组装，以及 matcher 内部的画布准备、相位变换、模板匹配、极值归约、Lab 转换和颜色距离；`report.json` 还会记录 `startup_performance` 与各 case 的 `runner_performance`。正常模式不采集这些计时。示例：

```powershell
./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task manual -Dataset adb -GridType transfer -Image sample.png -Side full -Jobs 1 -Debug
```

生产自定义识别参数中的 `debug: true` 同样会采集 `diagnostics.performance`，并随现有 debug capture 写入 detail JSON。细粒度计时会引入少量观测开销，比较绝对耗时时应固定图片、ROI、构建配置和 worker 数，并至少重复三次。

`diagnostics.performance.ranking` 中与 rarity 候选缩减相关的计数为：

- `rarity_prefiltered_cells`：实际启用同 rarity 首轮的 cell 数；
- `rarity_fallback_cells`：首轮未达到阈值并执行剩余候选的 cell 数；
- `rarity_preferred_candidates`：首轮实际评分的同 rarity 模板总数；
- `rarity_remaining_candidates`：回退轮实际评分的其余模板总数。

`baseline_candidates` 是两轮实际基础评分总数。回退时首轮和剩余候选互斥，因此单个 cell 的两轮总数不会超过原候选数量；`matcher.score_calls` 还会额外包含必要的亚像素相位评分。

## 查看结果

每次人工运行创建独立的 `output/<时间戳>-<dataset>-<选择范围>/`，例如 `*-win32-all` 与 `*-adb-all`，不会覆盖另一套素材或之前的审核结果：

- `annotated/<grid-type>-<roi-name>-<文件名>.png`：完整原图上的 ROI、cell 和 item 框；下方审核栏列出编号、发布原图标、中文名、item ID、分数与网格坐标。
- `detail/<grid-type>-<roi-name>-<文件名>.json`：公开结果加内部 diagnostics。
- `report.json`：本次 case 数、失败数，以及每个 case 的图片相对路径、`grid_type`、`roi_name`、ROI、命中数和输出路径。

人工审核时依次检查 ROI 是否覆盖正确区域、编号 cell 是否对应审核栏原图标与中文名、item 框是否贴合、分数是否合理，以及红色标出的“未进入识别结果”格子是否符合预期。

## 图像回归门槛

截图回归通过 `manual` runner 执行。runner 扫描所选数据集与本地 `input/` 合并后的 `<网格类型>/` 图片；本地图片不会进入 `quick`。文件名只是输入标识，不参与生产判断，也不对应隐藏的 C++ 固定断言。需要复核某个算法场景时，应在报告或 PR 说明中记录数据集、图片相对路径、ROI、预期现象和实际结果；quick 只保留上面列出的少量典型样本，不要把本地任意图片编号写入测试代码。

回归审核至少覆盖：

- 六档可信颜色条计数、近色背景是否跨格粘连、同屏同档的颜色一致性，以及孤立灰条和重复横线对网格位置的影响；
- 送货选中框下的细条、同卡多条混色边缘和干员卡片定位；
- 同一行混合 rarity 共同支持晶格，不要求整行同色；
- 据点交易和贵重品库在正常大小的窗口中检查空白、单卡、单行、单列、选中框高光和上下裁切的临界可见率；
- 浮点 pitch 的整数投影无累积误差，递增可变 pitch 序列被拒绝；
- transfer 和 port_storager 的双侧 ROI、稀疏网格、full/split 一致性；
- 便捷存取站完整框、断边、无底条末行和工具栏遮挡。先核对 `diagnostics.cells[]` 中实际进入逐格识别的位置，再核对 `matches`，避免把残格未命中误当成定位已正确排除。

全量审核应分别根据 Win32 与 ADB 数据集中实际存在的图片统计 case 数，并覆盖 transfer 与 port_storager 的可用 ROI。正确 match 总数不能整体下降，任一数据集新增整片错位立即视为失败；结构和色带都不足时，明确失败优于输出低置信网格。

人工 detail 的 `diagnostics.grids[]` 应按控制器检查几何尺度和可信色条计数，并对比 full/split 的 origin、pitch、行列数和两条轴的来源。`x_source` 和 `y_source` 分别说明列、行最终采用格框（`frame`）还是色条（`strip`）定位，两者可以不同。

`trusted_rarity_cells` 统计通过行列拟合的颜色条，可能包含之后按可见率排除的行。它不是原始候选数，也不等于物品命中数。`diagnostics.cells[]` 的 `fallback_used` 记录单格匹配的后备处理，不表示网格来源。最后按 `matches` 核对具体物品与位置。
