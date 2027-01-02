# 网格配置维护

本文档说明网格定位配置如何组织和验证，只面向 `IconRecognition:Item` 实现维护者。调用者需要的 `grid_type`、参考 ROI 和参数写法统一见[开发者使用指南](../../../../../docs/zh_cn/developers/components/item-recognition.md)。

## 事实来源

网格相关信息按用途维护，避免形成多个事实来源：

- 调用者可见的界面类型和参考 ROI：中英文开发者使用指南；
- C++ 枚举和字符串映射：`item/ItemRecognitionTypes.h`；
- 通用与双侧网格 profile：`detail/GridProfiles.h` 和 `detail/GridProfiles.cpp`；
- 检测、候选选择和回退逻辑：`detail/GridDetector.cpp` 及其拆分组件；
- 标定常量的含义、调参影响和依据：对应 `constexpr` 或 profile 字段旁的注释；
- 行为边界：小算法测试、Custom 入口测试和全量截图差异测试。

内部阈值、权重、搜索范围和图像算法参数不得复制到本文件。修改这些值时，应直接修改代码旁的注释并补充或更新能锁定行为的测试。

## Profile 分层

`GridProfile` 提供格子尺寸、横纵间距和匹配策略。`ProfileFor()` 根据 `GridType` 返回相应配置，不规定最少行列数。据点交易与贵重品库允许一张白卡独立定位，间距只用于排列已经找到的卡片和复核候选位置。信用交易以白卡位置为准，不预设需要补齐的列数。

`TransferGridProfile` 描述背包、仓库和便捷存取站共用的双侧网格约束。`TransferProfileFor()` 再根据左右侧和具体界面选择变体。双侧 profile 除几何范围外，还约束颜色条锚点、可见范围和候选扩展边界。

稀有度预判默认检查原图格子底边。非标准条带由网格的 `match_policy.rarity_strip` 描述相对格子左上角的起点、长度和方向，据点交易使用名称左侧竖条，信用交易使用价格下方横条。不要以模板裁剪框作为条带坐标原点。奖励和信用交易在选取白卡连通域时还检查亮色是否沿多条外边分布，不单凭面积确认卡片。

帝江号选人和干员派驻的局部峰还要分别通过上沿和侧沿的分段对比检查。帝江号取亮底部分，派驻按含信息栏的整卡宽度取样，不能把卡片内的高对比图案当成外框。

两种 profile 都只提供定位策略所需的先验，不是公开协议。调用方不能根据这些字段自行计算 ROI 或格子坐标。

`GridDetector` 复用 Win32 标准 profile 与 ADB 240 dpi 放大 profile，调用方不能指定比例。Custom 入口按运行时 `type` 将 `Win32`、`Linux`、`MacOS` 暂映射到标准 profile，将 `Adb`、`PlayCover`、`native_android` 暂映射到 ADB profile；CloudADB 的运行时 `type` 是 `Adb`。除 Win32/Adb 外，这些映射暂没有独立截图数据验证，后续可按实际画面调整；其他情况从 ROI 图像推断。双侧网格、据点交易和贵重品库按当前密度换算几何参数，直接在原图定位。其他网格将 ADB 画面临时归一化到标准逻辑密度，返回前再将检测结果映射为原图坐标。临时归一化图不会进入图标匹配阶段。profile 判断只读取调用方 ROI，不向外扩展；证据不足时直接失败。公开参数与失败行为见[开发者使用指南](../../../../../docs/zh_cn/developers/components/item-recognition.md)。

`Transfer` 和 `PortStorager` 通过 `TransferPanelRegionsFor()` 将调用方 ROI 与左右面板的可信内容区分别求交。色条定位、格框连续性、可见率和前景判空共用这个窗口。各界面、控制器和面板分别标定边界。对比同一排图标滚动前后的边缘对比度，浅渐隐中仍保留清晰轮廓的部分可以计入可见高度，不能直接把渐隐起点当作遮挡边界。

