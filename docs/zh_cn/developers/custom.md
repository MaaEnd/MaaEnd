# 开发手册 - Custom 动作与识别参考

`Custom` 用于在 Pipeline 中调用项目侧注册的自定义逻辑，分为两类：

- `Custom Action`：执行动作逻辑，如子任务调度、状态清理、复杂交互。
- `Custom Recognition`：执行识别逻辑，返回是否命中，以及可选的识别结果详情。

项目中的 Go 实现通常位于 `agent/go-service/` 下，并通过：

- `maa.AgentServerRegisterCustomAction(...)`
- `maa.AgentServerRegisterCustomRecognition(...)`

完成注册。

---

## Custom Action

Action 节点用于执行自定义动作。常见写法如下：

```json
{
    "action": "Custom",
    "custom_action": "SomeAction",
    "custom_action_param": {
        "foo": "bar"
    }
}
```

- `custom_action`：注册名。
- `custom_action_param`：任意 JSON 值，由框架序列化后传给实现侧。

### SubTask

`SubTask` 实现位于 `agent/go-service/common/subtask`，用于顺序执行一组子任务。

- 参数：
    - `sub: string[]`：子任务名列表，必填。
    - `continue?: bool`：某个子任务失败后是否继续执行后续子任务，默认 `false`。
    - `strict?: bool`：某个子任务失败时当前 Action 是否返回失败，默认 `true`。
    - `random_choice?: int`：若指定且大于 `0`，则先将 `sub` 列表随机打乱，再从中挑选不超过该数量的子任务执行；超过列表长度时按列表长度处理。默认不随机，按原顺序执行全部子任务。

    执行前会先剔除 `sub` 中无法解析或 `enabled` 为 `false` 的子任务节点（未显式声明 `enabled` 的节点视为启用），随后才进行随机挑选与执行。若过滤后没有可执行的子任务，当前 Action 记录一条 error 日志并返回失败。

示例文件：[`SubTask.json`](../../../assets/resource/pipeline/Interface/Example/SubTask.json)

### FailureCollector

`FailureCollector` 实现位于 `agent/go-service/common/failurecollector`，用于在多个子任务中收集失败项，全部执行完毕后统一汇报失败。单个子任务失败不会中断后续子任务的执行。

提供三个 Custom Action，通过相同的 `key` 关联同一次收集：

- `FailureCollectorReset`：重置指定 `key` 的收集状态，必须在所有 RunTask 之前调用。
- `FailureCollectorRunTask`：执行 `task` 子任务。成功则继续；失败时按发生顺序记录 `failure_task` 并可选执行 `recovery_task`，子任务失败时 Action 本身仍返回成功，以保证 Pipeline 继续执行后续节点（参数无效或取不到 `task` 节点时返回失败）。
- `FailureCollectorFinish`：按失败发生顺序依次执行本轮记录的全部 `failure_task` 节点，随后清空状态。存在失败记录时返回失败，否则返回成功。

- 参数：
    - `FailureCollectorReset`：
        - `key: string`：收集标识，必填。同一流程中须保持一致且全局唯一。
    - `FailureCollectorRunTask`：
        - `key: string`：收集标识，必填。
        - `task: string`：要执行的子任务 Pipeline 节点名，必填。该节点被禁用（`Enabled = false`）时直接跳过，不视为失败。
        - `failure_task: string`：子任务失败时记录的 Pipeline 节点名，必填。该节点通常通过 `focus` 在客户端输出用户提示信息。
        - `recovery_task?: string`：子任务失败后执行的恢复任务节点名，可选。
    - `FailureCollectorFinish`：
        - `key: string`：收集标识，必填。

示例文件：[`AutoCollect.json`](../../../assets/resource/pipeline/AutoCollect.json)

### ClearHitCount

`ClearHitCount` 实现位于 `agent/go-service/common/clearhitcount`，用于清除指定节点的命中计数。

- 参数：
    - `nodes: string[]`：要清理的节点名列表，必填。
    - `strict?: bool`：任一节点清理失败时当前 Action 是否返回失败，默认 `false`。

示例文件：[`ClearHitCount.json`](../../../assets/resource/pipeline/Interface/Example/ClearHitCount.json)

### FalseAction

`FalseAction` 实现位于 `agent/go-service/common/falseaction`，始终返回失败。常用于 Pipeline 中需要强制让 Action 执行失败的占位场景。

- 参数：无。

### FocusOCRAction

`FocusOCRAction` 实现位于 `agent/go-service/common/focusocr`。截图后执行指定 Pipeline 识别节点，取出第一条 OCR 文本，再通过 `maafocus` 输出。

参数：

- `node: string`：必填。Pipeline 识别节点名（OCR，或 `And` 且 `box_index` 指向 OCR）。
- `focus: string`：可选。`maafocus` 文案，`%s` 为 OCR 文本，例如 `当前理智 %s`。省略则输出原文。

示例文件：[`FocusOCRAction.json`](../../../assets/resource/pipeline/Interface/Example/FocusOCRAction.json)

```json
{
    "action": {
        "type": "Custom",
        "param": {
            "custom_action": "FocusOCRAction",
            "custom_action_param": {
                "node": "CommonSanityText",
                "focus": "当前理智 %s"
            }
        }
    }
}
```

节点自身的 recognition 仍由 Pipeline 负责分流；本 Action 只在命中后截图、识别并播报。

