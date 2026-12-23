# 编码规范

## AI 编程规范

### 禁止无脑使用 AI 开发

- 直接向 AI 下达笼统指令，例如「帮我开发 xxx 功能并提 PR」「帮我修这个 bug 并提 PR」。
- 在关键模块中，用 AI 生成大量难以维护、难以理解的「黑盒」代码——例如毫无意义的过度封装，或为简单功能堆砌数千行 Go/C++。
- 在关键模块中提交自己看不懂、无法掌控的代码。

> [!CAUTION]
> 禁止在未向 AI 提供游戏界面截图、界面跳转逻辑等上下文的情况下，让 AI 直接编写 Pipeline。
> MaaFramework 的 Pipeline 强依赖游戏界面与业务逻辑，缺乏界面信息的 AI 只能依赖幻觉和项目已有代码拼凑，产出代码质量极低。
> 充分的信息至少包括：每个识别节点需提供 `roi` 与模板图片，并说明界面间的跳转关系（从哪个界面、点击什么、跳转到何处）。
>
> 不满足以上条件的 PR 将被直接关闭。

_Custom 代码通常只能由作者本人维护。若连作者都看不懂，就别提扩展新功能——修 bug 也无人敢动。更不能不经思考，无脑让 AI 全权负责修复——自己既不 review，也不理解改动；更何况，全盘交给 AI 的做法在本项目中成功率仍然偏低。_

### 推荐的 AI 开发方式

- 先学习本项目的编码规范；自行做架构设计，或将 AI 的建议作为参考。
- 用 AI 做有目标的增量开发，自行 review 生成代码是否符合预期。
- 确认无误后再提交 PR。

## Pipeline 低代码规范

### 命名：PascalCase

节点名称使用 PascalCase，同一任务内以任务名或模块名为前缀。例如 `AutoSellPressStockRedistribution`、`DailyProtocolPassInMenu`、`RealTimeAutoSkipEntry`。

### 识别 → 操作 → 再识别

每一步操作都基于识别。

**推荐：** 识别 A → 点击 A → 识别 B → 点击 B

**禁止：** 整体识别一次 → 点击 A → 点击 B → 点击 C

例如：

1. 在界面跳转中，需要 识别 跳转按钮 → 点击 跳转按钮 → 识别 界面已跳转完成。
   _你没法保证点完 关闭按钮 之后画面是否还和之前一样。极端情况下游戏弹出新池子公告，直接点 下一个节点 可能点到抽卡里去。_
   _你没法保证界面跳转过程中是否需要后台加载，导致画面卡住，直接点击 下一个节点 可能没有反应。_

2. 在点击会更改账号数据的按钮时，需要 识别 提交按钮 → 点击 提交按钮 → 识别 按钮点击成功。
   _你没法保证每个用户的网络都是顺畅的，点击按钮事件未与服务器成功交互，整个交互界面会卡死不动，怎么点都没反应。_

### 不要盲目重试、添加限制

**项目拒绝以下两类重试：**

1. **容易导致死循环的重试** — 失败后自身再试一次，依旧失败，无限循环直到超时。
2. **掩盖失败的重试** — 用重试糊弄过去，不去修复真正的问题。

例如：

