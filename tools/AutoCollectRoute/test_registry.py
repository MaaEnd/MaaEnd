import json
import re
import unittest
from unittest.mock import patch

from tools.AutoCollectRoute import registry


class StockPanelTest(unittest.TestCase):
    def test_stock_comments_survive_regeneration(self) -> None:
        text = registry.DISPATCH_PATH.read_text(encoding="utf-8")
        plain = json.dumps(registry.read_jsonc(registry.DISPATCH_PATH), ensure_ascii=False, indent=4)
        self.assertEqual(registry.add_stock_comments(plain) + "\n", text)
        self.assertEqual(len(re.findall(r'(?m)^ +// .*0/8.*7/8.*10/8.*\n +"expected":', text)), 2)
        other = json.dumps({"Other": {"expected": ["^0/.*$"]}}, indent=4)
        self.assertEqual(registry.add_stock_comments(other), other)

    def test_stock_switch_reuses_existing_setting(self) -> None:
        task = registry.read_jsonc(registry.TASK_PATH)
        entry = next(item for item in task["task"] if item["name"] == "AutoCollect")
        self.assertEqual(entry["option"].count("AutoCollectSkipEmptyStock"), 1)
        self.assertNotIn("AutoCollectOnlyFullStock", entry["option"])
        self.assertNotIn("AutoCollectOnlyFullStock", task["option"])
        stock = task["option"]["AutoCollectSkipEmptyStock"]
        self.assertEqual(stock["default_case"], "No")
        cases = {case["name"]: case.get("pipeline_override", {}) for case in stock["cases"]}
        self.assertEqual(cases["No"], {})
        dispatch = registry.read_jsonc(registry.DISPATCH_PATH)
        checks = {key: {"enabled": True} for key in dispatch if key.endswith("StockCheck")}
        self.assertTrue(checks)
        self.assertEqual(cases["Yes"], checks)

    def test_minimum_stock_includes_overflow(self) -> None:
        shared = registry.stock_panel_shared_nodes()
        patterns = {
            state: shared["AutoCollectStockPanel" + state]["recognition"]["param"]["expected"][0]
            for state in ("Empty", "Stocked")
        }
        for count in range(11):
            for suffix in ("/8", "/", "/B"):
                text = f"{count}{suffix}"
                with self.subTest(text=text):
                    matches = [state for state, pattern in patterns.items() if re.search(pattern, text)]
                    self.assertEqual(matches, ["Empty" if count < 7 else "Stocked"])
        for text in ("7", "/8", "O/8"):
            self.assertFalse(any(re.search(pattern, text) for pattern in patterns.values()))

    def test_only_stock_before_slash_decides(self) -> None:
        shared = registry.stock_panel_shared_nodes()
        empty = shared["AutoCollectStockPanelEmpty"]["recognition"]["param"]
        stocked = shared["AutoCollectStockPanelStocked"]["recognition"]["param"]
        self.assertEqual(empty["threshold"], 0.9)
        for text, result in (
            ("0/12", (True, False)),
            ("0/", (True, False)),
            ("0/I2", (True, False)),
            ("10/12", (False, True)),
            ("10/", (False, True)),
            ("1/I2", (True, False)),
            ("0", (False, False)),
            ("/12", (False, False)),
            ("O/12", (False, False)),
        ):
            with self.subTest(text=text):
                self.assertEqual(tuple(bool(re.search(p["expected"][0], text)) for p in (empty, stocked)), result)

    def test_close_requires_title_and_clicks_only_the_close_button(self) -> None:
        shared = registry.stock_panel_shared_nodes()
        close = shared["AutoCollectStockPanelClose"]
        self.assertEqual(close["recognition"], "And")
        title, button = close["all_of"]
        self.assertEqual(title["recognition"], "Or")
        self.assertCountEqual(
            title["any_of"], ["AutoCollectStockPanelRareCollectArea", "AutoCollectStockPanelRareMineralArea"]
        )
        for name in title["any_of"]:
            self.assertEqual(shared[name]["recognition"]["type"], "TemplateMatch")
        self.assertEqual(button, "CloseButtonType1")
        self.assertEqual(close["box_index"], 1)

    def test_timeout_closes_panel_without_disabling_route(self) -> None:
        shared = registry.stock_panel_shared_nodes()
        for icon in registry.STOCK_ICONS:
            with self.subTest(icon=icon):
                for node in (registry.stock_open_node(icon), registry.stock_pick_node(icon)):
                    self.assertEqual(shared[node]["on_error"], registry.STOCK_PANEL_EXIT)
                    self.assertNotIn("AutoCollectStockPanelClose", shared[node]["next"])
                low = shared[registry.stock_low_node(icon)]
                self.assertEqual(
                    low["all_of"], ["AutoCollectStockPanelEmpty", f"AutoCollectStockPanel{icon}", "CloseButtonType1"]
                )
                self.assertNotIn("custom_action", json.dumps(low))


