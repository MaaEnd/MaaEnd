# 开发手册 - AutoDelivery 送货组件

AutoDelivery 是任务无关的自动送货组件。调用方只需进入公共节点 `AutoDelivery`；组件会先确保任务界面已选中送货任务详情，再自行判断当前需要取货还是送货，并完成对应流程。

## 调用方式

### 前置条件与入口

调用方无需自行打开送货任务详情。组件会先确认任务界面是否已选中“送货任务”详情并等待详情页加载完成；未选中时通过 `SceneEnterMenuMission` 进入任务界面，在任务列表中滑动查找并选中送货任务，列表滑到底仍未找到时失败。

```json
{
    "MyTaskOpenCurrentJobDetail": {
        "next": [
            "AutoDelivery"
        ]
    }
}
```

`AutoDelivery` 是唯一公共执行入口。其余 `AutoDelivery...` 节点属于组件实现或配置契约，不应作为独立步骤写入调用方的 `next`。

### 默认流程

```text
任意界面
  -> AutoDelivery
       -> 已取货：识别终点 -> 返回大世界 -> 前往终点 -> 提交货物
       -> 未取货：识别仓储 -> 快速传送 -> 返回大世界
            -> 前往仓储 -> 取货 -> 重新打开送货任务详情
            -> 识别终点 -> 返回大世界 -> 前往终点 -> 提交货物
```

组件按任务详情中的区域和任务条件自行判断阶段。进入组件时以及取货后需要重新打开任务详情时，组件会通过 `SubTask` 依次执行 `SceneEnterMenuMission` 和送货任务选择流程（已选中送货任务详情时直接继续）；只有同时确认任务界面与右侧“送货任务”详情后，才会继续识别仓储或目的地。调用方无需为详情切换配置额外入口或 anchor。

页面信息无法识别、路线无法解析或操作失败时，组件不转发额外的 `on_error`，而是按 Pipeline 默认行为结束任务。调用方若需要在某个正常阶段返回自身流程，应使用下节的 anchor，不要直接引用内部节点。

## 阶段出口 anchor

四个阶段出口均采用“anchor 优先、默认节点兜底”的形式。未设置时继续默认流程；调用方只在需要截断流程或在提交后继续自身任务时配置：

| anchor | 触发位置 | 未设置时的默认行为 | 典型用途 |
| --- | --- | --- | --- |
| `AutoDeliveryAfterRecognizeDestination` | 已识别到送货终点后 | 返回大世界并前往终点 | 已取货时禁止仅传送、仅走到仓储等模式继续移动 |
| `AutoDeliveryAfterQuickTeleport` | 快速传送到仓储附近后 | 前往仓储 | 仅快速传送 |
| `AutoDeliveryAfterNavigateDepot` | 到达仓储后 | 取货 | 仅走到仓储节点 |
| `AutoDeliveryAfterSubmitGoods` | 关闭送货奖励界面后 | 正常结束组件 | 返回调用方主循环或完成节点 |

完整送货通常只需配置提交后的出口：

```json
{
    "MyTaskFullDelivery": {
        "recognition": "DirectHit",
        "action": "DoNothing",
        "anchor": {
            "AutoDeliveryAfterSubmitGoods": "MyTaskDeliveryDone"
        },
        "next": [
            "MyTaskOpenCurrentJobDetail"
        ]
    }
}
```

## 滑索配置

仓储和终点导航默认都以 `zip: false` 运行。需要允许滑索时，通过任务选项覆写两个固定导航节点的 `attach.zip`，不修改 `AutoDelivery.next`：

```json
{
    "pipeline_override": {
        "AutoDeliveryNavigateDepot": {
            "attach": {
                "zip": true
            }
        },
        "AutoDeliveryNavigateDestination": {
            "attach": {
                "zip": true
            }
        }
    }
}
```

