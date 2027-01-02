"""从下载缓存一次生成 IconRecognition catalog 与各语言名称。"""

import argparse
import json
import shutil
from collections import OrderedDict
from collections.abc import Collection, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path

from catalog import build_catalog, write_catalog
from download import (
    apply_item_blacklist,
    load_big_icon_ids,
    rarity_directories,
    validate_icon_png_bytes,
)
from fixed_items import FIXED_ITEMS
from image_utils import same_image_pixels
from localization import (
    LOCALE_MAP,
    build_locale_values,
    build_source_index,
    generate_locales,
    load_json_object,
    update_interface_locale,
)
from text import validate_identifier
from ui_icons.generate import generate_ui_icons

from tools.zmdmap import read_payload


@dataclass(frozen=True)
class PublishPaths:
    item_source: Path
    image_root: Path
    asset_image_root: Path
    catalog_output: Path
    localization_item_source: Path
    weapon_source: Path
    locale_root: Path


def default_publish_paths(repo_root: str | Path | None = None) -> PublishPaths:
    root = Path(repo_root) if repo_root is not None else Path(__file__).resolve().parents[2]
    cache_root = root / "tools" / "icon_recognition" / ".cache" / "downloads"
    data_root = root / "tools" / "zmdmap" / "data"
    return PublishPaths(
        item_source=cache_root / "item.json",
        image_root=cache_root / "images",
        asset_image_root=root / "assets" / "resource" / "image" / "IconRecognition",
        catalog_output=root / "assets" / "data" / "IconRecognition" / "recognition_items.json",
        localization_item_source=data_root / "item_mini_table.json",
        weapon_source=data_root / "weapons.json",
        locale_root=root / "assets" / "locales" / "interface",
    )


def _skipped_images(paths: PublishPaths, *, big: bool = False) -> dict[Path, Path]:
    # 下载和发布在两个进程中执行。失败项不能使用上轮残留缓存，只认本轮表对应的已发布图。
    report_path = paths.image_root.parent / "download_report.json"
    if not report_path.is_file():
        return {}
    report = json.loads(report_path.read_text(encoding="utf-8"))
    root = paths.asset_image_root
    if big:
        report = report.get("bigImages", {})
        root /= "Big"
    skipped = {}
    for key in ("preservedIcons", "unpublishedIcons", "failures"):
        for row in report.get(key, []):
            relative = Path(str(row["rarity"])) / f"{row['iconId']}.png"
            skipped[relative] = root / relative
    return skipped


def sync_published_images(
    image_root: Path,
    asset_image_root: Path,
    catalog: dict[str, dict[str, object]],
    item_source: Mapping[str, object],
    removed_items: Sequence[Mapping[str, object]] = (),
    *,
    skipped: Collection[Path] = (),
) -> set[str]:
    """按 catalog 同步图标并清理不再使用的已发布图标。"""
    expected_images: set[Path] = set()
    referenced_icon_ids: set[str] = set()
    for record in catalog.values():
        icon_id = str(record["iconId"])
        expected_images.add(Path(str(record["rarity"])) / f"{icon_id}.png")
        referenced_icon_ids.add(icon_id)

    # 流体物品本身不进入 catalog，稀有度必须以 item.json 的源记录为准。
    source_by_icon_id = {
        record.get("iconId"): record
        for record in item_source.values()
        if isinstance(record, Mapping) and isinstance(record.get("iconId"), str)
    }
    for record in catalog.values():
        fluid_icon_id = record.get("fluidIconId")
        if not isinstance(fluid_icon_id, str) or not fluid_icon_id:
            continue
        fluid_source = source_by_icon_id.get(fluid_icon_id)
        if fluid_source is None:
            raise ValueError(f"item.json 找不到流体图标对应物品: {fluid_icon_id}")
        referenced_icon_ids.add(fluid_icon_id)
        expected_images.add(
            Path(str(fluid_source["rarity"])) / f"{fluid_icon_id}.png"
        )
    asset_image_root.mkdir(parents=True, exist_ok=True)

    # 黑名单物品可能与正常物品共用图标;只有当前 catalog 完全不再引用时才能删除。
    for removal in removed_items:
        icon_id = removal.get("iconId")
        if not isinstance(icon_id, str) or not icon_id:
            continue
        icon_id = validate_identifier(icon_id, field="黑名单移除项.iconId")
        if icon_id in referenced_icon_ids:
            continue
        for rarity_directory in rarity_directories(asset_image_root):
            stale = rarity_directory / f"{icon_id}.png"
            if stale.is_file():
                stale.unlink()

    changed_icon_ids: set[str] = set()
    for relative_path in expected_images:
        if relative_path in skipped:
            continue
        destination = asset_image_root / relative_path
        source = image_root / relative_path
        stale_paths = []
        for rarity_directory in rarity_directories(asset_image_root):
            path = rarity_directory / relative_path.name
            if path.is_file() and path != destination:
                stale_paths.append(path)
        if destination.exists():
            for stale in stale_paths:
                stale.unlink()
            if source.is_file() and not same_image_pixels(source, destination):
                shutil.copy2(source, destination)
                changed_icon_ids.add(relative_path.stem)
            continue
        if len(stale_paths) == 1:
            destination.parent.mkdir(parents=True, exist_ok=True)
            stale_paths[0].replace(destination)
            if source.is_file() and not same_image_pixels(source, destination):
                shutil.copy2(source, destination)
            changed_icon_ids.add(relative_path.stem)
            continue
        if not source.is_file():
            continue
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, destination)
        changed_icon_ids.add(relative_path.stem)
    return changed_icon_ids


