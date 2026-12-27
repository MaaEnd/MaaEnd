# 内部架构与维护边界

本文档面向维护 `IconRecognition` 实现的开发者，只说明模块职责、数据流和修改边界。Pipeline、Go Service 和 C++ 调用所需的参数、参考 ROI、返回结构和错误码统一见开发者使用指南（[物品识别](/docs/zh_cn/developers/components/icon-recognition.md)、[干员识别](/docs/zh_cn/developers/components/character-recognition.md)），内部文档不再复制外部契约。

## 数据流

角色识别走独立入口 `character/CharacterRecognition.cpp`。`character/GridDetector` 的 `DetectCardGrid` 在调用方 ROI 与预设搜索范围的交集内根据色条或卡片边缘确定行列，复用物品的可信色条检测、加权合并和规则轴拟合。竖卡不预设首格位置和列数。大世界队伍栏和角色切换栏使用 `DetectBar` 换算屏幕坐标。

角色侧栏按稀有度色条拟合行列，首末行色条被裁掉时按行距外推。培养总览按色条间距区分「近期」和「全部」；若只观测到一组色条，则根据外推行的卡片上沿判断是否需要补上分组标题的高度。帝江号选人按亮色外框定位，多行时从下一排上沿按候选行距反推上一排信息区的位置，选择卡内亮度下降最明显的行距。干员派驻按含右侧信息栏的深色外框定位。

侧栏实际观测到多行色条时，在有色条支持的相邻列之间均匀取样。按平台在两种布局共同可见的高度内统计列缝灰度，深色使用培养总览的滚动边界，浅色使用编队与角色详情的公共边界。单行或没有可用列缝时不推断界面。

帝江号选人按当前平台的候选行距选择边界，短行距对应干员联络，长行距对应恢复心情。只观测到一整行时，可用滚动边缘残行的侧边证据区分两种布局。派驻使用已标定的独立边界。切换栏用固定栏位矩形定义内容区，Win32 横向滚动，ADB 纵向滚动。大世界使用固定槽位。

滚动边界从原图坐标换算到 ROI 内，网格与物品共用 `IsFormal` 按可见比例筛选残卡。角色侧栏三个界面都要求卡片底部完整可见，下边界遮挡的残卡不进入匹配，其他界面和其他边界沿用原有筛选规则。已确定边界时，纵向复用物品的 `ApplyEdgeOcclusionMask` 排除被遮挡的行，横向排除被遮挡的列，同一残行或残列共用处理后的模板。未确定边界时按定位区域筛选，不按 ROI 裁切掩膜。定位完成后将格框换算到原图坐标，逐格用原图、完整模板和掩膜调用 `RankSlot`，符合网格策略的格子可以在平滑图上重试。公开 `cell_box` 不随匹配偏移。竖卡沿已确定的上下边界裁切，切换栏与固定栏位矩形取交集。边界未判定的单卡、单行和大世界以完整格框为准。所有公开框限制在截图范围内。

`PortraitCatalog` 从 `recognition_characters.json` 加载角色名单和属性，按头像类型、卡片定位特征和目标宽高缓存已缩放、合并 Alpha 与界面掩膜的模板。合并网格取各界面遮挡区域的并集：角色侧栏避让职业、角标、星标、培养目标及底栏，帝江号选人避让信息按钮、礼物及设施信息区。派驻与角色侧栏同尺寸，但只避让卡边和派驻标签区。切换栏在圆框内避让出战徽标和右上提示。缓存构建、标准模板准备、网格搜索半径和逐格评分 `RankSlot` 与物品共用。`char_ids` 只限制定位后参与评分的模板。回调和离线报告共用 `Match::toJson()`，不读取下载缓存或 UI 图标。

物品和角色的 `ScoreTemplateAt` 仅在本次评分时取最终掩膜的非零外接矩形，向外保留 1px 供亚像素插值，并限制在完整模板内。模板、掩膜和原图取样窗口同步偏移，不改变搜索半径。响应峰值相对完整模板的搜索原点换算，`position` 仍是完整模板在原图中的左上角，物品动态遮挡检测仍使用完整模板。

