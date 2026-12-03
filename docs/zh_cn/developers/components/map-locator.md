# 开发手册 - MapLocator 小地图定位系统

MapLocator 是基于原生 C++ 实现的小地图定位系统，结合 AI 推理与传统计算机视觉算法，输出角色当前所处的地图区域（ZoneID）、全局像素坐标 `(x, y)` 与朝向角度。

它同时是 [MapNavigator](./map-navigator.md) 的位置来源——导航过程中的每一次位置判断都来自 MapLocator 的逐帧识别。

- [MapLocateRecognition](#maplocaterecognition)
- [MapLocateAssertLocation](#maplocateassertlocation)
- [定位原理](#定位原理)

MapLocator 属于 Recognition 层，只负责坐标与方位识别，不接管游戏控制。若要让角色移动到指定坐标，应使用 [MapNavigator](./map-navigator.md)——它已在 MapLocator 之上实现了寻路与移动控制；也可以基于 `out_detail` 的输出自行编写控制逻辑。

---

## MapLocateRecognition

获取角色当前所在的区域名（ZoneID）、全局像素坐标与朝向。

调用一次仅处理当前一帧画面。定位器在多次调用之间保持追踪状态：常规调用只在上一帧位置附近局部搜索，连续无有效结果超过 `max_lost_frames` 帧后判定追踪丢失并回退全局搜索。若需连续追踪，用 Pipeline 的循环机制（如 `next` 自连）高频调用本节点。

### 节点参数

无必填参数。可选参数（`custom_recognition_param`）：

| 参数 | 默认值 | 说明 |
| --------------------- | ------- | ------------------------------------------------------------------------------------ |
| `loc_threshold` | `0.55` | 全局搜索结果的校验分数线（局部追踪不使用），分数口径同 `locConf`。无过线结果时照样交付最高峰（峰值分数需大于 0，否则返回 `TrackingLost`；之后仍经远跳与冷启动一致性校验），不是命中分数的硬下限 |
| `yolo_threshold` | `0.70` | YOLO 置信度阈值。当前实现只保存、不参与判断：YOLO 始终取最高分的类别，改动此值不影响结果 |
| `force_global_search` | `false` | 跨区域传送、复活、长时间切屏恢复时设为 `true`，放弃当前追踪并强制全图搜索重新锁定 |
| `max_lost_frames` | `3` | 可容忍的连续无有效结果帧数，超过后判定追踪丢失（`OMVBase` 区域固定为 10）。调高可容忍短暂遮挡，但错误状态的持续时间相应变长 |
| `expected_zone_id` | 空 | 非空时仅接受该区域的定位结果，用于已知角色所在区域的场景 |

### 返回值（out_detail）

| 字段 | 说明 |
| ----------- | ------------------------------------------ |
| `status` | 状态码，见下表 |
| `message` | 失败原因或调试信息 |
| `mapName` | （成功时）定位到的区域名，如 `Wuling_Base`、`ValleyIV_L6_109` |
| `x` / `y` | （成功时）全局像素坐标 |
| `rot` | 本帧识别到的角色朝向，取值 `[0°, 360°)`，北为零向；未识别到时省略，定位失败时也可能携带 |
| `camRot` | 摄像机朝向，0°–360°，北为零向，仅定位成功帧携带（机制见[定位原理](#定位原理)）。与 `rot`（角色朝向）无关联 |
| `camRotConf` | 摄像机朝向置信度，与 `camRot` 同时携带或省略 |
| `locConf` | 本次命中的置信度得分，调参时参考。路面热力图区（`OMVBase`）为峰值相关分，其余区域为排他分 `1 - 次峰 / 主峰` |
| `latencyMs` | 本次计算耗时（毫秒） |

定位成功不保证朝向可用，调用方需检查所需朝向字段是否存在。

`status` 取值：

| 值 | 枚举 | 含义 |
| --- | --------------- | ---------------------------------------------- |
| `0` | `Success` | 定位成功 |
| `1` | `TrackingLost` | 追踪丢失，且全局搜索没有给出可接受的结果（含冷启动尚未凑齐一致帧、远跳被拒、YOLO 判为无小地图 `None`） |
| `2` | `ScreenBlocked` | 小地图中心认不出角色箭头（如被任务标记盖住），本帧拒绝定位；连续遮挡超过 5 秒后不再拒绝 |
| `3` | `Teleported` | 保留值，当前实现不会返回：帧间位移超速只会让追踪结果作废并改走全局搜索 |
| `4` | `YoloFailed` | YOLO 没有给出区域，或给出的区域与 `expected_zone_id` / 区块 ROI 校验不符 |

### 示例

最简调用（多数情况无需传参，节点自动通过 YOLO 确定所在区域并进入跟踪）：

```json
{
    "MyLocateTask": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateRecognition",
        "action": "DoNothing"
    }
}
```

覆写参数（如长途传送后强制全局搜索）：

```json
{
    "MyLocateTask": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateRecognition",
        "custom_recognition_param": {
            "loc_threshold": 0.55,
            "yolo_threshold": 0.7,
            "force_global_search": true
        },
        "action": "DoNothing"
    }
}
```

---

## MapLocateAssertLocation

判定角色当前是否位于指定 `zone_id` 的某个矩形区域内。

该节点执行的是**等待式判定**：重置追踪状态并强制全局搜索，随后以 250ms 间隔轮询（最多 60 帧，约 15 秒），直到某一帧定位成功且坐标落在矩形内为止。小地图中心被任务标记等盖住时，定位会拒帧最多 5 秒，这段预算要比它长。因此调用可能阻塞数秒，并非瞬时判定。

### 节点参数

必填参数（`custom_recognition_param`）：

| 参数 | 说明 |
| --------- | --------------------------------------------------- |
| `zone_id` | 目标区域名，`target` 按这一区的坐标填写 |
| `target` | 4 个数字的数组 `[x, y, w, h]`，矩形左上角坐标与宽高 |

没有可选参数。断言始终强制全局搜索，接受与 `zone_id` 同一张地图上的定位结果：定位落在同一地图的别的层上时，位置和 `target` 都换算到底图后再比。匹配分数与 YOLO 置信度沿用定位器默认值，与 `MapNavigator` 取位时一致。

### 返回值（out_detail）

| 字段 | 说明 |
| ----------- | ----------------------------------------- |
| `status` | 定位状态码，语义同 `MapLocateRecognition` |
| `matched` | 区域与矩形均命中时为 `true` |
| `inTarget` | 与 `matched` 等价 |
| `message` | 定位日志或失败原因 |
| `zoneId` | 本次判定要求的目标区域名 |
| `x` / `y` | （成功时）定位器返回的全局像素坐标 |
| `rot` | 角色朝向，语义同 `MapLocateRecognition` |
| `camRot` | 摄像机朝向，取值与来源同 `MapLocateRecognition` 的 `camRot` |
| `camRotConf` | 摄像机朝向置信度，与 `camRot` 同时携带或省略 |
| `locConf` | 本次命中的置信度得分，口径同 `MapLocateRecognition` |
| `latencyMs` | 本次计算耗时（毫秒） |
| `target` | 回显本次判定使用的 `[x, y, w, h]` |

### 示例

```json
{
    "WulingBaseAssert": {
        "recognition": "Custom",
        "custom_recognition": "MapLocateAssertLocation",
        "custom_recognition_param": {
            "zone_id": "Wuling_Base",
            "target": [
                605,
                878,
                60,
                20
            ]
        },
        "action": "DoNothing"
    }
}
```

> [!TIP]
>
> 该节点适合作为 `MapNavigateAction` 的入口判定：先确认角色位于预期区域，再开始整段导航。配套工具的 `断言` 模式可直接框选导出该节点，见 [MapNavigator](./map-navigator.md)。

---

## 定位原理

本节面向需要了解内部实现的读者，日常使用可跳过。

1. **原生 C++ 图像管线**：作为 `cpp-algo` 独立进程接入 Pipeline，图像处理基于 C++ / OpenCV 并针对内存拷贝优化，引入 YOLO 推理后仍保持毫秒级延迟。
2. **压暗还原**：跨区地名横幅、新任务提示等遮罩会把小地图连同中心箭头一起按比例压暗。中心认不出原亮度的箭头、但有一块大小和颜色都符合箭头的变暗斑块时，按它的亮度把整张小地图等比提亮后再定位；正常画面原样通过。
3. **YOLO 前置鉴别**：按分类结果判断当前画面是否存在合法的小地图区域（判为 `None` 时跳过定位），过滤全屏菜单、特效遮挡等异常画面。
4. **局部对比度归一匹配**：小地图和底图都转成灰度，每个像素换成相对邻域均值的偏离量除以邻域起伏，再用只遮挡圆外和中心箭头的掩膜做 ZNCC（零均值归一化互相关）模板匹配。雾、黑区这类整块明暗在归一后失去权重，图标等遮挡只按普通噪声计入。交出的分数是排他分 `1 - 次峰 / 主峰`，表示主峰比窗口内其他位置高出多少。路面热力图区（`OMVBase`）仍用路面颜色热力图匹配，交出峰值相关分。
5. **MotionTracker 运动预测**：根据历史运动速度推断当前帧的搜索范围，而非每帧全局搜索，既提升速度，也避免匹配到远处相似但不可达的区域。
6. **摄像机朝向工件**：`camRot` / `camRotConf` 由 C++ 预处理与 `assets/resource/model/map/cameraorientation/polar_with_ref.onnx` 输出。预处理由 `CameraOrientationPreprocess.cpp` 执行：输入 118×120 观测 ROI（BGR）、zone 底图资产（BGRA，尺寸动态）与定位 `(x, y, scale)`，输出观测条带与参考条带；参考 BGR 在资产透明处按白底合成、越界读 0，参考 alpha 保留资产原始值。`polar_with_ref.onnx` 消费 7 通道 `[obs.BGR, ref.BGR, ref.A]` 参考配对，输出 360 bin 方位角概率分布。参考缺失（裁剪越界或资产透明，`ref.A` 为 0）已在配对里显式表达、由模型自行处理，故 MapLocator 侧不选路也不回退：底图资产缺失或非 BGRA 时喂全透明占位资产，参考条带即为全缺失，缺口占比只进诊断日志。参考配对需要定位结果 `(x, y, zone)`，因此只有定位成功且 zone 非 `None` 的帧有 `camRot`；模型未加载或推理失败时不输出。

镜头朝向解码默认取最高峰，并在峰中心前后 5 个 bin 内求概率加权圆均值。定位器内部还可传入一个镜头方位角先验（`camera_heading_prior`，北为 `0°`）：只有存在独立次峰（峰顶高度不低于 `max(0.005, 主峰高度 × 0.05)`）时才启用消歧；先验方向前后 5 个 bin 内没有合格峰时忽略先验，不会退而选择远处的最近峰。两条高度门限都只用来把噪声排除在候选之外，不要求次峰够高——正确识别的非主峰信号低于 `0.001`，而真双峰的峰高差距可以很极端。典型主峰高度为 `[0.1, 0.2)`，5% 相对门限就落在 `0.005~0.01`：低于主峰 5% 的次模（例如主峰 `0.15`、次峰 `0.006`）按现行门限不算合格次峰，先验在这类帧上不启用。高度门限检查峰顶，先验角度自身的信号可以低于 `0.005`。候选峰需为局部极大值，且与主峰的精修窗口分离，避免把同一峰的肩部当作双峰；次峰间隔没有保证，故不设对跖前提。启用消歧后取先验窗口内最接近先验方向的合格峰，置信度改为所选峰窗口内的归一化合成模长，避免另一峰对消导致方向被执行侧拒绝。

镜头方位角先验是导航内部输入，不对 Pipeline 暴露：`MapLocateRecognition` 传了也不生效。它必须是**观测**而不是指令，何时才允许传见 [MapNavigator](map-navigator.md)。

> [!IMPORTANT]
>
> 逐帧识别结果是位置的唯一来源。定位短暂丢失时，**不应**基于运动预测推算一个“虚拟位置”来填补空缺——这会让上层在没有实际观测的情况下继续动作，误差会持续累积且无法自我修正。正确做法是依靠 `max_lost_frames` 的过渡与全局搜索恢复机制。
