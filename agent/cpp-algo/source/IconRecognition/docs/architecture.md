# 内部架构与维护边界

本文档面向维护 `IconRecognition` 实现的开发者，只说明模块职责、数据流和修改边界。Pipeline、Go Service 和 C++ 调用所需的参数、参考 ROI、返回结构和错误码统一见开发者使用指南（[物品识别](/docs/zh_cn/developers/components/icon-recognition.md)、[干员识别](/docs/zh_cn/developers/components/character-recognition.md)），内部文档不再复制外部契约。

## 数据流

角色识别走独立入口 `character/CharacterRecognition.cpp`。`character/GridDetector` 的 `DetectCardGrid` 在调用方 ROI 与预设搜索范围的交集内根据色条或卡片边缘确定行列，复用物品的可信色条检测、加权合并和规则轴拟合。竖卡不预设首格位置和列数。大世界队伍栏和角色切换栏使用 `DetectBar` 换算屏幕坐标。

角色侧栏优先按稀有度色条拟合行列，色条无法给出列距时独立检测卡片上沿与两侧，使用对齐的框补充列位置。首末行色条被裁掉时按行距外推。培养总览按行间距区分「近期」和「全部」；若只观测到一组，则根据外推行的卡片上沿判断是否需要补上分组标题的高度。帝江号选人按亮色外框定位，干员派驻按含右侧信息栏的深色外框定位。

侧栏在相邻列之间均匀取样，按平台在两种布局共同可见的高度内统计列缝灰度，深色使用培养总览的滚动边界，浅色使用编队与角色详情的公共边界。没有可用列缝时不推断界面。

帝江号选人按当前平台的候选行距选择边界，短行距对应干员联络，长行距对应恢复心情。只观测到一整行时，可用滚动边缘残行的侧边证据区分两种布局。派驻使用已标定的独立边界。切换栏用固定栏位矩形定义内容区，Win32 横向滚动，ADB 纵向滚动。大世界使用固定槽位。

滚动边界从原图坐标换算到 ROI 内，网格与物品共用 `IsFormal` 按可见比例筛选残卡。角色侧栏三个界面都要求卡片底部完整可见。已知滚动边界时，粗筛与平滑在内容窗口内独立取样，避免从窗口外借入像素。`RankSlot` 使用完整模板，将候选框和固定可见区统一换算到窗口坐标。模板每次平移后重新求交，形状与颜色只比较该位置实际可见的行和列。未判定边界时不按调用方 ROI 裁切模板。

公开 `cell_box` 仍是原图中的格框与实际内容区的交集，不跟随匹配偏移。竖卡沿已确定的上下边界裁切，切换栏与固定栏位矩形取交集。边界未判定的单卡和大世界使用截图边界。

`PortraitCatalog` 从 `recognition_characters.json` 加载角色名单和属性，按头像类型、卡片定位特征和目标宽高缓存已缩放、合并 Alpha 与界面掩膜的模板。合并网格取各界面遮挡区域的并集：角色侧栏避让职业、角标、星标、培养目标及底栏，帝江号选人避让信息按钮、礼物及设施信息区。派驻与角色侧栏同尺寸，但只避让卡边和派驻标签区。切换栏在圆框内避让出战徽标和右上提示。缓存构建、标准模板准备、网格搜索半径和逐格评分 `RankSlot` 与物品共用。`char_ids` 只限制定位后参与评分的模板。回调和离线报告共用 `Match::toJson()`，不读取下载缓存或 UI 图标。

物品和角色的 `ScoreTemplateAt` 仅在本次评分时取最终掩膜的非零外接矩形，向外保留一圈供亚像素插值，并限制在完整模板内。模板、掩膜和取样窗口同步偏移，不改变搜索半径。响应峰值相对完整模板的搜索原点换算，`position` 是完整模板在传入图像中的左上角。

`SlotSearch` 将格框、搜索半径和固定可见矩形传给整像素与亚像素评分。只有触碰边界的轴需要拆分搜索，裁剪范围相同的位置合并匹配，不修改缓存模板。物品动态遮挡检测使用完整模板，诊断的 `cutoff` 相对最终 `candidate_box` 的顶边，二者相加可还原截图中的遮挡边界。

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

