# RecoGrid / GridTracker / EssenceGrid 架构指南

基质库存扫描由三个可独立理解的 C++ 模块组成，不再由单体引擎包办识别、追踪和业务流程：

```mermaid
flowchart LR
    P["Pipeline 截图"] --> E["EssenceGrid 业务实例"]
    E --> L["InventoryLayout 格位定位"]
    L --> R["RecoGrid 占用与彩色图块"]
    R --> T["GridTracker 跨帧追踪"]
    T --> E
    E --> C["Pipeline 点击格子"]
    C --> G["Go OCR 与匹配决策"]
    G --> A["Pipeline 锁定 / 废弃 / 跳过"]
```

## 模块边界

| 模块 | 负责 | 不负责 |
| --- | --- | --- |
| `RecoGrid` | 按输入布局换算格子矩形、判断占用、生成对齐图块 | 格位定位、历史帧、滚动顺序、业务品质、点击 |
| `GridTracker` | 相邻帧对齐、全局行列、去重、顺序和结束确认 | 图像分割、模板加载、Pipeline 路由 |
| `EssenceGrid` | 基质品质、锁定/废弃缩略图、待处理队列和 Maa 回调 | 技能 OCR、匹配规则、实际 UI 操作 |
| Go `essencefilter` | 扫描结果到节点的映射、详情读取次数、OCR 归一化、目标组合匹配、Lock/Discard/Skip 决策 | 网格识别、点击按钮 |
| Pipeline | 截图时机、点击、滑动、等待、操作后确认 | 图像算法和匹配数据结构 |

源码旁还有更精确的模块文档：

- [RecoGrid README](../../../../agent/cpp-algo/source/RecoGrid/README.md)
- [GridTracker README](../../../../agent/cpp-algo/source/GridTracker/README.md)
- [EssenceGrid README](../../../../agent/cpp-algo/source/EssenceGridScan/README.md)
- [EssenceFilter Go README](../../../../agent/go-service/essencefilter/README.md)

## RecoGrid：只识别一帧

公共入口：

```cpp
recogrid::GridFrame RecognizeGrid(
    const cv::Mat& image,
    const recogrid::GridRecognitionOptions& options,
    const recogrid::GridLayout& detected);
```

识别过程：

1. `InventoryLayout` 在归一化截图中定位卡片，提供 `GridLayout` 的 ROI 图像、行列和格子矩形。
2. RecoGrid 将输入格子矩形换算回原截图坐标。
3. 按亮度判断格子占用。
4. 生成包含格间距的彩色图块，交给 GridTracker 对齐。

旧的投影检测入口和每格 pHash 已移除。EssenceGrid 将右侧详情核心采样为独立持有像素的 `cv::Mat`，使用 OpenCV L1 距离比较。

### 主要输入

| 字段 | 含义 |
| --- | --- |
| `region_.normalized_size_` | 坐标基准，MaaEnd 通常使用 `1280x720` |
| `region_.roi_` | 网格区域 |
| `GridLayout` | ROI 图像、相对 ROI 的行列和格子矩形 |
| 占用亮度参数 | 判断格子是否有内容 |

### 主要输出

`GridFrame` 包含行列数、诊断信息、对齐图块和 `GridCell` 列表。每个 `GridCell` 包含局部行列、当前帧 index、屏幕矩形以及 `occupied`。

RecoGrid 不加载物品分类模板，也不保存 session。空图或无效网格几何返回空 `GridFrame`，调用方负责失败和恢复决策。

## GridTracker：跨帧顺序与结束

公共入口：

```cpp
gridtracker::Result observe(
    const recogrid::GridFrame& frame,
    const gridtracker::Options& options);
```

一个滚动任务持有一个 `GridTracker`。新任务开始时调用 `reset()`。

### 状态