### RepeatUntilFoundAction / RepeatUntilNotFoundAction

二者实现均位于 `agent/go-service/common/repeataction`，用于反复执行一次内置或自定义动作，每次执行后在等待窗口内轮询识别；条件满足即成功，耗尽次数仍不满足则失败。

- `RepeatUntilFoundAction`：`wait_nodes` 中**任一命中**即成功。
- `RepeatUntilNotFoundAction`：`wait_node` **未命中**即成功。

- 公共参数：
    - `action: string`：内置动作类型（如 `Click`），与 `custom_action` 二选一。
    - `custom_action?: string`：已注册的自定义动作名（如 `AutoAltClickAction`），与 `action` 二选一。
    - `custom_action_param?: object`：透传给内层自定义动作的参数。
    - `repeat_count?: int`：最大尝试次数；省略或 `<= 0` 时默认 `3`。
    - `interval_ms?: int`：每次动作后的等待窗口（毫秒）；窗口内每 `500ms` 截图识别一次，条件满足则提前成功；省略或 `0` 时默认 `3000`；负值非法。
- `RepeatUntilFoundAction` 额外参数：
    - `wait_nodes: string[]`：等待出现的 Pipeline 节点名列表，必填。
- `RepeatUntilNotFoundAction` 额外参数：
    - `wait_node: string`：等待消失的 Pipeline 节点名，必填；一次只支持一个节点。

目标位置固定使用触发本 Action 的识别框 `box`（可由外层 `target` / `target_offset` 调整）。循环在任务停止信号（`Stopping`）时会立即中止并返回失败。

示例文件：[`RepeatUntilFoundAction.json`](../../../assets/resource/pipeline/Interface/Example/RepeatUntilFoundAction.json)

### CharacterSearchAction

