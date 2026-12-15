import json
import re
import unittest

from tools.AutoCollectRoute import registry


class StockPanelTest(unittest.TestCase):
    def test_stock_comments_survive_regeneration(self) -> None:
        for path in (registry.DISPATCH_PATH, registry.TASK_PATH):
            with self.subTest(path=path):
                text = path.read_text(encoding="utf-8")
                plain = json.dumps(registry.read_jsonc(path), ensure_ascii=False, indent=4)
                self.assertEqual(registry.add_stock_comments(plain) + "\n", text)
                self.assertEqual(len(re.findall(r'(?m)^ +// .*0/8.*7/8.*10/8.*\n +"expected":', text)), 2)
        other = json.dumps({"Other": {"expected": ["^0/.*$"]}}, indent=4)
        self.assertEqual(registry.add_stock_comments(other), other)

    def test_full_stock_switch_includes_overflow_and_works_alone(self) -> None:
        task = registry.read_jsonc(registry.TASK_PATH)
        options = task["option"]
        full = options["AutoCollectOnlyFullStock"]
        self.assertEqual(full["default_case"], "No")
        overrides = next(case for case in full["cases"] if case["name"] == "Yes")["pipeline_override"]
        old = next(case for case in options["AutoCollectSkipEmptyStock"]["cases"] if case["name"] == "Yes")
        checks = {key: value for key, value in overrides.items() if key.endswith("StockCheck")}
        self.assertTrue(checks)
        self.assertEqual(checks, old["pipeline_override"])
        patterns = {
            state: overrides["AutoCollectStockPanel" + state]["recognition"]["param"]["expected"][0]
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
            ("1/I2", (False, True)),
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
        route = registry.Route(id="Test1", region="Wuling", items=(), number=1)
        for icon, template in registry.STOCK_AREA_KINDS.values():
            with self.subTest(icon=icon):
                area = registry.StockArea((0, 0), icon, template, "SceneEnterMapTest")
                nodes = registry.stock_nodes(route, "Test", route.region, area)
                panel = "__AutoCollectTest1StockPanel"
                for step in ("Open", "Pick"):
                    click = nodes[panel + step]
                    self.assertEqual(click["on_error"], ["AutoCollectStockPanelClose", "AutoCollectStockPanelLeave"])
                    self.assertNotIn("AutoCollectStockPanelClose", click["next"])
                self.assertEqual(
                    nodes[panel + "Empty"]["all_of"], ["AutoCollectStockPanelEmpty", f"AutoCollectStockPanel{icon}"]
                )
