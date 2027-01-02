---
name: item-transfer
description: 为 MaaEnd 库存转移（ItemTransfer）新增可搬运物品，或重新生成该任务的去程和返程物品选项。仅用于物品清单，不用于修改搬运流程或维护其他任务。
---

# ItemTransfer 物品选项

去程 `WhatToTransfer.cases` 和返程 `ReturnWhatToTransfer.cases` 是同一个生成器的产物，不手改。

1. 在 `assets/data/IconRecognition/recognition_items.json` 核对目标 `item_id` 和所属仓库分类；核对相应的 `$iconRecognition.item.name.<item_id>` 文案。分类、矿物白名单、排序和 i18n 以[生成器说明](../../../tools/icon_recognition/item_transfer/README.md)为准。
2. 缺识别资源或文案时，按 [IconRecognition 工具说明](../../../tools/icon_recognition/README.md)维护上游数据和资源。不要编造 ID、按旧数字 class ID 填字段，或用旧 OCR/NND case 绕过当前识别流程。
3. 按生成器说明运行 `python tools/icon_recognition/item_transfer/generate.py` 及其测试。审查 `assets/tasks/ItemTransfer.json` 中去程和返程的目标条目、类别模板、实际 `item_ids` 和对应方向的查找节点；保留无关选项。生成器通过不代表实机搬运已验证。

现行识别与旧兼容代码的边界见 [Go 组件说明](../../../agent/go-service/itemtransfer/README.md)。