`TrustedRarity` 从图像本身提取同色长段，检查各行连续性、端点、局部背景对比和同屏同档颜色一致性，不读取格框位置。背包、仓库和便捷存取站共用 `GridAnchors.cpp` 中的 `FitTrustedRarityGrid`，先逐条验证原图前景，再按条带之间的间距消除重复观测，统一拟合灰条和彩条。干员和送货白卡复用底层色条检测，各自判断卡片位置，不套用双侧物品的前景规则。

`RegularLattice` 只从观测拟合规则轴，区分实测索引和投影位置，不规定允许缺几个观测。各检测器用本界面的图像证据核验格子。按行排满的列表再调用 `GridGeometry` 的 `KeepContinuousCells` 选择连续部分，分组边界由调用方提供。信用交易只保留实测白卡，不要求商品位置连续。

据点交易和贵重品库共用 `DetectWhiteCardGrid`，从原图上独立验证的白卡提取行列位置，与送货共用 `FitCardAxis`。单张卡的尺寸即可用于判别密度。首行被裁切时仍能提供列位置，行距优先从上沿清晰的卡片测量。拟合后逐格核验外沿，不依赖稀有度或图标分类结果。

背包、仓库和便捷存取站共用 `DetectPanels`。`GridFeatures` 的 `ContinuousFrameScore` 按颜色通道独立验证可见直边的轮廓、连续性及端点，不读取色条结果。`GridDetector` 用框线先测列，再用连续格框选择整片行的位置和间距。`GridAnchors` 独立返回色条轴和校正后的格子起点。两路共用可信窗口，优先保留共同支持的位置，只在错位方向比较间距证据。测距不读取识别可见率下限。确定位置后，`GridDetector` 用 `MatchPolicy::visibility` 筛格，`EdgeOcclusion` 用同一策略限定截线搜索。控制器未知时复用两种密度的定位结果选择网格，识别结果不反向影响网格位置。

`DetectRewardCards` 从奖励页白底独立定位卡片，在过大的亮块内分离粘连，并用原始亮度复核分出的卡片。`VerifiedRewardsRowStarts` 复用白底和亮度图核验实测白卡之间的缺口。`DetectRewardsGrid` 按居中面板的容量、左对齐换行和滚动窗口验证布局。`DetectRewardsAtBestScale` 复用同一检测器比较两种密度，同格数时用 `TrustedRarity` 独立扫描整个奖励区域的底条再与布局核对，不调用逐格判色。扫光复核由奖励网格的 `match_policy.rarity_strip` 启用，普通物品与战后基质从同一布局取得策略。

### 模板与匹配层

- `TemplateCatalog` 读取 catalog 并准备图标资源；
- `CandidateSelector` 负责候选集合运算和严格输入校验，不参与图像评分；
- `TemplateTypes` 和 `CompositeIcon` 处理模板表示与复合图标，`DisabledIcon` 负责生成当前地区不可用物品的模板；
- `MaskPolicy` 生成界面适配的匹配遮罩；
- `RarityClassifier` 在原图局部复用 `TrustedRarity` 的条带检测，`RarityCandidates` 决定优先搜索的档位，`CandidatePrefilter` 按颜色和图案缩小精匹配集合。底条被遮挡时按档保留候选，不猜测档位；
- `MatchPolicy` 随网格提供色条位置、候选粗筛与平滑重试设置，`MatchContext` 在一次识别内按强度复用平滑图；
- `IconMatcher` 和 `SubpixelMatcher` 计算基础分与精细相位分；
- `ForegroundTexture` 负责拒绝明显不应接受的格子，`MaskPolicy` 提供界面固定遮罩，`EdgeOcclusion` 在常规匹配失败后按实测残差判定遮挡边界与恢复条件。

定位时验证的是色条推算出的候选位置。正式格子确定后，逐格判空在原图测量一次，模板变体和重试共用结果。物品反查沿用该格命中时的图像，遮挡恢复命中还需保留 `SlotSearch`，让反查模板在相同可见范围内竞争。候选过滤只改变参与评分的模板集合，不得改变网格位置。模板评分也不得反向修改已经确定的格子几何。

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
