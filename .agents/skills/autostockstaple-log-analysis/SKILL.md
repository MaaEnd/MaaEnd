---
name: autostockstaple-log-analysis
description: 仅分析 `AutoStockStapleMain` 的 MaaEnd 日志。用于还原该任务实际购买了什么、购买所对应的证据、逐步剩余账单（券/账单）数值时间线，以及在 pipeline 或 go-service 中应当加日志/埋点的位置。适用于用户询问 `AutoStockStapleMain`、`AutoStockStaple`、武陵/四号谷地的稳定需求物资购买，或该任务内账单数值变化原因等场景。
---

# AutoStockStapleMain 日志分析

只用于 `AutoStockStapleMain`。`AutoStockpileMain`（go-service 里 autostockpile 的礼包/套装选择）是另一套任务，相邻出现时分开写，不并进购买列表。回答用户问的内容；完整还原时可参考文末模板。

## 证据来源

- `maafw.log` 和匹配的 `maafw.bak.*.log`：节点识别、点击和 OCR，是购买判定的依据。
- `go-service.log`：`AttachToExpectedRegexAction` 记录各分组 `AutoStockInStapleItemName{Group}` 挂载的商品白名单，以及运行时 override。
- `mxu-tauri.log`、`mxu-web-YYYY-MM-DD.log`：需要确认任务提交和运行时配置时再看。
- Pipeline：`assets/resource/pipeline/AutoStockStaple/`（`ValleyIV.json`、`Wuling.json`、`General/`）。

先用 `AutoStockStapleMain`、`Tasker.Task.Starting` / `Succeeded` 锁定 `task_id`，只跟这一次运行。任务可能跨轮转文件，跟着含该 `task_id` 的文件走，不按文件名时间戳切换。

## 节点语义

| 节点 | 含义 |
| --- | --- |
| `AutoStockInStapleValleyIV` / `AutoStockInStapleWuling` | 场景内搜索循环，分出买入、无法继续买、售罄、滑动几条路 |
| `AutoStockBuyItem{ValleyIV\|Wuling}Task{Group}` | 识别到候选商品并点击，进入数量判定。**不等于已购买** |
| `AutoStockStapleQuantityControl<Item>` | 候选商品已对上具体物品规则 |
| `AutoStockStapleQuantityControl<Item>Buy` / `Exclude` | 数量阈值判定：买 / 不需要买 |
| `AutoStockStapleQuantityControlAction` / `ConfirmBuy` | 实际购买与确认 |
| `AutoStockTargetCanNotBuyValleyIV` / `Wuling` | 账单低于阈值，停止购买 |
| `AutoStockCurrentStockBill` / `CurrentStockBillText` | 当前可见剩余账单 OCR |

`{Group}` 为 `Daily` / `Industrial` / `Cultural` / `EngravingPermit` / `ArtificingCatalyst`。`BuyItem...Task` 的点击 `box` 与附近 `AutoStockInStapleItemName{Group}` 的 OCR 框对应，才能确定候选商品名。

## 判定购买

- 只有 `...<Item>Buy` 命中并走到 `QuantityControlAction` / `ConfirmBuy` 成功，才算实际购买。
- `...<Item>Exclude` 命中：识别到但不需要买，写进「识别到但未购买」。
- 看到某节点 `Node.Recognition.Starting` 或一次 `Recognition.Failed`，不代表没买，要看到同一 `task_id` 后续的 `Action.Succeeded` / `Failed`、分支切换或任务结束。搜索结果被截断时缩小到命中的文件再查，查全之前不下「没有购买」的结论。

## 账单

- `CurrentStockBillText` 是识别时屏幕上的剩余账单。购买前最近一次读数视为购买前账单，购买后的下一次读数视为购买后账单；最后一次购买后没有读数时写明无法得到。
- 购买前两次相同读数是同一状态。
- `ValleyIV` 与 `Wuling` 的账单券种不同。场景切换附近的大额跳变按口径切换解释，不归到某一次购买，跨场景不做加减推导。

## 加日志的位置

用户问到时：

- 候选商品：`AutoStockBuyItem...Task` 识别成功处，记录区域、商品名、商品框、当前账单。
- 是否购买：`...<Item>Buy` / `Exclude`，记录持有数量、阈值和分支；实际完成以 `ConfirmBuy` 之后为准。
- 停止原因：`AutoStockTargetCanNotBuy*`，记录账单、阈值表达式。单靠它推不出买了什么。
- 购买后账单：确认节点之后再识别一次 `AutoStockCurrentStockBill`。

## 输出模板

````markdown
## AutoStockStapleMain 概要

- task_id: `...`
- 起止时间: `...`
- 结果: 成功 / 失败

## 实际购买顺序

1. `时间` - `区域` - `商品名`

## 识别到但未购买（如有）

- `时间` - `区域` - `商品名` - `原因：Exclude / Buy 未通过`

## 账单时间线

| 时间 | 场景 | 商品 | 购买前可见账单 | 购买后下一次可见账单 |
| --- | --- | --- | --- | --- |

## 关键依据

- `maafw*.log`: ...
````