Go 侧的 `AutoDeliveryResolveDepotAction` / `AutoDeliveryResolveDestinationAction` 分别读取这两个节点的 `attach.zip`，据此选择普通或允许滑索的生成路线节点。`AutoDeliveryNavigateDepot` 与 `AutoDeliveryNavigateDestination` 不是执行入口，但节点名属于任务选项使用的配置契约。允许滑索只表示 MapNavigator 可以在合适时选择滑索，不保证实际路线一定使用。

## 组件维护

本节面向 AutoDelivery 数据和实现维护者，普通调用方无需依赖其中的文件、路线字段或识别细节。

### 数据位置

| 路径 | 内容 |
| --- | --- |
| `tools/zmdmap/data/delivery_destinations.json` | zmdmap 数据 CI 自动生成并发布的仓储、终点、五语言文本、坐标和归属关系 |
| `tools/pipeline-generate/AutoDelivery/routes.json` | 自动路线无法适用时的仓储、终点和站位修正路线覆盖 |
| `assets/resource/pipeline/AutoDelivery/Routes/{RouteFileId}.json` | 由上述数据按仓储节点分组生成、可独立试跑的仓储与终点寻路节点 |
| `assets/data/AutoDelivery/catalog.json` | 运行时 OCR 匹配目录，仅保留文本、归属关系和生成节点名 |
| `assets/resource/pipeline/AutoDelivery/Common.json` | 公共入口和任务详情识别 |
| `assets/resource/pipeline/AutoDelivery/Pickup.json` | 快速传送、仓储导航和取货 |
| `assets/resource/pipeline/AutoDelivery/Delivery.json` | 识别终点、返回大世界、终点导航和提交货物 |
| `agent/go-service/autodelivery/` | OCR 匹配、运行时目录校验和生成路线节点分发 |

普通仓储和资源回收站由 `tools/zmdmap/datasets/delivery_destinations.py` 提供游戏数据坐标与 yaw。路线生成器先在目标 yaw 正方向 8 米处生成一个 `required: true` 的 `NAVMESH` 必经点，再前往实体正面 2 米处的交互范围中心（实体原点压在机体占地里，导航包把那块挖掉了），从而保证从交互正面接近（朝向不合适时用覆盖条目中的 `yaw` 修正，见下节）；普通收货 NPC 仍只生成原始坐标的单个 `NAVMESH` 目标。自动生成的点都带 `target_deck_y`，取值是该实体在数据源中的世界高度，接近点与终点同层、共用这个高度，用来在重叠可走面里选中目标层；人工覆盖路径的层声明按实测结果原样保留。只有断网格、分层或需要特殊站位时，才在 `routes.json` 中维护覆盖。

交货的主路线与 retry 路线由生成器在末尾接一个 `INTERACT` 交互点：末点是 `NAVMESH` 时补 `required: true` 并在同一坐标接交互点；末点是裸坐标时整点换成交互点（回收站落到交互范围中心）。交互点用 `AutoDeliverySubmitGoodsInteractScan` 预筛交货图标，再按文字复核：资源回收站认 `AutoDeliverySubmitGoodsInteractText`（交货），收货 NPC 认终点的五语言名称。交互点写了 `interact_rec`，认到提示就结束导航、不按键；交货仍由 `AutoDeliveryCheckSubmitGoodsTarget` → `AutoDeliverySubmitGoods` 识别交货图标后点击。走到点上仍认不到提示时导航判失败，由 `AutoDeliveryNavigateDestination` 的 `on_error` 接回识别交货图标、环绕搜索与站位修正。

提交货物之后先认哪一屏由终点类型决定：`AutoDeliveryResolveDestinationAction` 解析出终点时会把 `AutoDeliverySubmitGoods` 的 `next` 整体重写成单一条路径——收货 NPC 只认对话跳过按钮 `AutoDeliveryCheckSkipChatReady`，资源回收站只认奖励结算框 `AutoDeliveryCloseRewardDialog`。两个画面若并列在 `next` 里，另一类终点的识别框有机会抢先命中，所以不再并列。