class StockAreaTest(unittest.TestCase):
    AREAS = ((10.0, 20.0, "RareCollectArea"), (30.0, 40.0, "RareMineralArea"), (50.0, 60.0, "RareCollectArea"))

    def parse(self, kind: str, **entry: object) -> tuple[registry.StockArea, ...]:
        return registry.parse_stock_areas({"id": "Test1", **entry}, kind, self.AREAS)

    def test_declared_routes_are_checked(self) -> None:
        dispatch = registry.read_jsonc(registry.DISPATCH_PATH)
        for entry in registry.read_jsonc(registry.REGISTRY_PATH)["routes"]:
            with self.subTest(route=entry["id"]):
                declared = bool(entry.get("stock_areas"))
                self.assertEqual(f"__AutoCollect{entry['id']}StockCheck" in dispatch, declared)

    def test_declaration_errors(self) -> None:
        area = {"icon": "RareCollectArea", "at": [10, 20]}
        self.assertEqual(self.parse("rare", stock_areas=[area]), (registry.StockArea("RareCollectArea", (10, 20)),))
        self.assertEqual(self.parse("rare", stock_areas=[]), ())
        mapped = self.parse("rare", stock_areas=[{**area, "map": "SwordVaultDale"}])
        self.assertEqual(mapped, (registry.StockArea("RareCollectArea", (10, 20), "SwordVaultDale"),))
        for kind, entry in (
            ("rare", {}),
            ("common", {"stock_areas": []}),
            ("rare", {"stock_areas": [{"icon": "Unknown", "at": [10, 20]}]}),
            ("rare", {"stock_areas": [{"icon": "RareMineralArea", "at": [10, 20]}]}),
            ("rare", {"stock_areas": [{"icon": "RareCollectArea", "at": [12, 20]}]}),
            ("rare", {"stock_areas": [area, area]}),
            ("rare", {"stock_areas": [area, {"icon": "RareCollectArea", "at": [10.4, 20]}]}),
            ("rare", {"stock_areas": [{**area, "map": ""}]}),
            ("rare", {"stock_areas": [{**area, "zone": "Wuling"}]}),
        ):
            with self.subTest(kind=kind, entry=entry), self.assertRaises(registry.RegistryError):
                self.parse(kind, **entry)

    def test_areas_are_checked_in_order(self) -> None:
        areas = self.parse("rare", stock_areas=[{"icon": icon, "at": [u, v]} for u, v, icon in self.AREAS])
        route = registry.Route("Test1", "Wuling", (), 1, areas)
        nodes = registry.stock_nodes(route, "Test", ("SceneEnterMapTest",) * 3)
        steps = [f"__AutoCollectTest1StockArea{index}" for index in (1, 2, 3)]
        self.assertEqual(nodes["__AutoCollectTest1StockCheck"]["next"][0], steps[0])
        for step, after, (u, v, icon) in zip(
            steps, [*steps[1:], "__AutoCollectTest1StockSkip"], self.AREAS, strict=True
        ):
            with self.subTest(step=step):
                self.assertEqual(nodes[step]["anchor"], {"AutoCollectStockArea": step, "AutoCollectStockAfter": after})
                self.assertEqual(nodes[step]["next"], [registry.stock_open_node(icon)])
                self.assertEqual(nodes[step]["recognition"]["param"]["custom_recognition_param"]["at"], [u, v])
        self.assertEqual(len([name for name in nodes if "StockArea" in name]), 3)
        skip = nodes["__AutoCollectTest1StockSkip"]["action"]["param"]["custom_action_param"]
        self.assertEqual(skip, {"patch": {"__AutoCollectTest1Run": {"enabled": False}}})

    def test_area_on_another_map_opens_it_first(self) -> None:
        areas = self.parse("rare", stock_areas=[{"icon": icon, "at": [u, v]} for u, v, icon in self.AREAS])
        route = registry.Route("Test1", "Wuling", (), 1, areas)
        nodes = registry.stock_nodes(route, "Test", ("SceneEnterMapA", "SceneEnterMapB", "SceneEnterMapB"))
        node = "__AutoCollectTest1"
        self.assertEqual(
            nodes[f"{node}StockCheck"]["action"]["param"]["custom_action_param"], {"sub": ["SceneEnterMapA"]}
        )
        self.assertEqual(nodes[f"{node}StockArea1"]["anchor"]["AutoCollectStockAfter"], f"{node}StockArea2Map")
        switch = nodes[f"{node}StockArea2Map"]
        self.assertEqual(switch["action"]["param"]["custom_action_param"], {"sub": ["SceneEnterMapB"]})
        self.assertEqual(switch["next"], [f"{node}StockArea2", "AutoCollectStockKept"])
        self.assertEqual(nodes[f"{node}StockArea2"]["anchor"]["AutoCollectStockAfter"], f"{node}StockArea3")
        self.assertNotIn(f"{node}StockArea3Map", nodes)

    def test_declared_map_must_exist(self) -> None:
        dispatch = registry.read_jsonc(registry.DISPATCH_PATH)
        check = dispatch["__AutoCollectWulingIgneosite2StockCheck"]["action"]["param"]["custom_action_param"]
        self.assertEqual(check, {"sub": ["SceneEnterMapWulingSwordVaultDale"]})
        route = registry.Route("Test1", "Wuling", (), 1, (registry.StockArea("RareCollectArea", (10, 20), "Nowhere"),))
        with self.assertRaises(registry.RegistryError):
            registry.stock_scenes([route])

    def test_shared_nodes_follow_anchors(self) -> None:
        shared = registry.stock_panel_shared_nodes()
        for icon in registry.STOCK_ICONS:
            with self.subTest(icon=icon):
                target = shared[registry.stock_open_node(icon)]["action"]["param"]["target"]
                self.assertEqual(target, "[Anchor]AutoCollectStockArea")
                self.assertEqual(shared[registry.stock_low_node(icon)]["next"], ["AutoCollectStockPanelGone"])
                self.assertNotIn("post_wait_freezes", shared[registry.stock_low_node(icon)])
        gone = shared["AutoCollectStockPanelGone"]
        self.assertEqual((gone["recognition"], gone["all_of"]), ("And", ["InMapAny"]))
        # 确认关闭后等画面静止再找下一片区域，等待区域需显式写明
        self.assertEqual(gone["pre_wait_freezes"], registry.STOCK_PANEL_FREEZE)
        self.assertEqual(gone["next"], ["[Anchor]AutoCollectStockAfter", "AutoCollectStockKept"])

    def test_suggest_areas_near_points_in_visit_order(self) -> None:
        areas = {"map02": self.AREAS}
        with patch.object(registry, "load_area_points", return_value=areas):
            suggest = registry.suggest_stock_areas
            self.assertEqual(suggest("Wuling", [(10, 35)]), [{"icon": "RareCollectArea", "at": [10.0, 20.0]}])
            self.assertEqual(suggest("Wuling", [(10, 35.1)]), [])
            found = suggest("Wuling", [(50, 61), (10, 21), (51, 60), (30, 41)])
            self.assertEqual([area["at"] for area in found], [[50.0, 60.0], [10.0, 20.0], [30.0, 40.0]])
