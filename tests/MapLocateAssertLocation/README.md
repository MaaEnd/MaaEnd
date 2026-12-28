# 定位节点截图测试

`map_locate.py` 用静态截图验证 `MapLocateAssertLocation` 定位节点：在截图上执行识别，检查定位结果是否落在用例的 `target` 矩形内。

`MapLocateAssertLocation` 由 C++ Agent 提供，`maa-tools test` 不启动 Agent，无法覆盖这类节点，因此本测试使用独立的 Python 执行器，不依赖 `maa-tools`、`loader.mts` 或普通测试 Schema。

样本取自自动采集各路线的传送落点。定位参数直接写在用例文件中，不读取 Pipeline 节点。

## 工作方式

- 通过 `AgentClient` 启动 `install/agent/cpp-algo` 并加载仓库 `assets/resource`。
- 使用离线截图控制器：任何截图都返回当前样本，所有输入操作都被拒绝，不连接游戏。
- 按用例参数临时组装 `MapLocateAssertLocation` 节点，只执行识别。节点内部的追踪重置与多帧等待保持生产行为。
- 截图按 Win32 小地图 ROI 识别。

## 用例格式

用例文件为 `map_locate_assert_location.json`。它沿用普通测试的 `configs` / `cases` / `image` / `hits` 结构，但特意不使用 `test_*.json` 命名，避免进入 `pnpm test` 的扫描。

```json
{
    "configs": {
        "name": "定位断言（正例）",
        "resource": "官服",
        "controller": "Win32"
    },
    "cases": [
        {
            "image": "自动采集_路线1_定位点.png",
            "hits": [
                {
                    "name": "AutoCollectWulingBlightedJadeleaf1AssertLocation",
                    "zone_id": "Wuling_Base",
                    "target": [1037, 1778, 20, 20]
                }
            ]
        }
    ]
}
```

- `controller` 固定为 `Win32`，`resource` 固定为 `官服`，不展开矩阵。
- `image` 为 `tests/MaaEndTestset/Win32/Official_CN/MapLocateAssertLocation/` 下的 1280×720 PNG 文件名，同一图片只列一次。
- `hits` 为非空数组，每项独立执行：`name` 是用例名，不可重复；`zone_id` 与 `target` 同 `MapLocateAssertLocation` 的参数。同一截图满足多个定位点时可列出多项。
- 只支持正例，不使用 `box`（定位节点回填的是地图坐标矩形，不是屏幕框）。

## 补充样本

截图要求：角色位于用例的 `target` 矩形内，小地图完整可见，没有被传送横幅等界面遮挡。被遮挡的截图只能依靠遮挡超时后的兜底定位才能通过，验证不到正常路径。

入库前按 `maaend-test-image` 技能对 UID 等信息做脱敏，不要改动小地图区域。

## 运行

```powershell
uv sync
uv run build-and-install --cpp-algo
uv run tests/MapLocateAssertLocation/map_locate.py
```

也可以用 `pnpm test:map-locate`。运行前确认 `install/agent/cpp-algo` 由当前源码构建，`install/maafw` 与 Agent 版本匹配，`install/resource` 包含定位底图和模型。脚本以 `install/` 作为 Agent 的工作目录启动它，资源按该目录解析；同时用 `PI_USER_DATA_DIR` 把 Agent 的日志与调试产物指到 `--output` 目录，安装目录不落盘。

可选参数：`--cases <文件>` 指定其它用例文件，`--output <目录>` 指定输出目录。

CI 由 `.github/workflows/test.yml` 中的 `map-locate-test` job 执行：在 Linux x64 上构建当前源码的 `cpp-algo`，再运行本测试。

## 结果

缺图、用例参数无效、Agent 不可用、缺少结果或正例未命中时，进程返回非零退出码。输出写入 `output/`（已被 Git 忽略）：

- `report.json`：逐项记录图片、节点、是否命中和错误信息。`passedNodes` 是通过的用例名。
- `agent.log` 和 MaaFramework 日志：用于排查 Agent 启动、连接和定位失败。
