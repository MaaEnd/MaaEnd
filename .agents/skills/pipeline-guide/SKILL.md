---
name: pipeline-guide
description: MaaEnd Pipeline JSON 编写指南。基于 MaaFramework Pipeline 协议，提供节点命名、识别算法、动作类型、流程控制、可复用节点等编码规范与模式参考。在编写、修改或审查 Pipeline JSON、设计节点流程、使用 TemplateMatch/OCR/Custom 识别或 Click/Swipe 动作时使用。
---

# MaaEnd Pipeline 编写指南

协议字段和默认值查 [field-reference.md](field-reference.md) 或 [PipelineProtocol](https://github.com/MaaXYZ/MaaFramework/blob/main/docs/en_us/3.1-PipelineProtocol.md)。本文只写 MaaEnd 自己的约定，完整理由见 `docs/zh_cn/developers/coding-standards.md`。

## 流程

- 每次点击都基于识别结果，点击后用识别确认画面变了，不假设操作后的状态。
- `next` 覆盖这一步有证据的正常去向和可处理的阻塞画面（弹窗、加载），力争一次截图命中；不预加不相关的全局兜底。
- 不用 `pre_delay` / `post_delay` / `timeout` 换稳定，不靠重复点击、重试或 `max_hit` 掩盖识别问题。
- 不需要等待的节点显式写 `rate_limit` / `pre_delay` / `post_delay` 为 0：协议默认 `rate_limit=1000ms`、`pre_delay/post_delay=200ms`。`tools/add_node_defaults.py` 会为 Common 节点补齐这些字段。

## wait_freezes

只在画面不稳定会导致识别错误时用：

- `pre_wait_freezes` 显式写 `target`。默认的 `reco.box` 已识别过，对它比对等于 `pre_delay`；`inverse` 或 `DirectHit` 节点的 `reco.box` 为空，不写 `target` 会被静默跳过。
- `post_wait_freezes` 只用在无法识别动作已生效、后续识别又要求画面稳定的场景，典型是 `Swipe` / `Scroll` 后接列表识别。`DoNothing` 节点不加。

## 命名与格式

- 节点名用 PascalCase，以任务名或模块名为前缀。内部节点以 `__` 开头。
- 坐标、ROI、图片以 1280×720 为基准；模板从无损原图裁剪。
- 颜色匹配用 HSV（`method: 40`）或灰度（`method: 6`），不直接卡 RGB。

## OCR

- `expected` 写完整文本。同一个数组里并列写会出现的各语言文本：简中必写，其它语言拿不到界面时不要自己翻译。
- 英文写成 `(?i)` 开头、空格换成 `\\s*` 的宽松正则，标点处理见 coding-standards 的「英文写成忽略大小写的宽松正则」。
- 只有完整文本识别不稳定时才截断，并在数组上方注释保留原文：

```jsonc
// OCR 引擎对 "稳定生产 100%" 中的百分号识别不稳定，截断匹配
"expected": [
    // "稳定生产 100%"
    "稳定生产"
]
```

- 其它语言文本更长时用 `roi_offset` 放宽范围，第三项是宽度增量，不是右边界。

## 先复用

写新节点前先查 `components-guide.md`。本节提到的文档都在 `docs/zh_cn/developers/`。

- **通用按钮**（`Common/Button/`）：`WhiteConfirmButtonType1/2`、`YellowConfirmButtonType1/2`、`CancelButton`、`CloseButtonType2`（兼容 ESC 菜单，优先于 `Type1`）、`TeleportButton`、`QuickTeleportButton`、`CloseRewardsButton`。见 `common-buttons.md`。
- **SceneManager**：从任意界面跳到目标场景，如 `SceneAnyEnterWorld`、`SceneEnterMapAny`、`SceneDialogConfirm`、`SceneWaitLoadingExit`。只引用 `Interface/` 下的接口节点，不引用 `__ScenePrivate*`。见 `scene-manager.md`。
- **Custom**：`SubTask`、`ClearHitCount`、`ExpressionRecognition` 等，见 `custom.md`。

任务入口的常见写法：

```jsonc
{
    "MyTaskEntry": {
        "next": [
            "MyTaskMainStep",
            "[JumpBack]SceneDialogConfirm",
            "[JumpBack]SceneWaitLoadingExit",
            "[JumpBack]SceneAnyEnterWorld",
        ],
    },
}
```

新增任务还要同步 `assets/tasks/`、`assets/interface.json`、`assets/locales/interface/*.json`，识别节点补 `tests/**` 用例（见 `node-testing.md`）。