| 状态 | 含义 | Go / Pipeline 路由 |
| --- | --- | --- |
| `Initial` | 已验证顶端，建立首屏坐标 | 处理新格 |
| `Advanced` | 新增了可定位的格位 | 处理新格 |
| `Stalled` | 与上一页对齐但没有新增格位 | 短滑一次，仍无进展则失败 |
| `Complete` | 不同格位数等于库存数量 | 处理剩余队列，末行填满时再滑一次，然后独立复核 |
| `Rejected` | 起点、网格或重叠关系未能验证 | 对齐丢失时可回滑找重叠 |

### 对齐与去重

使用控制器对应的首格和格距确定布局。完整卡片的轮廓提供行位置，每一列独立判断占用。碰到 ROI 下边缘的卡片已被截断，不提供行位置，所在行等滑入后再读；各控制器的 ROI 下边缘停在列表底部渐暗开始处。列表只向下滚动，候选行偏移从 0 到上一页行数减 1，且不超过库存数量对应的最后一行。数量只允许一个行偏移时，一整行各列核心一致即可确认重叠。存在多个可能偏移时需要至少两行和唯一的图案匹配，否则保留原进度。只有符合库存数量的连续占用位置才进入全局坐标表。

### 完成条件

起点已确认，各页之间有连续重叠，每个库存格位都有识别结果。首屏必须是列表顶端：进入基质页时会切换页签，列表回到顶端，所以首屏不在顶端时直接失败，不往回滑。符合跳过选项的格位可直接记账。需要处理的格位在确认选中并从详情流程成功返回后记账。格位数等于库存数量后，再次读取数量并检查当前页，已处理格位数须等于库存数量。末行留有空位时，空位已证明到底；数量正好填满末行时，`EssenceGridSwipeBottomCheck` 再滑一次，首行移动不超过四分之一行、各格图标和占用都不变才算到底，否则以 `bottom_moved` 失败。单屏库存可以在首屏完成。

「生成基质报告」和目标模式的盘点共用只读扫描。进入基质页后，从开头读取已锁定的无瑕基质词条，按五星、六星武器的精确适配关系入库。未锁定的基质不点开，直接划过。仓库按品质降序排列时分为三段：带愿望单角标的、已装备的、其余的，每段内已锁定的排在前面，弃置与未标记不分先后。因此最近看到的连续三整行都没有锁、没有装备标记、没有愿望单角标时，后面不会再有已锁定的基质，扫描到此结束；等不到这三行就走到列表末尾。同一页取下一格直接使用已定位的格子，滑动后等网格稳定，点格后等右侧核心稳定。

自定义筛选按用户配置派发需要处理的格位。用户在自定义筛选后可以运行目标模式的「开始前重新盘点基质库存」，将实际标记反映到当前账号库存。

## EssenceGrid：基质业务实例

`main.cpp` 创建一个 `EssenceGrid`，并通过 `trans_arg` 同时注册：

- `EssenceGridAdvanceRecognition`
- `EssenceGridPendingRecognition`
- `EssenceGridDetailRecognition`
- `EssenceGridResetAction`

实例持有 Tracker、任务 id、合并后的配置、缩略图模板、当前页队列和 pending cell。任务 id 变化时会重置 Tracker 与队列；Pipeline 执行 `EssenceGridResetAction` 时也会立即清空这些追踪状态，让下一次 `EssenceGridAdvanceRecognition` 从头扫描，已加载的模板与配置保留。

### `EssenceGridAdvance.attach`

| 字段 | 用途 |
| --- | --- |
| `roi`、`normalized_size`、`first_cell`、`row_pitch` | 定位卡片 |
| `preview_core`, `preview_quality` | 右侧详情大图的核心与顶部品质色条 |
| `thumb_lock_template_paths` | 识别已锁定缩略图 |
| `thumb_discard_template_path` | 识别已废弃缩略图 |
| `flawless_essence` / `pure_essence` | 品质过滤 |
| `skip_thumb_lock` / `skip_thumb_discard` | 缩略图状态过滤 |

