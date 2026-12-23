"""装备制造的截图流程。

用法见 tools/test_capture/README.md：

    uv run test-capture run --flow tests/GearAssembly/capture_flow.py --controller Win32-Front --testset

跑完会把三个装备类别、材料不足、列表到底这些界面存进 tests/MaaEndTestset/<控制器>/<资源>/GearAssembly/。

只切类别、点装备卡片、翻列表，不点「制作」，不消耗材料。
"""

from tools.test_capture import Capture, Flow, FlowError, NodeName, Nodes

flow = Flow("装备制造")


@flow.step(enter=Nodes.GearAssemblyBasicGear, route=Nodes.SceneEnterMenuGearAssembly, stop=False)
def 装备类别(c: Capture) -> None:
    """每个类别刚切过去的样子：第一件装备默认选中，中间详情里有装备名。"""
    c.click(Nodes.GearAssemblyBasicGear)
    c.shot("基础装备_默认选中")

    c.click(Nodes.GearAssemblySetGear)
    c.shot("高阶套组装备_默认选中")

    c.click(Nodes.GearAssemblyNonsetGear)
    c.shot("高阶独立装备_默认选中")


@flow.step(enter=Nodes.GearAssemblyBasicGear, route=Nodes.SceneEnterMenuGearAssembly, stop=False)
def 材料不足(c: Capture) -> None:
    """逐行点第一列，碰到材料不足的装备就截一张。"""
    rows: list[NodeName] = [
        Nodes.GearAssemblySpecifiedRow1,
        Nodes.GearAssemblySpecifiedRow2,
        Nodes.GearAssemblySpecifiedRow3,
        Nodes.GearAssemblySpecifiedRow4,
        Nodes.GearAssemblySpecifiedRow5,
    ]
    for category in (Nodes.GearAssemblyNonsetGear, Nodes.GearAssemblySetGear, Nodes.GearAssemblyBasicGear):
        c.click(category)
        c.sleep(1)
        for row in rows:
            if not c.hit(row):
                break
            c.run(row)
            if c.hit(Nodes.GearAssemblyCheckNotEnough):
                c.shot("材料不足")
                return
            c.run(Nodes.GearAssemblySpecifiedRowDone)
    # 材料都够时截不到这张，跳过，不影响其它界面
    print("  三个类别的第一页都没有材料不足的装备，跳过「材料不足」")


@flow.step(enter=Nodes.GearAssemblyBasicGear, route=Nodes.SceneEnterMenuGearAssembly)
def 列表到底(c: Capture) -> None:
    """高阶套组装备最多，翻到底截一张，看最后一行停在哪。"""
    c.click(Nodes.GearAssemblySetGear)
    c.sleep(1)
    if not c.hit(Nodes.GearAssemblySpecifiedRow1):
        raise FlowError("高阶套组装备列表里没认出装备卡片")
    for _ in range(15):
        c.swipe((80, 520), (80, 150))
        c.sleep(0.3)
    c.run(Nodes.GearAssemblySpecifiedRowDone)
    c.shot("高阶套组装备_列表到底")