物品识别的一次 Custom Recognition 调用按以下层次处理：

1. `IconRecognitionRecognition.cpp` 把 MaaFramework 回调参数转换为 `RecognitionRequest`，调用核心识别器，并把 `RecognitionResult` 写回 Maa detail；
2. `IconRecognizer.cpp` 校验请求、加载候选模板、调用网格检测、逐格匹配并汇总结果；
3. `detail/GridDetector.cpp` 解析网格比例，必要时用局部临时图归一化网格检测，并返回已经映射到原图的 `GridDetection`；该层不参与 catalog 过滤和图标分类；
4. `detail/CandidateSelector.cpp`、`TemplateCatalog.cpp`、`RarityCandidates.cpp` 和 `IconMatcher.cpp` 负责候选集合运算、模板准备、稀有度缩减与模板评分；
5. `RecognitionDiagnostics.cpp` 和 `DebugCapture.cpp` 只记录内部诊断，不改变识别结果。

直接调用 C++ API 时会跳过第一层，其余数据流与 Custom 入口相同。

## 公开类型与内部类型

`IconRecognitionTypes.h` 定义跨入口共用的请求和结果类型：

- `RecognitionRequest` 是核心识别器唯一接受的请求对象；
- `RecognitionResult` 是 C++ 返回值，也是 Custom detail 的序列化来源；
- `ItemMatchLess` 固定公开结果的排序规则；
- `DeduplicateMatches` 在排序后按物品 ID 去重。

`detail/GridTypes.h` 中的 `GridCell`、`GridLayout`、`GridDetection` 和 `GridSelectionDiagnostics` 只服务内部网格定位。不得让调用方依赖这些类型中的拟合中间量，也不要把内部诊断并入公开 detail。

## 模块职责

### Custom 适配层

`IconRecognitionRecognition.cpp` 只负责：

- 解析 MaaFramework 传入的 JSON 和 ROI；
- 把字段映射到 `RecognitionRequest`；
- 调用进程内共享的 `IconRecognizer`；
- 写入命中框、detail 和可选 debug 文件。

参数语义和默认值应定义在公开类型或解析代码附近，并同步到外部开发者指南。不要在适配层加入网格定位或业务流程。

### 核心编排层

`IconRecognizer.cpp` 是识别流程的编排入口，负责：

- 校验阈值、ROI 和候选过滤条件；
- 按固定顺序计算基础交集、附加分类和排除 ID，并选择界面默认候选集与模板尺寸；
- 调用网格定位或构造临时单格；
- 按网格检测返回的比例直接从原始图标资源生成最终尺寸模板，并在输入原图上执行候选缩减、匹配、门控和诊断记录；
- 排序、去重并生成稳定的错误结果。

新增步骤时应先判断它属于所有界面共用的识别编排，还是某个界面的内部策略。界面专用逻辑优先下沉到 `detail/`，避免继续扩大入口函数。

### 网格定位层

网格定位的文件职责见[网格配置维护](grid-profiles.md)，具体决策流程见[识别算法](algorithm.md)。该层只输出原图坐标的格子位置、解析后的比例和可选诊断，不加载物品图标，也不执行物品分类。归一化图必须是 `DetectGrid()` 的局部变量，返回结构不得持有该图或其 ROI 视图。

`TrustedRarity` 从图像本身提取同色长段、检查局部背景对比和同屏同档颜色一致性，不读取格框位置。背包、仓库和便捷存取站共用 `GridAnchors.cpp` 中的 `FitTrustedRarityGrid`，按条带之间的间距消除重复观测，统一拟合灰条和彩条。`GridDetector` 在选择网格时再结合对应位置的原图前景与格框证据，并按面板补全网格。干员和送货白卡复用底层色条检测，各自判断卡片位置，不套用双侧物品的补行和前景规则。