def sync_published_big_images(
    image_root: Path,
    asset_image_root: Path,
    catalog: Mapping[str, Mapping[str, object]],
    big_icon_ids: set[str],
    *,
    skipped: Collection[Path] = (),
) -> None:
    source_root = image_root.parent / "big_images"
    target_root = asset_image_root / "Big"
    expected: set[Path] = set()
    for record in catalog.values():
        icon_id = str(record["iconId"])
        if icon_id not in big_icon_ids:
            continue
        relative_path = Path(str(record["rarity"])) / f"{icon_id}.png"
        expected.add(relative_path)
        target = target_root / relative_path
        if relative_path in skipped:
            if not target.is_file():
                raise FileNotFoundError(f"大图名单中的图标下载失败且没有已发布图片: {target}")
            continue
        source = source_root / relative_path
        if not source.is_file():
            raise FileNotFoundError(f"大图名单中的下载缓存不存在: {source}")
        validate_icon_png_bytes(source.read_bytes())
        target.parent.mkdir(parents=True, exist_ok=True)
        if not same_image_pixels(source, target):
            shutil.copy2(source, target)
    if target_root.is_dir():
        for rarity_directory in rarity_directories(target_root):
            for path in rarity_directory.glob("*.png"):
                if path.relative_to(target_root) not in expected:
                    path.unlink()


def publish(paths: PublishPaths) -> tuple[int, dict[str, int]]:
    previous_catalog = (
        load_json_object(paths.catalog_output)
        if paths.catalog_output.is_file()
        else {}
    )
    source = json.loads(paths.item_source.read_text(encoding="utf-8-sig"), object_pairs_hook=OrderedDict)
    if not isinstance(source, dict):
        raise ValueError(f"JSON 顶层必须是对象: {paths.item_source}")
    source, removals = apply_item_blacklist(source)
    skipped = _skipped_images(paths)
    catalog = build_catalog(source, paths.image_root, image_overrides=skipped)
    localization_source = build_source_index(
        read_payload(paths.localization_item_source),
        read_payload(paths.weapon_source),
    )
    zh_cn_values = build_locale_values(
        catalog,
        localization_source,
        "CN",
    )
    for item_id, record in catalog.items():
        record["name"] = zh_cn_values[f"iconRecognition.item.name.{item_id}"]
    changed_icon_ids = sync_published_images(
        paths.image_root,
        paths.asset_image_root,
        catalog,
        source,
        removals,
        skipped=skipped,
    )
    sync_published_big_images(
        paths.image_root, paths.asset_image_root, catalog, load_big_icon_ids(), skipped=_skipped_images(paths, big=True)
    )
    paths.catalog_output.parent.mkdir(parents=True, exist_ok=True)
    write_catalog(catalog, paths.catalog_output)
    refresh_item_ids = {
        item_id
        for item_id, record in catalog.items()
        if record["iconId"] in changed_icon_ids
        or record.get("fluidIconId") in changed_icon_ids
        or any(
            previous_catalog.get(item_id, {}).get(field) != record.get(field)
            for field in ("iconId", "rarity", "fluidIconId")
        )
    }
    generate_ui_icons(refresh_item_ids=refresh_item_ids)
    locale_counts = generate_locales(
        paths.catalog_output,
        paths.localization_item_source,
        paths.weapon_source,
        paths.locale_root,
    )
    return len(catalog), locale_counts


