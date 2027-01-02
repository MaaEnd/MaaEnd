# IconRecognition:Character 干员头像识别

`IconRecognition:Character` 是 C++ Custom Recognition，用于在已知游戏界面识别干员头像。它只负责定位和分类，不负责进入界面、点击干员或控制流程。物品图标识别见 [IconRecognition:Item](./item-recognition.md)，两者共用同一套控制器 profile、阈值语义、多结果协议和诊断采图机制。

`roi` 可选，省略时使用全屏，一般不需要传入特定 ROI。组件将 ROI 与当前 `grid_type`、控制器对应的预设搜索范围取交集，在该区域定位网格，在原图上匹配头像。指定局部 ROI 时应保留格点定位所需的卡片边缘及稀有度色条；返回格框按游戏内容区和截图范围计算，可能超出调用方指定的 ROI。截图或识别前，建议先将鼠标移动到不会遮挡头像网格的位置（例如左上角），再等待目标区域画面稳定。

从旧版迁移时，将 `custom_recognition` 的 `CharacterRecognition` 改为 `IconRecognition:Character`，并同步识别相关的 `attach` 前缀。不提供旧注册别名；干员 ID、翻译键和资源路径不变。

## Pipeline 调用

Pipeline 使用 `Custom` 识别，注册名固定为 `IconRecognition:Character`。原生 `roi` 写在 `recognition.param.roi`，可省略；组件参数写在 `recognition.param.custom_recognition_param`，不要把 `roi` 放进组件参数。

### 查找指定干员

`char_ids` 使用 [recognition_characters.json](../../../../assets/data/IconRecognition/recognition_characters.json) 的顶层键。例如在培养总览界面查找佩丽卡，省略 `roi` 即全屏识别：

```json
{
    "FindPelicaInGrowthOverview": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "character_sidebar",
                    "char_ids": [
                        "chr_0004_pelica"
                    ]
                }
            }
        },
        "action": "DoNothing"
    }
}
```

### 识别界面内所有干员

不传 `char_ids` 时，组件先在搜索范围内定位该界面的头像网格，再逐格识别全部可用头像。例如扫描帝江号选人界面：

```json
{
    "ScanDijiangCharacters": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "dijiang_selection"
                }
            }
        },
        "action": "DoNothing"
    }
}
```

角色侧栏可以跨「近期」和「全部」分组识别，同一干员同时出现在两个分组时保留两个位置。角色侧栏的三个界面都只识别底部完整可见的卡片，被底部滚动边界遮挡的卡片不参与识别，便于后续 OCR 干员等级。帝江号选人会根据卡片内部的明暗变化自动选择行距，短行距对应干员联络，长行距对应恢复心情。干员派驻的卡片带有右侧信息栏，需单独指定 `character_stationing`。切换栏在 Win32 顶部横向滚动、ADB 左侧纵向滚动，分别按左右、上下的可见比例筛选残格；队伍栏在 Win32 左下、ADB 右上。

识别结果只表示干员身份，不代表该干员可选。大世界独立识别四个位置，保留变暗但可辨认的头像，不补全空位或被符号替代的头像；无人时返回空数组，识别不命中。

## 参数参考

Pipeline、Go Service 和 C++ API 使用同一套识别语义，只是字段承载位置不同：

| 内容 | Pipeline | Go Service | C++ API |
| --- | --- | --- | --- |
| 原生 ROI | `recognition.param.roi` | `CustomRecognitionParam.ROI` | `Request.roi` |
| 组件参数 | `custom_recognition_param` | `CustomRecognitionParam.CustomRecognitionParam` | `Request` |
| 注册名 | `IconRecognition:Character` | `IconRecognition:Character` | 直接构造 `CharacterRecognizer`，无需注册名 |

原生 ROI 采用 1280x720 基准下的 `[x,y,width,height]` 语义，三个入口均可省略，省略或留空时使用全屏。C++ 直调时，默认构造的 `cv::Rect{}` 和显式传入的 `cv::Rect(0, 0, 0, 0)` 均表示全屏。其他矩形的宽高必须为正且区域必须完全位于图片内，否则返回 `invalid_argument`。组件不会猜测、移动或扩大请求 ROI。