便捷存取站的 `ContinuousFrameScore` 与色条检测互不依赖。`GridDetector` 在原图坐标下合并两路观测，按实际窗口检查可见范围，再把完整格框和可信判空区域交给逐格识别。识别结果不反向影响网格位置。

### 模板与匹配层

- `TemplateCatalog` 读取 catalog 并准备图标资源；
- `CandidateSelector` 负责候选集合运算和严格输入校验，不参与图像评分；
- `TemplateTypes` 和 `CompositeIcon` 处理模板表示与复合图标，`DisabledIcon` 负责生成当前地区不可用物品的模板；
- `MaskPolicy` 生成界面适配的匹配遮罩；
- `RarityClassifier`、`RarityCandidates` 和 `CandidatePrefilter` 缩小参与精匹配的候选集合；
- `MatchPolicy` 随网格提供候选粗筛与平滑重试设置，`MatchContext` 在一次识别内按强度复用平滑图；
- `IconMatcher` 和 `SubpixelMatcher` 计算基础分与精细相位分；
- `ForegroundTexture` 负责拒绝明显不应接受的格子，`MaskPolicy` 提供界面固定遮罩，`EdgeOcclusion` 在常规匹配失败后按实测残差生成可叠加的动态边缘遮罩。

低纹理判断基于每格一次的原图测量。物品反查沿用该格命中时的图像。候选过滤只改变参与评分的模板集合，不得改变网格位置。模板评分也不得反向修改已经确定的格子几何。

`TemplateCatalog::load()` 与 `loadRegionUnavailable()` 分别维护普通模板和当前地区不可用模板的缓存；后者只处理 `regionRestricted=true` 的记录。默认请求不读取叠加素材，显式启用的 preload 会在并发识别前完成预热。`IconRecognizer` 对两类模板复用同一个单格评估流程，模板合成与后备顺序见[识别算法](algorithm.md#候选选择与图标匹配)。

### 诊断层

内部诊断分为网格级与格子级：

- 网格级记录候选比较、规则网格拟合和回退原因；
- 格子级记录候选模板、分数、稀有度缩减、是否使用禁用后备，以及候选为何没有进入公开结果；
- 性能诊断记录各阶段耗时与模板数量。

正常执行到结果汇总阶段时会收集网格级和格子级诊断；提前返回的 `invalid_image`、`invalid_argument`、`grid_detection_failed` 或 `exception` 可能不包含诊断。这些诊断供内部实现、debug 文件、自动诊断采图和人工测试使用；性能诊断以及 Custom 入口的 debug 文件由 debug 开关控制。添加诊断字段时，需要同步人工测试输出；除非公开契约确实需要，否则不要修改 `RecognitionResult::to_json()`。

`DiagnosticCapture` 在 Custom 回调内消费最终诊断：有格子但最终零命中时保存；部分命中时结合本次分类范围的候选覆盖率和拒绝证据决定是否采图，页面特征仅用于去重，不重跑识别或改变结果。保存时同步调用 MaaFramework `Screencap`，检查动作状态和实际图片路径，诊断信息写入日志；失败不影响识别，不在回调外持有框架句柄。采图条件、缓存限制、文件格式与清理方式见[开发者指南](/docs/zh_cn/developers/components/icon-recognition.md#自动诊断采图)。

## 维护约束

- Pipeline 负责界面跳转和操作流程；本组件只做单次图标识别。
- Custom、Go 和 C++ 三种入口最终必须复用同一个 `RecognitionRequest` / `RecognitionResult` 语义。
- 调参常量的含义、影响和标定依据写在对应定义旁，并由针对性测试锁定；内部 Markdown 不复制常量名称和值。
- 调用者可见的参数、默认值、参考 ROI 或返回字段发生变化时，更新中英文开发者使用指南。
- 只改变内部算法而不改变外部行为时，更新本目录的算法、网格或测试文档，不向调用指南暴露中间实现。