`CharacterSearchAction` 实现位于 `agent/go-service/common/charactercontroller`，用于找不到交互点时按固定 WASD 绕圈路径微调位置并识别目标节点。详细参数与路径说明见 [CharacterController 参考文档](./components/character-controller.md#action-charactersearchaction)。

示例文件：[`CharacterController.json`](../../../assets/resource/pipeline/Interface/Example/CharacterController.json)

### CameraScanAction

`CameraScanAction` 实现位于 `agent/go-service/common/camerascan`，用于在拍照模式中分步移动镜头并识别目标。动作从中心按 5 × 5 螺旋扫描前方区域，每个机位相差一个方向节点的一步（半格，约 22.5°）；仍未命中时，摇回中心并按中、上、下三档俯仰分别转一圈（每圈 8 次转动、每次 2 步，合计约一整圈）。每个机位移动后只识别一次（一步可能连续移动多格，中间不识别），摇回中心那一步不识别；任一目标命中即成功，完整扫描后仍未命中则失败。

- `wait_nodes: string[]`：每个机位移动后检查的 Pipeline 识别节点，必填；任一节点命中即成功。摇回中心那一步不检查。
- `aim_target?: bool`：命中后是否从屏幕中心滑向该识别结果的 `Box` 中心，默认 `false`。
- `move_up?: string`：上移镜头节点，默认 `__CameraScanMoveUp`。
- `move_down?: string`：下移镜头节点，默认 `__CameraScanMoveDown`。
- `move_left?: string`：左移镜头节点，默认 `__CameraScanMoveLeft`。
- `move_right?: string`：右移镜头节点，默认 `__CameraScanMoveRight`。
- `fallback_yaw_steps?: int`：fallback 每档俯仰绕圈的离散步数，默认 `8`（每步 2 个方向节点步，8 步约一整圈），范围 `[4, 72]`。

镜头移动通过 `ctx.RunTask` 执行对应方向节点（默认节点见 `Common/Private/CameraScan/Action.json`）。方向节点默认带 `post_wait_freezes`（`time` 40ms、`timeout` 200ms、阈值 0.95、`rate_limit` 40ms）：滑屏结束后等画面静止再返回，避免拿镜头还在转的那一帧去做识别。比较区域写的是拍照停止节点 `__TakePhotoShutter` 的搜索范围并集 `[0, 100, 1174, 580]`，不是全屏——全屏会把界面动画一起算进去，导致每格都等满 `timeout`。换用别的 `wait_nodes` 时，把这几个方向节点的 `target` 改成对应节点的 `roi`，或改用自定义方向节点。每格都等一次，嫌慢可以调小 `timeout`。对准目标时仍使用私有节点 `__CameraScanAimSwipe`。

### PipelineOverride

`PipelineOverride` 实现位于 `agent/go-service/common/pipelineoverride`，用于在运行时把**按节点组织的局部 JSON** 合并到 Pipeline 中。默认走 `ctx.OverridePipeline`（仅当前任务）；可选 Resource 级覆盖。适合在**不改静态流转拓扑**的前提下，动态切换节点开关或调整识别/动作参数。

- 参数：
    - `patch: object`：必填。键为**节点名**，值为该节点的**局部覆盖对象**。语义与 MaaFramework `OverridePipeline` 一致：同名节点合并、同名字段覆盖。
    - `allow_next?: bool`：是否允许局部节点对象包含顶层 `next`。默认 `false`；为 `false` 时，会在应用前移除每个 patch 项里的 `next`，避免运行时改写预设拓扑。
    - `strict?: bool`：当 `allow_next` 为 `false` 时，若 patch 中仍带有 `next`，是否直接报错失败。默认 `false`（会移除 `next` 并记录日志）；为 `true` 时当前 Action 直接失败且不会应用任何覆盖。若 `allow_next` 为 `true`，则 `strict` 会被忽略并按 `false` 处理。
    - `resource_override?: bool`：是否使用 Resource 级覆盖（`Resource.OverridePipeline`）。默认 `false`（Context / 当前任务级）；为 `true` 时改写绑定 Resource 上的节点定义，会影响后续使用同一 Resource 的任务，需自行评估副作用。

使用建议：

- 优先在**流程入口**决定策略；若必须中途调整，尽量只改 `enabled`、识别器参数、动作参数等字段，不要随意改 `next` 图结构。
- 如果确实需要在运行时修改 `next`，请显式设置 `allow_next: true`，并自行评估调试与回归成本；默认应保持关闭。
- 默认保持 `resource_override: false`；仅在确实需要跨任务/全局改写节点时开启。
- 排障时可结合额外日志节点或截图节点一起使用。
- 运行时日志只记录节点数量、节点名、参数长度等非敏感元数据，不会输出完整 `custom_action_param` 或 patch 内容；这些负载里可能包含凭证、token 等敏感信息。

示例文件：[`PipelineOverride.json`](../../../assets/resource/pipeline/Interface/Example/PipelineOverride.json)

### AttachToExpectedRegexAction

`AttachToExpectedRegexAction` 实现位于 `agent/go-service/common/attachregex`，用于通用地读取目标节点自身 `attach` 中的关键词，并把合并后的白名单正则写回该目标 OCR 节点的 `expected`。

- 参数：
    - `target: string` / `targets: string[]`：目标节点名（将被覆盖 `expected`），至少填一个；`targets` 可一次处理多个节点。
    - `substring?: bool`：可选，默认 `false`，生成精确匹配 `^(…)$`；为 `true` 时生成子串匹配 `.*(…).*`。
    - `keywords?: string`：可选。改用该字符串生成正则（按 `,`、`，`、`;`、`；`、`、` 和空白拆分并去重），不读取 `attach`。
    - `confusables?: bool`：可选，默认 `false`。为 `true` 时，关键词中的视觉易混 ASCII 字符（`l/I/1/L`、`O/0/o`、`S/5/s`、`B/8`、`Z/2/z`、`G/6`）扩展为字符类（如 `l` → `[1IlL]`），其余字符仍逐字转义。用于 OCR 易把小写 `l` 读成大写 `I` 等场景（如好友名匹配）。仅在 `keywords` 模式下生效。

处理规则：

- `attach` 内支持 `string` 或 `string[]` 两种值类型；会自动去空白、去重和正则转义。
- 当关键词列表为空时，生成 `a^`（等价于“永不匹配”）。
- 最终通过 `OverridePipeline` 覆盖目标节点的 `expected`。

示例：

```json
{
    "action": "Custom",
    "custom_action": "AttachToExpectedRegexAction",
    "custom_action_param": {
        "target": "Priority2OCR"
    }
}
```

兼容性说明：

- 信用点商店已切换为直接使用 `AttachToExpectedRegexAction`。
- 需要覆盖多个目标节点时，用 `targets` 一次处理。
- 若多个节点需要相同白名单，应在任务配置中分别把同一份 `attach` 写入各自节点。
- 其他任务也建议优先使用通用名，避免与具体业务耦合。

### PostStop

`PostStop` 实现位于 `agent/go-service/common/poststop`，调用 `Tasker.PostStop()` 异步停止当前任务。适合在 Pipeline 中某个条件满足后主动终止整个任务的场景。

- 参数：无。

### AutoAltClickAction

`AutoAltClickAction` 实现位于 `agent/go-service/common/autoalt`，用于在指定位置执行 Alt + 点击操作。先按下 Alt 键，再点击目标位置，最后松开 Alt 键。

- 参数：
    - `target_offset?: [int, int, int, int]`：可选。形如 `[dx, dy, dw, dh]`，叠加到 `box` 后再取中心点击，语义与内置 `Click` 动作的 `target_offset` 一致；省略时直接点击 `box` 中心。

默认目标位置由 Pipeline 节点的 `box` 决定。

### AutoCtrlClickAction

`AutoCtrlClickAction` 与 `AutoAltClickAction` 一同实现在 `agent/go-service/common/autoalt`，用于在指定位置执行 Ctrl + 点击操作。按下 Ctrl、点击和释放 Ctrl 均通过 Pipeline 子节点执行，因此各平台资源可以覆盖对应键码；即使按下或点击失败，也会尝试释放 Ctrl。

- 参数：无。

目标位置由 Pipeline 节点的 `box` 决定，可使用外层 `target` / `target_offset` 调整。

### AutoAltSwipeAction

`AutoAltSwipeAction` 实现位于 `agent/go-service/common/autoalt`，用于执行 Alt + 滑动操作。先按下 Alt 键，再执行滑动，最后松开 Alt 键。

- 参数（均可选，透传给子节点 `__AutoAltSwipeMouseSwipeAction` 的 Swipe 动作）：
    - `begin?: [int, int] | [int, int, int, int]`：滑动起点；省略时默认 `arg.Box`。
    - `end?: [int, int] | [int, int, int, int]`：滑动终点；省略时默认 `arg.Box`。
    - `begin_offset?: [int, int, int, int]`：在默认起点（`arg.Box`）上叠加 `[dx, dy, dw, dh]`。
    - `end_offset?: [int, int, int, int]`：在默认终点（`arg.Box`）上叠加 `[dx, dy, dw, dh]`。
    - `duration?: int`：滑动持续时间（毫秒）。
    - `end_hold?: int`：滑动结束后按住时长（毫秒）。
    - `only_hover?: bool`：是否仅悬停滑动。

### AutoSwipeClickAction

`AutoSwipeClickAction` 实现位于 `agent/go-service/common/autoalt`。先执行 `__AutoSwipeClickHoverAction`，再执行 `__AutoSwipeClickClickAction`。

PC 上悬停滑动从画面中心移到当前识别框，等待 200 毫秒后点击。ADB 资源把悬停节点覆盖为 `DoNothing`，因此只点击。

- 参数：无。

目标位置由 Pipeline 节点的 `box` 决定。

### EveryNthHitReset

`EveryNthHitReset` 实现位于 `agent/go-service/common/everynthhit`，用于把 `EveryNthHit` 在指定 `key` 上的计数清零，让下一趟从第 1 次重新开始数。

- 参数：
    - `key: string`：计数器标识，必填。须与 `EveryNthHit` 使用同一个 `key` 才能复位对应计数。

对应 `key` 还没有计数时同样直接返回成功；`key` 为空或 `custom_action_param` 不是合法 JSON 时记录 error 日志并返回失败。

示例文件：[`EveryNthHit.json`](../../../assets/resource/pipeline/Interface/Example/EveryNthHit.json)

### RunOnceReset

`RunOnceReset` 实现位于 `agent/go-service/common/runonce`，用于重置 `RunOnce` 节点，让它下一次被评估时再命中一次。

- 参数：
    - `node: string`：要重置的 `RunOnce` 节点名，必填。

该节点还没命中过时同样直接返回成功；`node` 为空或 `custom_action_param` 不是合法 JSON 时记录 error 日志并返回失败。

---

## Custom Recognition

Recognition 节点用于执行自定义识别。常见写法如下：

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "SomeRecognition",
            "custom_recognition_param": {
                "foo": "bar"
            }
        }
    }
}
```

- `custom_recognition`：注册名。
- `custom_recognition_param`：任意 JSON 值，由框架序列化后传给实现侧。
- 返回 `true` 表示命中；返回 `false` 表示未命中。

### ExpressionRecognition

`ExpressionRecognition` 实现位于 `agent/go-service/common/expressionrecognition`，用于计算由数字识别节点组成的布尔表达式。底层复用 `pkg/recogtarget`（And 解包）、`pkg/ocrnum`（OCR→整数）、`pkg/boolexpr`（占位符与求值），详见 [Go Service `pkg/` 公共包](./go-service-pkg.md)。

参数：

- `expression: string`：必填。表达式最终必须计算为布尔值。
- `box_node?: string`：可选。命中后返回哪个识别节点的结果框；若该节点是 `And`，则会先执行该节点，再按其原生 `box_index` 从本次识别返回结果中读取对应子识别结果的框（子项若仍是 `And` 节点名引用，会沿其 `box_index` 继续下钻）。
- `focus_matched_resolved_expression?: bool` / `focus_unmatched_resolved_expression?: bool`：可选，默认 `false`。为 `true` 时，命中 / 未命中后通过 `maafocus` 输出代入数值后的表达式（如 `120<300 匹配`）。

占位规则：

- 使用 `{节点名}` 引用其他识别节点。
- 被引用节点会以当前图片 `arg.Img` 执行一次识别。
- 若被引用节点是 `And`，当前实现会先执行该 `And` 节点本身，再按该节点原生 `box_index` 从本次识别返回结果中读取对应子识别结果（子项若仍是 `And` 节点名引用，会沿其 `box_index` 继续下钻），并将其视为该节点的最终取值来源。
- 当前实现会从被引用节点的 OCR 结果中提取数值参与计算，并支持常见缩写格式，例如 `1.38万`、`13.8K`、`22.01M`；这类值会先换算为整数再参与表达式计算。

支持的运算：

- 算术：`+` `-` `*` `/` `%`
- 比较：`<` `<=` `>` `>=` `==` `!=`
- 逻辑：`&&` `||` `!`
- 分组：`(...)`

示例：

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "ExpressionRecognition",
            "custom_recognition_param": {
                "expression": "{CreditShoppingReserveCreditOCRInternal}<300",
                "box_node": "CreditShoppingReserveCreditOCRInternal"
            }
        }
    }
}
```

