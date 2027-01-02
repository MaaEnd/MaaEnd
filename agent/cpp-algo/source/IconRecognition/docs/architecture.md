# 内部架构与维护边界

识别组件只回答「从这次输入能确认什么」；点哪里、是否翻页、是否更新库存，由 Pipeline 或业务 Service 决定。下面先说明新增识别应遵守的约定，再用物品和干员对照。查现有入口、调用方和源码位置，可直接跳到[现有实现索引](#现有实现索引)。

## 识别组件规范

**统一职责和交接方式，不统一算法、目录形状或请求与结果类型。** 以下约定用于设计新组件和评审后续重构，不表示已有入口的参数或返回格式已经统一。

### 每个组件都要说清楚什么

- **输入**：接收什么图像，在哪个坐标系里指定搜索范围；哪些参数必填，省略时如何处理。如果只支持特定界面、控制器或分辨率，在调用约定里说明。
- **输出**：识别结果表达什么，调用方如何使用。如果返回位置，区分搜索区域、目标所在格子、目标命中框；如果裁剪或缩放过，明确坐标如何换回约定的参考系。不是定位任务就不必返回框，也不必为了统一字段造一个 ID 或分数。
- **未命中与失败**：说明「正常识别但没有目标」和「没有得到可信结论」如何区分。结果为空不自动等于界面为空；输入不合法、必需资源不可用、必需定位失败时，要让调用方知道不能据此继续操作。具体状态通过各自接口表达，不要求共用错误码。
- **职责**：入口负责解析参数和转换回调结果，识别核心负责组织本次识别，调用方决定后续动作。不依赖特定 Pipeline 的识别逻辑可以放在核心；只为某一界面成立的规则保留在该组件内。诊断用于解释结果，不替代公开结果，也不改变识别结论。

### 哪些阶段按需使用

| 阶段 | 什么时候需要 |
| --- | --- |
| 解析与校验 | 明确调用方提供了什么、可以使用哪些默认值。 |
| 定位 | 需要从整张图找到一个或多个待识别区域时。已有单格 ROI 可以直接使用；检测器能同时给出位置和类别时，也不必拆成两次处理。 |
| 选候选 | 识别前有可用的候选范围，例如白名单、物品目录、模板集合。直接读取给定区域文字不需要候选表。 |
| 识别 | 根据目标选择模板匹配、OCR、模型或其他算法，不要求所有识别都有网格或模板。 |
| 整理结果 | 把算法输出转换为调用方可用的结果。排序、去重、坐标换算、诊断都是有需求才做。 |

表格用于对照模块职责，不规定代码必须按这个顺序执行，也不要求每行对应一个类。评估复用时，先看两边的输入、输出和限制是否相同。若共用代码需要知道物品 ID、干员界面或特定业务含义，应先找出能独立的部分，而不是把整个识别器或 `detail/` 目录变成公共层。

## 物品与干员怎么套用

| 阶段 | 找背包里的物品 | 找列表里的干员 |
| --- | --- | --- |
| 输入 | 物品界面截图及对应布局；可提供物品 ID、分类或搜索范围。 | 干员界面截图及对应布局；可提供干员 ID 或搜索范围。 |
| 定位 | 找到物品格子；如果已给单格 ROI，就跳过网格定位。 | 找到竖卡或栏位，具体位置由干员界面的布局决定。 |
| 选候选 | 查物品目录，按请求和界面规则缩小范围。 | 查头像目录，根据头像类型和 `char_ids` 选择模板。 |
| 识别 | 在格子内评估物品模板，按物品规则处理稀有度、遮挡等情况。 | 在卡片或栏位内评估头像模板，使用干员界面的可见范围和掩膜。两侧复用部分模板准备和评分代码。 |
| 输出与后续 | 返回 `item_id` 和位置等信息。若调用方需要数量，再由 Go 侧做数量 OCR。 | 返回 `char_id` 和位置等信息。是否点击该干员、是否送礼，由任务决定。 |

两套识别在表里对应的是同一种**职责**，并不是同一套请求或结果。两份使用指南分别维护对外字段：[物品识别](../../../../../docs/zh_cn/developers/components/item-recognition.md)、[干员识别](../../../../../docs/zh_cn/developers/components/character-recognition.md)。

## 新增识别接入清单

- [ ] 用一个真实场景说明要识别什么、调用方从哪里拿到输入、拿结果做什么，以及什么情况不能继续操作。
- [ ] 对照阶段表，标出需要、可跳过或可以合并的阶段；确认不需要为了接入而修改无关的物品或干员逻辑。
- [ ] 列出准备复用的能力及其限制，确认资源与领域规则由谁维护。如果不使用模板、候选表或网格，不引入这些依赖。
- [ ] 按实际调用入口补齐注册、Schema、调用说明；有新增资源时记录来源和发布方式。不新增入口就不改注册与 Schema。
- [ ] 验证正常命中、正常未命中和实际可能发生的失败。如果输出位置，验证裁剪和缩放后的坐标；如果改了共用实现，同时验证受影响的已有识别。

例如，新增一个读取固定区域提示文字的识别，只需定义输入区域、OCR 读取和结果语义；它不必接入物品网格、头像目录或模板匹配，也不需要返回 `item_id` 或 `char_id`。

## 现有实现索引

源码和资源目录沿用 `IconRecognition` 名称，同时承载物品图标与干员头像识别；注册名 `IconRecognition:Item` 只识别物品，`IconRecognition:Character` 只识别干员。两者有各自的请求、结果、网格策略和资源清单，不是同一个识别器的两种 `grid_type`。参数、参考 ROI、返回值与错误码分别见[物品识别指南](../../../../../docs/zh_cn/developers/components/item-recognition.md)和[干员识别指南](../../../../../docs/zh_cn/developers/components/character-recognition.md)。

### 命名与资源约定

后续新增同类图标识别时，独立注册 `IconRecognition:<Type>`，并在本目录提供 `<Type>Recognition` 入口。`<Type>` 使用完整类型名；需要本地化名称时使用 `iconRecognition.<type>.name.<id>`，其中 `<type>` 使用小写。识别参数需要由节点 `attach` 覆盖时，使用 `<注册名>.<参数>.<条目>`，不要使用节点名或翻译键作为前缀。

注册名只用于运行时调用，不决定图标文件名、资源路径、下载地址或缓存位置。改注册名时同步更新调用方、Schema、生成器和生成产物，不移动素材。

### 运行时调用关系

两个 Custom 入口都由 [C++ Agent](../../main.cpp) 注册。下图列出仓库内的业务调用；C++ 调用方可以绕过 Custom 回调直接使用核心：

```text
物品：Pipeline / Go → Custom IconRecognition:Item → ItemRecognition.cpp
                    → ItemRecognizer → 物品网格或单格 ROI / 候选与模板 / 逐格匹配
干员：Pipeline → Custom IconRecognition:Character → CharacterRecognition.cpp
                    → CharacterRecognizer → 干员网格或固定槽位 / 头像目录 / 逐格匹配
C++：EssenceReward → 物品奖励网格、稀有度分类，以及普通奖励的 ItemRecognizer 单格识别
```

- **Pipeline**：信用商店、`DeliveryJobs`、物品转移、背包存取、消耗品等直接使用物品入口；赠礼和干员培养直接使用干员入口。圆圆庄园的部分 Go 流程也通过 Pipeline 节点间接调用物品入口。
- **Go Service**：`pkg/iconrecognition` 按物品和干员提供各自的参数及结果类型，不实现图像匹配；干员的业务调用目前走 Pipeline。据点交易可直接调用物品 Custom；`pkg/iconqty` 调用同一入口后用 `cell_box` 定位数量 OCR，IMS 再使用识别和数量结果更新库存数据。数量 OCR 和库存逻辑不属于 C++ 识别器。
- **C++**：[EssenceReward](../../EssenceReward/EssenceReward.cpp) 不经过物品 Custom 适配器：它直接依赖 `detail/GridDetector` 的奖励网格和 `detail/RarityClassifier`，再对普通奖励调用 `ItemRecognizer` 的 `SingleRoi` 模式。修改奖励定位或稀有度策略时不能只核查 Custom 调用方。

### 模块归属与共享边界

下表路径相对于 `agent/cpp-algo/source/IconRecognition/`。`detail/` 同时包含物品内部实现和干员已复用的代码，不能整体视为通用层。

| 归属 | 位置 | 职责与依赖 |
| --- | --- | --- |
| 物品识别 | `ItemRecognition.*`、`item/ItemRecognizer.*`、`item/ItemRecognitionTypes.h` | Custom 适配、物品请求与结果、候选和逐格识别编排。`detail/TemplateCatalog`、`CandidateSelector`、`CompositeIcon`、`DisabledIcon` 等保留物品分类、过滤和变体语义。 |
| 干员识别 | `CharacterRecognition.*` 为入口；核心、头像目录和网格在 `character/` 下 | 独立处理 `char_ids`、头像目录、竖卡和栏位定位；定位后调用共用模板准备和逐格评分，不经过 `ItemRecognizer` 或物品候选筛选。 |
| 共用的几何与定位能力 | `detail/GridTypes`、`GridAnchors`、`GridGeometry`、`TrustedRarity`；规则轴在 [`Common/RegularLattice`](../../Common/RegularLattice.h) | 两侧复用格子表示、可见率判定、锚点、规则轴拟合和可信色条检测；物品和干员仍各自决定界面布局、滚动边界和搜索区域。 |
| 共用的模板与评分能力 | `detail/TemplateTypes`、`MatchPolicy`、`CandidatePrefilter`、`IconMatcher`、`SubpixelMatcher` | 两侧复用模板准备、候选粗筛、逐格评分 `RankSlot` 和亚像素匹配；模板来源、匹配策略和结果解释仍由识别器分别配置。 |
| 共用的回调辅助 | `detail/Attach`、`DiagnosticCapture`、`PerformanceDiagnostics`，以及物品适配器和类型头中的部分辅助函数 | 两侧按自己的注册名和字段处理 `attach`，复用控制器判断、结果序列化辅助和诊断设施，不共用同一请求或结果结构。 |

**已复用不等于已解耦。** 例如 `PreparedTemplate` 依赖的 `TemplateRecord` 仍有 `item_id`、`rarity` 等物品字段；干员入口也从物品适配器取得控制器类型和结果辅助函数。阅读或移动这些模块时，按实际依赖检查双方，不按目录名推断归属。

### 干员网格与匹配

角色识别走独立入口 `CharacterRecognition.cpp`。`character/GridDetector` 的 `DetectCardGrid` 在调用方 ROI 与预设搜索范围的交集内根据色条或卡片边缘确定行列，复用物品的可信色条检测、加权合并和规则轴拟合。竖卡不预设首格位置和列数。大世界队伍栏和角色切换栏使用 `DetectBar` 换算屏幕坐标。

角色侧栏优先按稀有度色条拟合行列，色条无法给出列距时独立检测卡片上沿与两侧，使用对齐的框补充列位置。首末行色条被裁掉时按行距外推。培养总览按行间距区分「近期」和「全部」；若只观测到一组，则根据外推行的卡片上沿判断是否需要补上分组标题的高度。帝江号选人按亮色外框定位，干员派驻按含右侧信息栏的深色外框定位。

侧栏在相邻列之间均匀取样，按平台在两种布局共同可见的高度内统计列缝灰度，深色使用培养总览的滚动边界，浅色使用编队与角色详情的公共边界。没有可用列缝时不推断界面。

帝江号选人按当前平台的候选行距选择边界，短行距对应干员联络，长行距对应恢复心情。只观测到一整行时，可用滚动边缘残行的侧边证据区分两种布局。派驻使用已标定的独立边界。切换栏用固定栏位矩形定义内容区，Win32 横向滚动，ADB 纵向滚动。大世界使用固定槽位。

滚动边界从原图坐标换算到 ROI 内，网格与物品共用 `IsFormal` 按可见比例筛选残卡。角色侧栏三个界面都要求卡片底部完整可见。已知滚动边界时，粗筛与平滑在内容窗口内独立取样，避免从窗口外借入像素。`RankSlot` 使用完整模板，将候选框和固定可见区统一换算到窗口坐标。模板每次平移后重新求交，形状与颜色只比较该位置实际可见的行和列。未判定边界时不按调用方 ROI 裁切模板。

公开 `cell_box` 仍是原图中的格框与实际内容区的交集，不跟随匹配偏移。竖卡沿已确定的上下边界裁切，切换栏与固定栏位矩形取交集。边界未判定的单卡和大世界使用截图边界。

`PortraitCatalog` 从 `recognition_characters.json` 加载角色名单和属性，按头像类型、卡片定位特征和目标宽高缓存已缩放、合并 Alpha 与界面掩膜的模板。合并网格取各界面遮挡区域的并集：角色侧栏避让职业、角标、星标、培养目标及底栏，帝江号选人避让信息按钮、礼物及设施信息区。派驻与角色侧栏同尺寸，但只避让卡边和派驻标签区。切换栏在圆框内避让出战徽标和右上提示。缓存构建、标准模板准备、网格搜索半径和逐格评分 `RankSlot` 与物品共用。`char_ids` 只限制定位后参与评分的模板。回调和离线报告共用 `Match::toJson()`，不读取下载缓存或 UI 图标。

物品和角色的 `ScoreTemplateAt` 仅在本次评分时取最终掩膜的非零外接矩形，向外保留一圈供亚像素插值，并限制在完整模板内。模板、掩膜和取样窗口同步偏移，不改变搜索半径。响应峰值相对完整模板的搜索原点换算，`position` 是完整模板在传入图像中的左上角。

`SlotSearch` 将格框、搜索半径和固定可见矩形传给整像素与亚像素评分。只有触碰边界的轴需要拆分搜索，裁剪范围相同的位置合并匹配，不修改缓存模板。物品动态遮挡检测使用完整模板，诊断的 `cutoff` 相对最终 `candidate_box` 的顶边，二者相加可还原截图中的遮挡边界。

### 物品识别数据流

物品识别的一次 Custom Recognition 调用按以下层次处理：

1. `ItemRecognition.cpp` 把 MaaFramework 回调参数转换为 `RecognitionRequest`，调用核心识别器，并把 `RecognitionResult` 写回 Maa detail；
2. `item/ItemRecognizer.cpp` 校验请求、加载候选模板、调用网格检测、逐格匹配并汇总结果；
3. `detail/GridDetector.cpp` 解析网格比例，必要时用局部临时图归一化网格检测，并返回已经映射到原图的 `GridDetection`；该层不参与 catalog 过滤和图标分类；
4. `detail/CandidateSelector.cpp`、`TemplateCatalog.cpp`、`RarityCandidates.cpp` 和 `IconMatcher.cpp` 负责候选集合运算、模板准备、稀有度缩减与模板评分；
5. `RecognitionDiagnostics.cpp` 和 `DebugCapture.cpp` 只记录内部诊断，不改变识别结果。

直接调用 `ItemRecognizer::recognize` 时跳过 Custom 适配层，复用同一物品核心；适配层负责的 `attach`、命中框及 Maa detail 由调用方自行处理。

### 物品公开类型与内部类型

`item/ItemRecognitionTypes.h` 定义物品 C++ API 和物品 Custom 适配器共用的请求与结果类型：

- `RecognitionRequest` 是核心识别器唯一接受的请求对象；
- `RecognitionResult` 是 C++ 返回值，也是 Custom detail 的序列化来源；
- `ItemMatchLess` 固定公开结果的排序规则；
- `DeduplicateMatches` 在排序后按物品 ID 去重。

`detail/GridTypes.h` 中的 `GridCell`、`GridLayout`、`GridDetection` 和 `GridSelectionDiagnostics` 只服务内部网格定位。不得让调用方依赖这些类型中的拟合中间量，也不要把内部诊断并入公开 detail。

### 物品模块职责

#### Custom 适配层

`ItemRecognition.cpp` 只负责：

- 解析 MaaFramework 传入的 JSON 和 ROI；
- 把字段映射到 `RecognitionRequest`；
- 调用进程内共享的 `ItemRecognizer`；
- 写入命中框、detail 和可选 debug 文件。

参数语义和默认值应定义在公开类型或解析代码附近，并同步到外部开发者指南。不要在适配层加入网格定位或业务流程。

#### 核心编排层

`item/ItemRecognizer.cpp` 是识别流程的编排入口，负责：

- 校验阈值、ROI 和候选过滤条件；
- 按固定顺序计算基础交集、附加分类和排除 ID，并选择界面默认候选集与模板尺寸；
- 调用网格定位或构造临时单格；
- 按网格检测返回的比例直接从原始图标资源生成最终尺寸模板，并在输入原图上执行候选缩减、匹配、门控和诊断记录；
- 排序、去重并生成稳定的错误结果。

新增步骤时应先判断它属于所有界面共用的识别编排，还是某个界面的内部策略。界面专用逻辑优先下沉到 `detail/`，避免继续扩大入口函数。

#### 网格定位层

网格定位的文件职责见[网格配置维护](grid-profiles.md)，具体决策流程见[识别算法](algorithm.md)。该层只输出原图坐标的格子位置、解析后的比例和可选诊断，不加载物品图标，也不执行物品分类。归一化图必须是 `DetectGrid()` 的局部变量，返回结构不得持有该图或其 ROI 视图。

`TrustedRarity` 从图像本身提取同色长段，检查各行连续性、端点、局部背景对比和同屏同档颜色一致性，不读取格框位置。背包、仓库和便捷存取站共用 `GridAnchors.cpp` 中的 `FitTrustedRarityGrid`，先逐条验证原图前景，再按条带之间的间距消除重复观测，统一拟合灰条和彩条。干员和送货白卡复用底层色条检测，各自判断卡片位置，不套用双侧物品的前景规则。

[`Common/RegularLattice`](../../Common/RegularLattice.h) 只从数值观测拟合规则轴，区分实测索引和投影位置，不规定允许缺几个观测。其他组件可直接链接 `regular-lattice`，不必链接识别核心；如何从截图提取观测、判断哪些格子可信，仍由调用方决定。各检测器用本界面的图像证据核验格子。按行排满的列表再调用 `GridGeometry` 的 `KeepContinuousCells` 选择连续部分，分组边界由调用方提供。信用交易只保留实测白卡，不要求商品位置连续。

据点交易和贵重品库共用 `DetectWhiteCardGrid`，从原图上独立验证的白卡提取行列位置，与送货共用 `FitCardAxis`。单张卡的尺寸即可用于判别密度。首行被裁切时仍能提供列位置，行距优先从上沿清晰的卡片测量。拟合后逐格核验外沿，不依赖稀有度或图标分类结果。

背包、仓库和便捷存取站共用 `DetectPanels`。`GridFeatures` 的 `ContinuousFrameScore` 按颜色通道独立验证可见直边的轮廓、连续性及端点，不读取色条结果。`GridDetector` 用框线先测列，再用连续格框选择整片行的位置和间距。`GridAnchors` 独立返回色条轴和校正后的格子起点。两路共用可信窗口，优先保留共同支持的位置，只在错位方向比较间距证据。测距不读取识别可见率下限。确定位置后，`GridDetector` 用 `MatchPolicy::visibility` 筛格，`EdgeOcclusion` 用同一策略限定截线搜索。控制器未知时复用两种密度的定位结果选择网格，识别结果不反向影响网格位置。

`DetectRewardCards` 从奖励页白底独立定位卡片，在过大的亮块内分离粘连，并用原始亮度复核分出的卡片。`VerifiedRewardsRowStarts` 复用白底和亮度图核验实测白卡之间的缺口。`DetectRewardsGrid` 按居中面板的容量、左对齐换行和滚动窗口验证布局。`DetectRewardsAtBestScale` 复用同一检测器比较两种密度，同格数时用 `TrustedRarity` 独立扫描整个奖励区域的底条再与布局核对，不调用逐格判色。扫光复核由奖励网格的 `match_policy.rarity_strip` 启用，普通物品与战后基质从同一布局取得策略。

#### 模板与匹配层

- `TemplateCatalog` 读取 catalog 并准备图标资源；
- `CandidateSelector` 负责候选集合运算和严格输入校验，不参与图像评分；
- `TemplateTypes` 和 `CompositeIcon` 处理模板表示与复合图标，`DisabledIcon` 负责生成当前地区不可用物品的模板；
- `MaskPolicy` 生成界面适配的匹配遮罩；
- `RarityClassifier` 在原图局部复用 `TrustedRarity` 的条带检测，`RarityCandidates` 决定优先搜索的档位，`CandidatePrefilter` 按颜色和图案缩小精匹配集合。底条被遮挡时按档保留候选，不猜测档位；
- `MatchPolicy` 随网格提供色条位置、候选粗筛与平滑重试设置，`MatchContext` 在一次识别内按强度复用平滑图；
- `IconMatcher` 和 `SubpixelMatcher` 计算基础分与精细相位分；
- `ForegroundTexture` 负责拒绝明显不应接受的格子，`MaskPolicy` 提供界面固定遮罩，`EdgeOcclusion` 在常规匹配失败后按实测残差判定遮挡边界与恢复条件。

定位时验证的是色条推算出的候选位置。正式格子确定后，逐格判空在原图测量一次，模板变体和重试共用结果。物品反查沿用该格命中时的图像，遮挡恢复命中还需保留 `SlotSearch`，让反查模板在相同可见范围内竞争。候选过滤只改变参与评分的模板集合，不得改变网格位置。模板评分也不得反向修改已经确定的格子几何。

`TemplateCatalog::load()` 与 `loadRegionUnavailable()` 分别维护普通模板和当前地区不可用模板的缓存；后者只处理 `regionRestricted=true` 的记录。默认请求不读取叠加素材，显式启用的 preload 会在并发识别前完成预热。`ItemRecognizer` 对两类模板复用同一个单格评估流程，模板合成与后备顺序见[识别算法](algorithm.md#候选选择与图标匹配)。

#### 诊断层

内部诊断分为网格级与格子级：

- 网格级记录候选比较、规则网格拟合和回退原因；
- 格子级记录候选模板、分数、稀有度缩减、是否使用禁用后备，以及候选为何没有进入公开结果；
- 性能诊断记录各阶段耗时与模板数量。

正常执行到结果汇总阶段时会收集网格级和格子级诊断；提前返回的 `invalid_image`、`invalid_argument`、`grid_detection_failed` 或 `exception` 可能不包含诊断。这些诊断供内部实现、debug 文件、自动诊断采图和人工测试使用；性能诊断以及 Custom 入口的 debug 文件由 debug 开关控制。添加诊断字段时，需要同步人工测试输出；除非公开契约确实需要，否则不要修改 `RecognitionResult::to_json()`。

`DiagnosticCapture` 在 Custom 回调内消费最终诊断：有格子但最终零命中时保存；部分命中时结合本次分类范围的候选覆盖率和拒绝证据决定是否采图，页面特征仅用于去重，不重跑识别或改变结果。保存时同步调用 MaaFramework `Screencap`，检查动作状态和实际图片路径，诊断信息写入日志；失败不影响识别，不在回调外持有框架句柄。采图条件、缓存限制、文件格式与清理方式见[开发者指南](../../../../../docs/zh_cn/developers/components/item-recognition.md#自动诊断采图)。

### 资源、Schema 与验证

- **运行时资源**：物品 `TemplateCatalog` 读 `assets/data/IconRecognition/recognition_items.json`，从 `assets/resource/image/IconRecognition/<rarity>/` 和 `Big/<rarity>/` 取常规模板和备用大图。干员 `PortraitCatalog` 读同一数据目录下的 `recognition_characters.json`，从图片目录下的 `char/` 取头像。IMS 也直接读取物品 catalog 做分类筛选，不只依赖 Custom 返回值。
- **离线生成**：[资源工具](../../../../../tools/icon_recognition/README.md)与[同步工作流](../../../../../.github/workflows/sync-zmdmap.yml)分别运行物品 `download.py` / `publish.py` 和干员 `character.py`。catalog、模板及多语言由各自的发布流程生成；下游 UI 图标和 ItemTransfer 生成工具不是运行时识别步骤。
- **注册与验证**：两个注册名和各自的参数约束维护在 [Custom Recognition Schema](../../../../../tools/schema/custom.recognition.schema.json)。`test/` 下的 `-Task quick` 覆盖 Win32、ADB 的物品和干员样本，`-Task regression` 跑两平台完整正式集。改动共用匹配、模板或网格能力时，验证两条识别链；涉及 `EssenceReward` 的分支另核对其直接调用。命令和范围见[测试说明](testing.md)。

### 维护约束

- Pipeline 和业务 Service 负责界面跳转、操作和库存更新；两个 C++ 核心各自完成单次识别。
- 对同一种识别，Custom、Go 和直接 C++ 调用应保持各自对应的核心请求与结果语义一致；不要为共用底层代码合并物品与干员的对外契约。
- 调参常量的含义、影响和标定依据写在对应定义旁，并由针对性测试锁定；内部 Markdown 不复制常量名称和值。
- 调用者可见的参数、默认值、参考 ROI 或返回字段发生变化时，更新中英文开发者使用指南。
- 只改变内部算法而不改变外部行为时，更新本目录的算法、网格或测试文档，不向调用指南暴露中间实现。