### 支持的控制器

干员识别与物品识别共用两套 1280x720 控制器 profile，运行时 `type` 的兼容映射见[物品识别文档](./item-recognition.md#支持的控制器)。区别在于干员识别不做图像证据回退：Custom 入口的运行时 `type` 不在兼容映射内时直接返回 `unsupported_controller`。C++ 直调没有上下文，通过 `Request.platform` 显式指定 `Platform::Win32` 或 `Platform::Adb`，默认 Win32。

### custom_recognition_param

| 字段 | 类型 | 必选 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `grid_type` | string / `GridType` | 是 | 无 | 选择当前界面的网格定位策略，合法值见下表 |
| `char_ids` | string[] | 否 | `[]` | 只保留指定干员；多个 ID 取并集，重复值按一次处理。省略或为空时搜索全部可用头像。仅指定一种管理员时，同时匹配另一种管理员的头像，命中后按指定的管理员 ID 返回角色资料 |
| `threshold` | number | 否 | `0.85` | 干员命中的最低最终分数，所有网格类型统一按该值判断 |
| `subpixel_threshold` | number | 否 | `0.60` | 基础分达到该值但低于 `threshold` 时，在头像附近尝试更细的位置偏移 |
| `order_by` | string | 否 | `"score"` | `score` 按分数降序；`natural` 按行从上到下、每行从左到右排列 |
| `reverse` | boolean | 否 | `false` | 反转 `order_by` 确定的最终结果顺序，不影响识别 |
| `debug` | boolean | 否 | `false` | 采集各阶段耗时与网格诊断，见 [Debug 输出](#debug-输出) |

阈值必须满足 `0 <= subpixel_threshold < threshold <= 1`，细化与门控语义与物品识别一致，见[物品识别参数说明](./item-recognition.md#custom_recognition_param)。干员识别没有 `item_filters`、`deduplicate` 等物品专用参数；候选只由 `char_ids` 限制，且只影响定位后参与匹配的模板，不改变网格定位。

### grid_type 与头像目录

| 界面 | `grid_type` | C++ `GridType` | 头像目录 |
| --- | --- | --- | --- |
| 角色侧栏（编队、角色详情左侧网格、培养总览） | `character_sidebar` | `GridType::CharacterSidebar` | `charicon` |
| 帝江号选人（干员联络、恢复心情） | `dijiang_selection` | `GridType::DijiangSelection` | `charicon` |
| 干员派驻 | `character_stationing` | `GridType::CharacterStationing` | `charicon` |
| 大世界队伍栏 | `world` | `GridType::World` | `charbattleicon` |
| 角色详情-切换栏（游戏内「总览」） | `character_switcher` | `GridType::CharacterSwitcher` | `charroundicon` |

组件根据控制器选择 Win32 或 ADB 的 1280x720 布局。竖卡的起始位置和列数由截图和 ROI 决定，不预设首格位置和列数。

### 干员 ID

干员 ID 是 [recognition_characters.json](../../../../assets/data/IconRecognition/recognition_characters.json) 的顶层 key，例如：

```json
{
    "chr_0004_pelica": {
        "name": "佩丽卡",
        "rarity": 5,
        "profession": "CASTER",
        "char_type": "Pulse",
        "weapon_type": "Wand"
    }
}
```

调用时使用 `chr_0004_pelica`，不要使用多语言 key 或显示名称。catalog 的 `name` 是中文名称，仅方便阅读；运行时 `matches[].name` 返回多语言键 `iconRecognition.character.name.<char_id>`。未知 ID 返回 `invalid_argument`。

组件只从 `assets/resource/image/IconRecognition/char/` 下的对应子目录读取表内角色的 Sprite：切换栏使用 `icon_round_<char_id>.png`，其余界面使用 `icon_<char_id>.png`。单个角色缺少该类头像时跳过该角色；请求的干员在当前网格类型下都没有可用头像时返回 `no_match`（前瞻干员可能尚未发布头像）。角色表无效或整类头像不可用时返回 `exception`。

## 返回值与 Pipeline 命中框

C++ 直接调用返回 `Result`：`matches` 为命中数组，失败或未命中时 `error_code` 和 `message` 非空；`debug` 时另含性能与网格诊断。Custom 入口把每项命中序列化为 detail，字段如下：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `char_id` | string | catalog 顶层干员 ID |
| `name` | string | 多语言 key，如 `iconRecognition.character.name.chr_0004_pelica` |
| `rarity` | integer | catalog 稀有度 |
| `profession` | string | 职业 |
| `char_type` | string | 属性类型 |
| `weapon_type` | string / null | 武器类型；角色表没有时为 `null` |
| `cell_box` | integer[4] | 原图中的可见格框，格式为 `[x,y,width,height]` |
| `score` | number | 最终匹配分数 |
| `row` / `column` | integer | 从 0 开始的行列号 |

`cell_box` 取完整格框与游戏内容区的交集：切换栏与固定栏位矩形取交集；竖卡已确定滚动内容边界时沿滚动轴裁切，单卡或单行无法确定边界时沿用完整格框；大世界按固定队伍槽位返回。所有坐标限制在截图范围内，框架命中 `box` 与 `cell_box` 相同。

结果默认按 `score` 降序排列；同分时依次比较 `cell_box.y`、`cell_box.x` 和 `char_id`。`natural` 按行列顺序返回，`reverse: true` 反转最终结果。干员识别不去重，同一干员的多个位置全部保留。

Custom 成功时返回与物品识别相同的标准多结果格式（协议见[物品识别文档](./item-recognition.md#返回值与-pipeline-命中框)），需要使用支持 MaaFramework PR #1535 协议的运行库：

```jsonc
{
    "$filtered": [
        {
            "box": [96, 150, 88, 110],
            "detail": {
                "char_id": "chr_0004_pelica",
                "cell_box": [96, 150, 88, 110]
                // 其余干员字段同上表
            }
        }
    ]
}
```

每项 `box` 是该干员的 `cell_box`，`detail` 只包含该干员。框架将这些项放入 `all` 和 `filtered`，按节点的原生 `index` 选出 `best`（默认 `0`，负数从末尾计数），供后续 Pipeline 消费；成功时不再填充 `out_box`。没有命中时返回 `MAA_FALSE`，`best` 为 `null`。

### error.code

| `code` | 触发条件 | 调用方处理 |
| --- | --- | --- |
| `invalid_image` | 输入图片为空 | 检查截图或直接调用输入；请求未进入正常识别 |
| `invalid_argument` | 参数校验失败：参数或 attach 格式错误、`grid_type` / ROI / 阈值不合法、未知干员 ID 等 | 修正节点参数、attach 或直接调用输入；不要按“未找到干员”处理 |
| `unsupported_controller` | Custom 入口的运行时控制器不在 Win32/Adb 兼容映射内 | 检查控制器类型；干员识别不做图像证据回退 |
| `grid_detection_failed` | 搜索范围内无法定位正式格子 | 检查当前界面是否对应该 `grid_type`；请求未进入逐格匹配 |
| `exception` | 资源加载、网格检测或匹配异常 | 可记录 `message` 排查，但不要依赖其文本做业务分支 |
| `no_match` | 识别正常完成，但没有找到足够可靠的干员，或请求的干员没有可用头像 | 按“本次未找到干员”处理，不表示组件异常 |

六种情况均返回 `MAA_FALSE`，但含义不同。错误码与物品识别一致，另加干员专用的 `unsupported_controller`。`no_match` 和 `grid_detection_failed` 的 detail 保留已解析的 `grid_type` 和 `roi`；解析期间发生的 `invalid_image`、`invalid_argument` 或 `unsupported_controller` 可能只有 `error`。C++ 直调不抛异常，错误通过 `Result.error_code` 返回。

## 参考界面

> [!NOTE]
> 以下截图来自 Win32 控制器的测试标注图，不适用于 ADB 控制器；ADB 布局由组件按控制器自动选择。

<details>
<summary>角色侧栏（character_sidebar）</summary>

以下三个界面都只识别底部完整可见的卡片，被底部滚动边界遮挡的卡片不参与识别，为后续 OCR 干员等级保留完整的卡片信息。

编队：

![formation](https://github.com/user-attachments/assets/0e1b0054-6f24-4e01-aa42-5de4f9213eba)

角色详情-列表：

![character-details-list](https://github.com/user-attachments/assets/b64ea357-2222-418f-b991-f85b116f3be7)

培养总览：

![growth-overview](https://github.com/user-attachments/assets/0bffa162-06d3-4a24-bdce-2897a6974e07)

</details>

<details>
<summary>帝江号选人（dijiang_selection）</summary>

干员联络：

![dijiang-contact](https://github.com/user-attachments/assets/279bbd50-1c9b-4271-9254-fd47b35d1c02)

总控中枢-恢复心情：

![mood-recovery](https://github.com/user-attachments/assets/b2e7340c-0791-40e8-a25f-721cce03f585)

</details>

<details>
<summary>干员派驻（character_stationing）</summary>

![character-stationing](https://github.com/user-attachments/assets/dce3a616-1920-4a2e-a7aa-567c0e68c71f)

</details>

<details>
<summary>角色详情-切换栏（character_switcher）</summary>

![character-switcher](https://github.com/user-attachments/assets/beac4db7-4f17-48a5-82aa-c8c7bb35dbea)

</details>

<details>
<summary>大世界队伍栏（world）</summary>

![world-party](https://github.com/user-attachments/assets/86452a57-a78d-4510-a640-57883f9f297f)

</details>

## 通过 attach 汇总数组选项

多个 CheckBox 可以通过 attach 共同配置 `char_ids`。各 case 在目标节点的 attach 中写入 `IconRecognition:Character.char_ids.<干员 ID>: true`。至少有一个选中项时，所有值为 `true` 的 ID 整体覆盖原 `char_ids`；没有选中项时沿用节点原有配置。attach 值必须是布尔值，其他干员识别参数不支持通过 attach 覆盖。机制与物品识别相同，见[物品识别 attach 说明](./item-recognition.md#通过-attach-汇总数组选项)。

> 在 And/Or 中使用 attach 时，将干员识别定义为独立节点，并按节点名引用。

<details>
<summary>完整示例：通过两个勾选项选择干员</summary>

**Task 配置**

```json
{
    "task": [
        {
            "name": "FindSelectedOperators",
            "label": "查找所选干员",
            "entry": "FindSelectedOperators",
            "option": [
                "Operators"
            ]
        }
    ],
    "option": {
        "Operators": {
            "type": "checkbox",
            "label": "选择干员",
            "default_case": [],
            "cases": [
                {
                    "name": "Pelica",
                    "label": "佩丽卡",
                    "pipeline_override": {
                        "FindSelectedOperators": {
                            "attach": {
                                "IconRecognition:Character.char_ids.chr_0004_pelica": true
                            }
                        }
                    }
                },
                {
                    "name": "Chen",
                    "label": "陈千语",
                    "pipeline_override": {
                        "FindSelectedOperators": {
                            "attach": {
                                "IconRecognition:Character.char_ids.chr_0005_chen": true
                            }
                        }
                    }
                }
            ]
        }
    }
}
```

**对应的 Pipeline**

```json
{
    "FindSelectedOperators": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "IconRecognition:Character",
                "custom_recognition_param": {
                    "grid_type": "character_sidebar"
                }
            }
        },
        "action": "DoNothing"
    }
}
```

勾选时按所选干员识别；未勾选时按 Pipeline 原配置识别全部可用头像。

</details>

## Go Service 调用

Go Service 调用方应直接复用 `agent/go-service/pkg/iconrecognition`，不要在业务包中重复声明 IconRecognition:Character 的参数或 detail JSON 结构。与物品识别相同，使用 functional options 构造 `CharacterParams`，通过 `ctx.RunRecognitionDirect` 调用注册名 `IconRecognition:Character`。省略原生 ROI 时使用全屏，也可以通过 `CustomRecognitionParam.ROI` 指定范围：

```go
import "github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/iconrecognition"

detail, err := ctx.RunRecognitionDirect(
    maa.RecognitionTypeCustom,
    &maa.CustomRecognitionParam{
        CustomRecognition: iconrecognition.CharacterRecognitionName,
        CustomRecognitionParam: iconrecognition.NewCharacterParams(
            iconrecognition.WithCharacterGridType(iconrecognition.CharacterGridTypeSidebar),
            iconrecognition.WithCharacterIDs("chr_0004_pelica"),
        ),
    },
    img,
)
if err != nil {
    return
}
parsed, err := iconrecognition.NewCharacterRecognitionDetail(detail)
if err != nil {
    return
}
matches, err := parsed.All().Matches()
if err != nil {
    return
}
for _, match := range matches {
    _ = match.CharID
    _ = match.CellBox
}
```

`All()`、`Filter()`、`Best()` 和 `Base()` 的语义与物品识别一致。只有调用 `Matches()` 时才解析干员详情：干员 ID、属性、分数、行列号和 `cell_box`，其中 `WeaponType` 为 `nil` 表示角色表没有武器类型。失败详情以 `*iconrecognition.CharacterDetailError` 返回，可通过 `errors.As` 读取稳定错误码。

## C++ API 调用

C++ 可直接构造 `CharacterRecognizer`，不经过 Maa Custom Recognition 注册。`data_root` 指向 `assets/data/IconRecognition`，头像目录按安装布局推导为同级 `resource/image/IconRecognition/char`。请求参数集中在 `Request`。`initialize()` 读取并校验数据目录中的资源表。资源表缺失或格式无效时会抛出异常，C++ 调用方应捕获异常或让其传播到上层处理。

```cpp
characterrecognition::CharacterRecognizer recognizer("assets/data/IconRecognition");
try {
    if (!recognizer.initialize()) {
        return;
    }
}
catch (const std::exception& error) {
    std::cerr << error.what() << '\n';
    return;
}

characterrecognition::Request request;
request.grid_type = characterrecognition::GridType::CharacterSidebar;
// roi 留空即全屏；需要局部范围时显式赋值 cv::Rect。
request.char_ids = { "chr_0004_pelica" };

// 并发识别前可选预热；不调用时会在识别过程中按需准备模板。
if (!recognizer.preload({ request })) {
    return;
}

const characterrecognition::Result result = recognizer.recognize(image, request);
```

`Request.platform` 默认 `Platform::Win32`，ADB 画面需显式设为 `Platform::Adb`。`request.char_ids` 对应 Pipeline 和 Go 的同名参数。C++ 直接返回 `Result`，不包含 MaaFramework 的 JSON 外层包装；识别失败不抛异常，错误通过 `error_code` 和 `message` 返回。

## Debug 输出

`debug=true` 时采集各阶段耗时和网格诊断（候选行、锚点、搜索范围、格子与内容区）。性能诊断写入日志（`IconRecognition:Character performance`），网格诊断保留在 C++ `Result` 中供离线测试输出使用；公开 detail 不包含这些内部字段。与物品识别不同，干员识别不写 `debug/vision` 文件。

## 自动诊断采图

`grid_detection_failed` 和 `no_match` 时，Custom 入口复用物品识别的自动诊断采图和页面去重，无需开启 `debug`，不改变识别结果；不会应用物品专用的纹理或色带规则。采图位置、文件名、同步保存和清理方式见[物品识别文档](./item-recognition.md#自动诊断采图)。

## 测试与内部实现

在 PowerShell 7（`pwsh`）中运行 `./agent/cpp-algo/source/IconRecognition/test/run-tests.ps1 -Task character`，可选 `-Dataset win32` 或 `-Dataset adb` 以及 `-GridType`、`-Image`。测试读取 Testset 中 `CharacterRecognition/<grid_type>/*.png`，统一使用全屏 ROI，按 `expected.csv` 校验每张图的干员 ID 与数量，使用仓库头像资源。每端独立输出 `annotated/` 标注图、`content-annotated/` 内容区标注图、`detail/` 逐图结果及 `report.json`。绿色表示分数不低于 0.95，黄色表示 0.90 至 0.95（不含），橙色表示低于 0.90 的命中。

- [测试截图、运行命令和人工审核图](../../../../agent/cpp-algo/source/IconRecognition/docs/testing.md)
- [内部架构与维护边界](../../../../agent/cpp-algo/source/IconRecognition/docs/architecture.md)
- [物品图标识别](./item-recognition.md)
- [资源下载与发布](../../../../tools/icon_recognition/README.md)