背包、仓库和便捷存取站的左右面板从各自的 `match_policy.visibility` 读取可见比例下限，默认取值相同。顶部遮挡更容易盖住图标主体，因此顶部的下限高于底部。格框和色条先测距，再用可信窗口内的可见高度除以原图投影的完整格高，达到下限即通过，不额外放宽像素，也不要求格心落在窗口内。调整下限也会改变动态遮挡的截线搜索范围，但不改变格框和色条的测距范围。其他界面的格子准入仍由各自的布局规则决定。

## 各类网格的维护入口

| 内部类型 | 定位策略 | 主要维护位置 |
| ------------------------ | ---------------------------------------------------- | ------------------------------------------------------------ |
| `GridType::Trade` | 按商品图标白卡定位，排除灰色空占位 | `GridProfiles.cpp`、`GridDetector.cpp`、`item/ItemRecognizer.cpp` |
| `GridType::Transfer` | 左右分别结合连续格框与稀有度颜色条拟合规则网格 | `GridProfiles.cpp`、`GridAnchors.cpp`、`GridDetector.cpp` |
| `GridType::PortStorager` | 复用双侧规则网格，但使用独立区域和边界策略 | `GridProfiles.cpp`、`GridAnchors.cpp`、`GridDetector.cpp` |
| `GridType::Valuables` | 按暗底上的白卡定位，匹配阶段处理头像遮挡 | `GridProfiles.cpp`、`GridDetector.cpp`、`MaskPolicy.cpp` |
| `GridType::Shipment` | 常规格框结构定位，匹配阶段检查并遮罩数量条 | `GridProfiles.cpp`、`GridDetector.cpp`、`MaskPolicy.cpp` |
| `GridType::CreditTrade` | 使用信用交易卡片布局与专用区域偏移 | `GridProfiles.cpp`、`GridDetector.cpp`、`item/ItemRecognizer.cpp` |
| `GridType::Rewards` | 居中面板内按白卡定位，满行后向左换行，长列表按滚动窗口校验；密度难分时比较底条支持数 | `GridProfiles.cpp`、`GridDetector.cpp`、`TrustedRarity.cpp` |
| `GridType::SingleRoi` | 不执行网格检测，直接构造临时格子 | `item/ItemRecognizer.cpp` |

## 双侧网格的约束

双侧网格同时接受大 ROI 和单侧 ROI。背包、仓库和便捷存取站都通过 `ContinuousFrameScore()` 检查可见直边的轮廓与端点，用 `GridAnchors` 独立定位色条。两路共用 `RegularLattice` 分别拟合规则轴。

维护时需要保持以下边界：

- 大 ROI 可以发现两个独立面板，单侧 ROI 不能凭先验扩展到另一侧；
- 色条拟合和逐格核验使用同一格子起点，不把纯色核心的左端当成校正后的格子左端；
- 格框先测列，再按连续格数、可见面积和边界强度选择行起点及间距，不能仅凭单排最强的横线推算整片网格；
- 单轴缺少间距时由对齐的格框补充；色条位置也有实测格框时，不因框线最强位置不同而否决色条。确有冲突时只比较错位方向的间距证据；
- 顶部和底部的可见率分别按可信窗口计算。被裁去的边不参与验证，仍可见的边须连续，格框至少要有横、竖两个方向的证据；
- 最终坐标由统一规则网格投影，不能逐格累积间距。

具体步骤和术语见[识别算法](algorithm.md)。

## 修改或新增网格类型

1. 在 `GridType`、字符串解析和 `ProfileFor()` 中建立明确映射。
2. 判断新界面可复用常规结构定位、双侧定位，还是需要独立检测器；不要把界面分支堆进无关模块。
3. 将标定值定义为带说明的命名常量或 profile 字段，不在 Markdown 中抄写数值。
4. 为几何拟合、裁切边界和失败路径添加小算法测试。
5. 使用真实截图补充全量差异测试，并检查 debug 标注中的格子范围。
6. 如果调用字符串或参考 ROI 变化，同步中英文开发者使用指南；如果只调整内部实现，仅更新测试和必要的内部说明。
