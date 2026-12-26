import unittest
from typing import cast

from tools.zmdmap.datasets.weapons import _weapon_entry  # pyright: ignore[reportPrivateUsage]
from tools.zmdmap.utils.inputs import TableCfg


class _FakeTableCfg:
    def ref_texts(self, ref: object) -> dict[str, str]:
        return {"CN": "测试武器", "TC": "測試武器", "EN": "Test Weapon", "JP": "テスト武器", "KR": "테스트 무기"}

    def texts(self, text_id: int) -> dict[str, str]:
        return {}


class WeaponEntryIconFallbackTest(unittest.TestCase):
    def test_missing_icon_id_falls_back_to_weapon_id(self) -> None:
        table_cfg = cast(TableCfg, _FakeTableCfg())
        entry = _weapon_entry(
            table_cfg,
            weapon_id="wpn_sword_0001",
            icon_id="",
            name_ref=None,
            weapon_type="Sword",
            rarity=6,
            skill_ids=["sk_1"],
            skill_name_ids={},
        )
        self.assertEqual(entry["icon_id"], "wpn_sword_0001")

    def test_explicit_icon_id_is_preserved(self) -> None:
        table_cfg = cast(TableCfg, _FakeTableCfg())
        entry = _weapon_entry(
            table_cfg,
            weapon_id="wpn_sword_0001",
            icon_id="icon_custom_sword",
            name_ref=None,
            weapon_type="Sword",
            rarity=6,
            skill_ids=[],
            skill_name_ids={},
        )
        self.assertEqual(entry["icon_id"], "icon_custom_sword")


if __name__ == "__main__":
    unittest.main()