def publish_fixed_items(paths: PublishPaths) -> int:
    fixed_source = {
        item_id: {
            "name": payload["name"],
            "names": payload["names"],
            "category": payload["category"],
            "storageKind": payload["storageKind"],
            "categoryType": payload["categoryType"],
            "rarity": payload["rarity"],
            "iconId": payload["iconId"],
            "fullContainers": [],
        }
        for item_id, payload in FIXED_ITEMS.items()
    }
    existing_rarity_directories = rarity_directories(paths.asset_image_root)
    skipped = _skipped_images(paths)
    for payload in FIXED_ITEMS.values():
        relative = Path(str(payload["rarity"])) / f"{payload['iconId']}.png"
        if relative in skipped:
            continue
        source = paths.image_root / relative
        validate_icon_png_bytes(source.read_bytes())
        for rarity_directory in existing_rarity_directories:
            stale = rarity_directory / source.name
            expected = paths.asset_image_root / str(payload["rarity"]) / source.name
            if stale.is_file() and stale != expected:
                stale.unlink()
        destination = paths.asset_image_root / str(payload["rarity"]) / source.name
        destination.parent.mkdir(parents=True, exist_ok=True)
        if not same_image_pixels(source, destination):
            shutil.copy2(source, destination)

    fixed_catalog = build_catalog(fixed_source, paths.asset_image_root)
    if len(fixed_catalog) != len(FIXED_ITEMS):
        raise ValueError("固定物品图标未完整生成 catalog")
    zh_cn_values = build_locale_values(fixed_catalog, fixed_source, "CN")
    for locale, (weapon_language, _) in LOCALE_MAP.items():
        values = build_locale_values(fixed_catalog, fixed_source, weapon_language)
        locale_path = paths.locale_root / f"{locale}.json"
        update_interface_locale(locale_path, values, remove_stale=False)

    for item_id, record in fixed_catalog.items():
        record["name"] = zh_cn_values[f"iconRecognition.item.name.{item_id}"]
    catalog = load_json_object(paths.catalog_output)
    catalog.update(fixed_catalog)
    write_catalog(OrderedDict(sorted(catalog.items())), paths.catalog_output)
    return len(fixed_catalog)


def main() -> int:
    defaults = default_publish_paths()
    parser = argparse.ArgumentParser(description="生成 IconRecognition 发布资源")
    parser.add_argument("--item-source", type=Path, default=defaults.item_source)
    parser.add_argument("--image-root", type=Path, default=defaults.image_root)
    parser.add_argument("--asset-image-root", type=Path, default=defaults.asset_image_root)
    parser.add_argument("--catalog-output", type=Path, default=defaults.catalog_output)
    parser.add_argument("--localization-item-source", type=Path, default=defaults.localization_item_source)
    parser.add_argument("--weapon-source", type=Path, default=defaults.weapon_source)
    parser.add_argument("--locale-root", type=Path, default=defaults.locale_root)
    parser.add_argument("--fixed-only", action="store_true")
    args = parser.parse_args()
    paths = PublishPaths(
        item_source=args.item_source,
        image_root=args.image_root,
        asset_image_root=args.asset_image_root,
        catalog_output=args.catalog_output,
        localization_item_source=args.localization_item_source,
        weapon_source=args.weapon_source,
        locale_root=args.locale_root,
    )
    if args.fixed_only:
        print(json.dumps({"fixed": publish_fixed_items(paths)}, ensure_ascii=False, indent=4))
        return 0
    count, locale_counts = publish(paths)
    print(json.dumps({"catalog": count, "locales": locale_counts}, ensure_ascii=False, indent=4))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
