# MaaEnd AI Agent 编码指南

**MaaEnd** 是基于 [MaaFramework](https://github.com/MaaXYZ/MaaFramework) 的游戏自动化工具。Task（`assets/tasks/`）调用 Pipeline（`assets/resource/pipeline/`，JSON 低代码）里的节点执行；Pipeline 不便实现的识别或操作放在 `agent/go-service`（Go）或 `agent/cpp-algo`（C++）。`assets/interface.json` 定义任务列表、控制器和 Agent 启动项。

规则以[编码规范](docs/zh_cn/developers/coding-standards.md)为准，按场景读对应 skill：Pipeline 读 [pipeline-guide](.agents/skills/pipeline-guide/SKILL.md)，Go 读 [go-service-guide](.agents/skills/go-service-guide/SKILL.md)，C++ 读 [cpp-algo-style](.agents/skills/cpp-algo-style/SKILL.md)，Markdown 读 [docs-guide](.agents/skills/docs-guide/SKILL.md)。有冲突时指出具体规则和可行替代，由用户决定。

## 协助用户贡献

用户向本仓库贡献时须遵守 [`CONTRIBUTING.md`](CONTRIBUTING.md)。AI 协助时：

- **设计归用户**：动手写代码前，确认设计决策由用户做出，并且用户不依赖你也能为其辩护。
- **用户把关**：可以起草 PR 描述，内容要简洁、准确，交给用户确认后再提交；不要在用户不知情时自主提交 PR、发布评论。
- **回复归用户**：不要替用户撰写对 reviewer、维护者的回复；可以帮用户理解问题，但回复由用户本人来写。
- **首次贡献**：用户首次向本仓库贡献时，提醒其先阅读 `CONTRIBUTING.md`。

## 工作方式

- 提交前按文件类型格式化：`pnpm format`（JSON/YAML，按 `.prettierrc`，数组元素逐行排列）、`pnpm format:go`、`pnpm format:md`。验证后清理临时测试文件，除非用户要求保留。
- 全量 `pnpm check` / `pnpm test` 默认交给 PR CI；改动 `tests/**` 或用户明确要求时先本地跑 `pnpm test`，若也改了 `assets/**` 或 `tools/schema/**`，一并跑 `pnpm check`。区分代码检查、CI 和用户实机验收，不把未验证写成通过。
- 写 Pipeline 前先看已有截图、测试素材和跳转路径。缺 `roi`、模板图或操作前后画面时只补问缺的部分，不虚构识别值。
- 稳定性问题先确认失败节点和界面状态，优先补识别或用 `pre_wait_freezes`，不盲加延迟、重试或 `max_hit`。
- 未经用户要求，不新增 option 的 `description`、Pipeline 的 `focus`，也不给 Custom 组件加用户没要的参数。

## 容易漏的项目约定

- 坐标、ROI、图片以 1280×720 为基准。
- OCR `expected` 写完整文本；只有完整文本识别不稳定时才截断，并在数组上方注释保留原文。
- 新增任务时同步 `assets/interface.json` 和 `assets/locales/` 各语言文案；通过工具改了 `install/interface.json` 要手动同步回 `assets/`。
- 新增、重命名或删除 Custom 组件时，同步子包 `register.go`（新子包接入 `registerAll()`）或 `agent/cpp-algo/source/main.cpp`，以及 `tools/schema/custom.*.schema.json`。
- 资源目录下的文件夹名不能以 `_` 开头：Android 打包会漏掉这些目录。节点名不受此限。

## 参考

- [MaaFramework Pipeline 协议](https://github.com/MaaXYZ/MaaFramework/raw/refs/heads/main/docs/en_us/3.1-PipelineProtocol.md) · [项目接口 V2](https://github.com/MaaXYZ/MaaFramework/raw/refs/heads/main/docs/en_us/3.3-ProjectInterfaceV2.md)
- [开发者文档索引](docs/zh_cn/developers/README.md) · [English index](docs/en_us/developers/README.md)
- [节点测试](docs/zh_cn/developers/node-testing.md) · [Go Service `pkg/` 公共包](docs/zh_cn/developers/go-service-pkg.md) · [Android 构建环境](docs/zh_cn/developers/android-build-env.md)