两类目标不接交互点，路线结尾与原来一样：仓储路线（只走到仓储节点、不取货的调用方也用这条路线，取货在业务侧）只把终点挪到交互范围中心，人工路线的裸坐标末点同样挪过去；开了 `verify_name` 的 NPC 照旧由业务侧复核名字后点击。

运行 `pnpm generate:AutoDelivery` 后，每条主路线会生成普通与允许滑索两个 `AutoDeliveryRoute...` 节点。所有仓储和送货目标还会用同一条两点接近路线生成一个不启用滑索的 retry 节点；显式 `retry_path` 可以覆盖该路线。送货时角色不能跳，所以送货目标的主路线和 retry 节点都写 `jump: false`；前往仓储节点的路线照常允许跑跳。固定的 `AutoDeliveryNavigateDepot`、`AutoDeliveryRetryNavigateDepot`、`AutoDeliveryNavigateDestination` 和 `AutoDeliveryRetryNavigateDestination` 是 `SubTask` 分发器：Go Service 只根据 OCR 结果选择生成节点名，不再把坐标或完整 `path` 注入 Pipeline。生成节点是公开的单路线测试入口，`desc` 会注明路线对应的仓储节点；它们不替代完整送货业务的唯一入口 `AutoDelivery`。

生成路线的首点由生成器统一插入 `ZONE` 区域声明（`ValleyIV_Base` / `Wuling_Base`，取自仓储 `map` 的 BaseNav 地区），作为定位器起步时的期望区域；因此 `path` / `retry_path` / `departure_path` 都不需要书写首点区域声明，路径中段为跨区路线保留的 `ZONE` 照常保留。

当前只支持**起点位于 base 图**：`delivery_destinations.json` 的 `maps[map].zone` 仅有 `map01base` / `map02base`。若将来出现位于层内或室内的仓储，需要先支持层级起点区域与层级坐标（`target_tier`）才能生成可用路线；否则按 base 地区生成的首点声明会让定位器在层内因区域不符直接失败。

覆盖文件只有顶层 `depots` 和 `destinations`：

| 数组 | 字段 | 含义 |
| --- | --- | --- |
| `depots` | `path` | 从快速传送落点前往仓储的完整 MapNavigator 路线；未配置时使用自动生成的仓储坐标 |
| `depots` | `retry_path` | 覆盖环绕搜索后仍未识别到取货按钮时执行的自动两点站位修正路线 |
| `depots` | `departure_path` | 拼接到该仓储所属终点路线前的公共离场路线 |
| `depots` | `yaw` | 覆盖主路线接近点与自动重试路线使用的朝向角；仓储朝向墙体时使用 |
| `depots` | `offset` | 微调自动生成的仓储导航落点（底图像素偏移） |
| `depots` | `walk_only` / `zipline_only` | 覆盖该仓储主路线的滑索策略，见下节；二者互斥 |
| `destinations` | `path` | 包含最终航点的完整终点路线；未配置时使用自动生成的终点坐标 |
| `destinations` | `retry_path` | 覆盖环绕搜索后仍未识别到提交按钮时执行的自动两点站位修正路线 |
| `destinations` | `yaw` | 覆盖回收站主路线接近点与自动重试路线使用的朝向角；NPC 主路线仍为单个终点 |
| `destinations` | `offset` | 微调自动生成的终点导航落点（底图像素偏移） |
| `destinations` | `walk_only` / `zipline_only` | 覆盖该终点主路线的滑索策略，见下节；二者互斥 |
| `destinations` | `verify_name` | 到达终点后用 OCR 复核世界交互提示中的角色名，见下节；仅支持 NPC 终点 |

