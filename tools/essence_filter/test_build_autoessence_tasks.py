"""Tests for tools/essence_filter/build_autoessence_tasks.py."""

import json
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from build_autoessence_tasks import (
    OCR_ROI,
    build_choose_location,
    build_region,
    build_select_location,
    ocr_expected,
    parse_location_keys,
    resolve_locations,
    select_weapons,
    strip_choose_location,
    sync_anchor_list,
    sync_teleport_reset_list,
    weapon_icon,
)

ROOT = Path(__file__).resolve().parents[2]


class LocationKeyTest(unittest.TestCase):
    def test_parse_go_map(self):
        source = '''
var locationLevelToKey = map[string]string{
	"map01_lv001": "VFTheHub",
	"map02_lv009": "WLSnowyForest",
}
'''
        self.assertEqual(
            parse_location_keys(source),
            {
                "map01_lv001": "VFTheHub",
                "map02_lv009": "WLSnowyForest",
            },
        )

    def test_resolves_by_level_id(self):
        resolved = resolve_locations(
            [{"name": "重度能量淤积点·枢纽区", "level_id": "map01_lv001"}],
            {"map01_lv001": "VFTheHub"},
            {"global.region.TheHub"},
        )
        self.assertEqual([key for key, _ in resolved], ["VFTheHub"])

    def test_missing_key_reports_level_id(self):
        with self.assertRaises(ValueError) as ctx:
            resolve_locations(
                [{"name": "重度能量淤积点·祀的画", "level_id": "map02_lv010"}],
                {"map01_lv001": "VFTheHub"},
                set(),
            )
        message = str(ctx.exception)
        self.assertIn("map02_lv010", message)
        self.assertIn("locationLevelToKey", message)

    def test_allow_missing_skips_unregistered_region(self):
        resolved = resolve_locations(
            [
                {"name": "重度能量淤积点·枢纽区", "level_id": "map01_lv001"},
                {"name": "重度能量淤积点·旧水坝", "level_id": "map02_lv011"},
            ],
            {"map01_lv001": "VFTheHub"},
            {"global.region.TheHub"},
            allow_missing=True,
        )
        self.assertEqual([key for key, _ in resolved], ["VFTheHub"])


class OcrExpectedTest(unittest.TestCase):
    def test_dedupes_pool_languages(self):
        expected = ocr_expected(
            "slot1",
            {
                "id": 3,
                "cn": "意志",
                "tc": "意志",
                "en": "Will",
                "jp": "意志",
                "kr": "의지",
            },
        )
        self.assertEqual(expected, ["意志", "Will", "의지"])

    def test_ultimate_uses_interface_text(self):
        pools = json.loads(
            (ROOT / "assets/data/EssenceFilter/skill_pools.json").read_text(encoding="utf-8")
        )
        entry = next(item for item in pools["slot2"] if item["id"] == 11)
        expected = ocr_expected("slot2", entry)
        self.assertIn("Ultimate Gain", expected)
        self.assertNotIn("ULT", expected)

    def test_arts_intensity_keeps_ui_aliases(self):
        pools = json.loads(
            (ROOT / "assets/data/EssenceFilter/skill_pools.json").read_text(encoding="utf-8")
        )
        entry = next(item for item in pools["slot2"] if item["id"] == 6)
        expected = ocr_expected("slot2", entry)
        self.assertEqual(expected[0], "源石技艺提升")
        self.assertIn("源石技艺强度", expected)
        self.assertIn("アーツ強度UP", expected)


class WeaponSelectionTest(unittest.TestCase):
    def test_keeps_five_and_six_star_sorted(self):
        grouped = select_weapons(
            {
                "wpn_sword_0009": {"weapon_type": "Sword", "rarity": 4},
                "wpn_sword_0005": {"weapon_type": "Sword", "rarity": 5},
                "wpn_sword_0010": {"weapon_type": "Sword", "rarity": 6},
                "wpn_sword_0006": {"weapon_type": "Sword", "rarity": 6},
            }
        )
        self.assertEqual(
            [item["id"] for item in grouped["Sword"]],
            ["wpn_sword_0006", "wpn_sword_0010", "wpn_sword_0005"],
        )

    def test_icon_path_uses_item_id(self):
        self.assertEqual(weapon_icon("wpn_sword_0010"), "resource/image/UI/Item/wpn_sword_0010.png")
        self.assertTrue((ROOT / "assets/resource/image/UI/Item/wpn_sword_0010.png").is_file())