再例如：

- `{CurrentCredit}<300`
- `{CurrentCredit}-{RefreshCost}<400`
- `({NodeA}+{NodeB})>=100 && {NodeC}==1`

注意事项：

- 表达式结果必须是布尔值，否则识别失败。
- 被引用节点当前应能返回可解析的 OCR 数值结果，否则表达式求值失败。
- 对 `And` 节点，沿 `box_index` 最终选中的子识别结果当前需要包含可解析的 OCR 数值结果。
- 表达式中的整数字面量，以及 OCR 换算后的数值，若超出当前平台 `int` 可表示范围，会自动钳制到 `int` 最大值或最小值（正溢出取最大值，负溢出取最小值），并输出警告日志；表达式会继续求值，而不是直接失败。
- 该识别器只负责表达式求值，不负责业务语义本身，业务侧应在 Pipeline 中自行组织节点与阈值。
- 若要对 **IMS 缓存物品数量**做同类布尔表达式，请用 IMS R1 `ItemQuantitySatisfied`（占位符为 `{物品ID}`，见 [IMS 文档](./components/ims.md#r1itemquantitysatisfied)），不要对本识别器传入物品 ID。

### ListCompleteRecognition

`ListCompleteRecognition` 实现位于 `agent/go-service/common/listcomplete`，用于通过指定区域的模板相似度判断列表是否**已经到底**。

**命中语义：`true` = 已到底；`false` = 尚未到底（应继续滑动）。**

参数：

- 节点原生 `roi: [x, y, w, h]`：可选。识别区域，基于 720p；缺省为全屏。V2 写在 `recognition.param` 内，与 `custom_recognition` 同级（不是 `custom_recognition_param`）。
- `custom_recognition_param.threshold: number`：可选，默认 `0.9`。模板匹配阈值；相似度 `>= threshold` 视为画面未变（列表到底）并命中。

行为：

1. 读取当前自定义识别节点自身的 `attach.ready`。
2. 若 `ready` 为假（首次）：按节点原生 `roi` 截取区域，经 `OverrideImage` 写入运行时模板 `ListCompleteRecognition/<当前节点名>.png`，将 `attach.ready` 置 `true`，返回**未命中**（尚不能判定到底）。
3. 若已就绪：在该 `roi` 内对模板做 `TemplateMatch`。
4. 相似度 `>= threshold`：视为列表到底，返回**命中**。
5. 相似度低于阈值：重新截取并 `OverrideImage`，返回**未命中**（仍应继续滑动）。

Pipeline 组织：把本识别放在滑动节点**之前**；命中走「到底」分支，未命中再落到滑动节点。滑动节点须配置 `post_wait_freezes`。

示例文件：[`ListCompleteRecognition.json`](../../../assets/resource/pipeline/Interface/Example/ListCompleteRecognition.json)

```json
{
    "ExampleScan": {
        "next": [
            "ExampleComplete",
            "[JumpBack]ExampleScroll"
        ]
    },
    "ExampleComplete": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ListCompleteRecognition",
                "custom_recognition_param": {
                    "threshold": 0.9
                },
                "roi": [480, 160, 320, 400]
            }
        },
        "action": "DoNothing",
        "attach": {
            "ready": false
        },
        "next": ["ExampleDone"]
    },
    "ExampleScroll": {
        "recognition": "DirectHit",
        "action": "Swipe",
        "begin": [650, 470],
        "end": [650, 150],
        "post_wait_freezes": 200
    }
}
```

注意事项：

- **识别时画面必须已经静止。** 本识别器比较的是「当前帧」与「上一轮截取的模板」；若滑动惯性、回弹或过渡动画尚未结束就进入下一轮识别，区域会持续变化，无法判定到底并会一直滑动。请在**滑动节点**上配置 `post_wait_freezes`（必要时可带 `target` 限定列表区域），等画面冻结后再回到扫描/识别。
- 状态保存在**当前 Custom 识别节点**的 `attach.ready`；运行时模板通过 `OverrideImage` 覆盖，不落盘。
- 需要重新开始一轮列表扫描时，应将 `attach.ready` 置 `false`（例如通过 `PipelineOverride`）。
- 该识别器只负责“是否已到底”，滑动、点击等流程仍由 Pipeline 组织。

### ScrollbarRecognition

`ScrollbarRecognition` 位于 `agent/go-service/common/listcomplete`，用于识别滚动条的白色滑块并输出位置与长度。它是无状态识别器，不读写 `attach`，适合需要获取滑块区域、当前位置或长度的 Pipeline 和 Custom 组件。

**命中语义：`true` = 找到有效滑块；`false` = 未找到有效滑块。**

参数：

- 原生 `roi: [x, y, w, h]`：必需。720p 基准下只覆盖滚动条轨道的窄区域；V2 中与 `custom_recognition` 同级放在 `recognition.param` 内。
- 无 `custom_recognition_param` 参数。

输出：

- `Box`：滑块的绝对 720p 区域 `[roi.x, roi.y + top, roi.width, length]`，可直接作为后续动作或识别的目标。
- `Detail`：JSON 对象，其中 `top`、`bottom` 是相对 ROI 顶部的边界，`length = bottom - top + 1`。

```json
{
    "top": 9,
    "bottom": 31,
    "length": 23
}
```

检测算法由两个滚动条 Recognition 共享：对 ROI 每一行取最亮 3 个像素的 `min(R, G, B)` 均值，与 ROI 左右各 3px 背景的中位数比较，归一化增亮比例 `>= 0.45` 的行记为滑块行；填补最长 2 行的内部断点后，从长度至少 5px 的连续段中选择累计对比度最高的一段。

```json
{
    "ExampleScrollbar": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ScrollbarRecognition",
                "roi": [
                    1119,
                    220,
                    5,
                    255
                ]
            }
        }
    }
}
```

### ScrollbarCompleteRecognition

`ScrollbarCompleteRecognition` 与 `ScrollbarRecognition` 位于同一个包，并复用相同的内部滑块检测函数。它在基础检测结果之上保存和比较连续两次位置，适合列表内容或背景会变化、无法稳定做整块模板比较的到顶/到底判断。

**命中语义：`true` = 滚动条未移动，或连续两次未检测到滚动条，列表已到顶、到底或不可滚动；`false` = 尚不能判定完成（应继续滚动）。**

参数：

- 原生 `roi: [x, y, w, h]`：必需。720p 基准下只覆盖滚动条轨道的窄区域；V2 中与 `custom_recognition` 同级放在 `recognition.param` 内，不放入 `custom_recognition_param`。
- `custom_recognition_param.position_tolerance: integer`：可选，默认 `2`，最小值 `0`。当前帧与上一次记录的滑块上、下边界都不超过该 720p 像素容差时判定未移动。`0` 表示要求两条边界完全一致。

处理流程：

1. 使用与 `ScrollbarRecognition` 相同的内部算法获取 `[top, bottom]`。
2. 首次识别或滑块位置变化时，将边界写入当前节点的 `attach.scrollbar_top` / `attach.scrollbar_bottom`，把 `attach.ready` 置 `true`，返回**未命中**。
3. 后续识别中，上、下边界都在 `position_tolerance` 内时返回**命中**；任一边界超出容差则更新位置并返回**未命中**。
4. 首次未找到有效连续白条时记录 `attach.scrollbar_missing = true` 并返回**未命中**，让 Pipeline 做一次确认滚动；连续第二次仍未找到时返回**命中**，将列表视为不可滚动。之后重新检测到有效滑块会清除缺失状态。

Pipeline 布局与 `ListCompleteRecognition` 相同：将本识别放在滚动节点之前；命中走“已到边界”分支，未命中落到滚动节点。滚动节点必须配置 `post_wait_freezes`，保证下一次识别发生在画面静止后。

```json
{
    "ExampleScrollbarComplete": {
        "recognition": {
            "type": "Custom",
            "param": {
                "custom_recognition": "ScrollbarCompleteRecognition",
                "custom_recognition_param": {
                    "position_tolerance": 2
                },
                "roi": [
                    1119,
                    220,
                    5,
                    255
                ]
            }
        },
        "attach": {
            "ready": false
        }
    }
}
```

注意事项：

- ROI 应只覆盖滚动条轨道，避免列表中的白色文字或图标形成更长的连续段。
- 首次调用只记录滑块位置或缺失观察，不能判定完成。每次开始新的列表扫描前，应通过 `PipelineOverride` 将当前节点的 `attach.ready` 重置为 `false`；该重置也会开启新的缺失确认周期。
- 组件不区分“到顶”和“到底”；方向语义由 Pipeline 当前采用的滚动方向决定。
- 组件只负责判断列表边界，滚动和后续业务流程仍由 Pipeline 组织。

### ExpendableRecognition

`ExpendableRecognition` 实现位于 `agent/go-service/common/expendable`，用于「点过一次就不再点同一目标」的列表消费（如活动中心未读入口、好友列表逐个拜访）。

参数：

- `candidate: string`：必填。候选节点：`OCR`，或 `And`（`box_index` 指向文案 OCR）。只覆盖该命名 OCR；命中框即返回给 `Click` 的框。
- `visited_node: string`：可选。黑名单读写该节点的 `attach.visited`；省略则用当前 Custom 节点。多个消费节点可指向同一 `visited_node` 共享黑名单（例如备注优先节点 + 普通节点）。
- `key_regex: string`：可选。从 OCR 原文提取写入 `attach.visited` 的 key（有捕获组取第 1 组，否则取整段匹配；未命中则用原文）。未配置时与旧行为一致：原文精确入库、精确排除。配置后黑名单会额外容忍 key 后的非数字 OCR 尾噪。业务文案规则（如备注截到第一个 `)`、普通名截到 `#UID`）由 Pipeline 声明，不写进通用模块。

行为：

1. 从 `visited_node`（或当前节点）读取 `attach.visited`。
2. 解析 `candidate` 的 key OCR（And 用 `box_index`），读取其 `expected`，按 `visited` 拼负向黑名单并只覆盖 `expected`（`order_by` 等其它字段保持原样）。
3. 执行 `candidate`；未命中则失败。
4. 从命中结果取 OCR 文案；若配置了 `key_regex` 则先提取 key，再写入上述节点的 `attach.visited`，返回命中框。

候选结构、点击目标、备注优先（多项 `expected` + `order_by: Expected`，或拆成两个消费节点 + 共享 `visited_node`），以及 OCR 文案如何收成 key，均由 Pipeline 配置。

示例文件：[`ExpendableRecognition.json`](../../../assets/resource/pipeline/Interface/Example/ExpendableRecognition.json)

```json
{
    "recognition": {
        "type": "Custom",
        "param": {
            "custom_recognition": "ExpendableRecognition",
            "custom_recognition_param": {
                "candidate": "SomeCandidateAnd",
                "key_regex": ".*?[)）]"
            }
        }
    },
    "attach": {
        "visited": []
    }
}
```

注意事项：

- 状态保存在 `visited_node`（默认当前 Custom 节点）的 `attach.visited`。
- 新一轮扫描前应清空该节点的 `attach.visited`（例如任务重入或 `PipelineOverride`）。
- 发现到的 key OCR 上的 `expected` 会被整表覆盖为「基模板 + visited 黑名单」；基模板来自覆盖前节点（会剥掉上一轮注入的负向前缀）。
- key OCR 必须是**命名节点引用**（`And.box_index` 不能指向内联 OCR）。
- `key_regex` 只执行调用方声明的截取规则；通用模块不内置具体游戏文案。

### ScheduleRecognition

`ScheduleRecognition` 实现位于 `agent/go-service/common/schedule`，用于按星期几判断当前任务是否应继续执行（按游戏日计算，本地时间每天 04:00 前算作前一天）。它只返回识别是否命中，不在 Go 中直接运行子任务；后续流程应通过 Pipeline 的 `next` 组织。

- 参数：无。
- `attach` 字段（写在当前识别节点中，可以在任务配置中合并）：
    - `monday: bool` — 周一是否执行。
    - `tuesday: bool` — 周二是否执行。
    - `wednesday: bool` — 周三是否执行。
    - `thursday: bool` — 周四是否执行。
    - `friday: bool` — 周五是否执行。
    - `saturday: bool` — 周六是否执行。
    - `sunday: bool` — 周日是否执行。

省略某个工作日标志时，默认视为 `false`（当天不执行）。若当天不在调度范围内，该 Recognition 会通过 `maafocus` 输出本地化提示（`schedule.skip_today`）并返回未命中。

### CountDownAction

`CountDownAction` 实现位于 `agent/go-service/common/countdown`。等待一段时间，并在运行日志输出倒计时。

剩余时间按总时长分档输出：总时长不超过 10 秒时只输出开始和结束；不超过 5 分钟时每 30 秒输出一次；超过 5 分钟时每 60 秒输出一次。

参数：

- `useOCRResult: bool`：可选，默认 `false`。是否使用当前节点的 OCR 识别结果作为等待时长。启用后忽略 `duration`，仍按 `duration_type` 解析 OCR 文本。
- `duration: int | string`：`useOCRResult` 为 `false` 时必填。本次等待时长，具体格式和单位由 `duration_type` 决定，解析后的时长必须大于零且不超过 24 小时。
- `duration_type: int`：可选，默认 `0`。等待时长的格式和单位：
    - `0`：毫秒，使用整数，例如 `3000` 表示 3 秒。
    - `1`：秒，使用整数，例如 `60` 表示 1 分钟。
    - `2`：分钟，使用整数，例如 `20` 表示 20 分钟。
    - `10`：Go duration 字符串，例如 `"1h20m30s"`。`h`、`m`、`s` 分别表示小时、分钟和秒，各部分可以省略，例如 `"20m"`、`"1h30s"`。
    - `11`：`hh:mm:ss` 或 `mm:ss` 字符串，例如 `"01:20:30"`、`"20:30"`，支持中文冒号 `：`。
- `duration_format_hms: string`：可选，默认 `countdown.format.hms`。剩余时间达到或超过 1 小时时使用的 i18n 键。
- `duration_format_ms: string`：可选，默认 `countdown.format.ms`。剩余时间达到 1 分钟但不足 1 小时时使用的 i18n 键。
- `duration_format_s: string`：可选，默认 `countdown.format.s`。剩余时间不足 1 分钟时使用的 i18n 键。
    - `duration_format_s`中可以使用`{ss}`代表有前导0的秒数，`3`会被格式化为`03`；`{s}`则代表无前导0的秒数，`3`会原样输出。
    - `duration_format_ms`中除了`{ss}`和`{s}`之外，还可以使用`{mm}`代表有前导0的分钟数，`{m}`代表无前导0的分钟数。
    - `duration_format_hms`中除了`{mm}`、`{m}`、`{ss}`和`{s}`之外，还可以使用`{hh}`代表有前导0的小时数，`{h}`代表无前导0的小时数。
- `step_message: string`：可选，默认 `countdown.message.step`。倒计时更新时输出的日志文案，填写 i18n 键。对应文案必须包含一个 `%s`，用于接收格式化后的剩余时间。
- `done_message: string`：可选，默认 `countdown.message.done`。倒计时正常结束时输出的日志文案，填写 i18n 键。对应文案可以包含一个 `%s`，用于接收格式化后的本次等待时长。
- `stop_message: string`：可选，默认 `countdown.message.stop`。倒计时因任务停止而提前结束时输出的日志文案，填写 i18n 键。
- `complex_conf: object`：可选。复杂模式配置，用于设置累计等待时长上限和单次最大等待时长：
    - `complex_mode: int`：可选，默认 `0`。`0` 表示关闭复杂模式；`1` 表示等待时长超过累计等待时长上限时直接跳过；`2` 表示等待时长超过累计等待时长上限时，按该上限等待。
    - `long_duration_max: int | string`：可选。累计等待时长上限，按 `long_duration_type` 解析。复杂模式启用时必填，必须大于零且不超过 24 小时的值。
    - `long_duration_type: int`：可选，默认 `0`。累计等待时长上限的格式和单位，取值与 `duration_type` 相同：`0` 为毫秒整数，`1` 为秒整数，`2` 为分钟整数，`10` 为 Go duration 字符串，`11` 为 `hh:mm:ss` 或 `mm:ss` 字符串。
    - `long_duration_step_max: int`：可选，默认 `1200`。单次最大等待时长，单位为秒，即默认每次最多等待 20 分钟。
    - `reset_start_time: bool`：可选，默认 `false`。复杂模式下，是否重新开始累计时间的计时，在预期的一批倒计时的第一次调用时，建议使用true，后续必须使用false。

示例：

```json
{
    "action": {
        "type": "Custom",
        "param": {
            "custom_action": "CountDownAction",
            "custom_action_param": {
                "duration": 3000
            }
        }
    }
}
```

### EveryNthHit

`EveryNthHit` 实现位于 `agent/go-service/common/everynthhit`，用于「每评估 N 次命中一次」的计数节流：该节点每被评估一次，对应 `key` 的计数加一，数到第 `every` 次时返回命中并把计数清零。

**命中语义：`true` = 本次正好数到第 N 次（计数已清零）；`false` = 其余所有情况。**

参数：

- `key: string`：计数器标识，必填。计数按 `key` 隔离，不同 `key` 互不影响。
- `every: int`：每评估多少次命中一次，必填。必须为正整数（`>= 1`）。

行为：

1. 计数保存在 go-service 进程内，按 `key` 隔离，不写入 Pipeline 的 `attach`；任务停止或重新进入不会自动清零。
2. `every <= 0` 时不计数、不命中，识别始终返回 `false`，并记录一条 warn 日志；非整数值在 JSON 解析阶段就失败。
3. 第 N 次命中后计数归零，下一次评估从 `1` 重新开始。
4. 命中时以原生 `roi` 作为 `Box` 返回。
5. 需要每趟都从干净计数开始时，用 `EveryNthHitReset` 复位同一个 `key`。

注意：计数只随「评估」增长，节点被主循环反复轮询同样会消耗计数；只希望在真正走到该节点时计数，应把它放在明确的流程分支上。`key` 为空或 `custom_recognition_param` 不是合法 JSON 时记录 error 日志并返回未命中，不会 panic。

示例文件：[`EveryNthHit.json`](../../../assets/resource/pipeline/Interface/Example/EveryNthHit.json)

### RunOnce

`RunOnce` 实现位于 `agent/go-service/common/runonce`，用于「整个运行只做一次」的门控：以所在节点名为标识，本次运行中第一次被评估时命中，之后都不命中。

**命中语义：`true` = 本次运行中第一次评估该节点；`false` = 其余所有情况。**

参数：无。

行为：

1. 记录保存在 go-service 进程内。MXU 每次开始执行任务都会重新启动 agent，所以作用范围就是一次运行。
2. 以节点名区分，不同节点互不影响。要单独定义成节点，在 `And` / `Or` 里按节点名引用；内联写法拿不到节点名，会记录 error 日志并返回未命中。
3. 命中时以原生 `roi` 作为 `Box` 返回。
4. 需要再做一次时，用 `RunOnceReset` 重置同一个节点名。

注意：被评估一次就算用掉，不管所在 `And` 后面的条件是否命中。放在 `And` 里时，排在它前面的条件不命中就不会评估到它，可以用来限定什么情况下才消耗这一次。

### ProcessRunningRecognition

`ProcessRunningRecognition` 实现位于 `agent/go-service/common/processrunning`，用于检测指定名称的进程是否正在运行（忽略大小写），底层复用 `pkg/processutil`。

**命中语义：`true` = 进程正在运行；`false` = 进程未运行，或参数 / 进程枚举失败。**

参数：

- `process_name: string`：必填。要检测的进程名。

命中时以原生 `roi` 作为 `Box` 返回。参数缺失、非法 JSON 或枚举进程失败时记录 error 日志并返回未命中。

## 小结

写 Pipeline 时，内置的 `TemplateMatch` / `OCR` / `Click` / `Swipe` 能解决绝大多数需求。遇到它们搞不定的——比如要比较两个 OCR 数值、运行时动态调参数、批量跑子任务——再来查这篇，看有没有现成的 Custom 能用。

| 场景 | 用什么 |
| ----------------------------- | ----------------------------- |
| 按顺序跑一组子任务 | `SubTask` |
| 清零某节点的命中计数 | `ClearHitCount` |
| 强制让 Action 失败 | `FalseAction` |
| 截图后播报 Pipeline OCR | `FocusOCRAction` |
| 重复动作直到节点出现 | `RepeatUntilFoundAction` |
| 重复动作直到节点消失 | `RepeatUntilNotFoundAction` |
| 主动停止当前任务 | `PostStop` |
| 运行时改节点参数 | `PipelineOverride` |
| 把关键词拼成正则写回 OCR 节点 | `AttachToExpectedRegexAction` |
| 计算 OCR 数值表达式 | `ExpressionRecognition` |
| 通过区域模板判断列表是否已到底 | `ListCompleteRecognition` |
| 检测指定进程是否正在运行 | `ProcessRunningRecognition` |
| 获取滚动条滑块的位置和长度 | `ScrollbarRecognition` |
| 通过滚动条位置判断列表是否已到顶或到底 | `ScrollbarCompleteRecognition` |
| 消费性点选（visited 排除） | `ExpendableRecognition` |
| 按星期几门控后续节点 | `ScheduleRecognition` |
| 在指定位置 Alt + 点击 | `AutoAltClickAction` |
| 在指定位置 Ctrl + 点击 | `AutoCtrlClickAction` |
| Alt + 滑动 | `AutoAltSwipeAction` |
| 从画面中心悬停到识别框后再点击 | `AutoSwipeClickAction` |
| 阻塞倒计时等待 | `CountDownAction` |
| 每评估 N 次命中一次 | `EveryNthHit` |
| 清零 EveryNthHit 的计数 | `EveryNthHitReset` |
| 整个运行只命中一次 | `RunOnce` |
| 重置 RunOnce，让它再命中一次 | `RunOnceReset` |

所有 Custom 的 Go 代码实现在 `agent/go-service/` 下，Pipeline 作者不需要关心，照文档参数写 JSON 就行。