终点目录中的 `area` 取自 `LevelDescTable.showName`，对应任务详情页实际显示的关卡名称，而不是地区建设中的仓储节点名称。普通收货任务按 `buyerName` 匹配终点；`kind` 为 `recycle_bin` 的回收站任务不显示买家名，改为匹配完整 `mission`。同一区域存在多个相同回收站文案时不凭文字选择终点，而是打开任务地图，按大地图图标判定是哪一个回收站。

### `retry_path`

`retry_path` 使用与 `MapNavigateAction.custom_action_param.path` 相同的格式。它从主路线结束后的实际站位开始执行，只需维护路径点；首点区域声明由生成器按仓储所在 `map` 统一注入，同区声明会被归一化后重新生成，跨区声明直接报错。所有仓储和送货目标未配置时都使用自动生成的“8 米必经接近点 → 终点”路线（仓储与回收站的终点是实体正面 2 米处的交互范围中心，NPC 为原始坐标），无需手工复制坐标；自动路线与主路线同源，从接近点到终点一律带 `target_deck_y`，共用实体的世界高度。接近点方位不合适时优先用下节的 `yaw` 修正，而不是改写整条 `retry_path`。这不改变 NPC 主路线仍为单个终点的规则。

只在已经确认自动两点修正不适用时配置 `retry_path`，例如断网格、分层或目标附近需要绕行。不要用它掩盖模板不稳定、页面未加载或主路线错误。

执行边界如下：

```text
前往仓储或终点
  -> 首次识别到交互按钮：继续取货或提交
  -> 首次未识别到：先环绕搜索；仍未找到且目录中存在 retry 节点时修正站位一次 -> 再识别一次
  -> 没有 retry 节点，或修正后仍未识别到：结束任务
```

retry 节点不继承主路线的 `zip`，也不形成 anchor 或循环重试。一次取货或交付流程最多执行一次站位修正。前往终点的导航失败时（如带交互点的交货路线走到点上仍认不到提示），同样按上面的流程识别、环绕搜索并修正站位。

### `yaw`

`yaw` 覆盖生成自动接近点使用的朝向角（度），用于收货 NPC 实际面向墙体、或数据源缺失朝向（`yaw` 缺省为 0）导致 8 米接近点落在不可达处、retry 站位修正必然失败的场景。它只改变接近点的方位，不改变路线结构：

- 仓储：同时作用于主路线接近点与自动重试路线；
- 终点：作用于资源回收站主路线的接近点与自动重试路线。NPC 主路线按既定规则仍只生成原始坐标的单个 `NAVMESH` 点，因此 `yaw` 只影响其 retry 路线。

取值与数据源 `yaw` 同义：接近点位于实体该朝向的正方向 8 米处，0 度指向底图上方，数值增大顺时针旋转（90 度向右、180 度向下、270 度向左）；写负数或超过 360 的值会先归一化到 `[0, 360)`。

`yaw` 只在存在自动接近点时生效：条目同时覆盖 `path` 与 `retry_path` 时生成器直接报错，避免配置静默失效。已经按实测路径覆盖接近段、或需要调整接近距离时，仍应使用 `retry_path`。

### `offset`

`offset` 用底图像素偏移 `[du, dv]` 微调自动生成的导航落点（右为正 `u`、下为正 `v`），用于数据源投影出来的坐标与实际可交互位置差几米的情况：落点被高架步道等上层结构挡住、停在另一张可走面上、或交互区域在相邻几米处，导致走到了坐标却触发不了交互按钮。相比整条重写 `path` / `retry_path`，它只改坐标，路线分段与区域声明仍由生成器维护。

- 作用范围：仓储与终点的主路线终点、自动接近点、自动重试路线一起平移；接近点仍按 8 米与 `yaw` 重新计算，`target_deck_y` 不变。
- 不影响回收站的大地图图标判定坐标：`AutoDeliveryFindRecycleBin...` 在 `assets/resource/pipeline/AutoDelivery/RecycleBinCandidates.json` 中用的 `at` 仍取自数据源。
- 偏移后的落点必须仍在底图范围内，越界、非两个数值、全零偏移都会让生成器直接报错；条目同时覆盖 `path` 与 `retry_path` 时同样报错，避免配置静默失效。
- 它只能修正水平落点。落点本身正确、只是停在了错误的可走层（高度差）时，`offset` 与 `yaw` 都无效，应按实测路径覆盖 `path` / `retry_path`。

