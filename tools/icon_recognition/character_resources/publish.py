"""发布角色识别资源和名称，再从已发布头像生成 UI 图标。"""

import re
import shutil
from pathlib import Path
from typing import Any

from catalog import write_catalog
from download import DownloadJob
from image_utils import same_image_pixels
from localization import CHARACTER_NAME_PREFIX, update_interface_locale
from text import clean_text
from ui_icons.character import generate_character_icons
from ui_icons.generate import RARITY_COLORS


def build_character_catalog(characters: dict[str, Any]) -> dict[str, dict[str, Any]]:
    if not isinstance(characters, dict) or not characters:
        raise ValueError("operator_growth.operators 必须是非空对象")
    catalog = {}
    for char_id, row in sorted(characters.items()):
        if not re.fullmatch(r"chr_[a-z0-9_]+", char_id) or not isinstance(row, dict):
            raise ValueError(f"角色 ID 或记录无效: {char_id}")
        rarity = row.get("rarity")
        if type(rarity) is not int or rarity not in RARITY_COLORS:
            raise ValueError(f"{char_id}.rarity 无效")
        if not isinstance(row.get("names"), dict):
            raise ValueError(f"{char_id}.names 必须是五语名称对象")
        # 前瞻表只有推荐武器，不能据此推断武器类型。
        weapon = row.get("weapon_type")
        if weapon is not None or row.get("stage_materials_source") != "foresight_table":
            weapon = clean_text(weapon, field=f"{char_id}.weapon_type")
        catalog[char_id] = {
            "name": clean_text(row["names"].get("zh_cn"), field=f"{char_id}.names.zh_cn"),
            "rarity": rarity,
            "profession": clean_text(row.get("profession"), field=f"{char_id}.profession"),
            "char_type": clean_text(row.get("char_type"), field=f"{char_id}.char_type"),
            "weapon_type": weapon,
        }
    return catalog


def publish_characters(
    assets: Path, catalog: dict[str, dict[str, Any]], values: dict[str, dict[str, str]], portraits: list[DownloadJob]
) -> None:
    for job in portraits:
        target = assets / "resource/image/IconRecognition/char" / job.icon_id
        if same_image_pixels(job.destination, target):
            continue
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(job.destination, target)
    catalog_path = assets / "data/IconRecognition/recognition_characters.json"
    catalog_path.parent.mkdir(parents=True, exist_ok=True)
    write_catalog(catalog, catalog_path)
    for locale, names in values.items():
        update_interface_locale(assets / "locales/interface" / f"{locale}.json", names, prefix=CHARACTER_NAME_PREFIX)
    print(f"角色数据：{len(catalog)} 名，{len(values)} 种语言")
    generate_character_icons(assets)
