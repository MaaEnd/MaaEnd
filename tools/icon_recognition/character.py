"""从 operator_growth 同步角色头像、识别数据、五语名称和 UI 图标。"""

import argparse

from character_resources.download import download_portraits
from character_resources.publish import build_character_catalog, publish_characters
from download import DEFAULT_CACHE_ROOT, REPO_ROOT, ZMDMAP_DATA_DIR
from localization import CHARACTER_NAME_PREFIX, LOCALE_MAP, build_locale_values

from tools.zmdmap import read_payload


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--workers", type=int, default=16)
    args = parser.parse_args()
    characters = read_payload(ZMDMAP_DATA_DIR / "operator_growth.json")["operators"]
    catalog = build_character_catalog(characters)
    # 培养表使用 zh_cn 等 locale 名，不是物品简表的 CN 等文本表后缀。
    values = {
        locale: build_locale_values(catalog, characters, locale, prefix=CHARACTER_NAME_PREFIX) for locale in LOCALE_MAP
    }
    portraits = download_portraits(catalog, DEFAULT_CACHE_ROOT / "char", args.workers)
    publish_characters(REPO_ROOT / "assets", catalog, values, portraits)


if __name__ == "__main__":
    main()