### `walk_only` / `zipline_only`

这两个字段覆盖一条主路线的滑索策略，二者互斥，同时声明时生成器直接报错。策略不改写生成节点的 `zip`：普通节点始终是 `zip: false`、`WithZipline` 节点始终是 `zip: true`，两个标记随运行时目录 `assets/data/AutoDelivery/catalog.json` 交给 Go，在分发路线节点时生效。节点名与参数因此永远一致，排查时不会看到 `WithZipline` 节点写着 `zip: false`：

- `walk_only: true`：完整保留录制路径，禁止全局滑索规划跳过作者路点。`AutoDeliveryResolveDepotAction` / `AutoDeliveryResolveDestinationAction` 无论用户是否启用滑索都只分派普通节点，即用户启用滑索时仍严格按作者路径步行执行；该条目在映射里保留的滑索节点只用于单路线试跑。动作日志会带上 `walkOnly=true`。
- `zipline_only: true`：该目标只有坐滑索才到得了（如终点裴令容），没有可用的步行路线。运行时若用户选择步行送货（「送货时优先使用滑索」为关），Go 侧在 `AutoDeliveryResolveDepotAction` / `AutoDeliveryResolveDestinationAction` 分发路线前直接输出红色提示说明原因并让动作失败，不会静默退化成步行走到不可达处再超时。

注意 `zip: true` 只表示允许 MapNavigator 在合适时使用滑索；未导入滑索坐标或滑索成本不占优时，导航仍可能选择步行。`zipline_only` 拦截的是「用户明确选择步行」这种配置错误，不保证导航规划一定采用滑索。

### `verify_name`

交货图标模板只有十几像素，目标周围还有别的角色时，模板匹配可能命中别人的交互提示。`verify_name: true` 让「已站在送货目标前」的判定在图标之外再复核一次交互提示中的文本：

- 世界交互提示把目标名称渲染在图标旁的提示区域里（NPC 显示角色名，如「赵昭」），这块提示区域和交货图标共用同一片 ROI，因此名称识别跟随控制器覆盖同步生效；
- Go 侧解析出终点后，把该终点的五语言名称注入 `AutoDeliveryCheckSubmitGoodsNameText` 的 `expected`，并把 `AutoDeliveryCheckSubmitGoodsTarget` 的 `all_of` 扩成「交货图标 + 名称复核」；未开启的终点 `all_of` 只保留交货图标，行为与过去一致；
- 名称不命中时按「未到位」处理：先由 `CharacterSearchAction` 环绕寻找，再执行一次站位修正路线，最终失败，而不是把货物交给提示里的另一个角色。

只在确认过会被周围角色干扰的 NPC 终点上开启。资源回收站与仓储节点的提示文本不显示终点名称，生成器与运行时都会拒绝这类终点开启该选项（`kind` 必须为 `npc`）。

### 验证

修改数据、识别或流程后，重新生成路线与运行时目录：

```powershell
pnpm generate:AutoDelivery
```

`pnpm check` / `pnpm test` 按需执行：改动包含 `tests/**` 时本地跑 `pnpm test`，若同时改了 `assets/**` 或 `tools/schema/**`，一并跑 `pnpm check`；其余情况不必在本地跑，提 PR 后跟进相应 CI 即可，详见[编码规范](../coding-standards.md#提交前检查)。

静态检查和节点测试不能代替游戏内验证。新增地区或修改交互界面后，仍需分别验证未取货恢复、已取货恢复、取货站位修正、NPC 交货和非 NPC 交货链路。
