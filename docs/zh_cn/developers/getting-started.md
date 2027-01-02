# 快速开始

以「自动售卖物品」为例，走一遍从需求到合并的完整开发流程。

## 环境准备

- Git
- [uv](https://docs.astral.sh/uv/)（自动管理 Python 3.14+ 与脚本依赖）
- Node.js 22
- pnpm 10+
- Go 1.25.6+

> [!NOTE]
> 上面这些只够跑桌面端。要出 Android 包，还得额外准备 JDK、Android SDK、NDK 和 Ninja，见 [Android 构建环境准备](./android-build-env.md)。

### 检查本地环境

```bash
git --version
uv --version
node --version
pnpm --version
go version
```

### 项目拉取与部署

```bash
git clone --recursive https://github.com/MaaEnd/MaaEnd.git
cd MaaEnd
uv run setup-workspace
pnpm install
```

> [!NOTE]
>
> 如果 `setup-workspace` 出错，参考下方[手动配置指南](#手动配置指南)。

**`setup-workspace` 常用参数：**

| 参数 | 说明 |
| --------------------- | --------------------------------------------------------------------------- |
| （无参数） | 首次初始化，已安装的组件自动跳过 |
| `--update` | 强制更新所有已安装的依赖到最新版本 |
| `--clean-cache` | 清理下载缓存目录 |
| `--cpp-algo-pr <N>` | 从指定 PR 的最新成功 CI run 下载 `cpp-algo`（用于快速测试尚未合并的 PR 改动） |
| `--cpp-algo-run <ID>` | 从指定 workflow run ID 下载 `cpp-algo` |

> `--cpp-algo-pr` 和 `--cpp-algo-run` 互斥，二选一；两者都表示明确指定，不再做任何推断。
>
> 不指定时的选取规则：
>
> - **主分支 `v2`**：取 `v2` 上最近一次成功的 push 构建（最新提交若未触发 CI，则沿提交向前找）。
> - **其他分支**：依次尝试「当前提交 → 当前分支名 → 由当前提交反查 PR → `v2`」。本地分支名常与远程不同（如 `pr-4945` 实为 `feat/android-agent-ci`），因此以提交为准。
> - 回退到 `v2` 产物时会打印告警——那意味着你拿到的是 `v2` 的 agent，而不是本分支的构建；需要本分支产物时用 `--cpp-algo-run <ID>` 明确指定。

> [!NOTE]
> 云游戏外壳 CloudShell 是「云·终末地」网页版的 Windows 套壳程序，只有 Windows 构建。Windows 上 `setup-workspace` 会自动从 CI 的 `cloud-shell-win-<arch>` artifact 下载预编译的 `maaend-cloud.exe` 到 `install/cloud-shell/`：已安装则跳过，`--update` 时按 artifact 的 sha256 摘要判断要不要重下，非 Windows 平台打印一行提示后跳过。
>
> 找不到 CI 产物时（例如没有配置 `GITHUB_TOKEN`，或这次提交没有触发 CI）只打印告警并继续，不中断 `setup-workspace`；CloudShell 是可选项，缺了它不影响其他步骤。要本地编译（例如改了 CloudShell 代码）时用 `uv run build-and-install --cloud-shell`。

### 编辑器（推荐）

推荐使用 [Visual Studio Code](https://code.visualstudio.com/)（VS Code）作为本项目的日常开发 IDE。完成上方克隆与初始化后，用 VS Code **打开仓库根目录**（需包含 `.vscode/extensions.json`），并安装工作区**推荐扩展（Workspace Recommendations）**，以便与团队环境一致（例如 Black、Prettier、**Maa Pipeline Support**、Markdownlint、Go、LLDB 等，完整列表见仓库内 `.vscode/extensions.json`）。

**安装推荐扩展：**

1. **打开工作区**：菜单 **文件 → 打开文件夹…**，选中克隆下来的仓库根目录。
2. **通知栏安装**：若右下角提示「此工作区具有扩展建议」或类似文案，选择 **安装** / **全部安装**。
3. **扩展视图**：按 `Ctrl+Shift+X`（macOS：`Cmd+Shift+X`）打开扩展侧栏，在搜索框输入 `@recommended`，展开 **工作区推荐**，对需要的扩展点击 **安装**。
4. **命令面板**：`Ctrl+Shift+P`（macOS：`Cmd+Shift+P`）→ 执行 **`Extensions: Show Recommended Extensions`**，在列表中安装。

更完整的说明见 VS Code 文档：[工作区推荐扩展](https://code.visualstudio.com/docs/editor/extension-marketplace#_workspace-recommended-extensions)。

## 0. Git 前置知识与规范

本项目依赖部分 Git 特性（特别是子模块）。在正式开始堆代码之前，请确保你已经掌握了基本的 Git 分支操作。

**如果你对 Git 还不太熟悉，请务必先通过以下外链进行互动练习，熟练后再继续往下看：**
👉 **[Learn Git Branching (Git 交互式学习与练习)](https://learngitbranching.js.org/)**

除了基础的 `add` / `commit` / `push` / `pull` 外，参与本项目你还需要了解以下两点：

### 提交规范 (Conventional Commits)

本项目的代码提交严格遵循 [约定式提交规范 (Conventional Commits)](https://www.conventionalcommits.org/zh-hans/v1.0.0/)。清晰的 Commit 历史能帮助 Reviewer 快速理解你的意图。

提交标题的格式是 `类型(范围): 描述`。范围可以省略，一般写模块或任务名，会显示在更新日志里。可用的类型以 [`.github/cliff.toml`](../../../.github/cliff.toml) 为准：发版时 git-cliff 按它把提交归入更新日志的各个分组。

| 类型 | 用途 | 更新日志分组 |
| --- | --- | --- |
| `feat` | 新增功能（例如：写了新的 Pipeline 节点） | ✨ 新功能 |
| `fix` | 修复 Bug（例如：修正了某处 ROI 坐标错误） | 🐛 Bug修复 |
| `refactor` | 重构：调整代码结构，不改变功能 | 🚜 代码重构 |
| `perf` | 优化现有功能（速度、准确性、容错等） | 🚀 性能优化 |
| `docs` | 仅文档更改 | 📚 文档 |
| `style` | 不影响代码含义的更改（空白、格式等） | 🎨 样式 |
| `test` | 新增或修改测试（例如 `tests/` 下的节点测试） | 🧪 测试 |
| `ci` | CI 工作流与配置（`.github/workflows/` 等） | ⚙️ 持续集成 |
| `chore` | 日常构建过程或辅助工具的变动（不涉及生产代码） | 🔧 日常维护 |
| `chore(deps)` | 依赖升级 | 📦 依赖更新 |
| `ai` | AI 协作相关：skill（`.agents/skills/`）、`AGENTS.md`、AI 相关工作流等 | 🤖 人工智能 |
| `revert` | 撤销之前的提交 | ◀️ 撤销 |

- 拼错或大小写不对的类型（如 `pref`、`doc`、`CI`）会被 CI 判为不合规：git-cliff 会直接用类型名当分组名，在更新日志末尾多出类似「Pref」这样的分组（见 v2.23.0），所以 `pr-title` 检查会拦下这类 PR 标题并提示应改成的类型。`cliff.toml` 还兼容 `rft`、`styles` 两种旧写法，但新提交请尽可能用上表的新写法。
- PR 一般以 squash 方式合并：PR 标题成为提交标题，PR 描述成为提交正文。所以 PR 标题也要按上面的格式写。

> **示例**：`feat(OutpostTrading): 新增地区建设自动售卖 Pipeline`

#### 特殊标记

下面两个标记写在 commit message 里会产生额外效果，存在关键词就生效。

- 虽然写在标题还是正文都会生效，但请写在正文里，避免标题将标记带入 changelog。
- 由于 PR 一般以 squash 方式合并，PR 描述会成为提交正文，只是提到标记时（例如修改相关文档或 CI），不要写出带方括号的完整标记，否则该 PR 也会意外触发标记。CodeRabbit 生成的摘要同样会写进 PR 描述，合并前请检查最终的 squash commit message。

`[skip changelog]`

标题或正文中含有该标记的提交不会出现在更新日志里，一般只有 bot 的自动格式化、同步等提交使用。

`[blame ignore]`

仓库根目录的 `.git-blame-ignore-revs` 列出了 `git blame` 时要跳过的提交，GitHub 网页的 Blame 视图会自动读取它，避免格式化提交覆盖真正的更改。如果你的 PR 只做全量格式化、批量排序等**不改变代码含义**的机械改动，请在 **PR 描述**里加上该标记：

- 如上所述，squash 合并后 PR 描述就是提交正文，标记随之进入 commit message。[`blame-ignore.yml`](../../../.github/workflows/blame-ignore.yml) 每天扫描 commit message，把带标记的提交追加到 `.git-blame-ignore-revs`，若非必要请勿手动编辑该文件。
- 带标记的 PR 必须只放纯格式化改动。由于整个 squash commit 都会被 blame 跳过，夹带的逻辑修改将无法通过 blame 追溯。
- [`format.yml`](../../../.github/workflows/format.yml) 的自动格式化提交已自带该标记，无需额外处理。

本地使用 `git blame` 时，执行以下命令即可同样跳过这些提交（Git 2.52 及以上）：

```bash
git config blame.ignoreRevsFile ":(optional).git-blame-ignore-revs"
```

`:(optional)` 表示文件不存在时跳过这项配置，这样签出没有该文件的版本（例如 `archive/v1` 分支，或添加该文件之前的提交）时，`git blame` 也能照常使用。

Git 2.52 之前不支持此前缀，会把它当成文件名的一部分，导致 `git blame` 报错，请改用：

```bash
git config blame.ignoreRevsFile .git-blame-ignore-revs
```

这样配置后，在没有该文件的版本里执行 `git blame` 会报错 `could not open object name list`，加上 `--no-ignore-revs-file` 即可临时跳过这项配置。

### 关于子模块 (Submodule) 更新

本项目使用 Git Submodule 来管理一些独立的依赖库和体积较大的文件（例如用于识别的模型库）。

**🚧 新手常见踩坑点：**
在准备 `commit` 提交代码时，你可能会在 Git 状态中看到提示 `model`（或其他子模块）发生了修改，但你确信自己并没有改过任何模型文件。
这通常是因为你刚拉取了最新代码或切换了分支，主仓库记录的子模块版本指针已经更新，但你**本地的子模块文件还没有同步**，导致 Git 认为你「修改」了它。

也可能在拉取主分支更新或切换分支后，出现莫名其妙的修改，或代码报找不到模型——同样多因**主仓库的指针更新了，但你本地的子模块文件还没有同步**。

> 主仓库不存子模块的文件内容，只存一个"指针"——指向子模块仓库的某个 commit SHA。
> **💡 解决办法：**
> 遇到这种「幽灵修改」，或每次执行 `git pull` 拉取最新代码后，在仓库根目录执行：

```bash
git submodule update --init --recursive
```

## 1. 确认需求

去 [Issue](https://github.com/MaaEnd/MaaEnd/issues) 找到或创建对应需求。例如：「希望自动售卖背包中的指定物品」。

- 先确认需求是否合理、是否已有人在做。
- 不确定的话，在 Issue 里讨论，或直接发 Issue / PR 找 maintainer 沟通。

## 2. Fork 并创建 Draft PR

```bash
# Fork 后克隆你的仓库，创建功能分支
git checkout -b feat/auto-sell-items
```

尽早在 GitHub 创建 **Draft PR**，标题写清楚你在做什么。这样别人知道有人在做，避免重复劳动。

## 3. 编写 Pipeline

先看一遍[组件指南](./components-guide.md)了解项目结构，确认你该改哪里。

对于「售卖物品」，按模块名 **OutpostTrading** 组织 Pipeline：入口写在 `assets/resource/pipeline/OutpostTrading.json`，流程复杂时可在同目录下建子目录 `OutpostTrading/` 拆成多个 JSON（与 MaaEnd 仓库里现有「据点交易」任务一致），然后开始写节点。

### 命名

节点名使用 PascalCase，并与任务前缀一致，例如：`OutpostTradingOpenBag`、`OutpostTradingSelectItem`、`OutpostTradingConfirmSell`。

### 像写状态机/决策树一样思考

Pipeline 的核心逻辑是类似**有限状态机（FSM）/决策树（Decision Tree）**：每个节点先识别当前画面，执行操作，再由 `next` 跳到下一个状态：

```text
打开背包 → 识别物品 → 点击物品 → 识别售卖按钮 → 点击售卖 → 识别确认弹窗 → 确认 → 回到列表
```

**先识别，后操作。永远不要盲点。** 更多规则详见[编码规范](./coding-standards.md)。

## 4. 截图与模板

识别节点需要模板图。使用[开发工具](./tools-and-debug.md#开发工具)截图：

- 推荐 **Maa Pipeline Support**（VS Code 插件）——可以直接截图、框选 ROI、取色。
- 也可以使用 [MaaPipelineEditor](https://mpe.codax.site/docs) 可视化构建 Pipeline。
- 所有图片和坐标以 **1280×720** 为基准，下图中我们使用 **Maa Pipeline Support**，无需自己切换游戏分辨率，framework 会自动改变图片尺寸。

> [!NOTE]
> 截图时请注意，不要开启 HDR、黑夜模式，以及 Nvidia 或游戏++等滤镜，否则颜色会干扰识别，可以使用取色工具查看是否为标准色号。

![screenshot](https://github.com/user-attachments/assets/c9bb7157-97e4-4049-bb0a-e937456456f8)

可以看到我们的图片中有背景干扰，这会降低匹配效率，这时候我们可以用自动绿幕工具来解决这个问题。（不推荐手动来做绿幕，不仅很慢，而且不准确）

![green background](https://github.com/user-attachments/assets/4da87f61-30fe-4a94-b6ed-68672877fff3)

将截好的模板放到 `assets/resource/image/OutpostTrading/` 下。

当有了图片后，我们可以开始编写第一个节点。下面用 **TemplateMatch** 在主界面找到「地区建设」入口，命中后 **Click** 进入；`template` 填你放到 `assets/resource/image/` 下的相对路径，`roi` 用插件框选缩小搜索范围（需按你的模板与界面微调）；若用绿幕处理了模板，可加上 `green_mask`。

```json
{
    "OutpostTradingMain": {
        "desc": "在主界面时，识别地区建设入口并点击进入",
        "recognition": {
            "type": "TemplateMatch",
            "param": {
                "template": "OutpostTrading/RegionalDevelopmentEntry.png",
                "roi": [
                    400,
                    200,
                    480,
                    320
                ],
                "threshold": 0.7,
                "green_mask": true
            }
        },
        "action": {
            "type": "Click"
        },
        "pre_delay": 0,
        "post_delay": 0,
        "rate_limit": 0,
        "post_wait_freezes": 100,
        "next": [
            "OutpostTradingLoop"
        ]
    }
}
```

该节点会识别这张图片，当识别命中后会执行 `Click`（默认点在匹配框中心）。

编码规范：不推荐使用 `pre_delay` 或 `post_delay` 这类硬延迟，因为不同设备的性能差距很大。10 帧和 60 帧在过动画时要等待的时间完全不同，硬延迟会掩盖很多问题，开发环境能跑不代表用户环境能跑。

只在必须等画面稳定时才使用 `pre_wait_freezes` 或 `post_wait_freezes`，其他时候应该尽量避免延迟。例如上文中 `"post_wait_freezes": 100` 表示点击后，等识别命中的那块区域（不是整个 `roi`）连续 100 ms 没有明显变化，再去识别 `next`。

下一步 `OutpostTradingLoop` 里应继续用识别节点确认已进入地区建设界面，而不是假设点击一定成功。FSM 最重要的是：先识别、确认当前状态，然后再进行操作。

```json
{
    "OutpostTradingLoop": {
        "desc": "主循环，仅支持从地区建设界面开始",
        "recognition": "And",
        "all_of": [
            "InRegionalDevelopment"
        ],
        "pre_delay": 0,
        "post_delay": 0,
        "rate_limit": 0,
        "next": [
            "OutpostTradingValleyIV",
            "OutpostTradingWuling",
            "OutpostTradingTaskEnd"
        ]
    }
}
```

上述 `all_of` 中调用的 `InRegionalDevelopment` 是项目中已经定义好的识别节点，用于确认当前处于地区建设主界面。**你可以直接通过填写节点名称来复用已有的识别逻辑**，从而避免重复编写相同的代码。

> **💡 进阶提示：组合识别 (And / Or)**
>
> 除了传统的 `TemplateMatch` (模板匹配)、`ColorMatch` (颜色匹配) 等基础方法外，Pipeline 还支持使用逻辑条件 **`And` (与)** 和 **`Or` (或)** 来组合多个识别节点。这在处理复杂或多变的 UI 状态时非常有用。
>
> 关于组合识别的具体语法和高级用法，请参阅 [MaaFramework 官方文档 - Pipeline 协议](https://maafw.com/docs/3.1-PipelineProtocol#and)。

下方示例展示了另一个用于识别地区建设二级界面的节点 `InRegionalDevelopmentView2`，它通过 OCR 识别顶部功能名称，来精准确认当前的界面状态：

```json
{
    "InRegionalDevelopmentView2": {
        "desc": "在地区建设二级界面",
        "recognition": "OCR",
        "roi": [
            0,
            0,
            400,
            70
        ],
        "expected": [
            "据点",
            "據點",
            "Outpost",
            "拠点",
            "거점",
            "物资调度",
            "物資調度",
            "Stock Redistribution",
            "商品取引",
            "물자 관리",
            "仓储节点",
            "倉儲節點",
            "Depot Node",
            "保管ボックス",
            "저장고 노드",
            "环境监测",
            "環境監測",
            "Environment Monitoring",
            "環境観測",
            "환경 관측"
        ]
    }
}
```

文字类识别请用 OCR，以配合 i18n；不要用 TemplateMatch 做文字类识别。上面仅为演示，项目中已有更成熟的复用方案。

更推荐直接调用已有的场景跳转节点，完成后通过 JumpBack 返回，再进入下一状态，避免重复造轮子。

```json
{
    "OutpostTradingMain": {
        "desc": "脚本入口",
        "pre_delay": 0,
        "post_delay": 0,
        "rate_limit": 0,
        "next": [
            "OutpostTradingLoop",
            "[JumpBack]SceneEnterMenuRegionalDevelopment"
        ]
    }
}
```

常用可复用入口见下表：

| 节点 | 说明 | 文档 |
| ------------ | -------------------------------------- | ---------------------------------------- |
| 通用按钮 | 白色/黄色确认、取消、关闭、传送等 | [common-buttons.md](./common-buttons.md) |
| SceneManager | 万能跳转：从任意界面自动导航到目标场景 | [scene-manager.md](./scene-manager.md) |

## 5. 调试与测试

在完成一套任务后需要测试。可选工具与流程见 [工具与调试](./tools-and-debug.md)。

用开发工具加载资源，连接模拟器或 PC 端，运行你的节点。

- 每改一次 Pipeline，在工具里**重新加载资源**即可，无需重编译。
- 注意不同帧率（12 fps vs 60 fps）下动画过渡速度不同，可能导致识别时机偏差。

> 如果改了 Go Service，必须先运行 `uv run build-and-install`，重新编译。

当前示例使用 **Maa Pipeline Support**（VS Code 插件）：在控制面板打开管理员模式并连接窗口。

![admin](https://github.com/user-attachments/assets/9d86ae89-0985-4606-bfa6-d4ec96dbee6f)

然后点击 Pipeline 任务上的 Launch，会自动开始执行并解析任务。执行了哪些节点、哪个节点报错，可以通过日志查看。

![launch](https://github.com/user-attachments/assets/6392310c-756c-4c33-b54a-9ab5ff9f4ad2)
![debug panel](https://github.com/user-attachments/assets/653c5314-f6ba-4ffc-91a5-739ab15382dc)

接下来根据反馈调试即可。

## 6. 完善配套文件

Pipeline 跑通后，补齐配套：

### Task 定义

在 `assets/tasks/` 下新建或修改 JSON，定义任务入口节点和选项，以导入前端。例如：

```json
{
    "task": [
        {
            "name": "OutpostTrading",
            "label": "$task.OutpostTrading.label",
            "entry": "OutpostTradingMain",
            "description": "$task.OutpostTrading.description",
            "option": [
                "ValleyIVSell",
                "WulingSell"
            ],
            "group": [
                "regional_development"
            ]
        }
    ]
}
```

### UI 图片资源路径

客户端 UI 可以显示 `assets/resource/` 目录中的图片。`icon` 字段直接填写图片路径；在 `description` 等支持 Markdown 的字段中，可以使用 Markdown 图片语法插入图片。`label` 按纯文本显示，不要在其中写 Markdown，需要配图标时使用 `option` 或 `case` 的 `icon` 字段（`input` 的输入项没有图标字段）：

```json
{
    "icon": "resource/image/UI/Item/item_lbmob_1_lbshamman_1_sp_1_1.png",
    "description": "![](resource/image/UI/Item/item_char_break_stage_3_4.png)"
}
```

图片路径相对于 `assets/` 目录，因此不要包含 `assets/` 前缀，统一从 `resource/` 开始。使用物品或角色的 UI 图标时，从对应 JSON 的顶层键中找到 ID，按下表拼接路径。引用前请确认对应的 PNG 文件已发布。

| 类型 | `icon` 路径 | ID 来源 |
| --- | --- | --- |
| 物品 | `resource/image/UI/Item/<item_id>.png` | `assets/data/IconRecognition/recognition_items.json` |
| 角色 | `resource/image/UI/Character/<char_id>.png` | `assets/data/IconRecognition/recognition_characters.json` |

`label` 可以用 `$iconRecognition.item.name.<item_id>` 引用物品的五语名称，用 `$iconRecognition.character.name.<char_id>` 引用角色的五语名称。例如，显示佩丽卡的名称和头像：

```json
{
    "label": "$iconRecognition.character.name.chr_0004_pelica",
    "icon": "resource/image/UI/Character/chr_0004_pelica.png"
}
```

### i18n 文案

在 `assets/locales/interface/` 中添加任务名称和描述的翻译键。例如：

```json
{
    "task.OutpostTrading.label": "🛒据点交易",
    "task.OutpostTrading.description": "使用货品在各个据点兑换对应调度券\n您可以在任务选项中启用或停用特定地区的销售功能。"
}
```

最后在 `assets/interface.json` 中通过 `import` 引入任务文件，例如：

```json
{
    "import": [
        "tasks/DijiangRewards.json",
        "tasks/DailyRewards.json",
        "tasks/ClaimSimulationRewards.json",
        "tasks/OutpostTrading.json"
    ]
}
```

（实际文件中还会有更多条目，按项目既有顺序追加即可。）

## 7. 验证与提交

### 在 MXU 中验证

启动 `install/mxu.exe`，确认任务在 UI 里正常显示和运行。

### Push 并请求 Review

```bash
git push origin feat/auto-sell-items
```

在 GitHub 把 Draft PR 改为 **Ready for Review**，Base 分支选择 `v2`，再在页面右侧栏的 Notifications（通知）下方找到 **Allow edits and access to secrets by maintainers**（没有 GitHub Actions 工作流时显示为 **Allow edits by maintainers**；中文界面为「允许维护员编辑」），确认它已勾选，等待 maintainer review。

![PR 右侧栏中的 Allow edits and access to secrets by maintainers 复选框](https://github.com/user-attachments/assets/6f6e6ce1-b0b4-4452-bcd8-66a1250409e9)

> 如果你修的 Bug 在最新正式版（Stable）里也存在，需要往 `release/vX.Y` 分支提，详见[发版流程](./release-process.md)。

恭喜您完成了第一个任务！

## 接下来看什么

- 了解可复用节点，避免重复造轮子 → [组件指南](./components-guide.md)
- 掌握开发工具细节 → [工具与调试](./tools-and-debug.md)
- 查阅编码规范完整版 → [编码规范](./coding-standards.md)
- 所有文档索引 → [README.md](./README.md)
- 更具体的 Pipeline 协议说明 → [Pipeline 协议](https://maafw.com/docs/3.1-PipelineProtocol/)

---

## 手动配置指南

<details>

1. 完整克隆项目及子仓库。

2. 下载 [MaaFramework](https://github.com/MaaXYZ/MaaFramework/releases) 并解压内容到 `deps` 文件夹。

3. 下载 MaaDeps pre-built。

    ```bash
    uv run tools/maadeps-download.py
    ```

4. 准备 `cpp-algo` 的构建环境。项目的 `assets/interface.json` 会启动 `go-service` 和 `cpp-algo`；`build-and-install` 默认只构建 `go-service`，因此下面使用 `--cpp-algo` 同时构建这两个 Agent。

    安装 CMake 3.28+、Ninja 和当前平台的 C++ 工具链。Windows 需安装 Visual Studio / Build Tools 的「使用 C++ 的桌面开发」工作负载（含 MSVC 和 Windows SDK），并下载 WebView2 SDK：

    ```bash
    uv run python -m tools.setup.dep_3rdparty --webview2
    ```

    该命令将 SDK 安装到 `agent/cpp-algo/3rdparty/webview2/`。非 Windows 平台无需 WebView2 SDK。

5. 编译并安装 `go-service` 和 `cpp-algo`，同时配置资源路径。

    ```bash
    uv run build-and-install --cpp-algo
    ```

    构建后确认 `install/agent/` 中存在 `go-service` 和 `cpp-algo`（Windows 下带 `.exe` 后缀）。Windows 下该目录还需包含配套的 `WebView2Loader.dll`，构建安装步骤会一并部署。

6. 将步骤 2 中解压的 `deps/bin` 内容复制到 `install/maafw/`。

7. 下载 [MXU](https://github.com/MistEO/MXU/releases) 并解压到 `install/`。

</details>