1. 当点击没反应时再点一次。
   _通过 `pre_wait_freezes`、`post_wait_freezes` 等待画面静止，或增加中间节点确认按钮可点击后再执行。第二次点击可能已作用于下一界面的其他元素。详见 [Issue #816](https://github.com/MaaEnd/MaaEnd/issues/816)。_

2. 当某个子任务失败后再跑一次。
   _重试只能略微提高成功率，并不能根本解决问题，只会让代码变得难以维护，最后演变成，A失败了换成B试试，B失败了换成C试试，A重试3次，B重试2次，问题变得难以定位。_

3. 当一个节点出现死循环后加 `max_hit`。
   _出现死循环一般都是识别问题、逻辑缺陷导致，盲目加 `max_hit` 只会让逻辑中断，类似在代码里盲目抛异常跳出任务，出现难以预估的后果_

**推荐：** 遇到bug时找问题根因，详细到具体哪个节点失败、哪个识别不符合预期，游戏因为触发了什么导致误触/没反应，去修补对应节点的识别、操作问题。

**禁止：** 同样的操作再试一次、盲目添加max_hit。

确实遇到无法解决的问题（如游戏本身动画卡死、网络波动等），经开发群讨论后可以引入有限次重试。

### 处理弹窗和加载

好的流程不是"主线能跑就行"，而是：正常主线能跑、弹窗能处理、加载能等过去，同时尽量使用线性流程以提高速度和稳定性。

常见做法是在 `next` 里挂：

```jsonc
"next": [
   "SceneEnterXXXSuccess", // 成功进入目标场景
   "SceneEnterXXXConfirmPopUp", // 处理弹窗。此节点不使用 JumpBack，next 连接 SceneEnterXXXSuccess，确保线性流程
   "[JumpBack]SceneWaitLoadingExit"
]
```

### 禁止硬延迟

尽可能少使用 `pre_delay`、`post_delay`、`timeout`、`on_error`。通过增加中间识别节点避免盲目 sleep。

**不要为了执行稳定而使用延迟，而是通过增加中间节点判断，因为延迟实际上是在掩盖问题，在用户设备存在高延迟时仍然不会稳定。**

> [!NOTE]
>
> 关于延迟，可扩展阅读[隔壁 ALAS 的基本运作模式](https://github.com/LmeSzinc/AzurLaneAutoScript/wiki/1.-Start#%E5%9F%BA%E6%9C%AC%E8%BF%90%E4%BD%9C%E6%A8%A1%E5%BC%8F)，其推荐的实践基本等同于我们的 `next` 字段。

### `next` 列表已是循环匹配

MaaFramework 会在未命中任何 `next` 节点时持续循环，直到任一节点命中或超时。多数中间过渡状态会在此过程中被筛掉，无需额外等待画面稳定。

需要等待画面稳定的情况只能是：

1. 后续识别依赖画面稳定**才能准确识别**。例：IMS A3 `AddItemData`，浮空回收 `AeroSalvageGridRecognition`
2. 识别在动画过渡状态提前命中，需要等待动画结束再点击。例：基建任务 DijiangRewards
3. 设计上需要在画面稳定后交付，且识别目标与画面变化的主体分属不同区域，识别目标稳定时主体画面未稳定。例：万能跳转

### wait_freezes 规范

`pre_wait_freezes` / `post_wait_freezes` 的工作原理是对指定区域连续截图，相邻两次截图之间做一次模板匹配，分数达标说明画面大致稳定。

目标匹配区域 `target` 未指定时会回退到节点 `action` 的 `target`，其进一步回退到节点识别结果 `reco.box`。注意 `target` 的默认值是识别结果 `reco.box`，不是节点里填写的 roi。

原则上，必须为 `pre_wait_freezes` 显式指明 `target` 区域，不得使用默认的 `reco.box`：`reco.box` 本身已经通过一次识别，再对这一局部进行模板匹配是无意义的，会退化为 `pre_delay`。

> [!NOTE]
>
> 节点属性 `"inverse": true`，或识别类型为 `DirectHit`（在某些情况下）时，识别结果 `reco.box` 为空，必须写明 `wait_freezes` 的 `target` 参数 ，否则会被静默跳过。

MaaEnd 的基本框架是 _识别 -> 操作 -> 再识别_。`pre_wait_freezes` 适用于识别后不能立刻操作，`post_wait_freezes` 适用于操作后不能立刻识别。

不关联操作的仅识别节点，例如识别点击成功，随后跳转其他流程，需要确保画面稳定的，应使用 `pre_wait_freezes` 而非 `post_wait_freezes`。

多数情况下，操作后都可以立刻进行识别：`next` 列表是轮询识别，不要求一次识别直接命中。因此我们对 `post_wait_freezes` 的使用有较为严格的限制：

- 不允许在 `"action": "DoNothing"` 的节点添加 `post_wait_freezes`。`post_wait_freezes` 必须紧跟在实际动作之后。
- 应充分利用 `next` 轮询特性，不要在执行动作后的 `next` 列表中混杂 `DirectHit` 破坏轮询。
- 非 `DirectHit`，但会在画面未稳定时识别命中，并取信错误的识别结果的，应避免直接接在动作后；应改为先识别动作执行成功，再等待画面稳定，最后进行识别。

根据这些限制，`post_wait_freezes` 的应用场景只能是在执行动作后，无法识别动作执行成功，并且后续识别要求画面稳定再识别。典型的例子是 `Swipe` / `Scroll` 搭配 `ListCompleteRecognition`。

### OCR 写完整文本

`expected` 必须写完整文本，不写半截。同一个数组里并列写会出现的各语言文本，英文写成忽略大小写的宽松正则。**仅当 OCR 引擎对完整文本识别不稳定时**，才允许用片段或手写正则，此时必须在数组上方注释保留完整原文。详见下文 [OCR 与 i18n](#ocr-与-i18n)。

### 先复用，再新增

写新节点前，先查[组件指南](./components-guide.md)确认是否已有现成能力。

## Go Service 规范

Go Service 仅用于处理 Pipeline 难以实现的复杂图像算法或特殊交互逻辑。**整体流程仍由 Pipeline 串联，禁止在 Go 中编写大量流程代码。**

例如：商品购买任务中，Go Service 仅做价格比较、商品遍历等逻辑；打开商品详情、点击购买、回到列表等界面跳转由 Pipeline 完成。

一句话：**Pipeline 管流程，Go 管难点。**
_没有必要的 Go 逻辑会大大增加代码复杂度，造成下一位开发者开发调试极其困难、跨平台适配十分艰难_

### 回调里的句柄怎么用

从 maa-framework-go v4.0.0-beta.19 起，Custom 的 `Run`、EventSink 各方法里拿到的 `ctx`、`tasker`、`controller`、`resource` 都只是**借用**，用错了不会编译报错，而是运行时出问题：

- **只在本次回调内用。** 回调返回后这些对象全部失效（`ctx.GetTasker()` 返回 `nil`，其余方法返回 `maa.ErrClosed`）。不要存进包级变量，不要交给回调返回后还在跑的 goroutine。
- **一次回调里 controller 只取一次，取到后往下传。** 每调用一次 `GetController()`，上一次拿到的那个就被销毁了，再用它是释放后使用，go-service 会随机崩溃。`GetResource()` 同理。辅助函数需要 controller 就加一个 `*maa.Controller` 参数，不要自己再从 `ctx` 取。
- **取到后先判空。** 与客户端断连时 `GetTasker()` / `GetController()` 会返回 `nil`，而回调里的空指针 panic 会直接结束整个 go-service 进程。
- **判断控制器类型用 `pienv.ControllerType()`**，不要为此去取 controller 调 `GetInfo()`。PI 协议允许 Client 省略 `PI_CONTROLLER`，需要兜底时用 `pienv.ResolveControllerKind(ctrl)`，`ctrl` 取[上面](#回调里的句柄怎么用)已经传下来的那个，仍然不要重新 `GetController()`。
- **识别未命中返回 `nil, false`。** 返回了非 nil 的结果，即使未命中，`Box` 和 `Detail` 也会写进识别详情。

```go
// ❌ capture 内部又取了一次 controller，Run 手里的 ctrl 随即失效
ctrl := ctx.GetTasker().GetController()
img := capture(ctx)
ctrl.PostClick(x, y).Wait()

// ✅ 入口取一次并判空，往下传
tasker := ctx.GetTasker()
if tasker == nil {
    return false
}
ctrl := tasker.GetController()
if ctrl == nil {
    return false
}
img := capture(ctrl)
ctrl.PostClick(x, y).Wait()
```

完整规则见 [Go Service 编写指南](../../../.agents/skills/go-service-guide/SKILL.md) 的「句柄生命周期」一节，绑定侧的变更见 [maa-framework-go beta.19 迁移指南](https://github.com/MaaXYZ/maa-framework-go/blob/v4.0.0-beta.19/docs/migration/v4.0.0-beta.19.md)。

## Cpp Algo 规范

Cpp Algo 支持原生 OpenCV 和 ONNX Runtime，但仅推荐用于实现单个识别算法。各类操作等业务逻辑推荐用 Go Service 编写。

其余规范参考 [MaaFramework 开发规范](https://github.com/MaaXYZ/MaaFramework/blob/main/AGENTS.md#%E5%BC%80%E5%8F%91%E8%A7%84%E8%8C%83)。

## 提交前检查

默认只需要格式化，不必在本地跑全量检查：

```bash
pnpm format        # JSON/YAML 格式化
pnpm format:go     # Go 格式化（改了 agent/go-service/ 时）
pnpm format:md     # Markdown 格式化（改了 md 文档时）
pnpm lint:py       # Python 静态检查（改了 .py 时）
```

`pnpm check` 与 `pnpm test` **按需执行**：

```bash
pnpm check         # 资源检查
pnpm test          # 节点测试
```

- 改动包含 `tests/**` 内容（新增/修改用例、测试截图、`hits` / `box` 期望）→ **先在本地跑 `pnpm test`**；若同时改了 `assets/**` 或 `tools/schema/**`，一并跑 `pnpm check`。
- 其他改动（Pipeline、Go、Cpp、文档等）→ 不必在本地跑这两条命令，提 PR 后跟进相应 CI 即可（Go 由 `go-check.yml` 校验，纯文档改动不触发 PR CI）。
- 需要本地自查时（例如调试某个识别节点的命中率、确认改动的影响范围），可随时单独执行。

CI 与这些命令的对应关系：`pnpm check` + `uv run tools/validate_schema.py`（[`check.yml`](../../../.github/workflows/check.yml)）、`pnpm test`（[`test.yml`](../../../.github/workflows/test.yml)，目标为 `v2` 的 PR 或推送改动 `assets/**`、`tests/**` 或 `agent/cpp-algo/**` 时触发）、`pnpm lint:py`（[`lint.yml`](../../../.github/workflows/lint.yml)，改动 `**/*.py`、`pyproject.toml` 或 `uv.lock` 时触发）、`pnpm format:all`（[`format.yml`](../../../.github/workflows/format.yml)，定时全量格式化并自动提交）。

## 配套文件

MaaEnd 里一个功能改动常常不只改一个地方。

### 新增或修改任务

- `assets/tasks/*.json`
- `assets/resource/pipeline/**/*.json`
- `assets/locales/interface/*.json`（全部语言）
- `assets/interface.json`
- `tests/**/*.json`

### 维护 Go Custom 组件

- 在对应子包 `register.go` 中新增、更新或移除注册
- 新增或删除子包时，在 `agent/go-service/register.go` 的 `registerAll()` 中接入或移除
- 修改完成后重新执行 `uv run build-and-install`

### 维护 Cpp Algo Custom 组件

- 在 `agent/cpp-algo/source/main.cpp` 中通过 `MaaAgentServerRegisterCustomAction` 或 `MaaAgentServerRegisterCustomRecognition` 新增、更新或移除注册
- 修改完成后重新执行 `uv run build-and-install --cpp-algo`

### 维护 Custom Schema

新增、修改、重命名或删除上述任一种 Custom 组件时：

- Action 对应 `tools/schema/custom.action.schema.json`，Recognition 对应 `tools/schema/custom.recognition.schema.json`
- 注册名有变化时，更新对应 Custom Schema 的 `enum`；重命名或删除前先更新 Pipeline 中的用法
- 参数有变化时，更新对应的参数 Schema，包括参数名、类型、是否必填和取值范围等
- 删除组件或参数时，一并清理不再使用的 Schema 规则和 `$ref`
- 复杂参数可拆到 `tools/schema/components/` 后引用
- 无参数或允许任意值透传时，无需创建空参数 Schema
- 无需修改已引用上述两个 Custom Schema 的 `tools/schema/pipeline.schema.json`

> MXU 是面向终端用户的 GUI，不建议用于日常开发调试。[开发工具](./tools-and-debug.md#开发工具)可以极大程度提高开发效率。

## 调试工作流

### 编辑 Pipeline

修改 `assets/resource/pipeline/**/*.json` 后，在开发工具中重新加载资源即可，无需重编译。

### 编辑 Go Service

修改 `agent/go-service/` 后，必须重新编译：

```bash
uv run build-and-install
```

可在 VS Code 终端的运行任务中使用 `build` 任务快捷运行，也可对 go-service 挂断点或 attach 调试。

### 编辑 `interface.json`

`assets/interface.json` 是源码主文件。修改后执行：

```bash
uv run build-and-install
```

若通过工具修改了 `install/interface.json`，需手动同步回 `assets/interface.json`。

### 编辑 Cpp Algo

需要 VC 生成器和 cmake，一般开发者无需更改：

```bash
uv run build-and-install --cpp-algo
```

## 资源规范

### 分辨率：720p 基准

所有图片、坐标（`roi`、`target`、`box`）均以 **1280x720** 为基准。MaaFramework 在运行时会根据用户设备自动转换。推荐使用[开发工具](./tools-and-debug.md#开发工具)进行截图和坐标换算。

#### 适配非 16:9 画面

Win32-Front 配置了 `display_expand: [1280, 720]`：截图等比缩放到两边都不小于 1280×720，不裁剪。`SceneAnyEnterWorld` 发现画面不是 16:9 时会进入设置改为 1280×720 窗口，所以**只有改完分辨率之前会经过的节点需要适配**：回大世界、登录、菜单列表和设置。其余节点仍按 1280×720 编写。

缩放后界面元素大小不变，只会平移。横向、纵向分开判断它贴哪边：

| 元素位置 | ROI 写法 | 例子 |
| --- | --- | --- |
| 贴左 / 贴上 | 不用改 | 选剑演武左上角标题 |
| 贴右 / 贴下 | `x` / `y` 用负数 | 右上角关闭按钮 `[-94, 1, 94, 78]` |
| 居中 | `[x, y, w, h]` → `[x, y, w + 230, h + 210]` | 菜单齿轮 `[140, 28, 110, 90]` → `[140, 28, 340, 300]` |

两个方向可以不同。登录界面的「点击任意位置继续」横向贴右、纵向居中，所以 `x` 用负数，只加高。

居中元素的平移量是多出部分的一半，230 和 210 由支持的最宽、最高画面得出，支持范围变化时按下式重算：

- 横向：`(缩放后宽 - 1280) / 2`。最宽 3840×1600 缩放后宽 1728，偏移 224，取 230。
- 纵向：`(缩放后高 - 720) / 2`。最高 1440×1280 缩放后高 1138，偏移 209，取 210。

改的时候注意：

- 居中元素原来写了负数坐标的，先换算成正数再加。例如 `[420, -100, 450, 100]` 先换成 `[420, 620, 450, 100]`。超出画面的部分由框架裁掉，一直到底时高可以写 `0`。
- 放大后会框进相似目标的，不能直接放大，要加其他识别条件或单独写节点。
- 放大 ROI 只解决识别。写死坐标的 `target` 仍会点空，要改为点击识别结果，或用 `Is16x9` 限制只在 16:9 时命中。
- 不确定贴哪边时，用 1440×1280 的截图和 720p 对比 `y`：不变是贴上，多约 418 是贴下，多约 209 是居中。
- 判断比例用 `Is16x9` / `IsNot16x9` 节点。`And` / `Or` 会忽略子节点的 `inverse`，不要用 `inverse` 取反后再组合。

### HDR / 颜色管理

**当被提示 "HDR" 或 "自动管理应用的颜色" 等功能已开启时，不要进行截图、取色等操作**，可能导致模板效果与用户实际显示不符。

### 资源文件夹链接

资源文件夹是链接状态，修改 `assets` 等同于修改 `install` 中的内容，无需额外复制。**但 `interface.json` 是文件硬链接**，git 检出新版本或被工具重写后链接会断开，修改后需手动同步或运行 `build-and-install`。

### 文件夹命名

**资源目录下的文件夹名禁止以下划线 `_` 开头**（如 `__Private`）。Android 打包逻辑无法处理下划线开头的目录名，会导致资源无法正确打入包内。

- 文件夹统一使用无下划线的普通命名，如 `Private`、`Button`；
- 此限制仅针对**文件夹名**。任务名（pipeline JSON 中的键名）仍可使用 `__` 前缀，如 `__AutoAltClickAltKeyDownAction`，两者互不影响。

### JSON 允许注释（JSONC）

资源 JSON 一律按 JSONC 处理，可以写 `//`、`/* */` 注释和尾逗号，`.json` 后缀不代表严格 JSON。

读仓库 JSON 的代码同样要按 JSONC 解析：Go 用 `pkg/jsonclean`（或 `resource.ReadJsonResource`），C++ 用 `Common/JsoncFile.h` 的 `OpenJsoncFile`，Node 用 `tools/pipeline-generate/jsonc.mjs`，Python 用 `json5`。

例外是 `assets/locales/**`：`tools/essence_filter/build_autoessence_tasks.py` 和 `tools/AutoCollectRoute/registry.py` 用严格的 `json` 读它，加注释会直接解析失败；其余写回 locale 的脚本重新序列化时也会把注释清掉。由外部工具严格解析的文件（`tools/schema/**`、`package.json` 等）同理保持严格 JSON。

`.vscode/settings.json` 的 `files.associations` 已把 `assets/**`、`tests/**` 和几个 `tools/` 子目录关联成 `jsonc`，编辑器不会报错。**在 `assets/`、`tests/` 之外新建放 JSON 的目录时，要往 `files.associations` 补一行**，否则编辑器会按严格 JSON 标红。

## OCR 与 i18n

OCR 节点会在游戏里遇到各种语言的界面，所以 `expected` 要由大家手工维护，把会出现的语言文本都写进同一个数组。目前支持 zh_cn、zh_tw、en_us、ja_jp、ko_kr 五种语言。

### 写法要求

- `expected` 写完整文本，不要只写片段。例如应写 `这是一段示例内容`，而不是只写 `示例内容`。
- 会出现的各语言文本并列写进同一个 `expected` 数组。简中必写，就写你手头这份界面的原文；其它语言尽量一并补上，拿不到对应界面时不要凭猜测自己翻译，遇到再补。
- 仅当 OCR 引擎对完整文本识别不稳定（如夹杂百分号、特殊符号、易混字符），确需用片段或手写正则才能稳定命中时，才允许截断。**截断不是默认手段，而是兜底手段。**

截断时在数组上方用普通 JSON 注释保留**完整原文**，方便审查、多语言对照以及未来 OCR 引擎升级后恢复完整匹配。

```jsonc
// OCR 引擎对 "稳定生产 100%" 中的百分号识别不稳定，截断匹配
"expected": [
    // "稳定生产 100%"
    "稳定生产"
]
```

默认写法（推荐）。这个界面五种语言都会出现，就按遇到的写全：

```jsonc
"expected": [
    "开始追踪",
    "開始追蹤",
    "(?i)Track",
    "追跡開始",
    "추적 시작"
]
```

只在简中界面见过的节点，先只写简中；之后在别的语言下跑到这个界面，再回来把对应文本补上。

### 英文写成忽略大小写的宽松正则

OCR 对英文单词之间的空白很不稳定，可能识别成多个空格等，所以英文条目不要写纯文本，改写成忽略大小写的正则，并在单词之间用 `\\s*`：

1. 整个正则以 `(?i)` 开头，让大小写不敏感。游戏里的英文标题经常全大写，不写 `(?i)` 会识别失败。
2. 把英文里的每个空格换成 `\\s*`：正则里写作 `\s*`，JSON 字符串里反斜杠要转义，所以文件里写两个反斜杠。
3. 单词里的其它字符照抄，一般不用转义。遇到 `(`、`)`、`+`、`[`、`]` 这类需要按字面匹配的正则元字符时，在正则里前面加一个反斜杠转义。由于内容也是 JSON 字符串，这个反斜杠还要再转义一次：文件里写两个反斜杠，正则引擎才会收到一个。

例：`Send Local Clues` → `(?i)Send\\s*Local\\s*Clues`。

例如，要匹配 `Mission (Hard)` 中的括号，JSONC 文件中写 `"(?i)Mission\\s*\\(Hard\\)"`；正则引擎收到的是 `(?i)Mission\s*\(Hard\)`。

标点要单独处理：OCR 认不出引号、撇号、点号和连字符，逐个用可缺省的 `.` 代替。

- 撇号：`Friend's Price` → `(?i)Friend.?s\\s*Price`。
- 点号：`N.A` → `(?i)N.?A`。
- 连字符：`Kilo-Nova` → `(?i)Kilo.?Nova`。
- 冒号：`Photo: Autumn Gold` → `(?i)Photo.?\\s*Autumn\\s*Gold`。

### `roi_offset`

同一条文本在不同语言下的显示宽度不一样，英文和韩文往往比中文长，`roi` 只按中文框住的话，换语言后两端会被切掉。这时用 `roi_offset` 把识别范围往两边放宽，不必改动 `roi` 本身。

`roi_offset` 的四个值依次加到 `roi` 的 `[x, y, w, h]` 上，顺序是 [left, top, right, bottom]：`x` 加上第一项、`y` 加上第二项、**宽度 `w` 加上第三项**、高度 `h` 加上第四项。第三项是宽度的增量，不是右边界：左边扩 `d` 像素时，第一项写 `-d`，第三项同时也要加 `d`；左右各扩 `d` 像素时，第三项写 `2d`。

例如 `roi` 是 `[1100, 300, 120, 40]`，想左右各扩 60 像素：左边写 `-60`，第三项写 `120`（左 60 + 右 60）：

```jsonc
"roi": [
    1100,
    300,
    120,
    40
],
"roi_offset": [
    -60,
    0,
    120,
    0
]
```

最终识别范围是 `[1040, 300, 240, 40]`：`x` 从 1100 挪到 1040，宽度从 120 变成 240，右边界从 1220 扩到 1280。左右各扩多少按实际文本估；在不影响任务流程的前提下，宁可多留一点。

`only_rec: true` 的节点不用管：它不做文字检测，`roi` 框住多少就识别多少，放宽范围帮不上忙。

## 测试

MaaEnd 使用 maa-tools 进行节点测试，详见[节点测试文档](./node-testing.md)。编写识别节点时请尽量添加测试用例。

## 常见坑

| 坑 | 处理 |
| ----------------------------------- | --------------------------------------------------------------------------------------- |
| `pnpm check` / `pnpm test` 跑不起来 | `pnpm install` |
| 模型或 C++ 依赖目录缺失 | `git submodule update --init --recursive` 或 `uv run setup-workspace --update` |
| 改了 Go 却没生效 | 忘了 `uv run build-and-install` |
| 直接引用了 `__ScenePrivate*` 节点 | 应引用 `Interface` 目录暴露的场景接口节点 |
| 只顾主线，不处理弹窗/加载 | 把弹窗、加载、中间态视为正常情况 |
| 改了任务但没补文案 | 文案放到 `assets/locales/` |
| 本地能跑但是其他人不行 | 开滤镜了/帧数不同/GPU不同颜色有轻微偏差,RGB卡太死了 |