MaaFramework 会先把基础资源、任务选项和控制器资源字典合并，C++ 再从 `MaaContextGetNodeData` 读取最终 `attach`。不要在 Go 中再复制这些字段。

### 队列构建

EssenceGrid 只处理 Tracker 的 `new_cells`：

1. 采样格子底部颜色判断无瑕/高纯。
2. 在格子左下区域匹配锁定/废弃缩略图。
3. 应用品质与跳过选项。
4. 把通过的格子加入队列。
5. Pipeline 点击目标格中心。扫描器比较点击前后右侧大图的核心图案和颜色。Go 比较两份完整读数的词条顺序和等级，色条清晰时也比较详情品质。只有两份读数相同且核心未变才在原坐标补点一次。最终读数用于标记和计数，不同格位上的相同基质分别计数。

### 共享格子识别

`EssenceGridScan/InventoryCell.cpp` 统一读取品质色条、锁定和弃置标记及角标。仓库报告按原来的角标范围判断是否可以提前结束。去重盘点使用独立队列和更小的装备模板，选中边框附近的标记会扩大取样范围。两者各自保存翻页进度，互不复用待点击坐标。

配置 CMake 时开启 `-DMAAEND_BUILD_RECOGRID_TESTS=ON`，构建 `recogrid-regression-tests` 后在构建目录运行 `ctest -C RelWithDebInfo -R recogrid-regression --output-on-failure`。在仓库根目录运行 `git submodule update --init -- tests/MaaEndTestset`，获取本次提交指定的 Win32 官服基质截图。

## Go 与 Pipeline

C++ 返回格位、追踪状态和覆盖结果，由现有 `EssenceFilterReadLockStateAction` 选择下一个 Pipeline 节点。`EssenceGridPendingRecognition` 只提供点击中心并采样点击前的核心，`EssenceGridDetailRecognition` 只读取点击后的品质和核心变化，不再按节点名称切换职责。Pipeline 的 `EssenceGridClickPending.max_hit` 保留每格最多两次点击的限制，Go 在派发新格子时清零，并记录已完成的详情读取次数，供相同详情补点规则使用。

Pipeline 点击格子后，OCR 节点读取三个技能和等级。Go 的 `decideSkillMark` 决定下一步执行的标记操作。

- 命中目标：进入 `EssenceFilterLockItem`；
- 未命中且开启废弃：进入 `EssenceFilterDiscardItem`；
- 其他情况：回到 `EssenceGridAdvance`。

实际按钮识别、点击和 `EssenceFilterCheckLocked` / `EssenceFilterCheckDiscarded` 确认都属于 Pipeline。Go 不能直接跳到确认节点，否则会跳过动作。

## 控制器差异

基础资源定义 Win32 几何；`resource_adb` 等控制器资源只覆盖确实不同的 ROI、模板和滑动参数。

锁定与废弃按钮必须使用彼此独立的 ROI。`Click` 会点击模板匹配返回的 box；把两个按钮放进同一个大 ROI，可能让相似模板命中相邻按钮。

## 排查入口

| 现象 | 先查哪一层 |
| --- | --- |
| 行列数或格子矩形错误 | InventoryLayout 的 ROI、首格、格距与轮廓定位 |
| 累计错行、重复、提前结束 | GridTracker 的 offset、support、match ratio 和状态 |
| 品质或已锁/已弃判断错误 | EssenceGrid 的 HSV 与缩略图模板 |
| 技能匹配不符合预期 | Go OCR 归一化、数据和匹配选项 |
| 锁定/废弃按钮点错或不确认 | Pipeline 模板、ROI、等待和 next 顺序 |

## 构建

三个模块最终由生产 `cpp-algo` 组合：

```powershell
cmake --build agent\cpp-algo\build --config RelWithDebInfo --target cpp-algo
```

CMake 中 `recogrid` 与 `grid-tracker` 是独立静态库；`EssenceGrid` 编译进 `cpp-algo`。
