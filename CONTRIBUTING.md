# 为 MaaEnd 做贡献

[English](./CONTRIBUTING.en.md)

本文写给准备开 issue、发起讨论或提交 PR 的人，开发相关的技术细节请看 [开发者文档](./docs/zh_cn/developers/README.md)。

MaaEnd 本身就有大量 AI 参与开发，我们欢迎 AI。但每一个 issue 和 PR 都由人来阅读和审查，带着自己都没把握的东西过来，等于把验证的负担全推给维护者。下面的规则针对的是人，而不是工具。

## 你必须理解你的代码

用 AI 写代码没问题，但如果不借助 AI 你就讲不清改动做了什么、和整个系统如何交互，那就不要提交。具体来说：

- **完全理解**：能独立调试，不借助 AI 也能向 reviewer 解释任何一处改动。
- **负责维护**：游戏更新经常会改动界面和流程，功能需要跟着调整，不理解代码就没法维护。
- **尊重维护者的时间**：提交前确认改动确实有必要，并且符合项目架构。

## 提交 PR

- 先搜一下现有的 issue 和 PR，确认没有人在做同样的事。新功能先开 issue 或到交流群讨论，确认方向后再动手。
- 通读 [编码规范](./docs/zh_cn/developers/coding-standards.md)。
- 创建 PR 后，在页面右侧栏的 Notifications（通知）下方找到 **Allow edits and access to secrets by maintainers**（没有 GitHub Actions 工作流时显示为 **Allow edits by maintainers**；中文界面为「允许维护员编辑」），确认它已勾选，方便维护者直接修小问题。

    ![PR 右侧栏中的 Allow edits and access to secrets by maintainers 复选框](https://github.com/user-attachments/assets/6f6e6ce1-b0b4-4452-bcd8-66a1250409e9)

- 保持简单：一个能解决 90% 问题的简单方案，往往比解决 100% 问题的复杂方案更好。

我们喜欢的 PR：

- 修正或补充文档，例如修正过时的说明、给组件补充用法示例
- 修复 Bug，例如修复某个节点在特定界面下识别失败
- 小幅增强，让现有任务适用于更多场景，例如支持更多平台或控制器
- 小功能，例如给现有任务增加一个选项
- 用 Pipeline 写流程，例如界面跳转、点击操作；Custom 只处理复杂识别和算法

我们不喜欢的 PR：

- 复杂度超过收益的改动，例如为一个小功能改动大量现有代码、大规模重构
- 没有验证过的 Pipeline 改动，例如没有在 [MaaDebugger](https://github.com/MaaXYZ/MaaDebugger) 或 [Maa Pipeline Support](https://github.com/neko-para/maa-support-extension) 里逐个节点调试过，只在 MXU 里盲跑过
- 用 Custom 写流程，例如在 Go 里写大量界面跳转、点击操作
- 作者自己不理解的改动，例如直接提交 AI 生成、自己讲不清楚的代码

## AI 使用规范

- 可以用 AI 学习代码库、按你自己的设计写代码、处理格式化等机械性任务、为你已经理解的模块起草文档。
- PR 描述可以用 AI 起草，但你必须核对其技术上是否准确，并删减到简洁。
- issue 和讨论里 AI 生成的内容，提交前必须经过你的审查和删减。
- **对 review 意见和维护者提问的回复，必须由你自己来写。** 用 AI 润色语法可以，但实质内容必须是你自己的。
- **不接受无人把关、由 AI 自动提交的 PR 和评论。**
