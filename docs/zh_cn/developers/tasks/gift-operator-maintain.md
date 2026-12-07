# 开发手册 - 赠送干员礼物维护文档

本文说明 `GiftOperator` 的文件分布与两条执行路线。  
该文档更新于 2026 年 12 月 6 日。

## 文件路径

| 路径 | 作用 |
| ------------------------------------------------------------------- | ----------------------------- |
| `assets/interface.json` | 任务挂载（`dijiang_ship` 组） |
| `assets/tasks/GiftOperator.json` | 任务入口与界面选项 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorMain.json` | 入口、帝江号定位 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorNavigation.json` | 寻路与联络台接触 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorContact.json` | 联络界面选人 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorGiftFlow.json` | 对话中的送礼 / 收礼 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorBagFull.json` | 背包已满处理 |
| `assets/resource/pipeline/GiftOperator/Operator/Operator.json` | 只收礼物模式的干员识别 |
| `assets/resource/pipeline/GiftOperator/GiftOperatorSendALLMain.json` | 批量送礼名单、换人及结束流程 |
| `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSend.json` | 各干员的单人送礼入口 |
| `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSendEnableOverride.json` | 批量送礼预扫描：按头像激活当前列表中的干员节点 |
| `assets/resource/image/GiftOperator/` | Win32 识别图片 |
| `assets/resource_adb/image/GiftOperator/` | ADB 识别图片 |
| `assets/resource_adb/pipeline/GiftOperator/` | ADB Pipeline 镜像 |
| `tools/gift_operator/fill_gift_operator_green_box.py` | 干员头像 green_mask 格式化 |
| `tools/pipeline-generate/GiftOperator/generate.mjs` | 从 zmdmap 数据补齐干员配置并调用头像生成 |
| `tools/gift_operator/build_avatars.py` | 从 CharIcon 原图生成缺失的 PC / ADB 头像模板 |
| `assets/locales/interface/*.json` | 任务、选项与干员名称文案 |

## 新增干员的增量生成

运行 `pnpm generate:GiftOperator`：先通过现有 zmdmap 下载器更新 `tools/zmdmap/data/sell_product.json`，再读取其中的 `operators`，排除男女管理员，为新增干员补齐下表中的配置与模板。`.github/workflows/sync-zmdmap.yml` 的 Pipeline 数据同步任务也执行这一命令。

已有选项、节点、五语文案和模板均保留，只补缺失项；不会改名、重排或删除旧选项。现有配置就是基线，不另存干员 ID 绑定表。若整份基线文件丢失，先从 Git 恢复，再运行生成器。原始头像按需直接下载，不依赖本地图片缓存。

干员名称来自 `sell_product.operators`，模板原图来自 `https://voice.fz.wiki/assets/beyond/dynamicassets/gameplay/ui/sprites/charicon/icon_<charId>.png@raw`。同一张 152×212 PNG 统一用浅灰底合成透明通道、双线性缩放和固定偏移裁剪：PC 比例 0.55、横移 −1 像素、输出 80×72；ADB 比例 0.6875、横移 −1.25 像素、输出 100×90。两端分别从原图生成，信息图标、礼物图标、右上角状态图标及边框使用固定绿色遮罩，无逐干员调参。

下载、解码或源图尺寸校验失败时，生成器报错且不写入配置；需检查上游图片和裁剪参数后再运行。ADB 固定参数已在一张真实 1280×720 截图上验证：12 名完整可见干员全部正确命中，最低分 0.904，未出现错误干员命中。该图不含祀；祀的 ADB 正例及完整交互流程仍待实机验证。下表中的 `<Name>` 与现有选项命名一致，新干员默认由上游英文名派生。

| # | 路径 | 说明 |
| --- | -------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| 1 | `assets/resource/image/GiftOperator/Operators/<Name>.png` | PC 干员头像模板，生成时已包含 green_mask |
| 2 | `assets/resource_adb/image/GiftOperator/Operators/<Name>.png` | ADB 干员头像模板，生成时已包含 green_mask |
| 3 | `assets/tasks/GiftOperator.json` → `SelectOperator` | 新增 case，在 UI 提供可选干员，并为「指定干员」路线提供头像模板与名称白名单 |
| 4 | `assets/resource/pipeline/GiftOperator/Operator/Operator.json` | 「只收礼物」模式下各干员的头像二次匹配与名称 OCR 白名单 |
| 5 | `assets/resource/pipeline/GiftOperator/GiftOperatorContact.json` → `GiftOperatorSelectGiftOp.next` | 在「只收礼物」选人节点的 `next` 数组追加 `GiftOperatorSelect_<Name>`，否则该干员节点不会被触发 |
| 6 | `assets/locales/interface/*.json` → `operator.<Name>` | 各语言干员显示名称 |
| 7 | `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSend.json` | 补齐单人送礼节点 |
| 8 | `assets/resource/pipeline/GiftOperator/GiftOperatorSendALLMain.json` → `GiftOperatorSendAllMain.next` | 在批量名单的 `next` 数组插入 `GiftOperatorSendSelect_<Name>`，并在激活与计数清理节点列表插入 `GiftOperatorSendEnable_<Name>`，否则该干员不会被批量送礼 |
| 9 | `assets/resource/pipeline/GiftOperator/Operator/GiftOperatorSendEnableOverride.json` | 新增该干员的激活节点 `GiftOperatorSendEnable_<Name>` 与搜索节点 `GiftOperatorSendSearch_<Name>` 定义；搜索节点命中头像后启用对应的 `GiftOperatorSendSelect_<Name>` |

### 增量补齐全部干员送礼名单

`pnpm generate:GiftOperator` 沿用匹配到的任务选项中的头像路径与名称白名单，在 `GiftOperatorSend.json` 中补齐缺失的 `GiftOperatorSendSelect_<Name>` 节点，并在 `GiftOperatorSendALLMain.json` 的 `GiftOperatorSendAllMain.next` 首位逐个插入缺失的节点引用。同时在 `GiftOperatorSendEnableOverride.json` 补齐对应的 `GiftOperatorSendEnable_<Name>` / `GiftOperatorSendSearch_<Name>` 节点，并把激活引用插入 `GiftOperatorSendALLEnableOperatorNodesMain.next` 与 `GiftOperatorSendALLClearEnableHitCount` 的节点列表。

已有干员节点、名单引用的相对顺序和 `focus` 均保留；新增送礼节点使用任务选项的 `label` 作为 `Node.Action.Starting` 提示，显示干员名称。补齐引用时读取现有 `next`，将新引用放在首位后写回整个数组，因此该数组内部的注释不会保留。`GiftOperatorSendAllMain` 和 `GiftOperatorSendFinished` 作为人工维护的基线保留，缺失时需先从 Git 恢复。新增单人节点进入 `GiftOperatorSendALLSelectNext`，由当前流程决定重新打开联络界面或进入单人入口。生成器按选项名排除 `Any` 和 `ALL`，再将名称白名单与数据中的干员名称作字符串精确比较。`TrustNotFull` 和 `AllTrustNotFull` 使用 `GiftOperatorName.expected: [".*"]` 占位；生成器按普通字符串比较该值，因此不会命中实际干员名称。运行批量送礼时，由名单节点覆写目标名称。

### 批量送礼的续行

「全部干员」与「全部信赖未满干员」在任务入口启用 `GiftOperatorSendAllMain` 与 `GiftOperatorSendALLEnableOperatorNodesMain`。打开联络界面后先做一轮预扫描：`GiftOperatorSendEnable_<Name>` 依次对当前画面识别该干员的头像，命中则由 `GiftOperatorSendSearch_<Name>` 启用对应的 `GiftOperatorSendSelect_<Name>` 节点，未命中则跳过。激活节点与搜索节点都是 `max_hit: 1`，未命中的节点在同一轮内不会重复识别。

每轮预扫描先由 `GiftOperatorSendALLEnableOperatorEndReached` 判底（`ListCompleteRecognition`）。已到底则进入名单；未到底则由 `GiftOperatorSendALLEnableOperatorScrollEnd` 向下滑动一屏，等列表静止后由 `GiftOperatorSendALLClearEnableHitCount` 清空激活节点计数，回到扫描继续判底，最多滑动 10 次。预扫描结束后由名单按顺序调用已启用的 `GiftOperatorSendSelect_<Name>`，其余干员保持禁用，其它模式跳过默认禁用的这两个批次节点。后者每次打开联络界面后应用信赖筛选。

名单节点先设置目标头像与名称，再进入单人流程。名单用单人节点的 `max_hit: 1` 记录进度，单人入口不清空这些计数，名单耗尽后进入 `GiftOperatorSendFinished`。

找不到目标时，`GiftOperatorSendALLSearchFail` 通过 `allow_next: true` 将下一名单人节点的后继设为 `GiftOperatorClickContact`。随后关闭联络界面，确认已回到大世界，清空联络入口和下滑计数，再切换名单中的下一名干员并重新打开界面。

正常离开对话后，先确认回到大世界，再由 `GiftOperatorSendALLSuccess` 将后继恢复为 `GiftOperatorEntry` 并切换下一名；滑满 10 次仍未判到底时也走同一兜底，避免预扫描卡死。

## 路线一：默认（送礼 + 收礼）

对应选项「只收礼物」关闭。可配置赠送对象与赠送数量。

1. 任务开始前存放背包，再进入帝江号舰桥大世界。
2. 寻路至干员联络台并打开联络界面。
3. 选人（点击后须经[选中态校验](#选中态校验)确认，实现见 `GiftOperatorContact.json`）：
    - **任意**：切换为信赖度升序，连选三名干员（含满信赖）；每点一人校验序号 1 → 2 → 3，三人齐备后才确认呼唤。
    - **指定干员**：在列表中用头像模板匹配目标干员，命中后同样校验选中态再呼唤。
4. 确认呼唤；若干员未到位，按[预设朝向逐步挪动兜底](#召唤干员后找不到对话按钮怎么办)（实现见 `GiftOperatorNavigation.json`）。
5. 等待干员出现，进入对话。
6. 对话中按优先级处理：
    - 能赠送 → 选礼物（选中后校验高亮颜色，见[选中态校验](#选中态校验)，实现见 `GiftOperatorGiftFlow.json`）、确认赠送、跳过对话、离开。满信赖仍可赠送。
    - 能收礼 → 领取礼物、跳过对话、离开。
7. 赠送件数由「赠送数量」选项控制：`GiftOperatorClickGift` 按该值重复点击礼物格后一次确认赠送，默认 1 件。

## 路线二：只收礼物

对应选项「只收礼物」开启。不再主动送礼，只领取干员送来的礼物。

1. 同样先存放背包，再寻路至干员联络台。
2. 在联络列表中[识别带礼物图标的干员](#收礼模式如何正确选中目标干员)（实现见 `GiftOperatorContact.json` 与 `Operator/Operator.json`），而非按信赖排序或指定干员选人。
3. 确认呼唤，进入对话，优先点击「收下礼物」。
4. 领取后：
    - **接受全部礼物**关闭 → 跳过对话后离开，任务结束。
    - **接受全部礼物**开启 → 回到任务开头，继续找下一名有礼物的干员；直到联络界面无可选干员才离开。
5. 若背包已满，提示后结束任务。

## 特殊处理

### 选中态校验

本任务里「点一下」不等于「选中了」，联络台选干员用**三层串联**判断避免空点或点偏；送礼界面选礼物目前只保留第一层（见下）：

```text
选中高亮颜色 → 高亮区域内的文字底色 → OCR 读取关键文字
```

#### 联络台选干员

实现位于 `GiftOperatorContact.json`。每次点击列表行后，用 `And` 同时满足：

1. **标签高亮颜色**：识别该行选中态的 HSV 色块（黄色标签底）。
2. **序号文字底色**：以上一步命中区域为锚，再识别序号数字所在的文字底色。
3. **序号 OCR**：在文字区域内读取 `1` / `2` / `3`，与当前应选的第几人对应。

「任意」路线据此逐步确认第一、二、三名干员均已入列；「指定干员」与收礼路线在点中目标后，校验序号 `1` 无误再点确认呼唤。

#### 送礼界面选礼物

实现位于 `GiftOperatorGiftFlow.json`，与选干员不同，数量 OCR 放在点击前：

1. 先用颜色匹配加数量 OCR（`[1-9]\d*`）在底部礼物栏定位可点击项，并点击该数量位置。
2. 点击后只校验礼物格的选中高亮颜色（`GiftOperatorGiftSelectedLabelColor`）。
3. 文字颜色与 OCR（`\d+`）两层在 `GiftOperatorGiftSelected` 中已注释停用，高亮命中即继续点「确认赠送」。

维护时若选中态识别漂移，优先检查这三层的颜色阈值与 OCR 区域偏移，干员与礼物两处应对照排查。

### 收礼模式：如何正确选中目标干员

收礼不能靠干员名字 OCR 直接点列表，而是**先找礼物、再认头像、最后校验名字**，逻辑分布在 `GiftOperatorContact.json` 与 `Operator/Operator.json`。

1. **第一步：定位「有礼物的行」**  
   在联络列表区域用 `Gift.png` 模板匹配礼物图标（`green_mask`）。命中后向右偏移 40 px 点击，选中该行干员。

2. **第二步：确认是哪位干员**  
   以礼物图标命中位置为锚点，在相邻区域二次匹配该干员头像（`Operators/<Name>.png`，同样 `green_mask`）。  
   匹配成功后，临时把后续对话阶段使用的干员名称 OCR 白名单改成这名干员的多语言名字。  
   这一步写在 `Operator/Operator.json`，每名干员各一条；新增干员时必须同步维护。

    > **举例**：联络列表里礼物行旁二次匹配到 `Operators/Gilberta.png`，白名单即收窄为「洁尔佩塔 / Gilberta / …」仅这名干员。呼唤后在大世界等待对话时，须同时看到对话图标且名称 OCR 命中该白名单才会点击；场上出现佩丽卡、伊冯等其他干员时，名称对不上，**不会误点**。

3. **第三步：确认选中态**  
   复用上方[选中态校验](#选中态校验)逻辑，确认列表行高亮且序号为 `1`，再点击黄色确认按钮呼唤。

4. **第四步：对话阶段二次校验**  
   干员到场后，同时识别「对话图标」和「干员名称 OCR」，两者都命中才发起交互。  
   这样即使列表里点中了礼物行，也能在对话前再挡一次「叫错人」的情况。

生成的头像模板已经包含绿色遮罩，无需再运行 `fill_gift_operator_green_box.py`。手动截取的模板仍使用该脚本处理（绿色描边 + 右上角遮罩）；Win32 与 ADB 各有一套图片，需分别处理。

ADB 的指定干员节点 `GiftOperatorSelectSpecifiedOp` 与收礼节点 `GiftOperatorSelectGiftOp` 均使用 `[520, 130, 690, 390]` 搜索列表，覆盖首排与左右边缘；头像仍用固定生成参数，无需因 ROI 扩大而重新裁剪模板。

当前屏找不到目标干员时，列表最多滑动 4 次，每次滑动返回联络界面识别后再次查找；仍找不到则落入「无可选干员」，在开启「接受全部礼物」时可作为整轮结束条件。

### 召唤干员后：找不到对话按钮怎么办

呼唤确认后，任务会先等干员出现并尝试点击对话入口。若此时画面上还看不到可交互的对话按钮，不会一直傻等，而是进入**站位修正兜底**，逻辑在 `GiftOperatorNavigation.json`。

兜底由 `GiftOperatorMoveAhead` 驱动：先用 `MapLocateAssertLocation` 确认角色仍在联络台附近，再按固定顺序转向，各朝向的次数是对应节点的 `max_hit`（任务开头会清零计数，避免上轮残留）：

| 次序 | 节点 | 朝向 | 次数 |
| ---- | ----------------------------- | ------------------ | ---- |
| 1 | `GiftOperatorTurnEast` | 正东（90°） | 2 |
| 2 | `GiftOperatorTurnNorthwest` | 西北（315°） | 1 |
| 3 | `GiftOperatorTurnNorthByWest` | 北偏西 15°（345°） | 1 |
| 4 | `GiftOperatorTurnWest` | 正西（270°） | 2 |
| 5 | `GiftOperatorTurnSoutheast` | 东南（135°） | 2 |

每次转向是一个 `HEADING` 路径点：转到指定朝向后按一下 `W`，角色也会朝该方向挪一小步，8 步走下来是从联络台出发绕的一小圈。每挪一步都回到呼唤后的判断（`[JumpBack]`），重新寻找对话按钮，找到就进入对话、不再转向。

`GiftOperatorMoveAhead` 的 `max_hit` 也设为 8，与上表次数之和相等：转向用完后它自己也不再命中，流程才会落到失败分支。文件里还留着定点移动节点 `GiftOperatorMoveLocation{1,2,3}Move`，但它们不在任何 `next` 里，当前不会执行。

若 8 步都走完仍找不到，或角色已不在联络台附近，流程落入 `GiftOperatorMoveFail`：任务报错结束并提示「寻路或寻找干员失败」，同时保留截图供排查。常见原因是干员刷在了这几步覆盖的范围外，或呼唤后站位与模板 ROI 偏差过大。

另外两处同类重试，用于应对干员走过来导致点击偏移：

- 找到对话按钮但点完没进对话 → 先后退一步（只退一次），再重新识别并点击对话按钮。
- 进了对话但右侧动作按钮还没出来 → 跳过按钮的 `next` 含自身，会重复点击，直到赠送 / 收礼按钮出现；「只收礼物」开启时 `next` 不含自身，只点一次。

### 默认模式选人的差异（对比收礼）

「任意」路线不靠头像，而是：切信赖度升序 → 从上到下找**未被选中**的行，连点三名。  
「指定干员」路线与收礼第二步类似，直接在列表里用头像模板匹配，但不需要先找礼物图标。