class TextRewriteTest(unittest.TestCase):
    def test_strip_choose_location(self):
        text = """{
    "option": {
        "Keep": {
            "type": "select"
        },
        "AutoEssenceChooseLocation": {
            "cases": [
                {"name": "VFTheHub"}
            ]
        },
        "Next": {
            "type": "select"
        }
    }
}
"""
        updated = strip_choose_location(text)
        self.assertNotIn("AutoEssenceChooseLocation", updated)
        self.assertIn('"Keep"', updated)
        self.assertIn('"Next"', updated)

    def test_sync_anchor_list(self):
        text = """{
    "sub": [
        "GotoTriggerPointSetAnchor_VFTheHub",
        "GotoTriggerPointSetAnchor_WLSnowyForest"
    ]
}
"""
        updated = sync_anchor_list(text, ["VFTheHub", "WLWulingCity"])
        self.assertIn('"GotoTriggerPointSetAnchor_WLWulingCity"', updated)
        self.assertNotIn("WLSnowyForest", updated)
        self.assertEqual(updated.count("GotoTriggerPointSetAnchor"), 2)

    def test_sync_teleport_reset_list_covers_every_location(self):
        text = """{
    "sub": [
        "GotoTriggerPointSetAnchor_WLSisPainting"
    ],
    "nodes": [
        "GotoTriggerPointMaybeTeleport_VFTheHub",
        "GotoTriggerPointMaybeTeleport_WLSnowyForest"
    ]
}
"""
        updated = sync_teleport_reset_list(text, ["WLSisPainting", "VFTheHub", "WLSnowyForest"])
        self.assertIn(
            '"GotoTriggerPointMaybeTeleport_VFTheHub",\n'
            '        "GotoTriggerPointMaybeTeleport_WLSisPainting",\n'
            '        "GotoTriggerPointMaybeTeleport_WLSnowyForest"\n',
            updated,
        )
        self.assertIn('"GotoTriggerPointSetAnchor_WLSisPainting"', updated)


class SecondaryShapeTest(unittest.TestCase):
    def test_roi_is_720p(self):
        self.assertEqual(OCR_ROI, [43, 125, 904, 540])


LOCATION = {
    "slot2": [{"id": 2, "cn": "攻击", "tc": "攻擊", "en": "ATK", "jp": "攻撃力", "kr": "공격력"}],
    "slot3": [{"id": 6, "cn": "强攻", "tc": "強攻", "en": "Assault", "jp": "強攻", "kr": "강공"}],
}


class EngraveTicketTest(unittest.TestCase):
    def test_region_file_contains_ticket_switch_and_secondary(self):
        options = build_region("VFTheHub", LOCATION)["option"]
        self.assertEqual(
            list(options),
            ["AutoEssenceUseEngraveTicket_VFTheHub", "AutoEssenceLocationSecondary_VFTheHub"],
        )

    def test_switch_on_shows_affix_options(self):
        switch = build_region("VFTheHub", LOCATION)["option"]["AutoEssenceUseEngraveTicket_VFTheHub"]
        self.assertEqual(switch["type"], "switch")
        self.assertEqual(switch["default_case"], "Yes")
        yes, _ = switch["cases"]
        self.assertEqual(
            yes["option"],
            ["AutoEssenceLocationSlot1", "AutoEssenceLocationSecondary_VFTheHub"],
        )
        # 开：不改动开始挑战前的流程，只把领取界面的刻写打开
        self.assertNotIn("AutoEssenceClickEssenceStartPrepare", yes["pipeline_override"])
        self.assertTrue(yes["pipeline_override"]["AutoEssenceChooseOverrideOn"]["enabled"])
        self.assertFalse(yes["pipeline_override"]["AutoEssenceChooseOverrideOff"]["enabled"])

    def test_switch_off_skips_engrave_check_and_claim(self):
        switch = build_region("VFTheHub", LOCATION)["option"]["AutoEssenceUseEngraveTicket_VFTheHub"]
        _, no = switch["cases"]
        self.assertNotIn("option", no)
        override = no["pipeline_override"]
        self.assertEqual(
            override["AutoEssenceClickEssenceStartPrepare"]["next"],
            ["AutoEssenceClickEssenceStartButton"],
        )
        self.assertTrue(override["AutoEssenceChooseOverrideOff"]["enabled"])
        self.assertFalse(override["AutoEssenceChooseOverrideOn"]["enabled"])
        self.assertTrue(
            override["AutoEssenceDismissWarningEngravePermitInsufficientContinue"]["enabled"]
        )
        self.assertFalse(
            override["AutoEssenceDismissWarningEngravePermitInsufficientCancel"]["enabled"]
        )

    def test_region_case_points_at_ticket_switch(self):
        select = build_select_location(["VFTheHub", "WLSnowyForest"])["option"]["AutoEssenceSelectLocation"]
        self.assertEqual(
            [case["option"] for case in select["cases"]],
            [
                ["AutoEssenceUseEngraveTicket_VFTheHub"],
                ["AutoEssenceUseEngraveTicket_WLSnowyForest"],
            ],
        )

    def test_random_mode_keeps_no_affix_options(self):
        # 随机地区模式不配置词条，地区勾选 case 不注入任何子选项
        choose = build_choose_location(["VFTheHub"])["option"]["AutoEssenceChooseLocation"]
        self.assertNotIn("option", choose["cases"][0])


if __name__ == "__main__":
    unittest.main()
